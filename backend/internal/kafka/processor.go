package kafka

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/repository"
)

var lima = func() *time.Location {
	l, err := time.LoadLocation("America/Lima")
	if err != nil {
		panic(err)
	}
	return l
}()

type Store interface {
	Obtener(ctx context.Context, id string) (domain.Comprobante, domain.Totales, error)
	DocumentBody(ctx context.Context, id string) (string, []byte, error)
	Transicionar(ctx context.Context, id string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) error
	Reclamar(ctx context.Context, id string, lease time.Duration) (bool, error)
	Liberar(ctx context.Context, id string) error
	AbrirCaida(ctx context.Context, inicio time.Time) error
	CerrarCaida(ctx context.Context, fin time.Time) error
}

// defaultLease cubre Find+Send (20 s de timeout cada uno) y queda por debajo del menor delay de producción (1m).
// Un reclamo fallido se difiere lease+Delays[0], así un reintento tras un Send ambiguo de otro handler conserva
// el mismo margen que la escalera normal (≥ Delays[0]) para que el proveedor indexe el documento.
const defaultLease = 45 * time.Second

var _ Store = (*repository.Repo)(nil)

// BajaStore persiste la comunicación de baja (voidBill) de un comprobante ACEPTADO.
type BajaStore interface {
	ObtenerBaja(ctx context.Context, id string) (*repository.Baja, error)
	ReclamarBaja(ctx context.Context, id string, lease time.Duration) (bool, error)
	LiberarBaja(ctx context.Context, id string) error
	TransicionarBaja(ctx context.Context, id string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) error
}

var _ BajaStore = (*repository.Repo)(nil)

type Evento struct {
	ComprobanteID, FileName string
	Estado                  domain.Estado
	Detalle                 string
	At                      time.Time
}

type Processor struct {
	Store    Store
	Bajas    BajaStore // nil → los mensajes de baja se descartan
	Provider provider.InvoicingProvider
	Ladder   Ladder
	Now      func() time.Time
	Notify   func(Evento)
	OnFinal  func(id string) // se invoca cuando un CPE llega a estado final con XML/CDR por archivar
	Lease    time.Duration   // 0 → defaultLease
	Salud    *Salud          // nil → no se publica el estado de APISUNAT
}

// Handle procesa un Envelope. Devuelve error solo ante fallos de BD (el consumidor no hace commit y reintenta);
// los errores del proveedor se resuelven con transiciones y reintentos por niveles.
func (p *Processor) Handle(ctx context.Context, env Envelope) (Next, error) {
	c, _, err := p.Store.Obtener(ctx, env.ComprobanteID)
	if errors.Is(err, domain.ErrNoEncontrado) {
		slog.Warn("envelope de comprobante inexistente; se descarta", "comprobante_id", env.ComprobanteID)
		return Next{}, nil
	}
	if err != nil {
		return Next{}, fmt.Errorf("obtener comprobante %s: %w", env.ComprobanteID, err)
	}
	switch env.Op {
	case "send":
		return p.send(ctx, env, c)
	case "poll":
		return p.poll(ctx, env, c)
	case "void_send", "void_poll":
		if p.Bajas == nil {
			slog.Warn("mensaje de baja sin BajaStore; se descarta", "comprobante_id", c.ID)
			return Next{}, nil
		}
		b, err := p.Bajas.ObtenerBaja(ctx, c.ID)
		if err != nil || b == nil {
			return Next{}, err
		}
		fileName, _, err := p.Store.DocumentBody(ctx, c.ID)
		if err != nil {
			return Next{}, fmt.Errorf("documentBody %s: %w", c.ID, err)
		}
		if env.Op == "void_send" {
			return p.voidSend(ctx, env, c, b, fileName)
		}
		return p.voidPoll(ctx, env, b, fileName)
	}
	slog.Warn("envelope con op desconocida; se descarta", "comprobante_id", env.ComprobanteID, "op", env.Op)
	return Next{}, nil
}

