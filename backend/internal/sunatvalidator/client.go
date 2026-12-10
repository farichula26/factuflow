// Package sunatvalidator implementa el cliente de la Consulta Integrada de Comprobantes de Pago de SUNAT (v2.0).
package sunatvalidator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

const (
	defaultAuthBaseURL = "https://api-seguridad.sunat.gob.pe"
	defaultAPIBaseURL  = "https://api.sunat.gob.pe"
	oauthScope         = "https://api.sunat.gob.pe/v1/contribuyente/contribuyentes"
	margenRenovacion   = 60 * time.Second
)

var (
	rucRe   = regexp.MustCompile(`^\d{11}$`)
	serieRe = regexp.MustCompile(`^[A-Z0-9]{1,4}$`)
)

type Config struct {
	AuthBaseURL  string
	APIBaseURL   string
	ClientID     string
	ClientSecret string
	RUC          string
}

type Consulta struct {
	NumRUC       string
	CodComp      string
	NumeroSerie  string
	Numero       int
	FechaEmision time.Time
	Monto        *decimal.Decimal // requerido para comprobantes electrónicos (series F, B, E)
}

type Resultado struct {
	EstadoCp        string
	EstadoCpDesc    string
	EstadoRuc       string
	EstadoRucDesc   string
	CondDomiRuc     string
	CondDomiRucDesc string
	Observaciones   []string
	Simulado        bool
}

type Client struct {
	cfg  Config
	http *http.Client
	Now  func() time.Time

	mu          sync.Mutex
	cachedToken string
	renewAt     time.Time
}

func New(cfg Config, httpClient *http.Client) *Client {
	if strings.TrimSpace(cfg.AuthBaseURL) == "" {
		cfg.AuthBaseURL = defaultAuthBaseURL
	}
	if strings.TrimSpace(cfg.APIBaseURL) == "" {
		cfg.APIBaseURL = defaultAPIBaseURL
	}
	cfg.AuthBaseURL = strings.TrimRight(cfg.AuthBaseURL, "/")
	cfg.APIBaseURL = strings.TrimRight(cfg.APIBaseURL, "/")
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RUC = strings.TrimSpace(cfg.RUC)
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{cfg: cfg, http: httpClient, Now: time.Now}
}

func (c *Client) Simulado() bool {
	return c.cfg.ClientID == "" || c.cfg.ClientSecret == ""
}

func (c *Client) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// flexString decodifica valores JSON que pueden llegar como string o número (discrepancias del manual SUNAT).
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err == nil {
		*f = flexString(n.String())
		return nil
	}
	return fmt.Errorf("valor inesperado para string/número: %s", string(b))
}

func validarConsulta(q *Consulta) error {
	q.NumRUC = strings.TrimSpace(q.NumRUC)
	q.CodComp = strings.ToUpper(strings.TrimSpace(q.CodComp))
	q.NumeroSerie = strings.ToUpper(strings.TrimSpace(q.NumeroSerie))

	if !rucRe.MatchString(q.NumRUC) {
		return fmt.Errorf("%w: el RUC emisor debe tener 11 dígitos", domain.ErrValidacion)
	}
	if _, ok := domain.CodigosCompValidacion[q.CodComp]; !ok {
		return fmt.Errorf("%w: tipo de comprobante %q inválido para Consulta Integrada", domain.ErrValidacion, q.CodComp)
	}
	if !serieRe.MatchString(q.NumeroSerie) {
		return fmt.Errorf("%w: la serie debe tener entre 1 y 4 caracteres alfanuméricos", domain.ErrValidacion)
	}
	if q.Numero < 1 || q.Numero > 99999999 {
		return fmt.Errorf("%w: el número de comprobante debe estar entre 1 y 99999999", domain.ErrValidacion)
	}
	if q.FechaEmision.IsZero() {
		return fmt.Errorf("%w: la fecha de emisión es obligatoria", domain.ErrValidacion)
	}
	esElectronico := strings.HasPrefix(q.NumeroSerie, "F") || strings.HasPrefix(q.NumeroSerie, "B") || strings.HasPrefix(q.NumeroSerie, "E")
	if esElectronico && q.Monto == nil {
		return fmt.Errorf("%w: el monto es obligatorio para comprobantes electrónicos (serie %s)", domain.ErrValidacion, q.NumeroSerie)
	}
	if q.Monto != nil {
		if q.Monto.IsNegative() {
			return fmt.Errorf("%w: el monto no puede ser negativo", domain.ErrValidacion)
		}
		if !q.Monto.Equal(q.Monto.Round(2)) {
			return fmt.Errorf("%w: el monto admite hasta 2 decimales", domain.ErrValidacion)
		}
	}
	return nil
}

