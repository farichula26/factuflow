package handler

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/farid/factuflow/internal/archiver"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/xmlutils"
)

var topicEmit = kafka.Colas[0].Topic // cpe.emit

func (s *Server) crearCPE(w http.ResponseWriter, r *http.Request) {
	var req CPERequest
	if !readJSON(w, r, &req) {
		return
	}
	c, err := req.comprobante(s.hoy())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	t, err := c.Validar(s.Cfg.IGVTasa)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	c.Origen, c.IdempotencyKey = origenDe(r), r.Header.Get("Idempotency-Key")
	if len(c.IdempotencyKey) > 100 {
		writeErr(w, r, errCampo{"Idempotency-Key", "Idempotency-Key admite hasta 100 caracteres"})
		return
	}
	ruc := s.Cfg.EmisorRUC
	out, err := s.Repo.CrearComprobante(r.Context(), c, t, ruc,
		func(c domain.Comprobante) ([]byte, error) { return s.buildBody(c, t) }, topicEmit, kafka.PayloadEnvio)
	if errors.Is(err, domain.ErrNoEncontrado) {
		writeErr(w, r, errCampo{"serie", fmt.Sprintf("la serie %s-%s no está registrada", c.Tipo, c.Serie)})
		return
	}
	if errors.Is(err, repository.ErrIdempotente) { // reintento del POS: mismo CPE, sin reservar otro número
		prev, pt, err := s.Repo.Obtener(r.Context(), out.ID)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": prev.ID, "file_name": domain.FileName(ruc, prev.Tipo, prev.Serie, prev.Correlativo),
			"estado": prev.Estado, "totales": totalesDTO(pt), "impresion": s.impresion(prev, pt)})
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	fn := domain.FileName(ruc, out.Tipo, out.Serie, out.Correlativo)
	s.Hub.Publish(kafka.Evento{ComprobanteID: out.ID, FileName: fn, Estado: out.Estado, Detalle: "crear", At: time.Now()})
	writeJSON(w, http.StatusAccepted, map[string]any{"id": out.ID, "file_name": fn, "estado": out.Estado, "totales": totalesDTO(t),
		"impresion": s.impresion(out, t)})
}

func (s *Server) editarCPE(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req CPERequest
	if !readJSON(w, r, &req) {
		return
	}
	prev, _, err := s.Repo.Obtener(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if prev.Estado != domain.EstadoError && prev.Estado != domain.EstadoExcepcion { // Editar lo vuelve a verificar bajo lock
		writeErr(w, r, fmt.Errorf("solo se edita en ERROR o EXCEPCION, está en %s: %w", prev.Estado, domain.ErrEstadoInvalido))
		return
	}
	c, err := req.comprobante(s.hoy())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if c.Tipo != prev.Tipo || c.Serie != prev.Serie {
		writeErr(w, r, errCampo{"serie", "no se puede cambiar el tipo ni la serie: el número ya está asignado"})
		return
	}
	t, err := c.Validar(s.Cfg.IGVTasa)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	c.ID, c.Correlativo = id, prev.Correlativo
	body, err := s.buildBody(c, t)
	if err != nil {
		writeErr(w, r, fmt.Errorf("construir documentBody: %w", err))
		return
	}
	fn := domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
	if err := s.Repo.Editar(r.Context(), id, c, t, body, topicEmit, kafka.PayloadEnvio(id, fn)); err != nil {
		writeErr(w, r, err)
		return
	}
	s.Hub.Publish(kafka.Evento{ComprobanteID: id, FileName: fn, Estado: domain.EstadoEncolado, Detalle: "edicion", At: time.Now()})
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "file_name": fn, "estado": domain.EstadoEncolado, "totales": totalesDTO(t)})
}

type anularRequest struct {
	Motivo string `json:"motivo"`
}

