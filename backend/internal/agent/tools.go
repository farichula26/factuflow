package agent

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/sunatvalidator"
)

type Deps struct {
	Cfg       config.Config
	Repo      *repository.Repo
	Validator *sunatvalidator.Client
}

var limaLoc = mustLima()

func mustLima() *time.Location {
	l, err := time.LoadLocation("America/Lima")
	if err != nil {
		return time.FixedZone("PET", -5*3600)
	}
	return l
}

func hoyLima() time.Time {
	y, m, d := time.Now().In(limaLoc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, limaLoc)
}

func parseFecha(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return hoyLima(), nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, limaLoc); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("02/01/2006", s, limaLoc); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("fecha %q inválida (use YYYY-MM-DD)", s)
}

func parseDec(s string, def decimal.Decimal) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("número decimal %q inválido", s)
	}
	return d, nil
}

// --- DTOs compatibles 1:1 con POST /api/cpe ---

type cpeClienteDTO struct {
	TipoDoc string `json:"tipo_doc"`
	NumDoc  string `json:"num_doc"`
	Nombre  string `json:"nombre"`
	Email   string `json:"email,omitempty"`
}

type cpeItemDTO struct {
	Descripcion   string `json:"descripcion"`
	Unidad        string `json:"unidad"`
	Cantidad      string `json:"cantidad"`
	ValorUnitario string `json:"valor_unitario"`
	Descuento     string `json:"descuento"`
	Afectacion    string `json:"afectacion"`
	ICBPER        bool   `json:"icbper,omitempty"`
	CodigoSUNAT   string `json:"codigo_sunat,omitempty"`
}

type cpeCuotaDTO struct {
	Numero      int    `json:"numero"`
	Monto       string `json:"monto"`
	Vencimiento string `json:"vencimiento"`
}

type cpeDetraccionDTO struct {
	Codigo     string `json:"codigo"`
	Porcentaje string `json:"porcentaje"`
	CuentaBN   string `json:"cuenta_bn"`
	MedioPago  string `json:"medio_pago"`
}

type cpeRetencionDTO struct {
	Porcentaje string `json:"porcentaje"`
}

type cpePercepcionDTO struct {
	Codigo     string `json:"codigo"`
	Porcentaje string `json:"porcentaje"`
}

type cpeReferenciaDTO struct {
	Tipo         string `json:"tipo"`
	Serie        string `json:"serie"`
	Correlativo  int    `json:"correlativo"`
	MotivoCodigo string `json:"motivo_codigo"`
	MotivoDesc   string `json:"motivo_desc"`
}

type cpeRequestDTO struct {
	Tipo            string            `json:"tipo"`
	Serie           string            `json:"serie"`
	FechaEmision    string            `json:"fecha_emision"`
	Moneda          string            `json:"moneda"`
	TipoCambio      string            `json:"tipo_cambio,omitempty"`
	Cliente         cpeClienteDTO     `json:"cliente"`
	Items           []cpeItemDTO      `json:"items"`
	DescuentoGlobal string            `json:"descuento_global"`
	FormaPago       string            `json:"forma_pago"`
	Cuotas          []cpeCuotaDTO     `json:"cuotas,omitempty"`
	Detraccion      *cpeDetraccionDTO `json:"detraccion,omitempty"`
	Retencion       *cpeRetencionDTO  `json:"retencion,omitempty"`
	Percepcion      *cpePercepcionDTO `json:"percepcion,omitempty"`
	Referencia      *cpeReferenciaDTO `json:"referencia,omitempty"`
}

type totalesDraftDTO struct {
	Gravada            string `json:"gravada"`
	Exonerada          string `json:"exonerada"`
	Inafecta           string `json:"inafecta"`
	DescuentoGlobal    string `json:"descuento_global"`
	IGV                string `json:"igv"`
	Total              string `json:"total"`
	Detraccion         string `json:"detraccion"`
	Retencion          string `json:"retencion"`
	Percepcion         string `json:"percepcion"`
	TotalConPercepcion string `json:"total_con_percepcion"`
	NetoPendiente      string `json:"neto_pendiente"`
}

func toTotalesDraft(t domain.Totales) totalesDraftDTO {
	return totalesDraftDTO{
		Gravada:            t.Gravada.StringFixed(2),
		Exonerada:          t.Exonerada.StringFixed(2),
		Inafecta:           t.Inafecta.StringFixed(2),
		DescuentoGlobal:    t.DescuentoGlobal.StringFixed(2),
		IGV:                t.IGV.StringFixed(2),
		Total:              t.Total.StringFixed(2),
		Detraccion:         t.Detraccion.StringFixed(2),
		Retencion:          t.Retencion.StringFixed(2),
		Percepcion:         t.Percepcion.StringFixed(2),
		TotalConPercepcion: t.TotalConPercepcion.StringFixed(2),
		NetoPendiente:      t.NetoPendiente.StringFixed(2),
	}
}

