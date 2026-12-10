package handler

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
)

// Montos: decimal.Decimal viaja como string JSON ("295.00"); también acepta número al leer.
// Fechas: "YYYY-MM-DD" en hora de Lima.

type ClienteDTO struct {
	TipoDoc   string `json:"tipo_doc"`
	NumDoc    string `json:"num_doc"`
	Nombre    string `json:"nombre"`
	Email     string `json:"email,omitempty"`
	Direccion string `json:"direccion,omitempty"`
}

type ItemDTO struct {
	Descripcion   string          `json:"descripcion"`
	Unidad        string          `json:"unidad"`
	Cantidad      decimal.Decimal `json:"cantidad"`
	ValorUnitario decimal.Decimal `json:"valor_unitario"`
	Descuento     decimal.Decimal `json:"descuento"`
	Afectacion    string          `json:"afectacion"`
}

type CuotaDTO struct {
	Numero      int             `json:"numero"`
	Monto       decimal.Decimal `json:"monto"`
	Vencimiento string          `json:"vencimiento"`
}

type DetraccionDTO struct {
	Codigo     string          `json:"codigo"`
	Porcentaje decimal.Decimal `json:"porcentaje"`
	CuentaBN   string          `json:"cuenta_bn"`
	MedioPago  string          `json:"medio_pago"`
}

type RetencionDTO struct {
	Porcentaje decimal.Decimal `json:"porcentaje"`
}

type PercepcionDTO struct {
	Codigo     string          `json:"codigo"`
	Porcentaje decimal.Decimal `json:"porcentaje"`
}

type ReferenciaDTO struct {
	Tipo         string `json:"tipo"`
	Serie        string `json:"serie"`
	Correlativo  int    `json:"correlativo"`
	MotivoCodigo string `json:"motivo_codigo"`
	MotivoDesc   string `json:"motivo_desc"`
}

// CPERequest es el cuerpo de POST y PUT /api/cpe: un domain.Comprobante sin id, correlativo ni estado.
type CPERequest struct {
	Tipo            string          `json:"tipo"`
	Serie           string          `json:"serie"`
	FechaEmision    string          `json:"fecha_emision,omitempty"` // vacío → hoy en Lima
	Moneda          string          `json:"moneda"`
	TipoCambio      decimal.Decimal `json:"tipo_cambio"`
	Cliente         ClienteDTO      `json:"cliente"`
	Items           []ItemDTO       `json:"items"`
	DescuentoGlobal decimal.Decimal `json:"descuento_global"`
	FormaPago       string          `json:"forma_pago"`
	Cuotas          []CuotaDTO      `json:"cuotas"`
	Detraccion      *DetraccionDTO  `json:"detraccion"`
	Retencion       *RetencionDTO   `json:"retencion"`
	Percepcion      *PercepcionDTO  `json:"percepcion"`
	Referencia      *ReferenciaDTO  `json:"referencia"`
}

type LineaDTO struct {
	ValorVenta     decimal.Decimal `json:"valor_venta"`
	IGV            decimal.Decimal `json:"igv"`
	PrecioUnitario decimal.Decimal `json:"precio_unitario"`
	Total          decimal.Decimal `json:"total"`
}

type TotalesDTO struct {
	Gravada            decimal.Decimal `json:"gravada"`
	Exonerada          decimal.Decimal `json:"exonerada"`
	Inafecta           decimal.Decimal `json:"inafecta"`
	DescuentoGlobal    decimal.Decimal `json:"descuento_global"`
	IGV                decimal.Decimal `json:"igv"`
	Total              decimal.Decimal `json:"total"`
	Detraccion         decimal.Decimal `json:"detraccion"`
	Retencion          decimal.Decimal `json:"retencion"`
	Percepcion         decimal.Decimal `json:"percepcion"`
	TotalConPercepcion decimal.Decimal `json:"total_con_percepcion"`
	NetoPendiente      decimal.Decimal `json:"neto_pendiente"`
	Lineas             []LineaDTO      `json:"lineas"`
}