func (p *Processor) send(ctx context.Context, env Envelope, c domain.Comprobante) (Next, error) {
	now, nivel := p.now(), p.Ladder.nivel(env)
	if c.Estado == domain.EstadoPendiente && c.ProviderDocumentID != "" {
		// Reentrega tras caer entre la transición a PENDIENTE y publicar el poll: se reprograma el poll.
		// Una cadena de poll extra es inocua (poll sobre un CPE que ya no está PENDIENTE no hace nada).
		// FirstPollAt=now porque Obtener no expone primer_poll_at: el tope de MaxPoll se reinicia en este caso raro.
		return Next{Topic: p.Ladder.Topics[0], Env: Envelope{ComprobanteID: c.ID, Op: "poll", NotBefore: now.Add(p.Ladder.Delays[0]), FirstPollAt: &now}}, nil
	}
	if c.Estado != domain.EstadoEncolado && c.Estado != domain.EstadoEnviando {
		return Next{}, nil // duplicado (at-least-once): ya terminó o fue editado
	}
	fileName, body, err := p.Store.DocumentBody(ctx, c.ID)
	if err != nil {
		return Next{}, fmt.Errorf("documentBody %s: %w", c.ID, err)
	}
	if c.ProviderDocumentID != "" { // el proveedor ya tiene el documento: no se reenvía
		return p.pendiente(ctx, c.ID, fileName, c.ProviderDocumentID, nivel, now, 0, "ok")
	}
	lease := p.Lease
	if lease == 0 {
		lease = defaultLease
	}
	ok, err := p.Store.Reclamar(ctx, c.ID, lease)
	if err != nil {
		return Next{}, err
	}
	if !ok {
		// Otro handler tiene el envío en curso (o murió con el lease tomado): se difiere sin consumir intento.
		// Si ese handler termina, este mensaje llegará como duplicado y será no-op; si murió, reclamará al vencer.
		env.NotBefore = now.Add(lease + p.Ladder.Delays[0])
		return Next{Topic: p.Ladder.Topics[0], Env: env}, nil
	}
	p.notify(c.ID, fileName, domain.EstadoEnviando, "enviando", now)
	// Las llamadas al proveedor terminan antes de que venza el lease: si no, otro handler podría reclamar y enviar
	// en paralelo. Un Send cortado por este timeout es ambiguo y el reintento busca antes de reenviar. La BD usa ctx.
	pctx, cancel := context.WithTimeout(ctx, lease*9/10)
	defer cancel()

	// Siempre se busca antes de enviar: una reentrega tras caída, un reintento ambiguo o un reenvío desde DLQ
	// pueden tener ya el documento en el proveedor. FindBySerieNumero ignora los EXCEPCION.
	start := time.Now()
	d, err := p.Provider.FindBySerieNumero(pctx, string(c.Tipo), c.Serie, c.Correlativo)
	if esCaida(ctx, err) { // APISUNAT caída: sin poder verificar no se envía; se retiene el registro sin gastar intento
		if lerr := p.Store.Liberar(ctx, c.ID); lerr != nil {
			return Next{}, lerr
		}
		return Next{}, p.caido(ctx, err)
	}
	if err != nil { // sin poder verificar no se envía
		in := repository.Intento{Op: "send", Nivel: nivel, Resultado: "transitorio", Error: "verificar existencia: " + err.Error(), HTTPStatus: httpStatus(err), DuracionMs: msDesde(start)}
		return p.reintentar(ctx, env, fileName, domain.EstadoEnviando, in, now)
	}
	p.arriba(ctx)
	if d != nil {
		return p.pendiente(ctx, c.ID, fileName, d.ID, nivel, now, msDesde(start), "adoptado")
	}

	if err := domain.ValidarPlazoEmision(c.Tipo, c.FechaEmision, p.now().In(lima)); err != nil {
		in := repository.Intento{Op: "send", Nivel: nivel, Resultado: "plazo_vencido", Codigos: []string{"2108"}, Error: err.Error(), DuracionMs: msDesde(start)}
		_, terr := p.transicionar(ctx, c.ID, fileName, []domain.Estado{domain.EstadoEnviando}, domain.EstadoError, repository.Cambios{}, in)
		return Next{}, terr
	}

	docID, err := p.Provider.Send(pctx, fileName, body, c.Cliente.Email)
	in := repository.Intento{Op: "send", Nivel: nivel, HTTPStatus: httpStatus(err), DuracionMs: msDesde(start)}
	if err == nil {
		return p.pendiente(ctx, c.ID, fileName, docID, nivel, now, in.DuracionMs, "ok")
	}
	in.Error = err.Error()
	var rej *provider.RejectedError
	if errors.As(err, &rej) && domain.CodigoJSON(rej.Detail) == "1033" {
		// 1033 "Numeración repetida": el fileName ya existe en APISUNAT (un Send previo que getAll aún no listaba).
		// No es un rechazo del CPE: se adopta el existente; si aún no aparece, se reintenta por la escalera.
		if d, ferr := p.Provider.FindBySerieNumero(pctx, string(c.Tipo), c.Serie, c.Correlativo); ferr == nil && d != nil {
			return p.pendiente(ctx, c.ID, fileName, d.ID, nivel, now, msDesde(start), "adoptado")
		}
		env.Ambiguo, in.Resultado = true, "ambiguo"
		return p.reintentar(ctx, env, fileName, domain.EstadoEnviando, in, now)
	}
	if errors.As(err, &rej) {
		in.Resultado = "rechazado"
		in.Codigos, in.SUNAT = domain.CodigosSUNAT([]string{rej.Detail}), sunatJSON([]string{rej.Detail}, nil)
		set := repository.Cambios{Faults: jsonList([]string{rej.Detail})}
		_, err := p.transicionar(ctx, c.ID, fileName, []domain.Estado{domain.EstadoEnviando}, domain.EstadoError, set, in)
		return Next{}, err
	}
	var te *provider.TransientError
	ambiguo := !errors.As(err, &te) || te.Ambiguo // error desconocido: asumir que pudo llegar
	env.Ambiguo = env.Ambiguo || ambiguo
	in.Resultado = "transitorio"
	if ambiguo {
		in.Resultado = "ambiguo"
	}
	return p.reintentar(ctx, env, fileName, domain.EstadoEnviando, in, now)
}

