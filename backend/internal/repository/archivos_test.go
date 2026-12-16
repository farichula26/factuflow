package repository

import (
	"context"
	"testing"

	"github.com/farid/factuflow/internal/domain"
)

func TestArchivadoCicloCompleto(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion = "Contado", nil, nil
	c.Cliente.Direccion = "JR. JUNIN 450, LIMA"
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	xmlURL, cdrURL := "https://cdn.apisunat.com/x.xml", "https://cdn.apisunat.com/c.zip"
	pend := "PENDIENTE"
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado,
		Cambios{XMLURL: &xmlURL, CDRURL: &cdrURL, ArchivosEstado: &pend}, Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}

	ps, err := r.ReclamarArchivosPendientes(ctx, 10)
	if err != nil || len(ps) != 1 || ps[0].ID != out.ID {
		t.Fatalf("pendientes = %+v, err=%v", ps, err)
	}
	if err := r.MarcarArchivoFallido(ctx, out.ID, "timeout temporal"); err != nil {
		t.Fatal(err)
	}
	ps2, err := r.ReclamarArchivosPendientes(ctx, 10)
	if err != nil || len(ps2) != 1 || ps2[0].ID != out.ID {
		t.Fatalf("fallido debe seguir siendo reclamable: %+v err=%v", ps2, err)
	}

	err = r.GuardarArchivoComprobante(ctx, out.ID, "digestXYZ==", ArchivoGuardado{
		XMLGzip: []byte("gzbytes"), XMLSHA256: "sha1", XMLDiskPath: "/tmp/a.xml",
		CDRBytes: []byte("cdrzip"), CDRExt: ".zip", CDRSHA256: "sha2", CDRDiskPath: "/tmp/R-a.zip",
		CDRResponseCode: "0", CDRDescription: "Aceptado",
	})
	if err != nil {
		t.Fatal(err)
	}
	ps3, err := r.ReclamarArchivosPendientes(ctx, 10)
	if err != nil || len(ps3) != 0 {
		t.Fatalf("ya archivado no debe reclamarse: %+v err=%v", ps3, err)
	}

	got, _, err := r.Obtener(ctx, out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cliente.Direccion != "JR. JUNIN 450, LIMA" || got.DigestValue != "digestXYZ==" || got.ArchivosEstado != "ARCHIVADO" {
		t.Fatalf("cpe = %+v", got)
	}
	arch, err := r.ObtenerArchivoComprobante(ctx, out.ID)
	if err != nil || arch == nil || string(arch.XMLGzip) != "gzbytes" || arch.CDRExt != ".zip" || arch.CDRResponseCode != "0" {
		t.Fatalf("arch = %+v, err=%v", arch, err)
	}
}
