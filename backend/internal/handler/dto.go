package handler

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
)

// Fechas: "YYYY-MM-DD" en hora de Lima. Cantidades, porcentajes y valor_unitario (hasta 6 decimales)
// viajan como decimal.Decimal en string sin ceros sobrantes; los montos, como Monto.

// Monto es dinero en JSON: escribe un string con 2 decimales ("295.00"); lee string o número.
type Monto decimal.Decimal

func (m Monto) MarshalJSON() ([]byte, error) {
	return []byte(`"` + decimal.Decimal(m).StringFixed(2) + `"`), nil
}

func (m *Monto) UnmarshalJSON(b []byte) error { return (*decimal.Decimal)(m).UnmarshalJSON(b) }

func (m Monto) dec() decimal.Decimal { return decimal.Decimal(m) }

// Precio representa un precio unitario con mínimo 2 y hasta 10 decimales significativos (UBL 2.1).
type Precio decimal.Decimal

func (p Precio) MarshalJSON() ([]byte, error) {
	d := decimal.Decimal(p).Round(10)
	if d.Equal(d.Round(2)) {
		return []byte(`"` + d.StringFixed(2) + `"`), nil
	}
	return []byte(`"` + strings.TrimRight(d.StringFixed(10), "0") + `"`), nil
}

func (p *Precio) UnmarshalJSON(b []byte) error { return (*decimal.Decimal)(p).UnmarshalJSON(b) }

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
	Descuento     Monto           `json:"descuento"`
	Afectacion    string          `json:"afectacion"`
	ICBPER        bool            `json:"icbper,omitempty"`
	CodigoSUNAT   string          `json:"codigo_sunat,omitempty"`
	ISC           *ISCDTO         `json:"isc,omitempty"`
}

type ISCDTO struct {
	Sistema       string          `json:"sistema"`
	Tasa          decimal.Decimal `json:"tasa"`
	MontoFijo     Monto           `json:"monto_fijo"`
	PrecioPublico Precio          `json:"precio_publico"`
}

type AnticipoDTO struct {
	Tipo        string `json:"tipo"`
	Serie       string `json:"serie"`
	Correlativo int    `json:"correlativo"`
	Valor       Monto  `json:"valor"` // sin impuestos
	Afectacion  string `json:"afectacion"`
}

type CuotaDTO struct {
	Numero      int    `json:"numero"`
	Monto       Monto  `json:"monto"`
	Vencimiento string `json:"vencimiento"`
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
	DescuentoGlobal Monto           `json:"descuento_global"`
	FormaPago       string          `json:"forma_pago"`
	Cuotas          []CuotaDTO      `json:"cuotas"`
	Detraccion      *DetraccionDTO  `json:"detraccion"`
	Retencion       *RetencionDTO   `json:"retencion"`
	Percepcion      *PercepcionDTO  `json:"percepcion"`
	Referencia      *ReferenciaDTO  `json:"referencia"`
	Anticipos       []AnticipoDTO   `json:"anticipos"`
}

type LineaDTO struct {
	ValorVenta     Monto  `json:"valor_venta"`
	IGV            Monto  `json:"igv"` // IGV o IVAP (17); en gratuitas, el referencial
	ISC            Monto  `json:"isc"`
	ICBPER         Monto  `json:"icbper"`
	PrecioUnitario Precio `json:"precio_unitario"`
	Total          Monto  `json:"total"`
}

