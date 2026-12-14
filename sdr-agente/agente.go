package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// ClienteMensagens é o pedaço do SDK que o agente usa. Nos testes entra um falso.
type ClienteMensagens interface {
	New(ctx context.Context, body anthropic.MessageNewParams, opts ...option.RequestOption) (*anthropic.Message, error)
}

// Lead é o que o SDR registra; vira uma linha da planilha no passo 4.
type Lead struct {
	ConversaID   string    `json:"conversa_id"`
	Canal        string    `json:"canal"`
	Nome         string    `json:"nome"`
	Cargo        string    `json:"cargo,omitempty"`
	Empresa      string    `json:"empresa,omitempty"`
	CNPJ         string    `json:"cnpj,omitempty"`
	Setor        string    `json:"setor,omitempty"`
	Telefone     string    `json:"telefone,omitempty"`
	Email        string    `json:"email,omitempty"`
	Funcionarios int       `json:"funcionarios,omitempty"`
	ControleHoje string    `json:"controle_hoje,omitempty"`
	DorPrincipal string    `json:"dor_principal,omitempty"`
	Nota         int       `json:"nota"`
	Plano        string    `json:"plano,omitempty"`
	ProximoPasso string    `json:"proximo_passo,omitempty"`
	Resumo       string    `json:"resumo"`
	RegistradoEm time.Time `json:"registrado_em"`
}

// Alerta é o aviso para um humano assumir (WhatsApp do Davi, no passo 4).
type Alerta struct {
	ConversaID string    `json:"conversa_id"`
	Canal      string    `json:"canal"`
	Motivo     string    `json:"motivo"`
	Resumo     string    `json:"resumo"`
	Em         time.Time `json:"em"`
}

// Destino recebe leads e alertas. Hoje grava em arquivo; no passo 4, planilha e WhatsApp.
type Destino interface {
	RegistrarLead(ctx context.Context, l Lead) error
	ChamarHumano(ctx context.Context, a Alerta) error
}

type conversa struct {
	mu        sync.Mutex
	canal     string
	mensagens []anthropic.MessageParam
	tocadaEm  time.Time
}

type Agente struct {
	cliente  ClienteMensagens
	modelo   string
	esforco  anthropic.OutputConfigEffort
	destino  Destino
	fuso     *time.Location
	agora    func() time.Time
	validade time.Duration

	mu        sync.Mutex
	conversas map[string]*conversa
}

func NovoAgente(cliente ClienteMensagens, modelo string, esforco string, destino Destino) *Agente {
	fuso, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		fuso = time.FixedZone("BRT", -3*3600)
	}
	return &Agente{
		cliente:   cliente,
		modelo:    modelo,
		esforco:   anthropic.OutputConfigEffort(esforco),
		destino:   destino,
		fuso:      fuso,
		agora:     time.Now,
		validade:  48 * time.Hour,
		conversas: map[string]*conversa{},
	}
}

const maxRodadasFerramenta = 5

var diasSemana = [...]string{"domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"}

// Responder recebe a mensagem do lead e devolve o que o SDR responde.
func (a *Agente) Responder(ctx context.Context, conversaID, canal, texto string) (string, error) {
	texto = strings.TrimSpace(texto)
	if conversaID == "" || texto == "" {
		return "", errors.New("conversa e mensagem são obrigatórias")
	}
	c := a.pegarConversa(conversaID, canal)
	c.mu.Lock()
	defer c.mu.Unlock()

	agora := a.agora().In(a.fuso)
	c.tocadaEm = agora
	// A hora vai na mensagem (e não no prompt de sistema) para o SDR saber o dia
	// ao marcar a demo sem quebrar o cache do prompt.
	cabecalho := fmt.Sprintf("[canal: %s | agora: %s, %s]\n", c.canal, diasSemana[agora.Weekday()], agora.Format("02/01/2006 15:04"))
	historico := append(c.mensagens, anthropic.NewUserMessage(anthropic.NewTextBlock(cabecalho+texto)))

	var resposta strings.Builder
	for rodada := 0; ; rodada++ {
		msg, err := a.cliente.New(ctx, a.parametros(historico))
		if err != nil {
			return "", fmt.Errorf("chamando o modelo: %w", err)
		}
		if msg.StopReason == anthropic.StopReasonRefusal {
			// Não guarda a rodada recusada no histórico; o lead pode reformular.
			return "Desculpe, não consigo ajudar com isso por aqui. Quer que eu chame alguém do time?", nil
		}
		historico = append(historico, msg.ToParam())

		var resultados []anthropic.ContentBlockParamUnion
		for _, bloco := range msg.Content {
			switch b := bloco.AsAny().(type) {
			case anthropic.TextBlock:
				if resposta.Len() > 0 {
					resposta.WriteString("\n\n")
				}
				resposta.WriteString(strings.TrimSpace(b.Text))
			case anthropic.ToolUseBlock:
				saida, ehErro := a.executarFerramenta(ctx, conversaID, c.canal, b)
				resultados = append(resultados, anthropic.NewToolResultBlock(b.ID, saida, ehErro))
			}
		}
		if msg.StopReason != anthropic.StopReasonToolUse || len(resultados) == 0 {
			break
		}
		historico = append(historico, anthropic.NewUserMessage(resultados...))
		if rodada >= maxRodadasFerramenta {
			break
		}
	}
	c.mensagens = historico
	return resposta.String(), nil
}

