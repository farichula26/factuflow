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
	if fc := serieID(t, s, "FC01"); !fc.Bloqueada {
		t.Errorf("serie con números previos en APISUNAT debe quedar bloqueada: %+v", fc)
	}
	if serieID(t, s, "BD01").Bloqueada {
		t.Error("BD01 no debe bloquearse")
	}
	rec := do(t, s, http.MethodGet, "/api/series", "", ck)
	var ss []map[string]any
	decode(t, rec, &ss)
	if rec.Code != 200 || len(ss) != 4 {
		t.Errorf("listar: %d %s", rec.Code, rec.Body)
	}
}
