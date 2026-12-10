package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/sunatvalidator"
)

type scriptModel struct {
	mu    sync.Mutex
	steps [][]string // cada turno: chunks del stream o tool calls
	turns []*schema.Message
	idx   int
}

func (m *scriptModel) WithTools(_ []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func (m *scriptModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idx >= len(m.turns) {
		return schema.AssistantMessage("Listo.", nil), nil
	}
	msg := m.turns[m.idx]
	m.idx++
	return msg, nil
}

func (m *scriptModel) Stream(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idx >= len(m.turns) {
		return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("Listo.", nil)}), nil
	}
	msg := m.turns[m.idx]
	m.idx++
	if len(msg.ToolCalls) > 0 {
		// Simula un chunk vacío/pensamiento previo antes del ToolCall (comportamiento Gemini).
		return schema.StreamReaderFromArray([]*schema.Message{
			schema.AssistantMessage("", nil),
			msg,
		}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{msg}), nil
}

func testRepo(t *testing.T) (*repository.Repo, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no definida")
	}
	ctx := context.Background()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schemaName := "t_" + hex.EncodeToString(b)

	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET search_path TO "+schemaName+", public")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schemaName+" CASCADE")
		admin.Close()
	})
	if err := repository.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	r := &repository.Repo{Pool: pool}
	for _, s := range []struct {
		t domain.TipoComprobante
		s string
	}{{domain.TipoFactura, "F001"}, {domain.TipoNotaCredito, "FC01"}, {domain.TipoBoleta, "B001"}} {
		id, _, err := r.UpsertSerie(ctx, s.t, s.s)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.ReconciliarSerie(ctx, id, 0); err != nil {
			t.Fatal(err)
		}
	}
	return r, pool
}

func testCfg() config.Config {
	return config.Config{
		EmisorRUC:         "20123456789",
		EmisorRazonSocial: "EMISOR SAC",
		APISUNATEnv:       "DESARROLLO",
		IGVTasa:           decimal.RequireFromString("0.18"),
	}
}