// pendiente guarda el documentID, pasa a PENDIENTE y programa el primer poll en el primer nivel.
// resultado: "ok" si lo creó este Send, "adoptado" si el documento ya existía en el proveedor.
func (p *Processor) pendiente(ctx context.Context, id, fileName, docID, nivel string, now time.Time, ms int, resultado string) (Next, error) {
	in := repository.Intento{Op: "send", Nivel: nivel, Resultado: resultado, DuracionMs: ms}
	set := repository.Cambios{ProviderDocumentID: &docID, PrimerPollAt: &now}
	desde := []domain.Estado{domain.EstadoEncolado, domain.EstadoEnviando}
	if ok, err := p.transicionar(ctx, id, fileName, desde, domain.EstadoPendiente, set, in); !ok {
		return Next{}, err
	}
	return Next{Topic: p.Ladder.Topics[0], Env: Envelope{ComprobanteID: id, Op: "poll", NotBefore: now.Add(p.Ladder.Delays[0]), FirstPollAt: &now}}, nil
}

func (p *Processor) poll(ctx context.Context, env Envelope, c domain.Comprobante) (Next, error) {
	if c.Estado != domain.EstadoPendiente {
		return Next{}, nil // duplicado: ya está final o fue reencolado
	}
	now, nivel := p.now(), p.Ladder.nivel(env)
	if env.FirstPollAt == nil { // sin referencia no habría tope de MaxPoll
		env.FirstPollAt = &now
	}
	fileName, _, err := p.Store.DocumentBody(ctx, c.ID)
	if err != nil {
		return Next{}, fmt.Errorf("documentBody %s: %w", c.ID, err)
	}
	start := time.Now()
	d, err := p.Provider.Get(ctx, c.ProviderDocumentID)
	if esCaida(ctx, err) {
		return Next{}, p.caido(ctx, err) // APISUNAT caída: se retiene el poll sin registrar un intento por sondeo
	}
	if err == nil {
		p.arriba(ctx)
	}
	in := repository.Intento{Op: "poll", Nivel: nivel, HTTPStatus: httpStatus(err), DuracionMs: msDesde(start)}
	if err != nil {
		in.Resultado, in.Error = "transitorio", err.Error()
		return p.reintentar(ctx, env, fileName, domain.EstadoPendiente, in, now)
	}
	switch d.Status {
	case provider.Aceptado, provider.Rechazado, provider.Excepcion:
		in.Resultado = strings.ToLower(string(d.Status))
		in.Codigos = domain.CodigosSUNAT(append(slices.Clone(d.Faults), d.Notes...))
		in.SUNAT = sunatJSON(d.Faults, d.Notes)
		set := repository.Cambios{XMLURL: ptr(d.XMLURL), CDRURL: ptr(d.CDRURL), Notas: jsonList(d.Notes), Faults: jsonList(d.Faults)}
		if d.XMLURL != "" || d.CDRURL != "" {
			set.ArchivosEstado = ptr("PENDIENTE")
		}
		ok, err := p.transicionar(ctx, c.ID, fileName, []domain.Estado{domain.EstadoPendiente}, domain.Estado(d.Status), set, in)
		if err == nil && ok && p.OnFinal != nil && set.ArchivosEstado != nil {
			p.OnFinal(c.ID)
		}
		return Next{}, err
	}
	in.Resultado = "pendiente"
	return p.reintentar(ctx, env, fileName, domain.EstadoPendiente, in, now)
}