func buildCPERequestDTO(c domain.Comprobante) cpeRequestDTO {
	req := cpeRequestDTO{
		Tipo:            string(c.Tipo),
		Serie:           c.Serie,
		FechaEmision:    c.FechaEmision.Format(time.DateOnly),
		Moneda:          c.Moneda,
		Cliente:         cpeClienteDTO{TipoDoc: c.Cliente.TipoDoc, NumDoc: c.Cliente.NumDoc, Nombre: c.Cliente.Nombre, Email: c.Cliente.Email},
		DescuentoGlobal: c.DescuentoGlobal.StringFixed(2),
		FormaPago:       c.FormaPago,
	}
	if c.TipoCambio.IsPositive() {
		req.TipoCambio = c.TipoCambio.String()
	}
	for _, it := range c.Items {
		req.Items = append(req.Items, cpeItemDTO{
			Descripcion:   it.Descripcion,
			Unidad:        it.Unidad,
			Cantidad:      it.Cantidad.String(),
			ValorUnitario: it.ValorUnitario.String(),
			Descuento:     it.Descuento.StringFixed(2),
			Afectacion:    string(it.Afectacion),
			ICBPER:        it.ICBPER,
			CodigoSUNAT:   it.CodigoSUNAT,
		})
	}
	for _, q := range c.Cuotas {
		req.Cuotas = append(req.Cuotas, cpeCuotaDTO{
			Numero:      q.Numero,
			Monto:       q.Monto.StringFixed(2),
			Vencimiento: q.Vencimiento.Format(time.DateOnly),
		})
	}
	if d := c.Detraccion; d != nil {
		mp := d.MedioPago
		if mp == "" {
			mp = "001"
		}
		req.Detraccion = &cpeDetraccionDTO{
			Codigo:     d.Codigo,
			Porcentaje: d.Porcentaje.String(),
			CuentaBN:   d.CuentaBN,
			MedioPago:  mp,
		}
	}
	if r := c.Retencion; r != nil {
		req.Retencion = &cpeRetencionDTO{Porcentaje: r.Porcentaje.String()}
	}
	if p := c.Percepcion; p != nil {
		req.Percepcion = &cpePercepcionDTO{Codigo: p.Codigo, Porcentaje: p.Porcentaje.String()}
	}
	if ref := c.Referencia; ref != nil {
		req.Referencia = &cpeReferenciaDTO{
			Tipo:         string(ref.Tipo),
			Serie:        ref.Serie,
			Correlativo:  ref.Correlativo,
			MotivoCodigo: ref.MotivoCodigo,
			MotivoDesc:   ref.MotivoDesc,
		}
	}
	return req
}

func runTool[In, Out any](ctx context.Context, name string, input In, fn func() (Out, string, error)) (Out, error) {
	emitFrom(ctx, "tool_start", map[string]any{"tool": name, "args": input})
	out, summary, err := fn()
	if err != nil {
		emitFrom(ctx, "tool_result", map[string]any{"tool": name, "ok": false, "summary": err.Error()})
		return out, err
	}
	emitFrom(ctx, "tool_result", map[string]any{"tool": name, "ok": true, "summary": summary})
	return out, nil
}

func localizarComprobante(ctx context.Context, repo *repository.Repo, id, serie string, correlativo int, fileName string) (domain.Comprobante, domain.Totales, []repository.Intento, error) {
	id = strings.TrimSpace(id)
	serie = strings.ToUpper(strings.TrimSpace(serie))
	fileName = strings.ToUpper(strings.TrimSpace(fileName))

	if id == "" && fileName != "" {
		// Formato esperado: RUC-TT-SSSS-NNNNNNNN
		parts := strings.Split(fileName, "-")
		if len(parts) == 4 {
			serie = parts[2]
			if n, err := strconv.Atoi(parts[3]); err == nil {
				correlativo = n
			}
		}
	}

	if id == "" && serie != "" && correlativo > 0 {
		list, _, err := repo.Listar(ctx, repository.Filtro{Serie: serie, Limit: 200})
		if err != nil {
			return domain.Comprobante{}, domain.Totales{}, nil, err
		}
		for _, item := range list {
			if item.Correlativo == correlativo {
				id = item.ID
				break
			}
		}
	}
	if id == "" {
		return domain.Comprobante{}, domain.Totales{}, nil, fmt.Errorf("no se encontró el comprobante (indique comprobante_id o serie + correlativo)")
	}
	c, t, err := repo.Obtener(ctx, id)
	if err != nil {
		return domain.Comprobante{}, domain.Totales{}, nil, err
	}
	intentos, err := repo.Intentos(ctx, id)
	if err != nil {
		return domain.Comprobante{}, domain.Totales{}, nil, err
	}
	return c, t, intentos, nil
}

func elegirSerieActiva(ctx context.Context, repo *repository.Repo, tipo domain.TipoComprobante, prefijo string) (serie string, warning string) {
	ss, err := repo.Series(ctx)
	if err != nil {
		return "", fmt.Sprintf("No se pudo consultar series: %v", err)
	}
	var bloqueada string
	for _, s := range ss {
		if s.Tipo != tipo {
			continue
		}
		if prefijo != "" && !strings.HasPrefix(s.Serie, prefijo) {
			continue
		}
		if s.Activa && !s.Bloqueada {
			return s.Serie, ""
		}
		if s.Bloqueada && bloqueada == "" {
			bloqueada = s.Serie
		}
	}
	if bloqueada != "" {
		return bloqueada, fmt.Sprintf("La serie %s está bloqueada; reconcíliala antes de confirmar.", bloqueada)
	}
	sug := "F001"
	switch {
	case tipo == domain.TipoBoleta:
		sug = "B001"
	case tipo == domain.TipoNotaCredito && prefijo == "B":
		sug = "BC01"
	case tipo == domain.TipoNotaCredito:
		sug = "FC01"
	case tipo == domain.TipoNotaDebito && prefijo == "B":
		sug = "BD01"
	case tipo == domain.TipoNotaDebito:
		sug = "FD01"
	}
	return sug, fmt.Sprintf("No existe serie activa registrada para tipo %s (%s); regístrala en Monitor de colas y reintentos antes de confirmar.", tipo, sug)
}

func validarSerieDisponible(ctx context.Context, repo *repository.Repo, tipo domain.TipoComprobante, serie string) string {
	ss, err := repo.Series(ctx)
	if err != nil {
		return ""
	}
	for _, s := range ss {
		if s.Tipo == tipo && s.Serie == serie {
			if !s.Activa {
				return fmt.Sprintf("La serie %s está inactiva.", serie)
			}
			if s.Bloqueada {
				return fmt.Sprintf("La serie %s está bloqueada (%s); reconcíliala antes de confirmar.", serie, s.MotivoBloqueo)
			}
			return ""
		}
	}
	return fmt.Sprintf("La serie %s-%s aún no está registrada; regístrala antes de confirmar.", tipo, serie)
}

