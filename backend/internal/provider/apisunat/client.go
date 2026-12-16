// Package apisunat implementa provider.InvoicingProvider sobre la API REST de APISUNAT.com.
package apisunat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/farid/factuflow/internal/provider"
)

const requestTimeout = 20 * time.Second

type Client struct {
	baseURL, personaID, token string
	hc                        *http.Client
}

func New(baseURL, personaID, personaToken string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{strings.TrimRight(baseURL, "/"), personaID, personaToken, hc}
}

// redact quita el token de cualquier texto de error (net/http incluye la URL completa) y lo deja apto para Postgres.
func (c *Client) redact(s string) string {
	if c.token == "" {
		return limpio(s)
	}
	return limpio(strings.ReplaceAll(s, c.token, "***"))
}

// limpio quita lo que Postgres no guarda (UTF-8 inválido en text, NUL en text y jsonb): un texto de APISUNAT que
// no se puede insertar en intentos dejaría al consumidor reintentando ese registro para siempre.
func limpio(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
}

type cancelCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelCloser) Close() error { defer c.cancel(); return c.ReadCloser.Close() }

// do ejecuta la request y clasifica errores. En éxito (200) devuelve el body abierto;
// el llamador debe cerrarlo (Close también libera el timeout).
func (c *Client) do(ctx context.Context, method, path string, query url.Values, payload any, send bool) (io.ReadCloser, error) {
	var rdr io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("serializar solicitud: %w", err)
		}
		rdr = bytes.NewReader(b)
	}
	u := c.baseURL + path
	if query != nil {
		u += "?" + query.Encode()
	}
	// context.WithTimeout respeta el deadline del llamador si es más corto.
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("crear solicitud: %s", c.redact(err.Error()))
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		cancel()
		return nil, c.netError(err, send)
	}
	if resp.StatusCode == http.StatusOK {
		return cancelCloser{resp.Body, cancel}, nil
	}
	defer cancel()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusBadRequest:
		var e struct {
			Error json.RawMessage `json:"error"`
		}
		detail := string(raw)
		if json.Unmarshal(raw, &e) == nil && len(e.Error) > 0 {
			detail = string(e.Error)
		}
		return nil, &provider.RejectedError{HTTPStatus: 400, Detail: c.redact(detail)}
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &provider.TransientError{HTTPStatus: 429, Err: errors.New("límite de solicitudes")}
	case resp.StatusCode >= 500:
		return nil, &provider.TransientError{HTTPStatus: resp.StatusCode, Err: errors.New("error del servidor"), Ambiguo: send}
	}
	return nil, &provider.TransientError{HTTPStatus: resp.StatusCode, Err: errors.New("respuesta inesperada"), Ambiguo: send}
}

func (c *Client) netError(err error, send bool) error {
	inner := err
	var ue *url.Error
	if errors.As(err, &ue) {
		inner = ue.Err // sin la URL
	}
	var oe *net.OpError
	dial := errors.As(inner, &oe) && oe.Op == "dial"
	var dns *net.DNSError
	ambiguo := send && !dial && !errors.As(inner, &dns)
	// shortcut: todo error de red tras conectar se marca ambiguo (reset, timeout, EOF); afinar si aparecen falsos positivos.
	return &provider.TransientError{Err: errors.New(c.redact(inner.Error())), Ambiguo: ambiguo}
}

func (c *Client) postJSON(ctx context.Context, path string, extra map[string]any, send bool, out any) error {
	m := map[string]any{"personaId": c.personaID, "personaToken": c.token}
	for k, v := range extra {
		m[k] = v
	}
	return c.call(ctx, http.MethodPost, path, nil, m, send, out)
}

func (c *Client) call(ctx context.Context, method, path string, q url.Values, payload any, send bool, out any) error {
	rc, err := c.do(ctx, method, path, q, payload, send)
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := json.NewDecoder(rc).Decode(out); err != nil {
		return &provider.TransientError{Err: fmt.Errorf("respuesta ilegible: %s", c.redact(err.Error())), Ambiguo: send}
	}
	return nil
}

func (c *Client) Send(ctx context.Context, fileName string, body []byte, email string) (string, error) {
	if !json.Valid(body) {
		return "", errors.New("documentBody no es JSON válido")
	}
	extra := map[string]any{"fileName": fileName, "documentBody": json.RawMessage(body)}
	if email != "" {
		extra["customerEmail"] = email
	}
	var out struct {
		DocumentID string `json:"documentId"`
	}
	if err := c.postJSON(ctx, "/personas/v1/sendBill", extra, true, &out); err != nil {
		return "", err
	}
	if out.DocumentID == "" {
		return "", &provider.TransientError{Err: errors.New("respuesta sin documentId"), Ambiguo: true}
	}
	return out.DocumentID, nil
}

