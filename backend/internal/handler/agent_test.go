package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/farid/factuflow/internal/agent"
)

type mockChatModel struct{}

func (mockChatModel) WithTools(_ []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return mockChatModel{}, nil
}

func (mockChatModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	return schema.AssistantMessage("Hola desde mock.", nil), nil
}

func (mockChatModel) Stream(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	last := msgs[len(msgs)-1]
	if last.Role == schema.User {
		return schema.StreamReaderFromArray([]*schema.Message{
			schema.AssistantMessage("", []schema.ToolCall{{
				ID:       "t1",
				Function: schema.FunctionCall{Name: "consultar_comprobantes", Arguments: `{}`},
			}}),
		}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{
		schema.AssistantMessage("Consulté tus comprobantes.", nil),
	}), nil
}

func TestAgentChatEndpoint(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)

	// Sin sesión → 401
	if rec := do(t, s, http.MethodPost, "/api/agent/chat", `{"messages":[{"role":"user","content":"hola"}]}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sin sesión: %d", rec.Code)
	}

	// Sin Agent configurado → 503
	if rec := do(t, s, http.MethodPost, "/api/agent/chat", `{"messages":[{"role":"user","content":"hola"}]}`, ck); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sin Agent: %d %s", rec.Code, rec.Body)
	}

	cp, err := agent.NewWithModel(context.Background(), mockChatModel{}, agent.Deps{
		Cfg:       s.Cfg,
		Repo:      s.Repo,
		Validator: s.Validator,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Agent = cp

	// Validación de entrada → 422
	if rec := do(t, s, http.MethodPost, "/api/agent/chat", `{"messages":[]}`, ck); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("messages vacío: %d", rec.Code)
	}

	// Streaming SSE real sobre httptest.Server
	ts := httptest.NewServer(s.Routes())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/chat", strings.NewReader(`{"messages":[{"role":"user","content":"Lista comprobantes"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(ck)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	sc := bufio.NewScanner(resp.Body)
	var gotEvents []string
	var lastEvent string
	var gotToken bool
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event: ") {
			lastEvent = strings.TrimPrefix(line, "event: ")
			gotEvents = append(gotEvents, lastEvent)
		} else if strings.HasPrefix(line, "data: ") && lastEvent == "token" {
			var p struct{ Text string }
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &p); err == nil && strings.Contains(p.Text, "Consulté") {
				gotToken = true
			}
		}
	}
	joined := strings.Join(gotEvents, ",")
	for _, want := range []string{"tool_start", "tool_result", "token", "done"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("faltó evento %q en stream: %v", want, gotEvents)
		}
	}
	if !gotToken {
		t.Fatal("no se recibió contenido esperado en evento token")
	}
}