type IntentoDTO struct {
	Op         string    `json:"op"`
	Nivel      string    `json:"nivel,omitempty"`
	Resultado  string    `json:"resultado,omitempty"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Error      string    `json:"error,omitempty"`
	DuracionMs int       `json:"duracion_ms,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// CPEResponse es un comprobante; el listado omite ítems, totales e intentos.
type CPEResponse struct {
	ID              string           `json:"id"`
	FileName        string           `json:"file_name"`
	Tipo            string           `json:"tipo"`
	Serie           string           `json:"serie"`
	Correlativo     int              `json:"correlativo"`
	FechaEmision    string           `json:"fecha_emision"`
	Moneda          string           `json:"moneda"`
	TipoCambio      *decimal.Decimal `json:"tipo_cambio,omitempty"`
	Cliente         ClienteDTO       `json:"cliente"`
	Estado          string           `json:"estado"`
	Version         int              `json:"version"`
	Items           []ItemDTO        `json:"items,omitempty"`
	DescuentoGlobal *decimal.Decimal `json:"descuento_global,omitempty"`
	FormaPago       string           `json:"forma_pago,omitempty"`
	Cuotas          []CuotaDTO       `json:"cuotas,omitempty"`
	Detraccion      *DetraccionDTO   `json:"detraccion,omitempty"`
	Retencion       *RetencionDTO    `json:"retencion,omitempty"`
	Percepcion      *PercepcionDTO   `json:"percepcion,omitempty"`
	Referencia      *ReferenciaDTO   `json:"referencia,omitempty"`
	TienePDF        bool             `json:"tiene_pdf"`
	TieneXML        bool             `json:"tiene_xml"`
	TieneCDR        bool             `json:"tiene_cdr"`
	Totales         *TotalesDTO      `json:"totales,omitempty"`
	Intentos        []IntentoDTO     `json:"intentos,omitempty"`
}

// fecha parsea "YYYY-MM-DD" como medianoche en Lima.
func fecha(campo, s string) (time.Time, error) {
	t, err := time.ParseInLocation(time.DateOnly, s, lima)
	if err != nil {
		return time.Time{}, errCampo{campo, fmt.Sprintf("%s debe tener formato YYYY-MM-DD", campo)}
	}
	return t, nil
}

func hoy() time.Time {
	y, m, d := time.Now().In(lima).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, lima)
}

func (q CPERequest) comprobante() (domain.Comprobante, error) {
	c := domain.Comprobante{
		Tipo: domain.TipoComprobante(q.Tipo), Serie: q.Serie, Moneda: q.Moneda, TipoCambio: q.TipoCambio,
		Cliente:         domain.Cliente{TipoDoc: q.Cliente.TipoDoc, NumDoc: q.Cliente.NumDoc, Nombre: q.Cliente.Nombre, Email: q.Cliente.Email, Direccion: q.Cliente.Direccion},
		DescuentoGlobal: q.DescuentoGlobal, FormaPago: q.FormaPago, FechaEmision: hoy(),
	}
	if q.FechaEmision != "" {
		f, err := fecha("fecha_emision", q.FechaEmision)
		if err != nil {
			return c, err
		}
		c.FechaEmision = f
	}
	for _, it := range q.Items {
		c.Items = append(c.Items, domain.Item{Descripcion: it.Descripcion, Unidad: it.Unidad, Cantidad: it.Cantidad,
			ValorUnitario: it.ValorUnitario, Descuento: it.Descuento, Afectacion: domain.Afectacion(it.Afectacion)})
	}
	for i, cu := range q.Cuotas {
		v, err := fecha(fmt.Sprintf("cuotas[%d].vencimiento", i), cu.Vencimiento)
		if err != nil {
			return c, err
		}
		c.Cuotas = append(c.Cuotas, domain.Cuota{Numero: cu.Numero, Monto: cu.Monto, Vencimiento: v})
	}
	if d := q.Detraccion; d != nil {
		c.Detraccion = &domain.Detraccion{Codigo: d.Codigo, Porcentaje: d.Porcentaje, CuentaBN: d.CuentaBN, MedioPago: d.MedioPago}
	}
	if r := q.Retencion; r != nil {
		c.Retencion = &domain.Retencion{Porcentaje: r.Porcentaje}
	}
	if p := q.Percepcion; p != nil {
		c.Percepcion = &domain.Percepcion{Codigo: p.Codigo, Porcentaje: p.Porcentaje}
	}
	if r := q.Referencia; r != nil {
		c.Referencia = &domain.Referencia{Tipo: domain.TipoComprobante(r.Tipo), Serie: r.Serie, Correlativo: r.Correlativo,
			MotivoCodigo: r.MotivoCodigo, MotivoDesc: r.MotivoDesc}
	}
	return c, nil
}