// voidSend pide la baja a APISUNAT (voidBill) y programa el sondeo de la comunicación de baja (RA/RC).
func (p *Processor) voidSend(ctx context.Context, env Envelope, c domain.Comprobante, b *repository.Baja, fileName string) (Next, error) {
	now, nivel := p.now(), p.Ladder.nivel(env)
	if b.Estado == domain.EstadoPendiente && b.ProviderDocumentID != "" { // reentrega tras caer antes de publicar el poll
		return Next{Topic: p.Ladder.Topics[0], Env: Envelope{ComprobanteID: c.ID, Op: "void_poll", NotBefore: now.Add(p.Ladder.Delays[0]), FirstPollAt: &now}}, nil
	}
	if b.Estado != domain.EstadoEncolado && b.Estado != domain.EstadoEnviando {
		return Next{}, nil // duplicado
	}
	lease := cmp.Or(p.Lease, defaultLease)
	ok, err := p.Bajas.ReclamarBaja(ctx, c.ID, lease)
	if err != nil {
		return Next{}, err
	}
	if !ok {
		env.NotBefore = now.Add(lease + p.Ladder.Delays[0])
		return Next{Topic: p.Ladder.Topics[0], Env: env}, nil
	}
	pctx, cancel := context.WithTimeout(ctx, lease*9/10)
	defer cancel()
	start := time.Now()
	if env.Ambiguo {
		// Un voidBill anterior pudo haber llegado: si el original ya figura BAJA, la baja se dio por aceptada.
		// shortcut: no se recupera el documentId de esa RA/RC (getAll no la busca por original), así que queda sin
		// XML/CDR de baja; buscarla en getAll por fecha si hace falta el respaldo.
		d, err := p.Provider.Get(pctx, c.ProviderDocumentID)
		if esCaida(ctx, err) {
			if lerr := p.Bajas.LiberarBaja(ctx, c.ID); lerr != nil {
				return Next{}, lerr
			}
			return Next{}, p.caido(ctx, err)
		}
		if err == nil && d.Status == provider.Baja {
			in := repository.Intento{Op: "baja", Nivel: nivel, Resultado: "adoptado", DuracionMs: msDesde(start)}
			_, err := p.transicionarBaja(ctx, c.ID, fileName, []domain.Estado{domain.EstadoEnviando}, domain.EstadoAceptado, repository.Cambios{}, in)
			return Next{}, err
		}
	}
	docID, err := p.Provider.Void(pctx, c.ProviderDocumentID, b.Motivo)
	in := repository.Intento{Op: "baja", Nivel: nivel, HTTPStatus: httpStatus(err), DuracionMs: msDesde(start)}
	if err == nil {
		p.arriba(ctx)
		in.Resultado = "ok"
		if ok, err := p.transicionarBaja(ctx, c.ID, fileName, []domain.Estado{domain.EstadoEnviando}, domain.EstadoPendiente,
			repository.Cambios{ProviderDocumentID: &docID}, in); !ok {
			return Next{}, err
		}
		return Next{Topic: p.Ladder.Topics[0], Env: Envelope{ComprobanteID: c.ID, Op: "void_poll", NotBefore: now.Add(p.Ladder.Delays[0]), FirstPollAt: &now}}, nil
	}
	in.Error = err.Error()
	var rej *provider.RejectedError
	if errors.As(err, &rej) {
		in.Resultado = "rechazado"
		in.Codigos, in.SUNAT = domain.CodigosSUNAT([]string{rej.Detail}), sunatJSON([]string{rej.Detail}, nil)
		_, err := p.transicionarBaja(ctx, c.ID, fileName, []domain.Estado{domain.EstadoEnviando}, domain.EstadoError,
			repository.Cambios{Faults: jsonList([]string{rej.Detail})}, in)
		return Next{}, err
	}
	var te *provider.TransientError
	ambiguo := !errors.As(err, &te) || te.Ambiguo
	env.Ambiguo = env.Ambiguo || ambiguo
	in.Resultado = map[bool]string{true: "ambiguo", false: "transitorio"}[ambiguo]
	return p.reintentar(ctx, env, fileName, domain.EstadoEnviando, in, now)
}

