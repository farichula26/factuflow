package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/farid/factuflow/internal/provider/mock"
	"github.com/farid/factuflow/internal/repository"
)

type lastNumberFalla struct{ *mock.Mock }

func (lastNumberFalla) LastNumber(context.Context, string, string) (int, error) {
	return 0, errors.New("apisunat caído")
}

func TestVerificacionSeriesAlIniciar(t *testing.T) {
	s, m := nuevoServer(t)
	ctx := context.Background()
	f, b := serieID(t, s, "F001"), serieID(t, s, "B001")
	for _, x := range []repository.Serie{f, b} {
		if err := s.Repo.ReconciliarSerie(ctx, x.ID, 3); err != nil {
			t.Fatal(err)
		}
	}
	if err := VerificarSeries(ctx, s.Repo, lastNumberFalla{m}); err != nil {
		t.Fatal(err)
	}
	if serieID(t, s, "F001").Bloqueada {
		t.Error("APISUNAT caído no debe bloquear")
	}
	m.LastNumbers["01-F001"] = 5 // APISUNAT usó números que FactuFlow no conoce
	m.LastNumbers["03-B001"] = 2 // CPE locales aún no enviados: no es peligroso
	if err := VerificarSeries(ctx, s.Repo, m); err != nil {
		t.Fatal(err)
	}
	f = serieID(t, s, "F001")
	if !f.Bloqueada || !strings.Contains(f.MotivoBloqueo, "5") || !strings.Contains(f.MotivoBloqueo, "3") {
		t.Errorf("F001 = %+v", f)
	}
	if serieID(t, s, "B001").Bloqueada {
		t.Error("B001 no debe bloquearse")
	}

	ck := sesion(t, s)
	rec := do(t, s, http.MethodPost, "/api/series/"+strconv.Itoa(f.ID)+"/reconciliar", "", ck)
	if f = serieID(t, s, "F001"); rec.Code != 200 || f.Bloqueada || f.UltimoCorrelativo != 5 {
		t.Errorf("reconciliar: %d %s %+v", rec.Code, rec.Body, f)
	}
}

func TestVerificarAmbienteContraElToken(t *testing.T) {
	s, _ := nuevoServer(t)
	ctx := context.Background()
	responde := func(prod bool, err error) func(context.Context, string, string) (bool, error) {
		return func(context.Context, string, string) (bool, error) { return prod, err }
	}
	for _, c := range []struct {
		ambiente string
		prod     bool
		err      error
		falla    bool
	}{
		{"DESARROLLO", false, nil, false},
		{"PRODUCCION", true, nil, false},
		{"DESARROLLO", true, nil, true},  // token real rotulado como prueba
		{"PRODUCCION", false, nil, true}, // ventas que nunca llegarían a SUNAT
		{"PRODUCCION", false, errors.New("apisunat caído"), false},
	} {
		err := VerificarAmbiente(ctx, s.Repo, responde(c.prod, c.err), c.ambiente)
		if (err != nil) != c.falla {
			t.Errorf("%s con production=%t (err %v): %v", c.ambiente, c.prod, c.err, err)
		}
	}
}