func totalesDTO(t domain.Totales) *TotalesDTO {
	out := &TotalesDTO{Gravada: t.Gravada, Exonerada: t.Exonerada, Inafecta: t.Inafecta, DescuentoGlobal: t.DescuentoGlobal,
		IGV: t.IGV, Total: t.Total, Detraccion: t.Detraccion, Retencion: t.Retencion, Percepcion: t.Percepcion,
		TotalConPercepcion: t.TotalConPercepcion, NetoPendiente: t.NetoPendiente, Lineas: []LineaDTO{}}
	for _, l := range t.Lineas {
		out.Lineas = append(out.Lineas, LineaDTO{ValorVenta: l.ValorVenta, IGV: l.IGV, PrecioUnitario: l.PrecioUnitario, Total: l.Total})
	}
	return out
}

// resumen arma la respuesta sin detalle (listado).
func (s *Server) resumen(c domain.Comprobante) CPEResponse {
	r := CPEResponse{ID: c.ID, FileName: domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo), Tipo: string(c.Tipo),
		Serie: c.Serie, Correlativo: c.Correlativo, FechaEmision: c.FechaEmision.Format(time.DateOnly), Moneda: c.Moneda,
		Cliente: ClienteDTO{TipoDoc: c.Cliente.TipoDoc, NumDoc: c.Cliente.NumDoc, Nombre: c.Cliente.Nombre, Email: c.Cliente.Email},
		Estado:  string(c.Estado), Version: c.Version,
		TienePDF: c.ProviderDocumentID != "", TieneXML: c.XMLURL != "", TieneCDR: c.CDRURL != ""}
	if c.TipoCambio.IsPositive() {
		r.TipoCambio = &c.TipoCambio
	}
	return r
}

func (s *Server) detalle(c domain.Comprobante, t domain.Totales, intentos []repository.Intento) CPEResponse {
	r := s.resumen(c)
	r.DescuentoGlobal, r.FormaPago, r.Totales, r.Intentos = &c.DescuentoGlobal, c.FormaPago, totalesDTO(t), []IntentoDTO{}
	for _, it := range c.Items {
		r.Items = append(r.Items, ItemDTO{Descripcion: it.Descripcion, Unidad: it.Unidad, Cantidad: it.Cantidad,
			ValorUnitario: it.ValorUnitario, Descuento: it.Descuento, Afectacion: string(it.Afectacion)})
	}
	for _, q := range c.Cuotas {
		r.Cuotas = append(r.Cuotas, CuotaDTO{Numero: q.Numero, Monto: q.Monto, Vencimiento: q.Vencimiento.Format(time.DateOnly)})
	}
	if d := c.Detraccion; d != nil {
		r.Detraccion = &DetraccionDTO{Codigo: d.Codigo, Porcentaje: d.Porcentaje, CuentaBN: d.CuentaBN, MedioPago: d.MedioPago}
	}
	if x := c.Retencion; x != nil {
		r.Retencion = &RetencionDTO{Porcentaje: x.Porcentaje}
	}
	if p := c.Percepcion; p != nil {
		r.Percepcion = &PercepcionDTO{Codigo: p.Codigo, Porcentaje: p.Porcentaje}
	}
	if x := c.Referencia; x != nil {
		r.Referencia = &ReferenciaDTO{Tipo: string(x.Tipo), Serie: x.Serie, Correlativo: x.Correlativo, MotivoCodigo: x.MotivoCodigo, MotivoDesc: x.MotivoDesc}
	}
	for _, i := range intentos {
		r.Intentos = append(r.Intentos, IntentoDTO{Op: i.Op, Nivel: i.Nivel, Resultado: i.Resultado, HTTPStatus: i.HTTPStatus,
			Error: i.Error, DuracionMs: i.DuracionMs, CreatedAt: i.CreatedAt})
	}
	return r
}
