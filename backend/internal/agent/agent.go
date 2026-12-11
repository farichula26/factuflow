package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/gemini"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
	"google.golang.org/genai"

	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/sunatvalidator"
)

type Copilot struct {
	agent *react.Agent
	deps  Deps
}

// New crea el copiloto IA usando Gemini vía CloudWeGo Eino.
func New(ctx context.Context, cfg config.Config, repo *repository.Repo, validator *sunatvalidator.Client) (*Copilot, error) {
	if strings.TrimSpace(cfg.GeminiAPIKey) == "" {
		return nil, errors.New("falta GEMINI_API_KEY")
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: cfg.GeminiAPIKey})
	if err != nil {
		return nil, fmt.Errorf("inicializar cliente genai: %w", err)
	}
	modelName := strings.TrimSpace(cfg.GeminiModel)
	if modelName == "" {
		modelName = "gemini-2.5-flash"
	}
	cm, err := gemini.NewChatModel(ctx, &gemini.Config{
		Client: client,
		Model:  modelName,
	})
	if err != nil {
		return nil, fmt.Errorf("inicializar modelo gemini %s: %w", modelName, err)
	}
	return NewWithModel(ctx, &retryChatModel{inner: cm}, Deps{Cfg: cfg, Repo: repo, Validator: validator})
}

type retryChatModel struct {
	inner model.ToolCallingChatModel
}

func isTransientModelErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "503") || strings.Contains(s, "UNAVAILABLE")
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (r *retryChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	next, err := r.inner.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &retryChatModel{inner: next}, nil
}

func (r *retryChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	backoffs := []time.Duration{1500 * time.Millisecond, 3000 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		msg, err := r.inner.Generate(ctx, input, opts...)
		if err == nil {
			return msg, nil
		}
		lastErr = err
		if attempt == len(backoffs) || !isTransientModelErr(err) {
			break
		}
		if ser := sleepCtx(ctx, backoffs[attempt]); ser != nil {
			return nil, ser
		}
	}
	return nil, lastErr
}

func (r *retryChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	backoffs := []time.Duration{1500 * time.Millisecond, 3000 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		sr, err := r.inner.Stream(ctx, input, opts...)
		if err == nil {
			first, rerr := sr.Recv()
			if errors.Is(rerr, io.EOF) {
				sr.Close()
				return schema.StreamReaderFromArray[*schema.Message](nil), nil
			}
			if rerr == nil {
				outR, outW := schema.Pipe[*schema.Message](8)
				go func() {
					defer outW.Close()
					defer sr.Close()
					if closed := outW.Send(first, nil); closed {
						return
					}
					for {
						msg, err := sr.Recv()
						if errors.Is(err, io.EOF) {
							return
						}
						if err != nil {
							outW.Send(nil, err)
							return
						}
						if closed := outW.Send(msg, nil); closed {
							return
						}
					}
				}()
				return outR, nil
			}
			sr.Close()
			err = rerr
		}
		lastErr = err
		if attempt == len(backoffs) || !isTransientModelErr(err) {
			break
		}
		if ser := sleepCtx(ctx, backoffs[attempt]); ser != nil {
			return nil, ser
		}
	}
	return nil, lastErr
}

// NewWithModel construye el agente ReAct con cualquier ToolCallingChatModel (útil para tests sin red).
func NewWithModel(ctx context.Context, cm model.ToolCallingChatModel, deps Deps) (*Copilot, error) {
	tools, err := buildTools(deps)
	if err != nil {
		return nil, fmt.Errorf("construir herramientas del copiloto: %w", err)
	}
	c := &Copilot{deps: deps}
	ag, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: cm,
		ToolsConfig:      compose.ToolsNodeConfig{Tools: tools},
		MaxStep:          10,
		MessageModifier: func(_ context.Context, input []*schema.Message) []*schema.Message {
			sys := schema.SystemMessage(c.systemPrompt())
			out := make([]*schema.Message, 0, len(input)+1)
			out = append(out, sys)
			out = append(out, input...)
			return out
		},
		// Gemini puede emitir texto o pensamiento antes de los chunks de ToolCalls.
		StreamToolCallChecker: func(_ context.Context, sr *schema.StreamReader[*schema.Message]) (bool, error) {
			defer sr.Close()
			for {
				msg, err := sr.Recv()
				if errors.Is(err, io.EOF) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				if len(msg.ToolCalls) > 0 {
					return true, nil
				}
			}
		},
	})
	if err != nil {
		return nil, fmt.Errorf("crear react agent: %w", err)
	}
	c.agent = ag
	return c, nil
}