type TotalesDTO struct {
	Gravada            Monto      `json:"gravada"`
	Exonerada          Monto      `json:"exonerada"`
	Inafecta           Monto      `json:"inafecta"`
	DescuentoGlobal    Monto      `json:"descuento_global"`
	IGV                Monto      `json:"igv"`
	Total              Monto      `json:"total"`
	Detraccion         Monto      `json:"detraccion"`
	Retencion          Monto      `json:"retencion"`
	Percepcion         Monto      `json:"percepcion"`
	TotalConPercepcion Monto      `json:"total_con_percepcion"`
	NetoPendiente      Monto      `json:"neto_pendiente"`
	Gratuita           Monto      `json:"gratuita"`
	IGVGratuita        Monto      `json:"igv_gratuita"`
	Exportacion        Monto      `json:"exportacion"`
	BaseIVAP           Monto      `json:"base_ivap"`
	IVAP               Monto      `json:"ivap"`
	ISC                Monto      `json:"isc"`
	ICBPER             Monto      `json:"icbper"`
	Anticipos          Monto      `json:"anticipos"` // con IGV
	Lineas             []LineaDTO `json:"lineas"`
}

type IntentoDTO struct {
	Op         string    `json:"op"`
	Nivel      string    `json:"nivel,omitempty"`
	Resultado  string    `json:"resultado,omitempty"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Error      string    `json:"error,omitempty"`
	DuracionMs int       `json:"duracion_ms,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	Codigos    []string  `json:"codigos,omitempty"`
	Faults     []string  `json:"faults,omitempty"`
	Notas      []string  `json:"notas,omitempty"`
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
	DescuentoGlobal *Monto           `json:"descuento_global,omitempty"`
	Total           *Monto           `json:"total,omitempty"`
	FormaPago       string           `json:"forma_pago,omitempty"`
	Cuotas          []CuotaDTO       `json:"cuotas,omitempty"`
	Detraccion      *DetraccionDTO   `json:"detraccion,omitempty"`
	Retencion       *RetencionDTO    `json:"retencion,omitempty"`
	Percepcion      *PercepcionDTO   `json:"percepcion,omitempty"`
	Referencia      *ReferenciaDTO   `json:"referencia,omitempty"`
	Anticipos       []AnticipoDTO    `json:"anticipos,omitempty"`
	TienePDF        bool             `json:"tiene_pdf"`
	TieneXML        bool             `json:"tiene_xml"`
	TieneCDR        bool             `json:"tiene_cdr"`
	DigestValue     string           `json:"digest_value,omitempty"`
	ArchivosEstado  string           `json:"archivos_estado,omitempty"`
	Totales         *TotalesDTO      `json:"totales,omitempty"`
	Intentos        []IntentoDTO     `json:"intentos,omitempty"`
	Faults          []string         `json:"faults,omitempty"`
	Notas           []string         `json:"notas,omitempty"`
	Reprocesos      int              `json:"reprocesos,omitempty"`
	Origen          string           `json:"origen,omitempty"`
	Caidas          []caidaDTO       `json:"caidas,omitempty"`
	EstadoBaja      string           `json:"estado_baja,omitempty"` // listado: estado de la baja, si se pidió
	Baja            *BajaDTO         `json:"baja,omitempty"`
}

// BajaDTO es la comunicación de baja (voidBill) del comprobante; el CPE sigue ACEPTADO para SUNAT.
type BajaDTO struct {
	Estado       string    `json:"estado"`
	Motivo       string    `json:"motivo"`
	FileName     string    `json:"file_name,omitempty"` // RA/RC que armó APISUNAT
	TieneXML     bool      `json:"tiene_xml"`
	TieneCDR     bool      `json:"tiene_cdr"`
	Faults       []string  `json:"faults,omitempty"`
	Notas        []string  `json:"notas,omitempty"`
	SolicitadaAt time.Time `json:"solicitada_at"`
}