// --- 1. consultar_comprobantes ---

type consultarInput struct {
	ID          string `json:"id,omitempty" jsonschema:"description=UUID del comprobante si se conoce"`
	Tipo        string `json:"tipo,omitempty" jsonschema:"description=Código tipo: 01 Factura, 03 Boleta, 07 Nota de crédito, 08 Nota de débito"`
	Serie       string `json:"serie,omitempty" jsonschema:"description=Serie de 4 caracteres, ej. F001 o B001"`
	Correlativo int    `json:"correlativo,omitempty" jsonschema:"description=Número correlativo del comprobante"`
	Estado      string `json:"estado,omitempty" jsonschema:"description=Estado: ENCOLADO, ENVIANDO, PENDIENTE, ACEPTADO, RECHAZADO, EXCEPCION, ERROR, DLQ"`
	Cliente     string `json:"cliente,omitempty" jsonschema:"description=RUC, DNI o nombre parcial del cliente"`
	Desde       string `json:"desde,omitempty" jsonschema:"description=Fecha inicial YYYY-MM-DD"`
	Hasta       string `json:"hasta,omitempty" jsonschema:"description=Fecha final YYYY-MM-DD"`
	IncluirKPIs bool   `json:"incluir_kpis,omitempty" jsonschema:"description=Incluir KPIs agregados del periodo"`
	Limit       int    `json:"limit,omitempty" jsonschema:"description=Máximo de resultados (1..50)"`
}

// --- 2. preparar_borrador_cpe ---

type borradorItemInput struct {
	Descripcion   string `json:"descripcion" jsonschema:"description=Descripción del bien o servicio,required"`
	Unidad        string `json:"unidad,omitempty" jsonschema:"description=Código unidad SUNAT: NIU (bienes) o ZZ (servicios)"`
	Cantidad      string `json:"cantidad" jsonschema:"description=Cantidad positiva (hasta 3 decimales),required"`
	ValorUnitario string `json:"valor_unitario" jsonschema:"description=Valor unitario SIN IGV (hasta 6 decimales),required"`
	Descuento     string `json:"descuento,omitempty" jsonschema:"description=Descuento de la línea en moneda del CPE"`
	Afectacion    string `json:"afectacion,omitempty" jsonschema:"description=Catálogo 07: 10 Gravado (default), 20 Exonerado, 30 Inafecto, 17 IVAP, 40 Exportación; 11-16, 21, 31-36 transferencias gratuitas o bonificaciones (15)"`
	ICBPER        bool   `json:"icbper,omitempty" jsonschema:"description=true si es una bolsa plástica sujeta al impuesto ICBPER (S/ 0.50 por unidad NIU)"`
	CodigoSUNAT   string `json:"codigo_sunat,omitempty" jsonschema:"description=Código de producto SUNAT (UNSPSC) de 8 dígitos; obligatorio en exportaciones"`
}

type borradorCuotaInput struct {
	Numero      int    `json:"numero,omitempty" jsonschema:"description=Número correlativo de cuota (1, 2...)"`
	Monto       string `json:"monto" jsonschema:"description=Importe de la cuota,required"`
	Vencimiento string `json:"vencimiento" jsonschema:"description=Fecha de vencimiento YYYY-MM-DD posterior a la emisión,required"`
}

type borradorDetraccionInput struct {
	Codigo     string `json:"codigo" jsonschema:"description=Código Cat. 54 (037, 022, 030, 020, 019, 012),required"`
	Porcentaje string `json:"porcentaje,omitempty" jsonschema:"description=Porcentaje de detracción (ej. 12)"`
	CuentaBN   string `json:"cuenta_bn" jsonschema:"description=Cuenta corriente del Banco de la Nación,required"`
	MedioPago  string `json:"medio_pago,omitempty" jsonschema:"description=Cat. 59 (001 Depósito en cuenta por defecto)"`
}

type prepararBorradorInput struct {
	Tipo            string                   `json:"tipo" jsonschema:"description=01 Factura, 03 Boleta o 08 Nota de débito,required"`
	Serie           string                   `json:"serie,omitempty" jsonschema:"description=Serie de 4 caracteres (si se omite se elige la serie activa)"`
	FechaEmision    string                   `json:"fecha_emision,omitempty" jsonschema:"description=YYYY-MM-DD (hoy en Lima si se omite)"`
	Moneda          string                   `json:"moneda,omitempty" jsonschema:"description=PEN (default) o USD"`
	TipoCambio      string                   `json:"tipo_cambio,omitempty" jsonschema:"description=Tipo de cambio SBS requerido cuando moneda=USD"`
	ClienteTipoDoc  string                   `json:"cliente_tipo_doc" jsonschema:"description=Cat. 06: 6=RUC, 1=DNI, 0=Sin doc (boletas < S/700), 4=CE, 7=Pasaporte,required"`
	ClienteNumDoc   string                   `json:"cliente_num_doc" jsonschema:"description=Número de documento del cliente (RUC 11 dígitos, DNI 8 dígitos o -),required"`
	ClienteNombre   string                   `json:"cliente_nombre" jsonschema:"description=Razón social o nombre completo del cliente,required"`
	ClienteEmail    string                   `json:"cliente_email,omitempty" jsonschema:"description=Correo del cliente opcional"`
	Items           []borradorItemInput      `json:"items" jsonschema:"description=Lista de ítems (mínimo 1),required"`
	DescuentoGlobal string                   `json:"descuento_global,omitempty" jsonschema:"description=Descuento global sobre base gravada"`
	FormaPago       string                   `json:"forma_pago,omitempty" jsonschema:"description=Contado (default) o Credito (solo facturas)"`
	Cuotas          []borradorCuotaInput     `json:"cuotas,omitempty" jsonschema:"description=Cuotas obligatorias si forma_pago=Credito"`
	Detraccion      *borradorDetraccionInput `json:"detraccion,omitempty" jsonschema:"description=Datos de detracción si aplica (> S/ 700)"`
	RetencionPct    string                   `json:"retencion_porcentaje,omitempty" jsonschema:"description=Porcentaje de retención IGV si aplica (ej. 3)"`
	PercepcionCod   string                   `json:"percepcion_codigo,omitempty" jsonschema:"description=Código de percepción Cat. 53 (51, 52, 53)"`
	PercepcionPct   string                   `json:"percepcion_porcentaje,omitempty" jsonschema:"description=Porcentaje de percepción"`
	RefTipo         string                   `json:"ref_tipo,omitempty" jsonschema:"description=Solo si tipo=08: 01 o 03"`
	RefSerie        string                   `json:"ref_serie,omitempty" jsonschema:"description=Solo si tipo=08: serie del CPE modificado"`
	RefCorrelativo  int                      `json:"ref_correlativo,omitempty" jsonschema:"description=Solo si tipo=08: correlativo del CPE modificado"`
	MotivoCodigo    string                   `json:"motivo_codigo,omitempty" jsonschema:"description=Solo si tipo=08: código motivo Cat. 10 (01, 02, 03)"`
	MotivoDesc      string                   `json:"motivo_desc,omitempty" jsonschema:"description=Solo si tipo=08: sustento del motivo"`
}

