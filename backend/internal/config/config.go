// Package config carga la configuración desde variables de entorno.
package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type Config struct {
	DatabaseURL  string
	KafkaBrokers []string
	HTTPAddr     string

	EmisorRUC, EmisorRazonSocial, EmisorDireccion, EmisorUbigeo string

	APISUNATBaseURL, APISUNATPersonaID, APISUNATPersonaToken, APISUNATEnv string

	IGVTasa     decimal.Decimal
	RetryDelays []time.Duration

	AdminUser, AdminPasswordHash, SessionSecret string

	GeminiAPIKey, GeminiModel string

	SunatClientID, SunatClientSecret, SunatRUC string
}

var rucRe = regexp.MustCompile(`^\d{11}$`)

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func Load() (Config, error) {
	c := Config{
		DatabaseURL:          os.Getenv("DATABASE_URL"),
		HTTPAddr:             getenv("HTTP_ADDR", ":8080"),
		EmisorRUC:            os.Getenv("EMISOR_RUC"),
		EmisorRazonSocial:    os.Getenv("EMISOR_RAZON_SOCIAL"),
		EmisorDireccion:      os.Getenv("EMISOR_DIRECCION"),
		EmisorUbigeo:         os.Getenv("EMISOR_UBIGEO"),
		APISUNATBaseURL:      getenv("APISUNAT_BASE_URL", "https://back.apisunat.com"),
		APISUNATPersonaID:    os.Getenv("APISUNAT_PERSONA_ID"),
		APISUNATPersonaToken: os.Getenv("APISUNAT_PERSONA_TOKEN"),
		APISUNATEnv:          getenv("APISUNAT_ENV", "DESARROLLO"),
		AdminUser:            os.Getenv("ADMIN_USER"),
		AdminPasswordHash:    os.Getenv("ADMIN_PASSWORD_HASH"),
		SessionSecret:        os.Getenv("SESSION_SECRET"),
		GeminiAPIKey:         os.Getenv("GEMINI_API_KEY"),
		GeminiModel:          getenv("GEMINI_MODEL", "gemini-2.5-flash"),
		SunatClientID:        os.Getenv("SUNAT_CLIENT_ID"),
		SunatClientSecret:    os.Getenv("SUNAT_CLIENT_SECRET"),
		SunatRUC:             os.Getenv("SUNAT_RUC"),
	}

	for _, k := range []string{"DATABASE_URL", "KAFKA_BROKERS", "EMISOR_RUC", "EMISOR_RAZON_SOCIAL", "EMISOR_DIRECCION", "EMISOR_UBIGEO", "APISUNAT_PERSONA_ID", "APISUNAT_PERSONA_TOKEN", "ADMIN_USER", "ADMIN_PASSWORD_HASH", "SESSION_SECRET"} {
		if os.Getenv(k) == "" {
			return Config{}, fmt.Errorf("falta variable requerida %s", k)
		}
	}
	for _, b := range strings.Split(os.Getenv("KAFKA_BROKERS"), ",") {
		if b = strings.TrimSpace(b); b != "" {
			c.KafkaBrokers = append(c.KafkaBrokers, b)
		}
	}
	if !rucRe.MatchString(c.EmisorRUC) {
		return Config{}, fmt.Errorf("EMISOR_RUC debe tener 11 dígitos")
	}
	if len(c.SessionSecret) < 32 {
		return Config{}, fmt.Errorf("SESSION_SECRET debe tener al menos 32 bytes")
	}

	igv, err := decimal.NewFromString(getenv("IGV_TASA", "0.18"))
	if err != nil {
		return Config{}, fmt.Errorf("IGV_TASA inválida: %w", err)
	}
	c.IGVTasa = igv

	parts := strings.Split(getenv("RETRY_DELAYS", "1m,5m,30m"), ",")
	if len(parts) != 3 {
		return Config{}, fmt.Errorf("RETRY_DELAYS debe tener exactamente 3 elementos, tiene %d", len(parts))
	}
	for _, p := range parts {
		d, err := time.ParseDuration(strings.TrimSpace(p))
		if err != nil {
			return Config{}, fmt.Errorf("RETRY_DELAYS inválido: %w", err)
		}
		c.RetryDelays = append(c.RetryDelays, d)
	}
	return c, nil
}
