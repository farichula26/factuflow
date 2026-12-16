package archiver

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/xmlutils"
)

const testXML = `<?xml version="1.0" encoding="UTF-8"?>
<Invoice xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
  <ds:Signature><ds:SignedInfo><ds:Reference><ds:DigestValue>hashFirmado== </ds:DigestValue></ds:Reference></ds:SignedInfo></ds:Signature>
</Invoice>`

const testCDR = `<?xml version="1.0" encoding="UTF-8"?>
<ar:ApplicationResponse xmlns:ar="urn:oasis:names:specification:ubl:schema:xsd:ApplicationResponse-2"
  xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2"
  xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2">
  <cac:DocumentResponse><cac:Response>
    <cbc:ResponseCode>0</cbc:ResponseCode>
    <cbc:Description>La Factura ha sido aceptada</cbc:Description>
  </cac:Response></cac:DocumentResponse>
</ar:ApplicationResponse>`

func zipEntry(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testRepo(t *testing.T) *repository.Repo {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no definida")
	}
	ctx := context.Background()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET search_path TO "+schema+", public")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	if err := repository.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	r := &repository.Repo{Pool: pool}
	id, _, err := r.UpsertSerie(ctx, domain.TipoFactura, "F001")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ReconciliarSerie(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestArchiveOneDobleCopiaYDigest(t *testing.T) {
	r := testRepo(t)
	ctx := context.Background()
	d := decimal.RequireFromString
	it := domain.Item{Descripcion: "Servicio", Unidad: "ZZ", Cantidad: d("1"), ValorUnitario: d("100"), Afectacion: domain.AfectacionGravado}
	c := domain.Comprobante{
		Tipo: domain.TipoFactura, Serie: "F001", FechaEmision: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC), Moneda: "PEN",
		Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC"}, Items: []domain.Item{it}, FormaPago: "Contado",
	}
	tot := domain.Totales{
		Lineas:  []domain.Linea{{Item: it, ValorVenta: d("100"), IGV: d("18"), PrecioUnitario: d("118"), Total: d("118")}},
		Gravada: d("100"), IGV: d("18"), Total: d("118"), NetoPendiente: d("118"), TotalConPercepcion: d("118"),
	}
	created, err := r.CrearComprobante(ctx, c, tot, "20100070970",
		func(domain.Comprobante) ([]byte, error) { return []byte(`{}`), nil },
		"cpe.emit", func(id, fn string) []byte { return []byte(fmt.Sprintf(`{"comprobante_id":%q}`, id)) })
	if err != nil {
		t.Fatal(err)
	}

	cdrZIP := zipEntry(t, "R-20100070970-01-F001-00000001.xml", []byte(testCDR))
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/doc.xml":
			_, _ = w.Write([]byte(testXML))
		case "/cdr.zip":
			_, _ = w.Write(cdrZIP)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	xmlURL, cdrURL := srv.URL+"/doc.xml", srv.URL+"/cdr.zip"
	pend := "PENDIENTE"
	if err := r.Transicionar(ctx, created.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado,
		repository.Cambios{XMLURL: &xmlURL, CDRURL: &cdrURL, ArchivosEstado: &pend}, repository.Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	w := New(r, "20100070970", dir, srv.URL, srv.Client())
	w.Sweep(ctx)

	got, _, err := r.Obtener(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DigestValue != "hashFirmado==" || got.ArchivosEstado != "ARCHIVADO" {
		t.Fatalf("comprobante = %+v", got)
	}

	// Copia 1: PostgreSQL
	arch, err := r.ObtenerArchivoComprobante(ctx, created.ID)
	if err != nil || arch == nil {
		t.Fatalf("arch = %+v, err=%v", arch, err)
	}
	plainXML, err := xmlutils.GzipDecompress(arch.XMLGzip)
	if err != nil || string(plainXML) != testXML {
		t.Fatalf("xml pg = %q, err=%v", string(plainXML), err)
	}
	if arch.CDRExt != ".zip" || !bytes.Equal(arch.CDRBytes, cdrZIP) || arch.CDRResponseCode != "0" {
		t.Fatalf("cdr pg = %+v", arch)
	}

	// Copia 2: Disco local
	diskXML := filepath.Join(dir, "2026", "12", "11", "20100070970-01-F001-00000001.xml")
	diskCDR := filepath.Join(dir, "2026", "12", "11", "R-20100070970-01-F001-00000001.zip")
	if b, err := os.ReadFile(diskXML); err != nil || string(b) != testXML {
		t.Fatalf("xml disco = %v, %s", err, b)
	}
	if b, err := os.ReadFile(diskCDR); err != nil || !bytes.Equal(b, cdrZIP) {
		t.Fatalf("cdr disco = %v", err)
	}

	// La comunicación de baja aceptada se respalda igual, con sufijo -baja.
	if err := r.SolicitarBaja(ctx, created.ID, "Error en el precio", "fn", "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.TransicionarBaja(ctx, created.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado,
		repository.Cambios{XMLURL: &xmlURL, CDRURL: &cdrURL, ArchivosEstado: &pend}, repository.Intento{Op: "baja_poll"}); err != nil {
		t.Fatal(err)
	}
	w.Sweep(ctx)
	if b, err := r.ObtenerBaja(ctx, created.ID); err != nil || b.ArchivosEstado != "ARCHIVADO" {
		t.Fatalf("baja = %+v %v", b, err)
	}
	if a, err := r.ObtenerArchivoBaja(ctx, created.ID); err != nil || !bytes.Equal(a.CDRBytes, cdrZIP) {
		t.Fatalf("archivo baja = %+v %v", a, err)
	}
	for _, f := range []string{"20100070970-01-F001-00000001-baja.xml", "R-20100070970-01-F001-00000001-baja.zip"} {
		if _, err := os.Stat(filepath.Join(dir, "2026", "12", "11", f)); err != nil {
			t.Fatalf("%s en disco: %v", f, err)
		}
	}
}