// anularCPE: POST /api/cpe/{id}/anular encola la comunicación de baja (voidBill) de un CPE ACEPTADO.
func (s *Server) anularCPE(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req anularRequest
	if !readJSON(w, r, &req) {
		return
	}
	c, _, err := s.Repo.Obtener(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	motivo := strings.TrimSpace(req.Motivo)
	if err := domain.ValidarAnulacion(c, motivo, s.hoy()); err != nil {
		writeErr(w, r, errCampo{"motivo", err.Error()})
		return
	}
	fn := domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
	if err := s.Repo.SolicitarBaja(r.Context(), id, motivo, fn, topicEmit, kafka.PayloadBaja(id)); err != nil {
		writeErr(w, r, err)
		return
	}
	s.Hub.Publish(kafka.Evento{ComprobanteID: id, FileName: fn, Estado: c.Estado, Detalle: "baja ENCOLADO: solicitada", At: time.Now()})
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "file_name": fn, "estado_baja": domain.EstadoEncolado})
}

func (s *Server) reenviarCPE(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, _, err := s.Repo.Obtener(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if c.Estado == domain.EstadoError || c.Estado == domain.EstadoExcepcion || (c.Estado == domain.EstadoDLQ && c.ProviderDocumentID == "") {
		if err := domain.ValidarPlazoEmision(c.Tipo, c.FechaEmision, s.hoy()); err != nil {
			writeErr(w, r, errCampo{"fecha_emision", err.Error() + "; edite la fecha antes de reenviar"})
			return
		}
	}
	desde := []domain.Estado{domain.EstadoError, domain.EstadoExcepcion, domain.EstadoDLQ}
	if err := s.Repo.Reencolar(r.Context(), id, desde, topicEmit, kafka.PayloadEnvio(id, "")); err != nil {
		writeErr(w, r, err)
		return
	}
	s.Hub.Publish(kafka.Evento{ComprobanteID: id, Estado: domain.EstadoEncolado, Detalle: "reenvio", At: time.Now()})
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "estado": domain.EstadoEncolado})
}

// reenviarDLQ: POST /api/cpe/reenviar-dlq reencola los CPE en DLQ, el más antiguo primero, conservando su número.
// shortcut: 500 por llamada, paginar si una caída deja más en DLQ
func (s *Server) reenviarDLQ(w http.ResponseWriter, r *http.Request) {
	ids, vencidos, err := s.Repo.IDsDLQParaReenvio(r.Context(), s.hoy(), 500)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var reencolados, fallidos int
	for _, id := range ids {
		if err := s.Repo.Reencolar(r.Context(), id, []domain.Estado{domain.EstadoDLQ}, topicEmit, kafka.PayloadEnvio(id, "")); err != nil {
			if !errors.Is(err, domain.ErrEstadoInvalido) { // cambió de estado entre la lista y el lock: no es un fallo de BD
				slog.Error("reencolar desde DLQ", "comprobante_id", id, "err", err)
			}
			fallidos++
			continue
		}
		reencolados++
		s.Hub.Publish(kafka.Evento{ComprobanteID: id, Estado: domain.EstadoEncolado, Detalle: "reenvio", At: time.Now()})
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"reencolados": reencolados, "fallidos": fallidos, "vencidos": vencidos})
}

