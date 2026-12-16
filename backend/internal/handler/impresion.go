package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/farid/factuflow/internal/domain"
)

// ImpresionDTO es todo lo necesario para la representación impresa local (ticket 80 mm o A4), sin APISUNAT.
// La usan la página /imprimir del frontend y los POS (viene también en la respuesta de POST /api/cpe).
type ImpresionDTO struct {
	Emisor            EmisorDTO   `json:"emisor"`
	TipoNombre        string      `json:"tipo_nombre"`
	Numero            string      `json:"numero"`
	Comprobante       CPEResponse `json:"comprobante"`
	MontoLetras       string      `json:"monto_letras"`
	QRTexto           string      `json:"qr_texto"`
	DigestValue       string      `json:"digest_value,omitempty"`
	Leyenda           string      `json:"leyenda"`
	CorreoEnmascarado string      `json:"correo_enmascarado,omitempty"`
	// Notas de crédito/débito: número del comprobante que modifican (el motivo va en comprobante.referencia).
	DocumentoModificado string `json:"documento_modificado,omitempty"`
	// Leyendas del Catálogo 52 que la representación impresa debe mostrar (las mismas del UBL).
	Leyendas []string `json:"leyendas,omitempty"`
}

type EmisorDTO struct {
	RUC         string `json:"ruc"`
	RazonSocial string `json:"razon_social"`
	Direccion   string `json:"direccion"`
}

var tipoNombre = map[domain.TipoComprobante]string{
	domain.TipoFactura: "FACTURA ELECTRÓNICA", domain.TipoBoleta: "BOLETA DE VENTA ELECTRÓNICA",
	domain.TipoNotaCredito: "NOTA DE CRÉDITO ELECTRÓNICA", domain.TipoNotaDebito: "NOTA DE DÉBITO ELECTRÓNICA",
}

func (s *Server) impresion(c domain.Comprobante, t domain.Totales) ImpresionDTO {
	nombre := tipoNombre[c.Tipo]
	return ImpresionDTO{
		Emisor:              EmisorDTO{RUC: s.Cfg.EmisorRUC, RazonSocial: s.Cfg.EmisorRazonSocial, Direccion: s.Cfg.EmisorDireccion},
		TipoNombre:          nombre,
		Numero:              fmt.Sprintf("%s-%08d", c.Serie, c.Correlativo),
		Comprobante:         s.detalle(c, t, nil),
		MontoLetras:         domain.MontoEnLetras(t.Total, c.Moneda),
		QRTexto:             qrTexto(s.Cfg.EmisorRUC, c, t),
		DigestValue:         c.DigestValue,
		Leyenda:             "Representación impresa de la " + strings.ToLower(nombre) + ". Consulte su validez en sunat.gob.pe",
		CorreoEnmascarado:   enmascararCorreo(c.Cliente.Email),
		DocumentoModificado: documentoModificado(c),
		Leyendas:            leyendas(c),
	}
}

func leyendas(c domain.Comprobante) []string {
	var l []string
	if c.TodoGratuito() {
		l = append(l, "TRANSFERENCIA GRATUITA DE UN BIEN Y/O SERVICIO PRESTADO GRATUITAMENTE")
	}
	if c.EsIVAP() {
		l = append(l, "Operación sujeta al IVAP")
	}
	if c.EsExportacion() {
		l = append(l, "Exportación de bienes: operación no gravada con el IGV")
	}
	return l
}

func documentoModificado(c domain.Comprobante) string {
	if c.Referencia == nil {
		return ""
	}
	return fmt.Sprintf("%s-%08d", c.Referencia.Serie, c.Referencia.Correlativo)
}

// impresionCPE: GET /api/cpe/{id}/impresion.
func (s *Server) impresionCPE(w http.ResponseWriter, r *http.Request) {
	c, t, err := s.Repo.Obtener(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	imp := s.impresion(c, t)
	b, err := s.Repo.ObtenerBaja(r.Context(), c.ID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	imp.Comprobante.Baja = bajaDTO(b) // sello ANULADO cuando la baja quedó aceptada
	writeJSON(w, http.StatusOK, imp)
}

// qrTexto arma el contenido del QR de la representación impresa: RUC|TIPO|SERIE|NUMERO|IGV|TOTAL|FECHA|TIPODOC|NUMDOC|[DIGEST|].
func qrTexto(ruc string, c domain.Comprobante, t domain.Totales) string {
	partes := []string{ruc, string(c.Tipo), c.Serie, fmt.Sprintf("%08d", c.Correlativo),
		t.IGV.StringFixed(2), t.Total.StringFixed(2), c.FechaEmision.Format(time.DateOnly), c.Cliente.TipoDoc, c.Cliente.NumDoc}
	if c.DigestValue != "" {
		partes = append(partes, c.DigestValue)
	}
	partes = append(partes, "")
	return strings.Join(partes, "|")
}

// enmascararCorreo deja la primera letra y el dominio: "juan@gmail.com" → "j***@gmail.com" (dato personal en papel).
func enmascararCorreo(s string) string {
	local, dominio, ok := strings.Cut(s, "@")
	if !ok || local == "" {
		return ""
	}
	return string([]rune(local)[:1]) + "***@" + dominio
}