func seedCPE(t *testing.T, r *repository.Repo, estado domain.Estado) domain.Comprobante {
	t.Helper()
	ctx := context.Background()
	c := domain.Comprobante{
		Tipo:         domain.TipoFactura,
		Serie:        "F001",
		FechaEmision: hoyLima(),
		Moneda:       "PEN",
		Cliente:      domain.Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC"},
		FormaPago:    "Contado",
		Items: []domain.Item{{
			Descripcion:   "Consultoría",
			Unidad:        "ZZ",
			Cantidad:      decimal.NewFromInt(2),
			ValorUnitario: decimal.NewFromInt(500),
			Afectacion:    domain.AfectacionGravado,
		}},
	}
	tot, err := c.Validar(decimal.RequireFromString("0.18"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.CrearComprobante(ctx, c, tot, "20123456789",
		func(_ domain.Comprobante) ([]byte, error) { return []byte(`{}`), nil },
		"cpe.emit",
		func(id, fn string) []byte { return []byte(`{}`) },
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, estado, repository.Cambios{}, repository.Intento{
		Op: "send", Resultado: "error", Error: "timeout SUNAT", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func countTable(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCopilotHumanInTheLoopBorradorCPE(t *testing.T) {
	r, pool := testRepo(t)
	ctx := context.Background()

	argsJSON, _ := json.Marshal(prepararBorradorInput{
		Tipo:           "01",
		ClienteTipoDoc: "6",
		ClienteNumDoc:  "20100070970",
		ClienteNombre:  "ACME SAC",
		Items: []borradorItemInput{{
			Descripcion:   "Servicio de consultoría",
			Unidad:        "ZZ",
			Cantidad:      "2",
			ValorUnitario: "500",
			Afectacion:    "10",
		}},
	})
	m := &scriptModel{
		turns: []*schema.Message{
			schema.AssistantMessage("", []schema.ToolCall{{
				ID:       "call-1",
				Function: schema.FunctionCall{Name: "preparar_borrador_cpe", Arguments: string(argsJSON)},
			}}),
			schema.AssistantMessage("Preparé el borrador de la factura por S/ 1,180.00 para que lo confirmes.", nil),
		},
	}

	cp, err := NewWithModel(ctx, m, Deps{Cfg: testCfg(), Repo: r, Validator: sunatvalidator.New(sunatvalidator.Config{}, nil)})
	if err != nil {
		t.Fatal(err)
	}

	var events []string
	var drafts []DraftPayload
	var tokens strings.Builder
	err = cp.StreamChat(ctx, []ChatMessage{{Role: "user", Content: "Prepara una factura"}}, func(ev string, data any) {
		events = append(events, ev)
		switch ev {
		case "token":
			if mp, ok := data.(map[string]string); ok {
				tokens.WriteString(mp["text"])
			}
		case "draft_ready":
			if d, ok := data.(DraftPayload); ok {
				drafts = append(drafts, d)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	if countTable(t, pool, "comprobantes") != 0 || countTable(t, pool, "outbox") != 0 {
		t.Fatal("VIOLACIÓN Human-in-the-Loop: el agente escribió en comprobantes u outbox")
	}
	if len(drafts) != 1 || drafts[0].Kind != "emitir_cpe" {
		t.Fatalf("drafts = %+v", drafts)
	}
	totBytes, _ := json.Marshal(drafts[0].Totales)
	if !strings.Contains(string(totBytes), `"total":"1180.00"`) {
		t.Fatalf("totales inesperados: %s", totBytes)
	}
	if !strings.Contains(strings.Join(events, ","), "tool_start") || !strings.Contains(strings.Join(events, ","), "tool_result") {
		t.Fatalf("faltan eventos tool_start/tool_result: %v", events)
	}
	if !strings.Contains(tokens.String(), "confirmes") {
		t.Fatalf("tokens inesperados: %q", tokens.String())
	}
}

func TestCopilotTodasLasHerramientas(t *testing.T) {
	r, pool := testRepo(t)
	ctx := context.Background()
	aceptado := seedCPE(t, r, domain.EstadoAceptado)
	dlqCPE := seedCPE(t, r, domain.EstadoDLQ)

	beforeCPE := countTable(t, pool, "comprobantes")
	beforeOutbox := countTable(t, pool, "outbox")

	a1, _ := json.Marshal(consultarInput{Serie: "F001", Correlativo: aceptado.Correlativo})
	a2, _ := json.Marshal(buscarCPEInput{ComprobanteID: dlqCPE.ID})
	a3, _ := json.Marshal(buscarCPEInput{ComprobanteID: dlqCPE.ID})
	a4, _ := json.Marshal(prepararNCInput{ComprobanteID: aceptado.ID, MotivoCodigo: "01"})
	a5, _ := json.Marshal(validarSUNATInput{NumRUC: "20100066603", CodComp: "01", Serie: "F001", Numero: 749, FechaEmision: "2026-12-09", Monto: "236.00"})

	m := &scriptModel{
		turns: []*schema.Message{
			schema.AssistantMessage("", []schema.ToolCall{
				{ID: "c1", Function: schema.FunctionCall{Name: "consultar_comprobantes", Arguments: string(a1)}},
				{ID: "c2", Function: schema.FunctionCall{Name: "diagnosticar_rechazo", Arguments: string(a2)}},
				{ID: "c3", Function: schema.FunctionCall{Name: "reencolar_comprobante_dlq", Arguments: string(a3)}},
				{ID: "c4", Function: schema.FunctionCall{Name: "preparar_nota_credito", Arguments: string(a4)}},
				{ID: "c5", Function: schema.FunctionCall{Name: "validar_comprobante_sunat", Arguments: string(a5)}},
			}),
			schema.AssistantMessage("Todas las consultas y propuestas listas.", nil),
		},
	}

	cp, err := NewWithModel(ctx, m, Deps{Cfg: testCfg(), Repo: r, Validator: sunatvalidator.New(sunatvalidator.Config{}, nil)})
	if err != nil {
		t.Fatal(err)
	}

	var drafts []DraftPayload
	err = cp.StreamChat(ctx, []ChatMessage{{Role: "user", Content: "Ejecuta diagnostico y propuestas"}}, func(ev string, data any) {
		if ev == "draft_ready" {
			if d, ok := data.(DraftPayload); ok {
				drafts = append(drafts, d)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	if countTable(t, pool, "comprobantes") != beforeCPE || countTable(t, pool, "outbox") != beforeOutbox {
		t.Fatal("el agente modificó comprobantes u outbox sin confirmación humana")
	}
	if len(drafts) != 2 {
		t.Fatalf("esperaba 2 drafts (reencolar + nota de crédito), got %d", len(drafts))
	}
	vals, err := r.ListarValidaciones(ctx, 10)
	if err != nil || len(vals) != 1 {
		t.Fatalf("esperaba 1 validación guardada en BD, got %d err=%v", len(vals), err)
	}
}