func (s *Server) obtenerCPE(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, t, err := s.Repo.Obtener(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	intentos, err := s.Repo.Intentos(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	d := s.detalle(c, t, intentos)
	b, err := s.Repo.ObtenerBaja(r.Context(), id)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	d.Baja = bajaDTO(b)
	if len(intentos) > 0 {
		// La cola se pausa sin gastar intentos: las caídas que vivió el caso explican esa espera en su línea de tiempo.
		ahora, desde := time.Now(), intentos[0].CreatedAt
		hasta := intentos[len(intentos)-1].CreatedAt
		if c.Estado == domain.EstadoEncolado || c.Estado == domain.EstadoEnviando || c.Estado == domain.EstadoPendiente {
			hasta = ahora
		}
		cs, err := s.Repo.Caidas(r.Context(), desde, hasta)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		if len(cs) > 0 {
			d.Caidas, _, _ = resumirCaidas(cs, desde, hasta, ahora)
		}
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) listarCPE(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := repository.Filtro{Tipo: q.Get("tipo"), Serie: q.Get("serie"), Estado: q.Get("estado"), Cliente: q.Get("cliente"),
		Codigo: q.Get("codigo"), Resultado: q.Get("resultado")}
	if f.Codigo != "" && !codigoSUNATRe.MatchString(f.Codigo) {
		writeErr(w, r, errCampo{"codigo", "codigo debe tener 4 dígitos"})
		return
	}
	if f.Resultado != "" && !resultadosFiltro[f.Resultado] {
		writeErr(w, r, errCampo{"resultado", fmt.Sprintf("resultado %q desconocido", f.Resultado)})
		return
	}
	if f.Estado != "" {
		for _, e := range strings.Split(f.Estado, ",") {
			if !estadosValidos[domain.Estado(e)] {
				writeErr(w, r, errCampo{"estado", fmt.Sprintf("estado %q desconocido", e)})
				return
			}
		}
	}
	for _, p := range []struct {
		campo string
		dst   **time.Time
	}{{"desde", &f.Desde}, {"hasta", &f.Hasta}} {
		if v := q.Get(p.campo); v != "" {
			d, err := fecha(p.campo, v)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			*p.dst = &d
		}
	}
	for _, p := range []struct {
		campo    string
		dst      *int
		min, max int
	}{{"limit", &f.Limit, 1, 200}, {"offset", &f.Offset, 0, 1 << 30}, {"reprocesos_min", &f.ReprocesosMin, 1, 100}} {
		if v := q.Get(p.campo); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < p.min || n > p.max {
				writeErr(w, r, errCampo{p.campo, fmt.Sprintf("%s debe ser un entero entre %d y %d", p.campo, p.min, p.max)})
				return
			}
			*p.dst = n
		}
	}
	cs, total, err := s.Repo.Listar(r.Context(), f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	items := make([]CPEResponse, len(cs))
	for i, c := range cs {
		items[i] = s.resumen(c.Comprobante)
		total := Monto(c.Total)
		items[i].Total = &total
		items[i].Reprocesos, items[i].EstadoBaja = c.Reprocesos, c.EstadoBaja
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

var (
	codigoSUNATRe    = regexp.MustCompile(`^[0-9]{4}$`)
	resultadosFiltro = map[string]bool{"rechazado": true, "excepcion": true, "transitorio": true, "ambiguo": true, "dlq": true, "adoptado": true, "plazo_vencido": true}
)

var estadosValidos = map[domain.Estado]bool{domain.EstadoEncolado: true, domain.EstadoEnviando: true, domain.EstadoPendiente: true,
	domain.EstadoAceptado: true, domain.EstadoRechazado: true, domain.EstadoExcepcion: true, domain.EstadoError: true, domain.EstadoDLQ: true}

// conteoCPE: GET /api/cpe/conteo → {"ENCOLADO": n, …} para las bandejas.
func (s *Server) conteoCPE(w http.ResponseWriter, r *http.Request) {
	c, err := s.Repo.ConteoPorEstado(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

var formatosPDF = map[string]bool{"A4": true, "A5": true, "ticket58mm": true, "ticket80mm": true}

func (s *Server) pdfCPE(w http.ResponseWriter, r *http.Request) {
	formato := r.URL.Query().Get("formato")
	if formato == "" {
		formato = "A4"
	}
	if !formatosPDF[formato] {
		writeErr(w, r, errCampo{"formato", "formato debe ser A4, A5, ticket58mm o ticket80mm"})
		return
	}
	c, _, err := s.Repo.Obtener(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if c.ProviderDocumentID == "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "el comprobante aún no tiene documento en APISUNAT"})
		return
	}
	fn := domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
	rc, err := s.Provider.PDF(r.Context(), c.ProviderDocumentID, formato, fn)
	if err != nil {
		slog.Error("pdf de APISUNAT", "comprobante_id", c.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "no se pudo obtener el PDF de APISUNAT"})
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", fn+".pdf"))
	if _, err := io.Copy(w, rc); err != nil {
		slog.Warn("copiar pdf", "comprobante_id", c.ID, "err", err)
	}
}

// archivoCPE sirve XML o CDR en cascada: PostgreSQL → Disco local → Proxy HTTP APISUNAT (con guarda SSRF).
// archivoCPE sirve el XML o CDR del comprobante (o, con baja, los de su comunicación de baja): PG → disco → APISUNAT.
func (s *Server) archivoCPE(cual string, baja bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, _, err := s.Repo.Obtener(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			writeErr(w, r, err)
			return
		}
		baseFn := domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
		obtenerArchivo := s.Repo.ObtenerArchivoComprobante
		if baja {
			b, err := s.Repo.ObtenerBaja(r.Context(), c.ID)
			if err == nil && b == nil {
				err = fmt.Errorf("el comprobante no tiene baja: %w", domain.ErrNoEncontrado)
			}
			if err != nil {
				writeErr(w, r, err)
				return
			}
			baseFn += "-baja"
			c.XMLURL, c.CDRURL = b.XMLURL, b.CDRURL
			obtenerArchivo = s.Repo.ObtenerArchivoBaja
		}
		prefijo := ""
		if cual == "cdr" {
			prefijo = "R-"
		}
		servirBytes := func(filename string, data []byte) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
			if _, err := w.Write(data); err != nil {
				slog.Warn("escribir "+cual, "comprobante_id", c.ID, "err", err)
			}
		}

		// Nivel 1: PostgreSQL
		arch, err := obtenerArchivo(r.Context(), c.ID)
		if err != nil {
			slog.Warn("leer archivo pg", "comprobante_id", c.ID, "err", err)
		}
		if arch != nil {
			if cual == "xml" && len(arch.XMLGzip) > 0 {
				plain, err := xmlutils.GzipDecompress(arch.XMLGzip)
				if err == nil {
					servirBytes(baseFn+".xml", plain)
					return
				}
				slog.Warn("descomprimir xml pg", "comprobante_id", c.ID, "err", err)
			}
			if cual == "cdr" && len(arch.CDRBytes) > 0 {
				ext := cmp.Or(arch.CDRExt, ".zip")
				servirBytes(prefijo+baseFn+ext, arch.CDRBytes)
				return
			}
		}

		// Nivel 2: Disco local
		if s.Cfg.ArchiveDir != "" {
			dir := archiver.DiskDir(s.Cfg.ArchiveDir, c.FechaEmision)
			var candidatos []string
			if cual == "xml" {
				if arch != nil && arch.XMLDiskPath != "" {
					candidatos = append(candidatos, arch.XMLDiskPath)
				}
				candidatos = append(candidatos, filepath.Join(dir, baseFn+".xml"))
			} else {
				if arch != nil && arch.CDRDiskPath != "" {
					candidatos = append(candidatos, arch.CDRDiskPath)
				}
				candidatos = append(candidatos, filepath.Join(dir, prefijo+baseFn+".zip"), filepath.Join(dir, prefijo+baseFn+".xml"))
			}
			for _, p := range candidatos {
				if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
					servirBytes(filepath.Base(p), data)
					return
				}
			}
		}

		// Nivel 3: Fallback Proxy APISUNAT
		raw := c.XMLURL
		if cual == "cdr" {
			raw = c.CDRURL
		}
		if raw == "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "el comprobante aún no tiene " + cual})
			return
		}
		u, err := url.Parse(raw)
		if err != nil || !s.hostPermitido(u) {
			slog.Warn("url de "+cual+" no permitida", "comprobante_id", c.ID)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "la URL del " + cual + " no apunta a APISUNAT"})
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		resp, err := s.HTTP.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if err == nil {
				resp.Body.Close()
				err = fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			slog.Error("descargar "+cual, "comprobante_id", c.ID, "err", err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "no se pudo descargar el " + cual + " de APISUNAT"})
			return
		}
		defer resp.Body.Close()
		ext := path.Ext(u.Path)
		if ext == "" {
			ext = ".xml"
		}
		fn := prefijo + baseFn + ext
		// Contenido de terceros servido desde nuestro origen: siempre descarga, nunca render.
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fn))
		if _, err := io.Copy(w, resp.Body); err != nil {
			slog.Warn("copiar "+cual, "comprobante_id", c.ID, "err", err)
		}
	}
}