func (c *Copilot) systemPrompt() string {
	hoy := hoyLima().Format(time.DateOnly)
	return fmt.Sprintf(`Eres Facturin, el asistente fiscal de FactuYa (facturación electrónica SUNAT Perú).
Contexto del emisor actual:
- RUC: %s
- Razón social: %s
- Ambiente APISUNAT: %s
- Fecha actual (Lima): %s
- Tasa IGV: %s

REGLAS OBLIGATORIAS:
1. HUMAN-IN-THE-LOOP ESTRICTO: Tus herramientas NUNCA emiten ni modifican comprobantes en la base de datos.
   - Para emitir una Factura (01), Boleta (03) o Nota de Débito (08), usa preparar_borrador_cpe.
   - Para emitir una Nota de Crédito (07), usa preparar_nota_credito.
   - Para reencolar un comprobante en DLQ/ERROR/EXCEPCION, usa reencolar_comprobante_dlq.
   - Cuando prepares un borrador o propuesta, NUNCA digas que ya lo emitiste o reencolaste. Indica claramente que preparaste la tarjeta de confirmación para que el usuario la revise y pulse Confirmar.
2. En el Perú, los montos unitarios de Facturas/Boletas ingresados en valor_unitario son SIN IGV (el sistema suma 18%% en ítems gravados afectación 10).
3. Reglas SUNAT clave:
   - Factura (01) requiere cliente con RUC (tipo_doc "6", 11 dígitos).
   - Boleta (03) de S/ 700 o más requiere cliente identificado (no tipo_doc "0"). Boleta no admite crédito ni detracción.
   - Detracción o retención solo proceden en operaciones > S/ 700 y no coexisten entre sí ni con percepción.
   - En pago a Credito, las cuotas deben vencer después de la fecha de emisión y sumar exactamente el neto_pendiente.
   - Estados terminales ACEPTADO y RECHAZADO consumen el número correlativo; ERROR y EXCEPCION conservan el número y pueden editarse/reenviarse.
4. Responde siempre en español claro, conciso y accionable. Llama a la sección de colas "Monitor de colas y reintentos" y no menciones el nombre "Kafka" al usuario.`,
		c.deps.Cfg.EmisorRUC,
		c.deps.Cfg.EmisorRazonSocial,
		c.deps.Cfg.APISUNATEnv,
		hoy,
		c.deps.Cfg.IGVTasa.String(),
	)
}

// StreamChat ejecuta el agente ReAct en modo streaming y emite token, tool_start, tool_result y draft_ready.
func (c *Copilot) StreamChat(ctx context.Context, history []ChatMessage, emit EmitFunc) error {
	if len(history) == 0 {
		return errors.New("se requiere al menos un mensaje")
	}
	msgs := make([]*schema.Message, 0, len(history))
	for _, m := range history {
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		switch m.Role {
		case "assistant":
			msgs = append(msgs, schema.AssistantMessage(text, nil))
		default:
			msgs = append(msgs, schema.UserMessage(text))
		}
	}
	if len(msgs) == 0 {
		return errors.New("los mensajes no pueden estar vacíos")
	}

	safeEmit := newThreadSafeEmitter(emit)
	sr, err := c.agent.Stream(WithEmitter(ctx, safeEmit), msgs)
	if err != nil {
		return fmt.Errorf("stream agente: %w", err)
	}
	defer sr.Close()

	for {
		msg, err := sr.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("leer stream agente: %w", err)
		}
		if msg != nil && msg.Content != "" && safeEmit != nil {
			safeEmit("token", map[string]string{"text": msg.Content})
		}
	}
}
