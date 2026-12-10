package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestLoad(t *testing.T) {
	base := map[string]string{
		"DATABASE_URL":           "postgres://x",
		"KAFKA_BROKERS":          "a:9092,b:9092",
		"EMISOR_RUC":             "20123456789",
		"EMISOR_RAZON_SOCIAL":    "MI EMPRESA S.A.C.",
		"EMISOR_DIRECCION":       "AV. PRUEBA 123",
		"EMISOR_UBIGEO":          "150101",
		"APISUNAT_PERSONA_ID":    "pid",
		"APISUNAT_PERSONA_TOKEN": "tok",
		"ADMIN_USER":             "admin",
		"ADMIN_PASSWORD_HASH":    "hash",
		"SESSION_SECRET":         strings.Repeat("s", 32),
	}
	tests := []struct {
		name    string
		mut     func(env map[string]string)
		wantErr string
		check   func(t *testing.T, c Config)
	}{
		{name: "base válido con defaults", check: func(t *testing.T, c Config) {
			if !c.IGVTasa.Equal(decimal.RequireFromString("0.18")) {
				t.Errorf("IGVTasa = %s", c.IGVTasa)
			}
			if c.HTTPAddr != ":8080" || c.APISUNATBaseURL != "https://back.apisunat.com" {
				t.Errorf("defaults: %q %q", c.HTTPAddr, c.APISUNATBaseURL)
			}
			if !reflect.DeepEqual(c.KafkaBrokers, []string{"a:9092", "b:9092"}) {
				t.Errorf("brokers = %v", c.KafkaBrokers)
			}
			if !reflect.DeepEqual(c.RetryDelays, []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute}) {
				t.Errorf("RetryDelays = %v", c.RetryDelays)
			}
		}},
		{name: "falta DATABASE_URL", mut: func(e map[string]string) { delete(e, "DATABASE_URL") }, wantErr: "DATABASE_URL"},
		{name: "RETRY_DELAYS válido", mut: func(e map[string]string) { e["RETRY_DELAYS"] = "2s,3s,4s" }, check: func(t *testing.T, c Config) {
			want := []time.Duration{2 * time.Second, 3 * time.Second, 4 * time.Second}
			if !reflect.DeepEqual(c.RetryDelays, want) {
				t.Errorf("RetryDelays = %v", c.RetryDelays)
			}
		}},
		{name: "RETRY_DELAYS con 2 elementos", mut: func(e map[string]string) { e["RETRY_DELAYS"] = "1s,2s" }, wantErr: "RETRY_DELAYS"},
		{name: "EMISOR_RUC corto", mut: func(e map[string]string) { e["EMISOR_RUC"] = "1234567890" }, wantErr: "EMISOR_RUC"},
		{name: "EMISOR_RUC no numérico", mut: func(e map[string]string) { e["EMISOR_RUC"] = "2012345678a" }, wantErr: "EMISOR_RUC"},
		// Van al UBL del emisor: vacíos (p. ej. un .env que no se pudo hacer source) emitirían un CPE inválido.
		{name: "falta EMISOR_RAZON_SOCIAL", mut: func(e map[string]string) { delete(e, "EMISOR_RAZON_SOCIAL") }, wantErr: "EMISOR_RAZON_SOCIAL"},
		{name: "falta EMISOR_DIRECCION", mut: func(e map[string]string) { delete(e, "EMISOR_DIRECCION") }, wantErr: "EMISOR_DIRECCION"},
		{name: "falta EMISOR_UBIGEO", mut: func(e map[string]string) { delete(e, "EMISOR_UBIGEO") }, wantErr: "EMISOR_UBIGEO"},
		{name: "SESSION_SECRET corto", mut: func(e map[string]string) { e["SESSION_SECRET"] = "corto" }, wantErr: "SESSION_SECRET"},
		{name: "SUNAT_CLIENT_ID vacío es válido", mut: func(e map[string]string) { e["SUNAT_CLIENT_ID"] = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range base {
				env[k] = v
			}
			if tt.mut != nil {
				tt.mut(env)
			}
			for _, k := range []string{"DATABASE_URL", "KAFKA_BROKERS", "EMISOR_RUC", "EMISOR_RAZON_SOCIAL", "EMISOR_DIRECCION", "EMISOR_UBIGEO", "APISUNAT_PERSONA_ID", "APISUNAT_PERSONA_TOKEN", "ADMIN_USER", "ADMIN_PASSWORD_HASH", "SESSION_SECRET", "RETRY_DELAYS", "IGV_TASA", "SUNAT_CLIENT_ID"} {
				t.Setenv(k, env[k]) // ausente => ""
			}
			c, err := Load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want contiene %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.check != nil {
				tt.check(t, c)
			}
		})
	}
}