func bajaDTO(b *repository.Baja) *BajaDTO {
	if b == nil {
		return nil
	}
	return &BajaDTO{Estado: string(b.Estado), Motivo: b.Motivo, FileName: b.FileName,
		TieneXML: b.XMLURL != "" || b.ArchivosEstado == "ARCHIVADO", TieneCDR: b.CDRURL != "",
		Faults: domain.MensajesSUNAT(b.Faults), Notas: domain.MensajesSUNAT(b.Notas), SolicitadaAt: b.UpdatedAt}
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

func (q CPERequest) comprobante(hoy time.Time) (domain.Comprobante, error) {
	c := domain.Comprobante{
		Tipo: domain.TipoComprobante(q.Tipo), Serie: q.Serie, Moneda: q.Moneda, TipoCambio: q.TipoCambio,
		Cliente:         domain.Cliente{TipoDoc: q.Cliente.TipoDoc, NumDoc: q.Cliente.NumDoc, Nombre: q.Cliente.Nombre, Email: q.Cliente.Email, Direccion: q.Cliente.Direccion},
		DescuentoGlobal: q.DescuentoGlobal.dec(), FormaPago: q.FormaPago, FechaEmision: hoy,
	}
	if q.FechaEmision != "" {
		f, err := fecha("fecha_emision", q.FechaEmision)
		if err != nil {
			return c, err
		}
		if f.After(hoy) { // SUNAT no acepta CPE con fecha futura: el número quedaría gastado
			return c, errCampo{"fecha_emision", "la fecha de emisión no puede ser futura"}
		}
		c.FechaEmision = f
	}
	if err := domain.ValidarPlazoEmision(c.Tipo, c.FechaEmision, hoy); err != nil {
		return c, errCampo{"fecha_emision", err.Error()}
	}
	for _, it := range q.Items {
		i := domain.Item{Descripcion: it.Descripcion, Unidad: it.Unidad, Cantidad: it.Cantidad, ValorUnitario: it.ValorUnitario,
			Descuento: it.Descuento.dec(), Afectacion: domain.Afectacion(it.Afectacion), ICBPER: it.ICBPER, CodigoSUNAT: it.CodigoSUNAT}
		if x := it.ISC; x != nil {
			i.ISC = &domain.ISC{Sistema: x.Sistema, Tasa: x.Tasa, MontoFijo: x.MontoFijo.dec(), PrecioPublico: decimal.Decimal(x.PrecioPublico)}
		}
		c.Items = append(c.Items, i)
	}
	for _, a := range q.Anticipos {
		c.Anticipos = append(c.Anticipos, domain.Anticipo{Tipo: a.Tipo, Serie: a.Serie, Correlativo: a.Correlativo, Valor: a.Valor.dec(),
			Afectacion: domain.Afectacion(a.Afectacion)})
	}
	for i, cu := range q.Cuotas {
		v, err := fecha(fmt.Sprintf("cuotas[%d].vencimiento", i), cu.Vencimiento)
		if err != nil {
			return c, err
		}
		// Por posición, como el UBL (Cuota001…): el numero del request se ignora (repetido o 0 chocaba con la PK).
		c.Cuotas = append(c.Cuotas, domain.Cuota{Numero: i + 1, Monto: cu.Monto.dec(), Vencimiento: v})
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
	out := &TotalesDTO{Gravada: Monto(t.Gravada), Exonerada: Monto(t.Exonerada), Inafecta: Monto(t.Inafecta),
		DescuentoGlobal: Monto(t.DescuentoGlobal), IGV: Monto(t.IGV), Total: Monto(t.Total), Detraccion: Monto(t.Detraccion),
		Retencion: Monto(t.Retencion), Percepcion: Monto(t.Percepcion), TotalConPercepcion: Monto(t.TotalConPercepcion),
		NetoPendiente: Monto(t.NetoPendiente), Gratuita: Monto(t.Gratuita), IGVGratuita: Monto(t.IGVGratuita), Exportacion: Monto(t.Exportacion),
		BaseIVAP: Monto(t.BaseIVAP), IVAP: Monto(t.IVAP), ISC: Monto(t.ISC), ICBPER: Monto(t.ICBPER), Anticipos: Monto(t.Anticipos), Lineas: []LineaDTO{}}
	for _, l := range t.Lineas {
		out.Lineas = append(out.Lineas, LineaDTO{ValorVenta: Monto(l.ValorVenta), IGV: Monto(l.IGV), ISC: Monto(l.MontoISC), ICBPER: Monto(l.MontoICBPER),
			PrecioUnitario: Precio(l.PrecioUnitario), Total: Monto(l.Total)})
	}
	return out
}

// resumen arma la respuesta sin detalle (listado).
func (s *Server) resumen(c domain.Comprobante) CPEResponse {
	r := CPEResponse{ID: c.ID, FileName: domain.FileName(s.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo), Tipo: string(c.Tipo),
		Serie: c.Serie, Correlativo: c.Correlativo, FechaEmision: c.FechaEmision.Format(time.DateOnly), Moneda: c.Moneda,
		Cliente: ClienteDTO{TipoDoc: c.Cliente.TipoDoc, NumDoc: c.Cliente.NumDoc, Nombre: c.Cliente.Nombre, Email: c.Cliente.Email, Direccion: c.Cliente.Direccion},
		Estado:  string(c.Estado), Version: c.Version, Origen: c.Origen,
		TienePDF: c.ProviderDocumentID != "", TieneXML: c.XMLURL != "" || c.ArchivosEstado == "ARCHIVADO", TieneCDR: c.CDRURL != "",
		DigestValue: c.DigestValue, ArchivosEstado: c.ArchivosEstado}
	if c.TipoCambio.IsPositive() {
		r.TipoCambio = &c.TipoCambio
	}
	return r
}

func (s *Server) detalle(c domain.Comprobante, t domain.Totales, intentos []repository.Intento) CPEResponse {
	r := s.resumen(c)
	dg, total := Monto(c.DescuentoGlobal), Monto(t.Total)
	r.DescuentoGlobal, r.Total, r.FormaPago, r.Totales, r.Intentos = &dg, &total, c.FormaPago, totalesDTO(t), []IntentoDTO{}
	r.Faults, r.Notas = domain.MensajesSUNAT(c.Faults), domain.MensajesSUNAT(c.Notas)
	for _, it := range c.Items {
		i := ItemDTO{Descripcion: it.Descripcion, Unidad: it.Unidad, Cantidad: it.Cantidad, ValorUnitario: it.ValorUnitario,
			Descuento: Monto(it.Descuento), Afectacion: string(it.Afectacion), ICBPER: it.ICBPER, CodigoSUNAT: it.CodigoSUNAT}
		if x := it.ISC; x != nil {
			i.ISC = &ISCDTO{Sistema: x.Sistema, Tasa: x.Tasa, MontoFijo: Monto(x.MontoFijo), PrecioPublico: Precio(x.PrecioPublico)}
		}
		r.Items = append(r.Items, i)
	}
	for _, a := range c.Anticipos {
		r.Anticipos = append(r.Anticipos, AnticipoDTO{Tipo: a.Tipo, Serie: a.Serie, Correlativo: a.Correlativo, Valor: Monto(a.Valor), Afectacion: string(a.Afectacion)})
	}
	for _, q := range c.Cuotas {
		r.Cuotas = append(r.Cuotas, CuotaDTO{Numero: q.Numero, Monto: Monto(q.Monto), Vencimiento: q.Vencimiento.Format(time.DateOnly)})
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
		var sunat struct{ Faults, Notas []string }
		if i.SUNAT != nil {
			_ = json.Unmarshal(i.SUNAT, &sunat) // lo escribe el processor como listas de strings; si no, se omite
		}
		r.Intentos = append(r.Intentos, IntentoDTO{Op: i.Op, Nivel: i.Nivel, Resultado: i.Resultado, HTTPStatus: i.HTTPStatus,
			Error: i.Error, DuracionMs: i.DuracionMs, CreatedAt: i.CreatedAt, Codigos: i.Codigos, Faults: domain.MensajesSUNAT(sunat.Faults), Notas: domain.MensajesSUNAT(sunat.Notas)})
	}
	return r
}