func (a *Agente) parametros(historico []anthropic.MessageParam) anthropic.MessageNewParams {
	p := anthropic.MessageNewParams{
		Model:     anthropic.Model(a.modelo),
		MaxTokens: 4096,
		System: []anthropic.TextBlockParam{{
			Text:         promptSistema,
			CacheControl: anthropic.NewCacheControlEphemeralParam(),
		}},
		Tools:    ferramentas,
		Messages: historico,
	}
	if a.esforco != "" {
		p.OutputConfig = anthropic.OutputConfigParam{Effort: a.esforco}
	}
	return p
}

func (a *Agente) pegarConversa(id, canal string) *conversa {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.conversas[id]; ok {
		return c
	}
	if canal == "" {
		canal = "site"
	}
	c := &conversa{canal: canal, tocadaEm: a.agora()}
	a.conversas[id] = c
	return c
}

// Limpar apaga conversas paradas há mais que a validade. Roda periodicamente.
func (a *Agente) Limpar() {
	limite := a.agora().Add(-a.validade)
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, c := range a.conversas {
		if c.mu.TryLock() {
			if c.tocadaEm.Before(limite) {
				delete(a.conversas, id)
			}
			c.mu.Unlock()
		}
	}
}

func (a *Agente) executarFerramenta(ctx context.Context, conversaID, canal string, b anthropic.ToolUseBlock) (string, bool) {
	bruto := []byte(b.JSON.Input.Raw())
	switch b.Name {
	case "registrar_lead":
		var l Lead
		if err := json.Unmarshal(bruto, &l); err != nil {
			return "entrada inválida: " + err.Error(), true
		}
		if l.Telefone == "" && canal == "whatsapp" {
			// No WhatsApp a conversa é identificada pelo número de quem escreveu.
			l.Telefone = strings.TrimPrefix(conversaID, "whatsapp:")
		}
		if strings.TrimSpace(l.Nome) == "" || (l.Telefone == "" && l.Email == "") {
			return "faltou o nome e pelo menos um contato (telefone ou e-mail)", true
		}
		l.ConversaID, l.Canal, l.RegistradoEm = conversaID, canal, a.agora()
		if err := a.destino.RegistrarLead(ctx, l); err != nil {
			return "não consegui registrar agora: " + err.Error(), true
		}
		return "lead registrado", false
	case "chamar_humano":
		var al Alerta
		if err := json.Unmarshal(bruto, &al); err != nil {
			return "entrada inválida: " + err.Error(), true
		}
		al.ConversaID, al.Canal, al.Em = conversaID, canal, a.agora()
		if err := a.destino.ChamarHumano(ctx, al); err != nil {
			return "não consegui avisar o time agora: " + err.Error(), true
		}
		return "time avisado", false
	}
	return "ferramenta desconhecida: " + b.Name, true
}

func texto(descricao string) map[string]any {
	return map[string]any{"type": "string", "description": descricao}
}

var ferramentas = []anthropic.ToolUnionParam{
	{OfTool: &anthropic.ToolParam{
		Name:        "registrar_lead",
		Description: anthropic.String("Registra ou atualiza o lead desta conversa na planilha do time comercial. Só use com o consentimento da pessoa."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"nome":          texto("Nome da pessoa"),
				"cargo":         texto("Cargo, ex.: técnico de segurança, RH, dono"),
				"empresa":       texto("Nome da empresa"),
				"cnpj":          texto("CNPJ, quando a pessoa pedir o teste grátis"),
				"setor":         texto("Setor, ex.: frigorífico, metalúrgica"),
				"telefone":      texto("Telefone com DDD"),
				"email":         texto("E-mail"),
				"funcionarios":  map[string]any{"type": "integer", "description": "Funcionários que recebem EPI"},
				"controle_hoje": texto("Como controlam hoje: papel, planilha, nenhum, outro sistema"),
				"dor_principal": texto("Maior problema citado"),
				"nota":          map[string]any{"type": "integer", "minimum": 0, "maximum": 10, "description": "Nota de qualificação de 0 a 10"},
				"plano":         texto("Plano indicado ou escolhido: Essencial, Profissional ou Empresa"),
				"proximo_passo": texto("Ex.: demo sugerida sex 18/12 10h, teste grátis, voltar a falar em janeiro"),
				"resumo":        texto("Resumo da conversa em 2 ou 3 frases"),
			},
			Required: []string{"nome", "nota", "resumo"},
		},
	}},
	{OfTool: &anthropic.ToolParam{
		Name:        "chamar_humano",
		Description: anthropic.String("Avisa o time da RadapTech no WhatsApp para assumir ou dar sequência a esta conversa."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"motivo": texto("Por que chamar: lead quente, pediu demo, pediu teste grátis, quer falar com alguém, pergunta fora do roteiro"),
				"resumo": texto("O que o time precisa saber para continuar, em 2 ou 3 frases"),
			},
			Required: []string{"motivo", "resumo"},
		},
	}},
}