// voidPoll sondea la comunicación de baja hasta su estado final.
func (p *Processor) voidPoll(ctx context.Context, env Envelope, b *repository.Baja, fileName string) (Next, error) {
	if b.Estado != domain.EstadoPendiente {
		return Next{}, nil
	}
	now, nivel := p.now(), p.Ladder.nivel(env)
	if env.FirstPollAt == nil {
		env.FirstPollAt = &now
	}
	start := time.Now()
	d, err := p.Provider.Get(ctx, b.ProviderDocumentID)
	if esCaida(ctx, err) {
		return Next{}, p.caido(ctx, err)
	}
	in := repository.Intento{Op: "baja_poll", Nivel: nivel, HTTPStatus: httpStatus(err), DuracionMs: msDesde(start)}
	if err != nil {
		in.Resultado, in.Error = "transitorio", err.Error()
		return p.reintentar(ctx, env, fileName, domain.EstadoPendiente, in, now)
	}
	p.arriba(ctx)
	switch d.Status {
	case provider.Aceptado, provider.Rechazado, provider.Excepcion:
		in.Resultado = strings.ToLower(string(d.Status))
		in.Codigos = domain.CodigosSUNAT(append(slices.Clone(d.Faults), d.Notes...))
		in.SUNAT = sunatJSON(d.Faults, d.Notes)
		set := repository.Cambios{FileName: ptr(d.FileName), XMLURL: ptr(d.XMLURL), CDRURL: ptr(d.CDRURL), Notas: jsonList(d.Notes), Faults: jsonList(d.Faults)}
		if d.XMLURL != "" || d.CDRURL != "" {
			set.ArchivosEstado = ptr("PENDIENTE")
		}
		ok, err := p.transicionarBaja(ctx, b.ComprobanteID, fileName, []domain.Estado{domain.EstadoPendiente}, domain.Estado(d.Status), set, in)
		if err == nil && ok && p.OnFinal != nil && set.ArchivosEstado != nil {
			p.OnFinal(b.ComprobanteID)
		}
		return Next{}, err
	}
	in.Resultado = "pendiente"
	return p.reintentar(ctx, env, fileName, domain.EstadoPendiente, in, now)
}

// reintentar registra el intento quedándose en estado y programa el siguiente nivel, o pasa a DLQ si se agotó la escalera.
func (p *Processor) reintentar(ctx context.Context, env Envelope, fileName string, estado domain.Estado, in repository.Intento, now time.Time) (Next, error) {
	next := p.Ladder.After(env, now, in.Error)
	a := estado
	if next.Topic == p.Ladder.DLQ {
		a, in.Resultado = domain.EstadoDLQ, "dlq"
		if in.Error == "" {
			in.Error = fmt.Sprintf("sigue %s tras %s de poll", estado, p.Ladder.MaxPoll)
			next.Env.LastError = in.Error
		}
	}
	tr := p.transicionar
	if esBaja(env.Op) {
		tr = p.transicionarBaja
	}
	if ok, err := tr(ctx, env.ComprobanteID, fileName, []domain.Estado{estado}, a, repository.Cambios{}, in); !ok {
		return Next{}, err
	}
	return next, nil
}