// Void pide la comunicación de baja del documento (APISUNAT arma el RA/RC). Devuelve el documentId de la baja,
// que se consulta con Get como cualquier otro documento.
func (c *Client) Void(ctx context.Context, documentID, reason string) (string, error) {
	var out struct {
		DocumentID string `json:"documentId"`
	}
	if err := c.postJSON(ctx, "/personas/v1/voidBill", map[string]any{"documentId": documentID, "reason": reason}, true, &out); err != nil {
		return "", err
	}
	if out.DocumentID == "" {
		return "", &provider.TransientError{Err: errors.New("respuesta de voidBill sin documentId"), Ambiguo: true}
	}
	return out.DocumentID, nil
}

type docJSON struct {
	ID         string            `json:"_id"`
	IDGetAll   string            `json:"id"` // getAll usa "id" (observado en el sandbox)
	DocumentID string            `json:"documentId"`
	Status     provider.Status   `json:"status"`
	XML        string            `json:"xml"`
	CDR        string            `json:"cdr"`
	FileName   string            `json:"fileName"`
	Faults     []json.RawMessage `json:"faults"`
	Notes      []json.RawMessage `json:"notes"`
}

func tolerant(raws []json.RawMessage) []string {
	var out []string
	for _, r := range raws {
		var s string
		if json.Unmarshal(r, &s) != nil {
			s = string(r)
		}
		out = append(out, limpio(s))
	}
	return out
}

func (d docJSON) doc() provider.Documento {
	id := d.ID
	for _, alt := range []string{d.IDGetAll, d.DocumentID} {
		if id == "" {
			id = alt
		}
	}
	return provider.Documento{ID: id, Status: d.Status, XMLURL: d.XML, CDRURL: d.CDR,
		FileName: d.FileName, Faults: tolerant(d.Faults), Notes: tolerant(d.Notes)}
}

func (c *Client) Get(ctx context.Context, documentID string) (provider.Documento, error) {
	var d docJSON
	if err := c.call(ctx, http.MethodGet, "/documents/"+url.PathEscape(documentID)+"/getById", nil, nil, false, &d); err != nil {
		return provider.Documento{}, err
	}
	doc := d.doc()
	if doc.ID == "" {
		doc.ID = documentID
	}
	return doc, nil
}

func (c *Client) FindBySerieNumero(ctx context.Context, tipo, serie string, numero int) (*provider.Documento, error) {
	q := url.Values{"personaId": {c.personaID}, "personaToken": {c.token}, "type": {tipo},
		"serie": {serie}, "number": {fmt.Sprintf("%08d", numero)}}
	var ds []docJSON
	if err := c.call(ctx, http.MethodGet, "/documents/getAll", q, nil, false, &ds); err != nil {
		return nil, err
	}
	sufijo := fmt.Sprintf("-%s-%s-%08d", tipo, serie, numero)
	// EXCEPCION no tiene valor legal ni consume el número: se ignora para poder reenviar el CPE corregido.
	for _, dj := range ds {
		if dj.Status == provider.Excepcion {
			continue
		}
		if dj.FileName != "" && !strings.HasSuffix(dj.FileName, sufijo) {
			continue
		}
		d := dj.doc()
		return &d, nil
	}
	return nil, nil
}

func (c *Client) PDF(ctx context.Context, documentID, formato, fileName string) (io.ReadCloser, error) {
	return c.do(ctx, http.MethodGet, "/documents/"+url.PathEscape(documentID)+"/getPDF/"+url.PathEscape(formato)+"/"+url.PathEscape(fileName)+".pdf", nil, nil, false)
}

func (c *Client) LastNumber(ctx context.Context, tipo, serie string) (int, error) {
	var out struct {
		LastNumber string `json:"lastNumber"`
	}
	if err := c.postJSON(ctx, "/personas/lastDocument", map[string]any{"type": tipo, "serie": serie}, false, &out); err != nil {
		return 0, err
	}
	if out.LastNumber == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(out.LastNumber)
	if err != nil {
		return 0, fmt.Errorf("lastNumber inválido %q: %w", out.LastNumber, err)
	}
	return n, nil
}

var _ provider.InvoicingProvider = (*Client)(nil)

// Production lee el flag "production" de lastDocument: el mismo URL sirve DESARROLLO y
// PRODUCCIÓN y solo el token decide. Si el campo falta devuelve error (no se puede asumir sandbox).
func (c *Client) Production(ctx context.Context, tipo, serie string) (bool, error) {
	var out struct {
		Production *bool `json:"production"`
	}
	if err := c.postJSON(ctx, "/personas/lastDocument", map[string]any{"type": tipo, "serie": serie}, false, &out); err != nil {
		return false, err
	}
	if out.Production == nil {
		return false, errors.New("lastDocument sin campo production")
	}
	return *out.Production, nil
}