func TestSeries(t *testing.T) {
	s, m := nuevoServer(t)
	ck := sesion(t, s)
	for _, body := range []string{`{"tipo":"01","serie":"B002"}`, `{"tipo":"03","serie":"F002"}`, `{"tipo":"09","serie":"F002"}`,
		`{"tipo":"07","serie":"X001"}`, `{"tipo":"01","serie":"F02"}`, `{"tipo":"01","serie":"f002"}`} {
		if rec := do(t, s, http.MethodPost, "/api/series", body, ck); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	m.LastNumbers["07-FC01"] = 7
	if rec := do(t, s, http.MethodPost, "/api/series", `{"tipo":"07","serie":"FC01"}`, ck); rec.Code != http.StatusCreated {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, http.MethodPost, "/api/series", `{"tipo":"08","serie":"BD01"}`, ck); rec.Code != http.StatusCreated {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	if fc := serieID(t, s, "FC01"); !fc.Bloqueada || !strings.Contains(fc.MotivoBloqueo, "APISUNAT=7") {
		t.Errorf("serie con números previos en APISUNAT debe quedar bloqueada: %+v", fc)
	}
	if bd := serieID(t, s, "BD01"); bd.Bloqueada || bd.UltimoCorrelativo != 0 {
		t.Errorf("BD01 verificada en 0 debe quedar desbloqueada: %+v", bd)
	}
	// Repetir el POST de una serie existente no la toca, aunque APISUNAT reporte otro número.
	m.LastNumbers["01-F001"] = 9
	if rec := do(t, s, http.MethodPost, "/api/series", `{"tipo":"01","serie":"F001"}`, ck); rec.Code != http.StatusConflict {
		t.Errorf("serie existente: %d %s", rec.Code, rec.Body)
	}
	if f := serieID(t, s, "F001"); f.Bloqueada || f.UltimoCorrelativo != 0 {
		t.Errorf("F001 cambió: %+v", f)
	}
	rec := do(t, s, http.MethodGet, "/api/series", "", ck)
	var ss []map[string]any
	decode(t, rec, &ss)
	if rec.Code != 200 || len(ss) != 4 {
		t.Errorf("listar: %d %s", rec.Code, rec.Body)
	}
}

// lastNumberEspia registra si la serie ya estaba bloqueada mientras se consultaba APISUNAT.
type lastNumberEspia struct {
	*mock.Mock
	repo      *repository.Repo
	bloqueada bool
}

func (e *lastNumberEspia) LastNumber(ctx context.Context, tipo, serie string) (int, error) {
	ss, err := e.repo.Series(ctx)
	if err != nil {
		return 0, err
	}
	for _, x := range ss {
		if string(x.Tipo) == tipo && x.Serie == serie {
			e.bloqueada = x.Bloqueada
		}
	}
	return e.Mock.LastNumber(ctx, tipo, serie)
}

func TestCrearSerieBloqueadaHastaVerificar(t *testing.T) {
	s, m := nuevoServer(t)
	ck := sesion(t, s)
	espia := &lastNumberEspia{Mock: m, repo: s.Repo}
	s.Provider = espia
	if rec := do(t, s, http.MethodPost, "/api/series", `{"tipo":"01","serie":"F002"}`, ck); rec.Code != http.StatusCreated {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	if !espia.bloqueada {
		t.Error("la serie debe nacer bloqueada mientras se verifica con APISUNAT")
	}
	if f := serieID(t, s, "F002"); f.Bloqueada {
		t.Errorf("verificada en 0 debe desbloquearse: %+v", f)
	}

	s.Provider = lastNumberFalla{m}
	if rec := do(t, s, http.MethodPost, "/api/series", `{"tipo":"01","serie":"F003"}`, ck); rec.Code != http.StatusCreated {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	if f := serieID(t, s, "F003"); !f.Bloqueada || !strings.Contains(f.MotivoBloqueo, "no se pudo verificar con APISUNAT") {
		t.Errorf("sin verificar debe quedar bloqueada: %+v", f)
	}
}

// El handler reconcilia con el lastNumber de APISUNAT aunque el contador local cambie entre la lectura y la escritura.
func TestReconciliarNoRetrocedeBajoLocal(t *testing.T) {
	s, m := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	f := serieID(t, s, "F001")
	if err := s.Repo.ReconciliarSerie(ctx, f.ID, 8); err != nil {
		t.Fatal(err)
	}
	m.LastNumbers["01-F001"] = 3
	rec := do(t, s, http.MethodPost, "/api/series/"+strconv.Itoa(f.ID)+"/reconciliar", "", ck)
	if f = serieID(t, s, "F001"); rec.Code != 200 || f.UltimoCorrelativo != 8 || f.Bloqueada {
		t.Errorf("reconciliar: %d %s %+v", rec.Code, rec.Body, f)
	}
}
