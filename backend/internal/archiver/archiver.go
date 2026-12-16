// Package archiver descarga y archiva localmente los XML firmados y CDR en doble copia (PostgreSQL + disco).
package archiver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/xmlutils"
)

const maxDownloadBytes = 25 << 20 // 25 MiB máx. por archivo XML/CDR descargado.

type Worker struct {
	Repo       *repository.Repo
	EmisorRUC  string
	ArchiveDir string
	BaseURL    string
	HTTP       *http.Client

	trigger chan string
}

func New(repo *repository.Repo, emisorRUC, archiveDir, baseURL string, httpClient *http.Client) *Worker {
	w := &Worker{
		Repo:       repo,
		EmisorRUC:  emisorRUC,
		ArchiveDir: archiveDir,
		BaseURL:    baseURL,
		trigger:    make(chan string, 256),
	}
	if httpClient != nil {
		w.HTTP = httpClient
	} else {
		w.HTTP = &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(r *http.Request, _ []*http.Request) error {
				if !w.hostPermitido(r.URL) {
					return errors.New("redirección a host no permitido")
				}
				return nil
			},
		}
	}
	return w
}

// DiskDir devuelve el subdirectorio por fecha de emisión ({ArchiveDir}/{YYYY}/{MM}/{DD}).
func DiskDir(archiveDir string, fechaEmision time.Time) string {
	y, m, d := fechaEmision.Date()
	return filepath.Join(archiveDir, fmt.Sprintf("%04d", y), fmt.Sprintf("%02d", m), fmt.Sprintf("%02d", d))
}

// Trigger solicita el archivado inmediato de un comprobante sin bloquear al consumidor Kafka.
func (w *Worker) Trigger(id string) {
	if id == "" || w.trigger == nil {
		return
	}
	select {
	case w.trigger <- id:
	default:
		// El barrido periódico cada 30s recogerá los restantes pendientes si el canal está lleno.
	}
}

// Run ejecuta el barrido inicial, atiende eventos inmediatos vía Trigger y reintenta cada 30s hasta cancelar ctx.
func (w *Worker) Run(ctx context.Context) {
	w.Sweep(ctx)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-w.trigger:
			w.archiveByID(ctx, id)
			w.sweepBajas(ctx) // el aviso también llega cuando termina una baja
		case <-ticker.C:
			w.Sweep(ctx)
		}
	}
}

// Sweep procesa un lote de comprobantes (y de bajas) con archivado pendiente o fallido.
func (w *Worker) Sweep(ctx context.Context) {
	defer w.sweepBajas(ctx)
	pendientes, err := w.Repo.ReclamarArchivosPendientes(ctx, 25)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("listar archivos pendientes", "err", err)
		}
		return
	}
	for _, p := range pendientes {
		if ctx.Err() != nil {
			return
		}
		if err := w.ArchiveOne(ctx, p); err != nil && ctx.Err() == nil {
			slog.Warn("archivar comprobante", "comprobante_id", p.ID, "err", err)
		}
	}
}

func (w *Worker) sweepBajas(ctx context.Context) {
	ps, err := w.Repo.BajasArchivoPendiente(ctx, 25)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("listar bajas por archivar", "err", err)
		}
		return
	}
	for _, p := range ps {
		if ctx.Err() != nil {
			return
		}
		if err := w.ArchiveBaja(ctx, p); err != nil && ctx.Err() == nil {
			slog.Warn("archivar baja", "comprobante_id", p.ID, "err", err)
		}
	}
}

// ArchiveBaja respalda el XML y CDR de la comunicación de baja como {fileName}-baja.xml y R-{fileName}-baja.{zip|xml}.
func (w *Worker) ArchiveBaja(ctx context.Context, p repository.ArchivoPendiente) error {
	saved, _, err := w.respaldar(ctx, p, "-baja")
	if err == nil {
		err = w.Repo.GuardarArchivoBaja(ctx, p.ID, saved)
	}
	if err != nil {
		if merr := w.Repo.MarcarArchivoBajaFallido(ctx, p.ID); merr != nil {
			slog.Warn("marcar archivo de baja fallido", "comprobante_id", p.ID, "err", merr)
		}
	}
	return err
}