// --- 3 & 4. diagnosticar_rechazo / reencolar_comprobante_dlq ---

type buscarCPEInput struct {
	ComprobanteID string `json:"comprobante_id,omitempty" jsonschema:"description=UUID del comprobante"`
	Serie         string `json:"serie,omitempty" jsonschema:"description=Serie del comprobante (ej. F001)"`
	Correlativo   int    `json:"correlativo,omitempty" jsonschema:"description=Correlativo del comprobante"`
	FileName      string `json:"file_name,omitempty" jsonschema:"description=FileName completo RUC-TT-SSSS-NNNNNNNN"`
}

// --- 5. preparar_nota_credito ---

type prepararNCInput struct {
	ComprobanteID  string              `json:"comprobante_id,omitempty" jsonschema:"description=UUID del comprobante original ACEPTADO"`
	RefTipo        string              `json:"ref_tipo,omitempty" jsonschema:"description=01 Factura o 03 Boleta (si no se pasó comprobante_id)"`
	RefSerie       string              `json:"ref_serie,omitempty" jsonschema:"description=Serie del comprobante original (ej. F001)"`
	RefCorrelativo int                 `json:"ref_correlativo,omitempty" jsonschema:"description=Correlativo del comprobante original"`
	SerieNota      string              `json:"serie_nota,omitempty" jsonschema:"description=Serie para la nota de crédito (ej. FC01 o BC01)"`
	MotivoCodigo   string              `json:"motivo_codigo,omitempty" jsonschema:"description=Cat. 09: 01 Anulación (default), 02 Error RUC, 03 Error desc., 04 Descuento global, 05 Descuento ítem, 06 Devolución total, 07 Devolución ítem, 08 Bonificación, 09 Disminución valor, 10 Otros"`
	MotivoDesc     string              `json:"motivo_desc,omitempty" jsonschema:"description=Descripción del sustento de la nota de crédito"`
	Items          []borradorItemInput `json:"items,omitempty" jsonschema:"description=Ítems opcionales; si se omiten se copian del comprobante original"`
}

// --- 6. validar_comprobante_sunat ---

type validarSUNATInput struct {
	NumRUC       string `json:"num_ruc" jsonschema:"description=RUC de 11 dígitos del emisor del comprobante,required"`
	CodComp      string `json:"cod_comp" jsonschema:"description=Tipo: 01 Factura, 03 Boleta, 04 Liq. compra, 07 NC, 08 ND, R1 RxH, R7 NC RxH,required"`
	Serie        string `json:"serie" jsonschema:"description=Serie (hasta 4 caracteres, ej. F001),required"`
	Numero       int    `json:"numero" jsonschema:"description=Número correlativo del comprobante,required"`
	FechaEmision string `json:"fecha_emision" jsonschema:"description=Fecha de emisión YYYY-MM-DD o DD/MM/YYYY,required"`
	Monto        string `json:"monto,omitempty" jsonschema:"description=Importe total (obligatorio para comprobantes electrónicos)"`
}