func enrichCatalogs(res Resultado) Resultado {
	res.EstadoCpDesc = domain.EstadosComprobanteSUNAT[res.EstadoCp]
	res.EstadoRucDesc = domain.EstadosRucSUNAT[res.EstadoRuc]
	res.CondDomiRucDesc = domain.CondicionesDomicilioSUNAT[res.CondDomiRuc]
	if res.Observaciones == nil {
		res.Observaciones = []string{}
	}
	return res
}

func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.cachedToken != "" && now.Before(c.renewAt) {
		return c.cachedToken, nil
	}
	tok, expiresIn, err := c.fetchToken(ctx)
	if err != nil {
		return "", err
	}
	margen := margenRenovacion
	if expiresIn <= margen {
		margen = expiresIn / 2
	}
	c.cachedToken = tok
	c.renewAt = now.Add(expiresIn - margen)
	return tok, nil
}

func (c *Client) invalidarToken(tok string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cachedToken == tok {
		c.cachedToken = ""
		c.renewAt = time.Time{}
	}
}

func (c *Client) fetchToken(ctx context.Context) (string, time.Duration, error) {
	endpoint := fmt.Sprintf("%s/v1/clientesextranet/%s/oauth2/token/", c.cfg.AuthBaseURL, url.PathEscape(c.cfg.ClientID))
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"scope":         {oauthScope},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, fmt.Errorf("construir solicitud oauth2 SUNAT: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("solicitar token SUNAT: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", 0, fmt.Errorf("leer respuesta token SUNAT: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("oauth2 SUNAT devolvió HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string     `json:"access_token"`
		ExpiresIn   flexString `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", 0, fmt.Errorf("decodificar token SUNAT: %w", err)
	}
	if out.AccessToken == "" {
		return "", 0, errors.New("oauth2 SUNAT devolvió access_token vacío")
	}
	sec, err := strconv.Atoi(string(out.ExpiresIn))
	if err != nil || sec <= 0 {
		sec = 3600
	}
	return out.AccessToken, time.Duration(sec) * time.Second, nil
}

type validarReq struct {
	NumRuc       string `json:"numRuc"`
	CodComp      string `json:"codComp"`
	NumeroSerie  string `json:"numeroSerie"`
	Numero       string `json:"numero"`
	FechaEmision string `json:"fechaEmision"`
	Monto        string `json:"monto,omitempty"`
}

type validarResp struct {
	Success   bool       `json:"success"`
	Message   string     `json:"message"`
	ErrorCode flexString `json:"errorCode"`
	Data      *struct {
		EstadoCp         flexString `json:"estadoCp"`
		EstadoRuc        flexString `json:"estadoRuc"`
		CondDomiRuc      flexString `json:"condDomiRuc"`
		Observaciones    []string   `json:"observaciones"`
		ObservacionesCap []string   `json:"Observaciones"`
	} `json:"data"`
}

// Validar consulta la validez de un comprobante ante SUNAT (o en modo simulado si no hay credenciales SOL).
func (c *Client) Validar(ctx context.Context, q Consulta) (Resultado, error) {
	if err := validarConsulta(&q); err != nil {
		return Resultado{}, err
	}
	if c.Simulado() {
		res := Resultado{
			EstadoCp:      "1",
			EstadoRuc:     "00",
			CondDomiRuc:   "00",
			Observaciones: []string{"Modo simulado: configure SUNAT_CLIENT_ID y SUNAT_CLIENT_SECRET para consultar SUNAT en vivo."},
			Simulado:      true,
		}
		switch q.Numero {
		case 99999999:
			res.EstadoCp = "0"
		case 99999998:
			res.EstadoCp = "2"
		}
		return enrichCatalogs(res), nil
	}
	if !rucRe.MatchString(c.cfg.RUC) {
		return Resultado{}, fmt.Errorf("%w: SUNAT_RUC / EMISOR_RUC debe tener 11 dígitos para consultar SUNAT", domain.ErrValidacion)
	}

	payload := validarReq{
		NumRuc:       q.NumRUC,
		CodComp:      q.CodComp,
		NumeroSerie:  q.NumeroSerie,
		Numero:       strconv.Itoa(q.Numero),
		FechaEmision: q.FechaEmision.Format("02/01/2006"),
	}
	if q.Monto != nil {
		payload.Monto = q.Monto.StringFixed(2)
	}
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return Resultado{}, fmt.Errorf("serializar consulta SUNAT: %w", err)
	}

	for intento := 0; intento < 2; intento++ {
		tok, err := c.token(ctx)
		if err != nil {
			return Resultado{}, err
		}
		status, body, err := c.postValidar(ctx, tok, rawReq)
		if err != nil {
			return Resultado{}, err
		}
		if status == http.StatusUnauthorized && intento == 0 {
			c.invalidarToken(tok)
			continue
		}
		return parseValidarResp(status, body)
	}
	return Resultado{}, errors.New("SUNAT rechazó el token tras reintentar")
}

func (c *Client) postValidar(ctx context.Context, tok string, rawReq []byte) (int, []byte, error) {
	endpoint := fmt.Sprintf("%s/v1/contribuyente/contribuyentes/%s/validarcomprobante", c.cfg.APIBaseURL, url.PathEscape(c.cfg.RUC))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return 0, nil, fmt.Errorf("construir consulta SUNAT: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("consultar SUNAT: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, nil, fmt.Errorf("leer respuesta SUNAT: %w", err)
	}
	return resp.StatusCode, body, nil
}

func parseValidarResp(status int, body []byte) (Resultado, error) {
	var out validarResp
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			return Resultado{}, fmt.Errorf("respuesta SUNAT HTTP %d inválida: %w", status, err)
		}
	}
	if status == http.StatusUnprocessableEntity || string(out.ErrorCode) == "99" {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = "consulta rechazada por SUNAT (HTTP 422)"
		}
		return Resultado{}, fmt.Errorf("%w: %s", domain.ErrValidacion, msg)
	}
	if status != http.StatusOK {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", status)
		}
		return Resultado{}, fmt.Errorf("SUNAT validarcomprobante falló: %s", msg)
	}
	if !out.Success || out.Data == nil {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = "consulta sin éxito en SUNAT"
		}
		if out.ErrorCode != "" {
			msg = fmt.Sprintf("%s (errorCode %s)", msg, out.ErrorCode)
		}
		return Resultado{}, errors.New(msg)
	}
	obs := out.Data.Observaciones
	if len(obs) == 0 && len(out.Data.ObservacionesCap) > 0 {
		obs = out.Data.ObservacionesCap
	}
	res := Resultado{
		EstadoCp:      string(out.Data.EstadoCp),
		EstadoRuc:     string(out.Data.EstadoRuc),
		CondDomiRuc:   string(out.Data.CondDomiRuc),
		Observaciones: obs,
	}
	return enrichCatalogs(res), nil
}