func (w *Worker) archiveByID(ctx context.Context, id string) {
	c, _, err := w.Repo.Obtener(ctx, id)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("cargar comprobante para archivar", "comprobante_id", id, "err", err)
		}
		return
	}
	if c.XMLURL == "" && c.CDRURL == "" {
		return
	}
	_ = w.ArchiveOne(ctx, repository.ArchivoPendiente{
		ID:           c.ID,
		Tipo:         c.Tipo,
		Serie:        c.Serie,
		Correlativo:  c.Correlativo,
		FechaEmision: c.FechaEmision,
		XMLURL:       c.XMLURL,
		CDRURL:       c.CDRURL,
	})
}

// ArchiveOne descarga XML y CDR, extrae DigestValue y metadata CDR, y guarda ambas copias (PostgreSQL + disco).
func (w *Worker) ArchiveOne(ctx context.Context, p repository.ArchivoPendiente) error {
	saved, digest, err := w.respaldar(ctx, p, "")
	if err == nil {
		err = w.Repo.GuardarArchivoComprobante(ctx, p.ID, digest, saved)
	}
	if err != nil {
		if merr := w.Repo.MarcarArchivoFallido(ctx, p.ID, err.Error()); merr != nil {
			slog.Warn("marcar archivo fallido", "comprobante_id", p.ID, "err", merr)
		}
	}
	return err
}

// respaldar descarga XML y CDR de p y los escribe en disco como {fileName}{sufijo}.xml y R-{fileName}{sufijo}.{ext}.
func (w *Worker) respaldar(ctx context.Context, p repository.ArchivoPendiente, sufijo string) (repository.ArchivoGuardado, string, error) {
	var saved repository.ArchivoGuardado
	var digest string
	fn := domain.FileName(w.EmisorRUC, p.Tipo, p.Serie, p.Correlativo) + sufijo
	dir := DiskDir(w.ArchiveDir, p.FechaEmision)
	fail := func(err error) (repository.ArchivoGuardado, string, error) { return saved, "", err }

	if p.XMLURL != "" {
		rawXML, err := w.download(ctx, p.XMLURL)
		if err != nil {
			return fail(fmt.Errorf("descargar xml: %w", err))
		}
		xmlBytes, err := xmlutils.UnwrapXML(rawXML)
		if err != nil {
			return fail(fmt.Errorf("desenvolver xml: %w", err))
		}
		if d, err := xmlutils.ExtractDigestValue(xmlBytes); err == nil {
			digest = d
		}
		gz, err := xmlutils.GzipCompress(xmlBytes)
		if err != nil {
			return fail(err)
		}
		saved.XMLGzip = gz
		saved.XMLSHA256 = xmlutils.SHA256Hex(xmlBytes)
		if w.ArchiveDir != "" {
			xmlPath := filepath.Join(dir, fn+".xml")
			if err := writeAtomic(xmlPath, xmlBytes); err != nil {
				return fail(fmt.Errorf("escribir xml en disco: %w", err))
			}
			saved.XMLDiskPath = xmlPath
		}
	}

	if p.CDRURL != "" {
		rawCDR, err := w.download(ctx, p.CDRURL)
		if err != nil {
			return fail(fmt.Errorf("descargar cdr: %w", err))
		}
		info, cdrExt, err := xmlutils.ReadCDR(rawCDR)
		if err != nil {
			return fail(fmt.Errorf("leer cdr: %w", err))
		}
		saved.CDRBytes = rawCDR
		saved.CDRExt = cdrExt
		saved.CDRSHA256 = xmlutils.SHA256Hex(rawCDR)
		saved.CDRResponseCode = info.ResponseCode
		saved.CDRDescription = info.Description
		if w.ArchiveDir != "" {
			cdrPath := filepath.Join(dir, "R-"+fn+cdrExt)
			if err := writeAtomic(cdrPath, rawCDR); err != nil {
				return fail(fmt.Errorf("escribir cdr en disco: %w", err))
			}
			saved.CDRDiskPath = cdrPath
		}
	}

	return saved, digest, nil
}

func (w *Worker) download(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !w.hostPermitido(u) {
		return nil, errors.New("URL no permitida por política SSRF")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("construir request: %w", err)
	}
	resp, err := w.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("leer respuesta: %w", err)
	}
	if len(data) > maxDownloadBytes {
		return nil, fmt.Errorf("archivo excede límite de %d bytes", maxDownloadBytes)
	}
	return data, nil
}

func (w *Worker) hostPermitido(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	h := u.Hostname()
	if h == "apisunat.com" || strings.HasSuffix(h, ".apisunat.com") {
		return true
	}
	base, err := url.Parse(w.BaseURL)
	return err == nil && base.Hostname() != "" && h == base.Hostname()
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o640); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
