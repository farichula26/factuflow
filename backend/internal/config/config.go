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

	ArchiveDir string
}

var (
	rucRe    = regexp.MustCompile(`^\d{11}$`)
	ubigeoRe = regexp.MustCompile(`^\d{6}$`)
)

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func Load() (Config, error) {
	c := Config{
		DatabaseURL:          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		HTTPAddr:             getenv("HTTP_ADDR", ":8080"),
		EmisorRUC:            strings.TrimSpace(os.Getenv("EMISOR_RUC")),
		EmisorRazonSocial:    strings.TrimSpace(os.Getenv("EMISOR_RAZON_SOCIAL")),
		EmisorDireccion:      strings.TrimSpace(os.Getenv("EMISOR_DIRECCION")),
		EmisorUbigeo:         strings.TrimSpace(os.Getenv("EMISOR_UBIGEO")),
		APISUNATBaseURL:      getenv("APISUNAT_BASE_URL", "https://back.apisunat.com"),
		APISUNATPersonaID:    strings.TrimSpace(os.Getenv("APISUNAT_PERSONA_ID")),
		APISUNATPersonaToken: strings.TrimSpace(os.Getenv("APISUNAT_PERSONA_TOKEN")),
		APISUNATEnv:          getenv("APISUNAT_ENV", "DESARROLLO"),
		AdminUser:            strings.TrimSpace(os.Getenv("ADMIN_USER")),
		AdminPasswordHash:    os.Getenv("ADMIN_PASSWORD_HASH"),
		SessionSecret:        os.Getenv("SESSION_SECRET"),
		GeminiAPIKey:         strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		GeminiModel:          getenv("GEMINI_MODEL", "gemini-2.5-flash"),
		SunatClientID:        strings.TrimSpace(os.Getenv("SUNAT_CLIENT_ID")),
		SunatClientSecret:    strings.TrimSpace(os.Getenv("SUNAT_CLIENT_SECRET")),
		SunatRUC:             strings.TrimSpace(getenv("SUNAT_RUC", os.Getenv("SUNAT_API_RUC"))),
		ArchiveDir:           strings.TrimSpace(getenv("ARCHIVE_DIR", "./storage/cpe")),
	}

	for _, k := range []string{"DATABASE_URL", "KAFKA_BROKERS", "EMISOR_RUC", "EMISOR_RAZON_SOCIAL", "EMISOR_DIRECCION", "EMISOR_UBIGEO", "APISUNAT_PERSONA_ID", "APISUNAT_PERSONA_TOKEN", "ADMIN_USER", "ADMIN_PASSWORD_HASH", "SESSION_SECRET"} {
		if strings.TrimSpace(os.Getenv(k)) == "" {
			return Config{}, fmt.Errorf("falta variable requerida %s", k)
		}
	}
	for _, b := range strings.Split(os.Getenv("KAFKA_BROKERS"), ",") {
		if b = strings.TrimSpace(b); b != "" {
			c.KafkaBrokers = append(c.KafkaBrokers, b)
		}
	}
	if len(c.KafkaBrokers) == 0 {
		return Config{}, fmt.Errorf("KAFKA_BROKERS debe contener al menos un broker")
	}
	if !rucRe.MatchString(c.EmisorRUC) {
		return Config{}, fmt.Errorf("EMISOR_RUC debe tener 11 dígitos")
	}
	if !ubigeoRe.MatchString(c.EmisorUbigeo) {
		return Config{}, fmt.Errorf("EMISOR_UBIGEO debe tener 6 dígitos")
	}
	if c.SunatRUC != "" && !rucRe.MatchString(c.SunatRUC) {
		return Config{}, fmt.Errorf("SUNAT_RUC debe tener 11 dígitos")
	}
	if c.APISUNATEnv != "DESARROLLO" && c.APISUNATEnv != "PRODUCCION" {
		return Config{}, fmt.Errorf("APISUNAT_ENV debe ser DESARROLLO o PRODUCCION")
	}
	if len(c.SessionSecret) < 32 {
		return Config{}, fmt.Errorf("SESSION_SECRET debe tener al menos 32 bytes")
	}

	igv, err := decimal.NewFromString(getenv("IGV_TASA", "0.18"))
	if err != nil {
		return Config{}, fmt.Errorf("IGV_TASA inválida: %w", err)
	}
	if igv.IsNegative() {
		return Config{}, fmt.Errorf("IGV_TASA no puede ser negativa")
	}
	c.IGVTasa = igv

	parts := strings.Split(getenv("RETRY_DELAYS", "1m,2m,5m"), ",")
	if len(parts) != 3 {
		return Config{}, fmt.Errorf("RETRY_DELAYS debe tener exactamente 3 elementos, tiene %d", len(parts))
	}
	for _, p := range parts {
		d, err := time.ParseDuration(strings.TrimSpace(p))
		if err != nil {
			return Config{}, fmt.Errorf("RETRY_DELAYS inválido: %w", err)
		}
		if d <= 0 {
			return Config{}, fmt.Errorf("RETRY_DELAYS debe ser mayor a 0")
		}
		c.RetryDelays = append(c.RetryDelays, d)
	}
	return c, nil
}