// transicionarBaja es transicionar para la baja. El evento lleva el estado del comprobante (sigue ACEPTADO) y el de
// la baja en el detalle, para que las vistas no confundan uno con otro.
func (p *Processor) transicionarBaja(ctx context.Context, id, fileName string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) (bool, error) {
	in.ComprobanteID, in.CreatedAt = id, p.now()
	if err := p.Bajas.TransicionarBaja(ctx, id, desde, a, set, in); err != nil {
		if errors.Is(err, domain.ErrEstadoInvalido) {
			slog.Info("transición de baja omitida: estado cambió", "comprobante_id", id, "a", a, "err", err)
			return false, nil
		}
		return false, fmt.Errorf("transicionar baja %s a %s: %w", id, a, err)
	}
	detalle := "baja " + string(a) + ": " + in.Resultado
	if in.Error != "" {
		detalle += ": " + in.Error
	}
	p.notify(id, fileName, domain.EstadoAceptado, detalle, in.CreatedAt)
	return true, nil
}

// transicionar aplica la transición y notifica. ok=false sin error si el estado ya no era el esperado (duplicado o carrera).
func (p *Processor) transicionar(ctx context.Context, id, fileName string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) (bool, error) {
	in.ComprobanteID, in.CreatedAt = id, p.now()
	if err := p.Store.Transicionar(ctx, id, desde, a, set, in); err != nil {
		if errors.Is(err, domain.ErrEstadoInvalido) {
			slog.Info("transición omitida: estado cambió", "comprobante_id", id, "a", a, "err", err)
			return false, nil
		}
		return false, fmt.Errorf("transicionar %s a %s: %w", id, a, err)
	}
	detalle := in.Resultado
	if in.Error != "" {
		detalle += ": " + in.Error
	}
	p.notify(id, fileName, a, detalle, in.CreatedAt)
	return true, nil
}

// caido marca APISUNAT como caída (notifica solo en la transición) y devuelve el error que retiene el registro.
func (p *Processor) caido(ctx context.Context, err error) error {
	if p.Salud != nil && p.Salud.marcarCaida(p.now()) {
		slog.Warn("APISUNAT no responde: cola en pausa", "err", err)
		if serr := p.Store.AbrirCaida(ctx, p.now()); serr != nil { // el historial no debe frenar la cola
			slog.Error("registrar caída de APISUNAT", "err", serr)
		}
		p.notify("", "", "", "apisunat_caida", p.now())
	}
	return fmt.Errorf("%w: %v", ErrProveedorCaido, err)
}

// arriba marca APISUNAT como disponible tras una respuesta suya (notifica solo en la transición).
func (p *Processor) arriba(ctx context.Context) {
	if p.Salud != nil && p.Salud.marcarArriba() {
		slog.Info("APISUNAT responde de nuevo: se reanuda la cola")
		if serr := p.Store.CerrarCaida(ctx, p.now()); serr != nil {
			slog.Error("cerrar caída de APISUNAT", "err", serr)
		}
		p.notify("", "", "", "apisunat_ok", p.now())
	}
}

func (p *Processor) notify(id, fileName string, e domain.Estado, detalle string, at time.Time) {
	if p.Notify != nil {
		p.Notify(Evento{ComprobanteID: id, FileName: fileName, Estado: e, Detalle: detalle, At: at})
	}
}

func (p *Processor) now() time.Time {
	if p.Now == nil {
		return time.Now()
	}
	return p.Now()
}

func httpStatus(err error) int {
	var rej *provider.RejectedError
	var te *provider.TransientError
	switch {
	case errors.As(err, &rej):
		return rej.HTTPStatus
	case errors.As(err, &te):
		return te.HTTPStatus
	}
	return 0
}

func msDesde(t time.Time) int { return int(time.Since(t).Milliseconds()) }

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// sunatJSON guarda en el intento los faults/notes tal como llegaron; nil si no hay ninguno.
func sunatJSON(faults, notas []string) []byte {
	if len(faults) == 0 && len(notas) == 0 {
		return nil
	}
	b, _ := json.Marshal(map[string][]string{"faults": faults, "notas": notas}) // []string siempre serializa
	return b
}

// jsonList devuelve nil para listas vacías, así COALESCE conserva lo que hubiera.
func jsonList(s []string) []byte {
	if len(s) == 0 {
		return nil
	}
	b, _ := json.Marshal(s) // []string siempre serializa
	return b
}