func buildTools(deps Deps) ([]tool.BaseTool, error) {
	t1, err := utils.InferTool(
		"consultar_comprobantes",
		"Consulta comprobantes emitidos, su detalle e intentos o KPIs agregados. Solo lectura.",
		func(ctx context.Context, in consultarInput) (map[string]any, error) {
			return runTool(ctx, "consultar_comprobantes", in, func() (map[string]any, string, error) {
				if in.ID != "" || (in.Serie != "" && in.Correlativo > 0) {
					c, t, intentos, err := localizarComprobante(ctx, deps.Repo, in.ID, in.Serie, in.Correlativo, "")
					if err != nil {
						return nil, "", err
					}
					res := map[string]any{
						"detalle": map[string]any{
							"id":            c.ID,
							"file_name":     domain.FileName(deps.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo),
							"tipo":          c.Tipo,
							"serie":         c.Serie,
							"correlativo":   c.Correlativo,
							"fecha_emision": c.FechaEmision.Format(time.DateOnly),
							"moneda":        c.Moneda,
							"estado":        c.Estado,
							"cliente":       c.Cliente,
							"totales":       toTotalesDraft(t),
							"faults":        c.Faults,
							"notas":         c.Notas,
							"intentos":      intentos,
						},
					}
					return res, fmt.Sprintf("Detalle de %s-%d (%s)", c.Serie, c.Correlativo, c.Estado), nil
				}

				f := repository.Filtro{
					Tipo:    strings.TrimSpace(in.Tipo),
					Serie:   strings.ToUpper(strings.TrimSpace(in.Serie)),
					Estado:  strings.ToUpper(strings.TrimSpace(in.Estado)),
					Cliente: strings.TrimSpace(in.Cliente),
					Limit:   in.Limit,
				}
				if f.Limit <= 0 || f.Limit > 50 {
					f.Limit = 20
				}
				if in.Desde != "" {
					d, err := parseFecha(in.Desde)
					if err != nil {
						return nil, "", err
					}
					f.Desde = &d
				}
				if in.Hasta != "" {
					h, err := parseFecha(in.Hasta)
					if err != nil {
						return nil, "", err
					}
					f.Hasta = &h
				}
				rows, total, err := deps.Repo.Listar(ctx, f)
				if err != nil {
					return nil, "", err
				}
				items := make([]map[string]any, 0, len(rows))
				for _, r := range rows {
					items = append(items, map[string]any{
						"id":            r.ID,
						"file_name":     domain.FileName(deps.Cfg.EmisorRUC, r.Tipo, r.Serie, r.Correlativo),
						"tipo":          r.Tipo,
						"serie":         r.Serie,
						"correlativo":   r.Correlativo,
						"fecha_emision": r.FechaEmision.Format(time.DateOnly),
						"moneda":        r.Moneda,
						"total":         r.Total.StringFixed(2),
						"estado":        r.Estado,
						"cliente":       r.Cliente.Nombre,
						"cliente_doc":   r.Cliente.NumDoc,
					})
				}
				out := map[string]any{"total": total, "items": items}
				if in.IncluirKPIs {
					hasta := hoyLima()
					desde := time.Date(hasta.Year(), hasta.Month(), 1, 0, 0, 0, 0, limaLoc)
					if f.Desde != nil {
						desde = *f.Desde
					}
					if f.Hasta != nil {
						hasta = *f.Hasta
					}
					kpis, err := deps.Repo.KPIs(ctx, desde, hasta)
					if err == nil {
						out["kpis"] = map[string]any{
							"por_estado":        kpis.PorEstado,
							"total_emitido_pen": kpis.TotalPEN.StringFixed(2),
							"total_emitido_usd": kpis.TotalUSD.StringFixed(2),
							"cantidad_aceptada": kpis.Cantidad,
						}
					}
				}
				return out, fmt.Sprintf("%d comprobante(s) encontrados (total %d)", len(items), total), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	t2, err := utils.InferTool(
		"preparar_borrador_cpe",
		"Valida y prepara un borrador de Factura (01), Boleta (03) o Nota de Débito (08) calculando totales SUNAT exactos. NUNCA emite ni guarda en BD; envía una tarjeta draft_ready para confirmación humana.",
		func(ctx context.Context, in prepararBorradorInput) (map[string]any, error) {
			return runTool(ctx, "preparar_borrador_cpe", in, func() (map[string]any, string, error) {
				tipo := domain.TipoComprobante(strings.TrimSpace(in.Tipo))
				if tipo == domain.TipoNotaCredito {
					return nil, "", errors.New("use preparar_nota_credito para emitir notas de crédito (07)")
				}
				fe, err := parseFecha(in.FechaEmision)
				if err != nil {
					return nil, "", err
				}
				moneda := strings.ToUpper(strings.TrimSpace(in.Moneda))
				if moneda == "" {
					moneda = "PEN"
				}
				tc, err := parseDec(in.TipoCambio, decimal.Zero)
				if err != nil {
					return nil, "", err
				}
				dg, err := parseDec(in.DescuentoGlobal, decimal.Zero)
				if err != nil {
					return nil, "", err
				}
				formaPago := strings.TrimSpace(in.FormaPago)
				if formaPago == "" || tipo == domain.TipoBoleta {
					formaPago = "Contado"
				}

				prefijo := "F"
				if tipo == domain.TipoBoleta {
					prefijo = "B"
				} else if tipo == domain.TipoNotaDebito && domain.TipoComprobante(in.RefTipo) == domain.TipoBoleta {
					prefijo = "B"
				}

				serie := strings.ToUpper(strings.TrimSpace(in.Serie))
				var warning string
				if serie == "" {
					serie, warning = elegirSerieActiva(ctx, deps.Repo, tipo, prefijo)
				} else {
					warning = validarSerieDisponible(ctx, deps.Repo, tipo, serie)
				}

				c := domain.Comprobante{
					Tipo:            tipo,
					Serie:           serie,
					FechaEmision:    fe,
					Moneda:          moneda,
					TipoCambio:      tc,
					Cliente:         domain.Cliente{TipoDoc: strings.TrimSpace(in.ClienteTipoDoc), NumDoc: strings.TrimSpace(in.ClienteNumDoc), Nombre: strings.TrimSpace(in.ClienteNombre), Email: strings.TrimSpace(in.ClienteEmail)},
					DescuentoGlobal: dg,
					FormaPago:       formaPago,
				}
				for i, it := range in.Items {
					cant, err := parseDec(it.Cantidad, decimal.Zero)
					if err != nil {
						return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
					}
					vu, err := parseDec(it.ValorUnitario, decimal.Zero)
					if err != nil {
						return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
					}
					desc, err := parseDec(it.Descuento, decimal.Zero)
					if err != nil {
						return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
					}
					unidad := strings.ToUpper(strings.TrimSpace(it.Unidad))
					if unidad == "" {
						unidad = "NIU"
					}
					afec := strings.TrimSpace(it.Afectacion)
					if afec == "" {
						afec = string(domain.AfectacionGravado)
					}
					c.Items = append(c.Items, domain.Item{
						Descripcion:   strings.TrimSpace(it.Descripcion),
						Unidad:        unidad,
						Cantidad:      cant,
						ValorUnitario: vu,
						Descuento:     desc,
						Afectacion:    domain.Afectacion(afec),
						ICBPER:        it.ICBPER,
						CodigoSUNAT:   strings.TrimSpace(it.CodigoSUNAT),
					})
				}
				for i, q := range in.Cuotas {
					num := q.Numero
					if num <= 0 {
						num = i + 1
					}
					monto, err := parseDec(q.Monto, decimal.Zero)
					if err != nil {
						return nil, "", fmt.Errorf("cuota %d: %w", num, err)
					}
					venc, err := parseFecha(q.Vencimiento)
					if err != nil {
						return nil, "", fmt.Errorf("cuota %d: %w", num, err)
					}
					c.Cuotas = append(c.Cuotas, domain.Cuota{Numero: num, Monto: monto, Vencimiento: venc})
				}
				if d := in.Detraccion; d != nil {
					pct := domain.PorcentajeDetraccion[d.Codigo]
					if d.Porcentaje != "" {
						pct, err = parseDec(d.Porcentaje, decimal.Zero)
						if err != nil {
							return nil, "", err
						}
					}
					mp := strings.TrimSpace(d.MedioPago)
					if mp == "" {
						mp = "001"
					}
					c.Detraccion = &domain.Detraccion{
						Codigo:     strings.TrimSpace(d.Codigo),
						Porcentaje: pct,
						CuentaBN:   strings.TrimSpace(d.CuentaBN),
						MedioPago:  mp,
					}
				}
				if in.RetencionPct != "" {
					pct, err := parseDec(in.RetencionPct, decimal.Zero)
					if err != nil {
						return nil, "", err
					}
					c.Retencion = &domain.Retencion{Porcentaje: pct}
				}
				if in.PercepcionCod != "" {
					pct := domain.PorcentajePercepcion[in.PercepcionCod]
					if in.PercepcionPct != "" {
						pct, err = parseDec(in.PercepcionPct, decimal.Zero)
						if err != nil {
							return nil, "", err
						}
					}
					c.Percepcion = &domain.Percepcion{Codigo: strings.TrimSpace(in.PercepcionCod), Porcentaje: pct}
				}
				if tipo == domain.TipoNotaDebito {
					motDesc := strings.TrimSpace(in.MotivoDesc)
					if motDesc == "" {
						motDesc = domain.MotivosND[strings.TrimSpace(in.MotivoCodigo)]
					}
					c.Referencia = &domain.Referencia{
						Tipo:         domain.TipoComprobante(strings.TrimSpace(in.RefTipo)),
						Serie:        strings.ToUpper(strings.TrimSpace(in.RefSerie)),
						Correlativo:  in.RefCorrelativo,
						MotivoCodigo: strings.TrimSpace(in.MotivoCodigo),
						MotivoDesc:   motDesc,
					}
				}

				tot, err := c.Validar(deps.Cfg.IGVTasa)
				if err != nil {
					return nil, "", err
				}
				reqDTO := buildCPERequestDTO(c)
				totDTO := toTotalesDraft(tot)
				tipoDesc := domain.TiposComprobante[string(c.Tipo)]
				draft := DraftPayload{
					Kind:        "emitir_cpe",
					Titulo:      fmt.Sprintf("Borrador de %s (%s)", tipoDesc, c.Serie),
					Resumen:     fmt.Sprintf("%s · %s (%s) · Total %s %s", c.Cliente.Nombre, c.Cliente.NumDoc, c.FormaPago, c.Moneda, totDTO.Total),
					Advertencia: warning,
					CPERequest:  reqDTO,
					Totales:     totDTO,
				}
				emitFrom(ctx, "draft_ready", draft)
				return map[string]any{
					"borrador_listo": true,
					"requiere_confirmacion_humana": true,
					"advertencia":    warning,
					"cpe_request":    reqDTO,
					"totales":        totDTO,
				}, fmt.Sprintf("Borrador %s %s preparado (%s %s)", c.Serie, tipoDesc, c.Moneda, totDTO.Total), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	t3, err := utils.InferTool(
		"diagnosticar_rechazo",
		"Inspecciona un comprobante con fallo (RECHAZADO, EXCEPCION, ERROR o DLQ), analiza faults, notas e intentos y recomienda la acción correcta sin modificar la BD.",
		func(ctx context.Context, in buscarCPEInput) (map[string]any, error) {
			return runTool(ctx, "diagnosticar_rechazo", in, func() (map[string]any, string, error) {
				c, t, intentos, err := localizarComprobante(ctx, deps.Repo, in.ComprobanteID, in.Serie, in.Correlativo, in.FileName)
				if err != nil {
					return nil, "", err
				}
				fn := domain.FileName(deps.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
				consumido := c.Estado == domain.EstadoAceptado || c.Estado == domain.EstadoRechazado
				var recomendacion string
				switch c.Estado {
				case domain.EstadoRechazado:
					recomendacion = "Estado terminal RECHAZADO: el número correlativo quedó consumido en SUNAT. Corrija los datos y emita un nuevo comprobante."
				case domain.EstadoExcepcion, domain.EstadoError:
					recomendacion = fmt.Sprintf("Estado %s: el número NO fue consumido. Puede editar el comprobante conservando el número (%s-%d) o reenviarlo.", c.Estado, c.Serie, c.Correlativo)
				case domain.EstadoDLQ:
					recomendacion = "Estado DLQ: agotó los reintentos automáticos de red/proveedor. Use reencolar_comprobante_dlq para proponer su reenvío."
				default:
					recomendacion = fmt.Sprintf("Estado actual %s: no requiere acción de recuperación.", c.Estado)
				}
				seenCod := map[string]bool{}
				var codigosSUNAT []map[string]string
				addCod := func(raw string) {
					norm := domain.NormalizarCodigoSUNAT(raw)
					if norm == "" || seenCod[norm] {
						return
					}
					seenCod[norm] = true
					codigosSUNAT = append(codigosSUNAT, map[string]string{
						"codigo":              norm,
						"tipo":                domain.TipoCodigoSUNAT(norm),
						"descripcion_oficial": domain.DescripcionCodigoSUNAT(norm),
					})
				}
				for _, cod := range domain.CodigosSUNAT(append(append([]string{}, c.Faults...), c.Notas...)) {
					addCod(cod)
				}
				for _, it := range intentos {
					for _, cod := range it.Codigos {
						addCod(cod)
					}
				}
				return map[string]any{
					"comprobante_id":   c.ID,
					"file_name":        fn,
					"estado":           c.Estado,
					"numero_consumido": consumido,
					"total":            t.Total.StringFixed(2),
					"moneda":           c.Moneda,
					"faults":           c.Faults,
					"notas":            c.Notas,
					"codigos_sunat":    codigosSUNAT,
					"intentos":         intentos,
					"recomendacion":    recomendacion,
				}, fmt.Sprintf("%s en estado %s (%d intentos)", fn, c.Estado, len(intentos)), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	t4, err := utils.InferTool(
		"reencolar_comprobante_dlq",
		"Prepara una tarjeta de confirmación humana para reencolar un comprobante en DLQ, ERROR o EXCEPCION. No modifica la BD directamente.",
		func(ctx context.Context, in buscarCPEInput) (map[string]any, error) {
			return runTool(ctx, "reencolar_comprobante_dlq", in, func() (map[string]any, string, error) {
				c, _, intentos, err := localizarComprobante(ctx, deps.Repo, in.ComprobanteID, in.Serie, in.Correlativo, in.FileName)
				if err != nil {
					return nil, "", err
				}
				if c.Estado != domain.EstadoDLQ && c.Estado != domain.EstadoError && c.Estado != domain.EstadoExcepcion {
					return nil, "", fmt.Errorf("el comprobante está en estado %s; solo se pueden reencolar comprobantes en DLQ, ERROR o EXCEPCION", c.Estado)
				}
				var ultimoError string
				for i := len(intentos) - 1; i >= 0; i-- {
					if intentos[i].Error != "" {
						ultimoError = intentos[i].Error
						break
					}
				}
				if ultimoError == "" && len(c.Faults) > 0 {
					ultimoError = strings.Join(c.Faults, " | ")
				}
				fn := domain.FileName(deps.Cfg.EmisorRUC, c.Tipo, c.Serie, c.Correlativo)
				draft := DraftPayload{
					Kind:          "reencolar_cpe",
					Titulo:        fmt.Sprintf("Reencolar %s-%08d", c.Serie, c.Correlativo),
					Resumen:       fmt.Sprintf("Estado actual: %s · Cliente: %s", c.Estado, c.Cliente.Nombre),
					ComprobanteID: c.ID,
					FileName:      fn,
					EstadoActual:  string(c.Estado),
					UltimoError:   ultimoError,
				}
				emitFrom(ctx, "draft_ready", draft)
				return map[string]any{
					"propuesta_lista":              true,
					"requiere_confirmacion_humana": true,
					"comprobante_id":               c.ID,
					"file_name":                    fn,
					"estado_actual":                c.Estado,
					"ultimo_error":                 ultimoError,
				}, fmt.Sprintf("Propuesta de reencolado lista para %s", fn), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	t5, err := utils.InferTool(
		"preparar_nota_credito",
		"Prepara un borrador de Nota de Crédito (07) referenciando una Factura (01) o Boleta (03) ACEPTADA, calculando totales exactos. Emite draft_ready para confirmación humana; no escribe en BD.",
		func(ctx context.Context, in prepararNCInput) (map[string]any, error) {
			return runTool(ctx, "preparar_nota_credito", in, func() (map[string]any, string, error) {
				orig, _, _, err := localizarComprobante(ctx, deps.Repo, in.ComprobanteID, in.RefSerie, in.RefCorrelativo, "")
				if err != nil {
					return nil, "", err
				}
				if orig.Tipo != domain.TipoFactura && orig.Tipo != domain.TipoBoleta {
					return nil, "", fmt.Errorf("la nota de crédito solo puede referenciar Factura (01) o Boleta (03), no tipo %s", orig.Tipo)
				}
				if orig.Estado != domain.EstadoAceptado {
					return nil, "", fmt.Errorf("el comprobante %s-%d está en estado %s; debe estar ACEPTADO para emitir una nota de crédito", orig.Serie, orig.Correlativo, orig.Estado)
				}

				motivo := strings.TrimSpace(in.MotivoCodigo)
				if motivo == "" {
					motivo = "01"
				}
				motDesc := strings.TrimSpace(in.MotivoDesc)
				if motDesc == "" {
					motDesc = domain.MotivosNC[motivo]
				}
				if motDesc == "" {
					motDesc = "Anulación de la operación"
				}

				prefijo := "F"
				if orig.Tipo == domain.TipoBoleta {
					prefijo = "B"
				}
				serieNota := strings.ToUpper(strings.TrimSpace(in.SerieNota))
				var warning string
				if serieNota == "" {
					serieNota, warning = elegirSerieActiva(ctx, deps.Repo, domain.TipoNotaCredito, prefijo)
				} else {
					warning = validarSerieDisponible(ctx, deps.Repo, domain.TipoNotaCredito, serieNota)
				}

				items := orig.Items
				if len(in.Items) > 0 {
					items = nil
					for i, it := range in.Items {
						cant, err := parseDec(it.Cantidad, decimal.Zero)
						if err != nil {
							return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
						}
						vu, err := parseDec(it.ValorUnitario, decimal.Zero)
						if err != nil {
							return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
						}
						desc, err := parseDec(it.Descuento, decimal.Zero)
						if err != nil {
							return nil, "", fmt.Errorf("ítem %d: %w", i+1, err)
						}
						unidad := strings.ToUpper(strings.TrimSpace(it.Unidad))
						if unidad == "" {
							unidad = "NIU"
						}
						afec := strings.TrimSpace(it.Afectacion)
						if afec == "" {
							afec = string(domain.AfectacionGravado)
						}
						items = append(items, domain.Item{
							Descripcion:   strings.TrimSpace(it.Descripcion),
							Unidad:        unidad,
							Cantidad:      cant,
							ValorUnitario: vu,
							Descuento:     desc,
							Afectacion:    domain.Afectacion(afec),
							ICBPER:        it.ICBPER,
							CodigoSUNAT:   strings.TrimSpace(it.CodigoSUNAT),
						})
					}
				}

				nc := domain.Comprobante{
					Tipo:         domain.TipoNotaCredito,
					Serie:        serieNota,
					FechaEmision: hoyLima(),
					Moneda:       orig.Moneda,
					TipoCambio:   orig.TipoCambio,
					Cliente:      orig.Cliente,
					Items:        items,
					FormaPago:    "Contado",
					Referencia: &domain.Referencia{
						Tipo:         orig.Tipo,
						Serie:        orig.Serie,
						Correlativo:  orig.Correlativo,
						MotivoCodigo: motivo,
						MotivoDesc:   motDesc,
					},
				}
				tot, err := nc.Validar(deps.Cfg.IGVTasa)
				if err != nil {
					return nil, "", err
				}
				reqDTO := buildCPERequestDTO(nc)
				totDTO := toTotalesDraft(tot)
				draft := DraftPayload{
					Kind:        "emitir_cpe",
					Titulo:      fmt.Sprintf("Nota de Crédito (%s) sobre %s-%08d", nc.Serie, orig.Serie, orig.Correlativo),
					Resumen:     fmt.Sprintf("Motivo %s (%s) · %s · Total %s %s", motivo, motDesc, nc.Cliente.Nombre, nc.Moneda, totDTO.Total),
					Advertencia: warning,
					CPERequest:  reqDTO,
					Totales:     totDTO,
				}
				emitFrom(ctx, "draft_ready", draft)
				return map[string]any{
					"borrador_listo":               true,
					"requiere_confirmacion_humana": true,
					"advertencia":                  warning,
					"cpe_request":                  reqDTO,
					"totales":                      totDTO,
				}, fmt.Sprintf("Borrador de Nota de Crédito %s listo (%s %s)", nc.Serie, nc.Moneda, totDTO.Total), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	t6, err := utils.InferTool(
		"validar_comprobante_sunat",
		"Consulta la validez de un comprobante externo ante la Consulta Integrada SUNAT (o modo simulado si faltan credenciales SOL) y guarda el historial.",
		func(ctx context.Context, in validarSUNATInput) (map[string]any, error) {
			return runTool(ctx, "validar_comprobante_sunat", in, func() (map[string]any, string, error) {
				if deps.Validator == nil {
					return nil, "", errors.New("validador SUNAT no inicializado")
				}
				fe, err := parseFecha(in.FechaEmision)
				if err != nil {
					return nil, "", err
				}
				var montoPtr *decimal.Decimal
				montoPersist := decimal.Zero
				if strings.TrimSpace(in.Monto) != "" {
					m, err := parseDec(in.Monto, decimal.Zero)
					if err != nil {
						return nil, "", err
					}
					montoPtr = &m
					montoPersist = m
				}
				serie := strings.ToUpper(strings.TrimSpace(in.Serie))
				cod := strings.ToUpper(strings.TrimSpace(in.CodComp))
				ruc := strings.TrimSpace(in.NumRUC)

				res, err := deps.Validator.Validar(ctx, sunatvalidator.Consulta{
					NumRUC:       ruc,
					CodComp:      cod,
					NumeroSerie:  serie,
					Numero:       in.Numero,
					FechaEmision: fe,
					Monto:        montoPtr,
				})
				if err != nil {
					return nil, "", err
				}
				saved, err := deps.Repo.GuardarValidacion(ctx, repository.Validacion{
					NumRUC:        ruc,
					CodComp:       cod,
					Serie:         serie,
					Numero:        strconv.Itoa(in.Numero),
					FechaEmision:  fe,
					Monto:         montoPersist,
					EstadoCp:      res.EstadoCp,
					EstadoRuc:     res.EstadoRuc,
					CondDomiRuc:   res.CondDomiRuc,
					Observaciones: res.Observaciones,
					Simulado:      res.Simulado,
				})
				if err != nil {
					return nil, "", err
				}
				return map[string]any{
					"id":                 saved.ID,
					"estado_cp":          res.EstadoCp,
					"estado_cp_desc":     res.EstadoCpDesc,
					"estado_ruc":         res.EstadoRuc,
					"estado_ruc_desc":    res.EstadoRucDesc,
					"cond_domi_ruc":      res.CondDomiRuc,
					"cond_domi_ruc_desc": res.CondDomiRucDesc,
					"observaciones":      res.Observaciones,
					"simulado":           res.Simulado,
				}, fmt.Sprintf("%s-%d: %s (%s)", serie, in.Numero, res.EstadoCpDesc, res.EstadoRucDesc), nil
			})
		},
	)
	if err != nil {
		return nil, err
	}

	return []tool.BaseTool{t1, t2, t3, t4, t5, t6}, nil
}
