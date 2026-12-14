package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// clienteFalso devolve respostas prontas, em ordem, e guarda os pedidos.
type clienteFalso struct {
	respostas []string
	pedidos   []anthropic.MessageNewParams
}

func (c *clienteFalso) New(_ context.Context, p anthropic.MessageNewParams, _ ...option.RequestOption) (*anthropic.Message, error) {
	c.pedidos = append(c.pedidos, p)
	var m anthropic.Message
	if err := json.Unmarshal([]byte(c.respostas[len(c.pedidos)-1]), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func mensagem(stop string, blocos ...string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"` + stop +
		`","content":[` + strings.Join(blocos, ",") + `],"usage":{"input_tokens":10,"output_tokens":5}}`
}

func textoBloco(t string) string {
	b, _ := json.Marshal(map[string]string{"type": "text", "text": t})
	return string(b)
}

func usoFerramenta(id, nome, entrada string) string {
	return `{"type":"tool_use","id":"` + id + `","name":"` + nome + `","input":` + entrada + `}`
}

func agenteDeTeste(c ClienteMensagens, d Destino) *Agente {
	a := NovoAgente(c, "claude-haiku-5-5", "low", d)
	a.agora = func() time.Time { return time.Date(2026, 12, 14, 23, 50, 0, 0, time.UTC) }
	return a
}

func TestResponderTextoSimples(t *testing.T) {
	c := &clienteFalso{respostas: []string{mensagem("end_turn", textoBloco("Oi! Sou o assistente da RadapTech."))}}
	a := agenteDeTeste(c, &destinoMemoria{})

	r, err := a.Responder(context.Background(), "x", "site", "oi")
	if err != nil {
		t.Fatal(err)
	}
	if r != "Oi! Sou o assistente da RadapTech." {
		t.Fatalf("resposta = %q", r)
	}
	p := c.pedidos[0]
	if p.Model != "claude-haiku-5-5" || p.OutputConfig.Effort != "low" {
		t.Fatalf("modelo/esforço errados: %q %q", p.Model, p.OutputConfig.Effort)
	}
	enviado := p.Messages[0].OfUser.Content[0].OfText.Text
	// 23:50 UTC = 20:50 em Brasília, segunda-feira.
	if !strings.Contains(enviado, "segunda, 14/12/2026 20:50") || !strings.HasSuffix(enviado, "oi") {
		t.Fatalf("mensagem enviada sem data local: %q", enviado)
	}
}

func TestResponderRegistraLeadEChamaHumano(t *testing.T) {
	c := &clienteFalso{respostas: []string{
		mensagem("tool_use",
			usoFerramenta("tu_1", "registrar_lead", `{"nome":"Ana","telefone":"(49) 99812-3344","nota":9,"resumo":"Frigorífico, 120 func."}`),
			usoFerramenta("tu_2", "chamar_humano", `{"motivo":"lead quente","resumo":"quer demo terça"}`)),
		mensagem("end_turn", textoBloco("Perfeito, Ana! O Rahil vai confirmar o horário.")),
	}}
	d := &destinoMemoria{}
	a := agenteDeTeste(c, d)

	r, err := a.Responder(context.Background(), "conv", "whatsapp", "pode ser terça 10h")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r, "Rahil") {
		t.Fatalf("resposta = %q", r)
	}
	ev := d.tirar()
	if len(ev) != 2 || !strings.Contains(ev[0], "Ana") || !strings.Contains(ev[1], "lead quente") {
		t.Fatalf("eventos = %v", ev)
	}
	// Segunda chamada leva os dois tool_result numa única mensagem do usuário.
	seg := c.pedidos[1].Messages
	ultima := seg[len(seg)-1]
	if len(ultima.OfUser.Content) != 2 || ultima.OfUser.Content[0].OfToolResult == nil || ultima.OfUser.Content[1].OfToolResult == nil {
		t.Fatalf("tool_results não vieram juntos: %+v", ultima.OfUser.Content)
	}
	// Histórico: user, assistant(tool_use), user(results), assistant(texto).
	if n := len(a.conversas["conv"].mensagens); n != 4 {
		t.Fatalf("histórico com %d mensagens", n)
	}
}

func TestRegistrarLeadSemContatoVoltaErro(t *testing.T) {
	c := &clienteFalso{respostas: []string{
		mensagem("tool_use", usoFerramenta("tu_1", "registrar_lead", `{"nome":"Carlos","nota":3,"resumo":"metalúrgica"}`)),
		mensagem("end_turn", textoBloco("Pode me passar um telefone?")),
	}}
	d := &destinoMemoria{}
	a := agenteDeTeste(c, d)
	if _, err := a.Responder(context.Background(), "c", "site", "sou o Carlos"); err != nil {
		t.Fatal(err)
	}
	if ev := d.tirar(); len(ev) != 0 {
		t.Fatalf("não devia registrar: %v", ev)
	}
	ultima := c.pedidos[1].Messages[len(c.pedidos[1].Messages)-1]
	if !ultima.OfUser.Content[0].OfToolResult.IsError.Value {
		t.Fatal("tool_result devia ser erro")
	}
}

func TestWhatsAppPreencheTelefone(t *testing.T) {
	c := &clienteFalso{respostas: []string{
		mensagem("tool_use", usoFerramenta("tu_1", "registrar_lead", `{"nome":"Carlos","nota":6,"resumo":"metalúrgica"}`)),
		mensagem("end_turn", textoBloco("Anotado!")),
	}}
	d := &destinoMemoria{}
	a := agenteDeTeste(c, d)
	if _, err := a.Responder(context.Background(), "whatsapp:5511988881212", "whatsapp", "pode, carlos"); err != nil {
		t.Fatal(err)
	}
	if ev := d.tirar(); len(ev) != 1 {
		t.Fatalf("devia registrar com o telefone do WhatsApp: %v", ev)
	}
}

func TestRecusaNaoEntraNoHistorico(t *testing.T) {
	c := &clienteFalso{respostas: []string{mensagem("refusal")}}
	a := agenteDeTeste(c, &destinoMemoria{})
	r, err := a.Responder(context.Background(), "r", "site", "...")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r, "chame alguém") {
		t.Fatalf("resposta = %q", r)
	}
	if n := len(a.conversas["r"].mensagens); n != 0 {
		t.Fatalf("histórico devia ficar vazio, tem %d", n)
	}
}

func TestRotaChat(t *testing.T) {
	c := &clienteFalso{respostas: []string{mensagem("end_turn", textoBloco("Olá!"))}}
	h := rotas(agenteDeTeste(c, &destinoMemoria{}), "https://radaptech.com.br")

	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"conversa_id":"abc","mensagem":"oi"}`))
	req.Header.Set("Origin", "https://radaptech.com.br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Olá!") {
		t.Fatalf("status %d corpo %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://radaptech.com.br" {
		t.Fatal("faltou CORS para a origem do site")
	}

	longa := strings.Repeat("a", maxCaracteresMensagem+1)
	req = httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"conversa_id":"abc","mensagem":"`+longa+`"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mensagem longa devia dar 400, deu %d", rec.Code)
	}
}

func TestLimitador(t *testing.T) {
	l := novoLimitador(2, time.Minute)
	if !l.permitir("1") || !l.permitir("1") || l.permitir("1") {
		t.Fatal("devia permitir 2 e barrar a 3ª")
	}
	if !l.permitir("2") {
		t.Fatal("outro IP tem a própria conta")
	}
}
