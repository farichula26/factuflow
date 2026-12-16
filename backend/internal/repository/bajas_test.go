package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/farid/factuflow/internal/domain"
)

func TestBajaCiclo(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	id := out.ID
	if err := r.SolicitarBaja(ctx, id, "Error en el precio", "F", "cpe.emit", []byte(`{}`)); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("baja de un CPE no aceptado: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE comprobantes SET estado='ACEPTADO', provider_document_id='doc-1' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := r.SolicitarBaja(ctx, id, "Error en el precio", "20123456789-01-F001-00000001", "cpe.emit", []byte(`{"op":"void_send"}`)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM outbox WHERE key='20123456789-01-F001-00000001' AND payload::text LIKE '%void_send%'`); n != 1 {
		t.Fatalf("outbox de la baja = %d", n)
	}
	if err := r.SolicitarBaja(ctx, id, "Otra vez", "F", "cpe.emit", []byte(`{}`)); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("baja duplicada en curso: %v", err)
	}
	if ok, err := r.ReclamarBaja(ctx, id, time.Minute); err != nil || !ok {
		t.Fatalf("reclamar: %v %v", ok, err)
	}
	if ok, _ := r.ReclamarBaja(ctx, id, time.Minute); ok {
		t.Fatal("el lease vigente no debe dejar reclamar de nuevo")
	}
	doc, fn, xml := "ra-1", "20123456789-RA-20261216-00001", "https://x.apisunat.com/ra.xml"
	if err := r.TransicionarBaja(ctx, id, []domain.Estado{domain.EstadoEnviando}, domain.EstadoPendiente, Cambios{ProviderDocumentID: &doc}, Intento{Op: "baja", Resultado: "ok"}); err != nil {
		t.Fatal(err)
	}
	pend := "PENDIENTE"
	if err := r.TransicionarBaja(ctx, id, []domain.Estado{domain.EstadoPendiente}, domain.EstadoAceptado,
		Cambios{FileName: &fn, XMLURL: &xml, ArchivosEstado: &pend}, Intento{Op: "baja_poll", Resultado: "aceptado"}); err != nil {
		t.Fatal(err)
	}
	b, err := r.ObtenerBaja(ctx, id)
	if err != nil || b == nil || b.Estado != domain.EstadoAceptado || b.ProviderDocumentID != doc || b.FileName != fn || b.Motivo != "Error en el precio" {
		t.Fatalf("baja = %+v %v", b, err)
	}
	if got, _, _ := r.Obtener(ctx, id); got.Estado != domain.EstadoAceptado {
		t.Fatalf("el comprobante debe seguir ACEPTADO, está %s", got.Estado)
	}
	if err := r.SolicitarBaja(ctx, id, "De nuevo", "F", "cpe.emit", []byte(`{}`)); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("una baja aceptada no se repite: %v", err)
	}
	ps, err := r.BajasArchivoPendiente(ctx, 10)
	if err != nil || len(ps) != 1 || ps[0].ID != id || ps[0].XMLURL != xml {
		t.Fatalf("pendientes = %+v %v", ps, err)
	}
	if err := r.GuardarArchivoBaja(ctx, id, ArchivoGuardado{XMLGzip: []byte("gz"), CDRBytes: []byte("cdr"), CDRExt: ".zip"}); err != nil {
		t.Fatal(err)
	}
	if a, err := r.ObtenerArchivoBaja(ctx, id); err != nil || string(a.XMLGzip) != "gz" || a.CDRExt != ".zip" {
		t.Fatalf("archivo = %+v %v", a, err)
	}
	if ps, _ := r.BajasArchivoPendiente(ctx, 10); len(ps) != 0 {
		t.Fatalf("ya archivada: %+v", ps)
	}
	// Una baja rechazada se puede volver a pedir.
	if _, err := pool.Exec(ctx, `UPDATE bajas SET estado='RECHAZADO' WHERE comprobante_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := r.SolicitarBaja(ctx, id, "Reintento", "F", "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if b, _ := r.ObtenerBaja(ctx, id); b.Estado != domain.EstadoEncolado || b.ProviderDocumentID != "" || b.Motivo != "Reintento" {
		t.Fatalf("baja reactivada = %+v", b)
	}
}

func TestKPIsExcluyenAnulados(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	a, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	b, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE comprobantes SET estado='ACEPTADO' WHERE id IN ($1,$2)`, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO bajas (comprobante_id, motivo, estado) VALUES ($1,'Error en el precio','ACEPTADO')`, a.ID); err != nil {
		t.Fatal(err)
	}
	k, err := r.KPIs(ctx, c.FechaEmision, c.FechaEmision)
	if err != nil {
		t.Fatal(err)
	}
	if k.PorEstado["ANULADO"] != 1 || k.PorEstado["ACEPTADO"] != 1 || !k.TotalPEN.Equal(tot.Total) || k.Cantidad != 1 {
		t.Fatalf("kpis = %+v", k)
	}
	e, err := r.Estadisticas(ctx, c.FechaEmision, c.FechaEmision, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Serie) != 1 || !e.Serie[0].ImportePEN.Equal(tot.Total) {
		t.Fatalf("serie = %+v", e.Serie)
	}
}
