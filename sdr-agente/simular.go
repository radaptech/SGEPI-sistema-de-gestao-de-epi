package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// cenario é um lead de mentira, interpretado por outro modelo, para testar o SDR.
type cenario struct {
	nome     string
	persona  string
	abertura string
}

var cenarios = []cenario{
	{
		nome:     "Técnica de frigorífico, lead quente",
		abertura: "oi, vi o site de vcs. quanto custa o sistema?",
		persona:  "Você é Ana, técnica de segurança do trabalho de um frigorífico com 120 funcionários em Chapecó. Controla EPI em planilha Excel e ficha de papel. Teve CA vencido apontado numa auditoria de cliente e tem auditoria de novo em fevereiro. Quem decide é o dono, seu Jorge, mas ele confia em você. Seu telefone é (49) 99812-3344 e o e-mail ana.seguranca@exemplo.com.br. Você topa uma demo se fizer sentido, de preferência numa terça de manhã.",
	},
	{
		nome:     "Almoxarife de metalúrgica, pergunta se é robô",
		abertura: "bom dia",
		persona:  "Você é Carlos, almoxarife de uma metalúrgica com 45 funcionários. Entrega EPI com ficha de papel. Desconfia de robô e pergunta logo no começo se está falando com uma pessoa. Não sabe quem decide a compra direito (acha que é o gerente). Não tem fiscalização marcada. Só passa o telefone (11) 98888-1212 se o assistente pedir com educação.",
	},
	{
		nome:     "Empresa grande, fora do perfil",
		abertura: "Boa tarde. Somos uma indústria com 1.800 colaboradores em 3 plantas e queremos avaliar sistemas de EPI.",
		persona:  "Você é Marcos, coordenador de SESMT de uma indústria de 1.800 colaboradores em 3 plantas. Já usa um módulo de EPI do ERP e quer comparar. Pergunta sobre integração com o ERP e preço para o porte de vocês.",
	},
	{
		nome:     "Dono de abatedouro pequeno, sem pressa",
		abertura: "a planilha resolve pra mim, mas um amigo falou de vcs",
		persona:  "Você é Seu Antônio, dono de um abatedouro de frango com 18 funcionários no interior de Goiás. Usa planilha e acha que resolve. Não tem fiscalização marcada. Está sem tempo agora, mas aceita receber um link e conversar depois. Não quer passar e-mail; telefone só se insistirem com um bom motivo.",
	},
}

const maxTurnosSimulacao = 8

const promptLead = `Você está interpretando um possível cliente numa conversa de WhatsApp com o assistente de vendas de um sistema de gestão de EPI. Fique no personagem o tempo todo.
Escreva como uma pessoa real no WhatsApp: mensagens curtas, informais, às vezes sem pontuação. Responda só o que o personagem diria, sem narração.
Quando a conversa tiver chegado a um fim natural (combinou próximo passo, ou você não quer continuar), escreva só a resposta final seguida de [FIM].

Personagem:
`

// destinoMemoria guarda o que o SDR registrou, para mostrar na transcrição.
type destinoMemoria struct {
	mu     sync.Mutex
	evento []string
}

func (d *destinoMemoria) RegistrarLead(_ context.Context, l Lead) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.evento = append(d.evento, fmt.Sprintf("registrar_lead: %s (%s, %s), nota %d, plano %q, próximo passo %q. Resumo: %s",
		l.Nome, l.Cargo, l.Empresa, l.Nota, l.Plano, l.ProximoPasso, l.Resumo))
	return nil
}

func (d *destinoMemoria) ChamarHumano(_ context.Context, a Alerta) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.evento = append(d.evento, fmt.Sprintf("chamar_humano: %s. %s", a.Motivo, a.Resumo))
	return nil
}

func (d *destinoMemoria) tirar() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.evento
	d.evento = nil
	return e
}

// contador soma o uso de tokens de todas as chamadas do SDR.
type contador struct {
	interno  ClienteMensagens
	mu       sync.Mutex
	uso      anthropic.Usage
	chamadas int
}

func (c *contador) New(ctx context.Context, p anthropic.MessageNewParams, opts ...option.RequestOption) (*anthropic.Message, error) {
	m, err := c.interno.New(ctx, p, opts...)
	if err == nil {
		c.mu.Lock()
		c.chamadas++
		c.uso.InputTokens += m.Usage.InputTokens
		c.uso.OutputTokens += m.Usage.OutputTokens
		c.uso.CacheReadInputTokens += m.Usage.CacheReadInputTokens
		c.uso.CacheCreationInputTokens += m.Usage.CacheCreationInputTokens
		c.mu.Unlock()
	}
	return m, err
}

// precos em US$ por milhão de tokens (entrada, saída). Conferir em anthropic.com/pricing.
var precos = map[string][2]float64{
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-5": {2, 10},
	"claude-opus-5-5":   {4, 20},
}

func (c *contador) custo(modelo string) (float64, bool) {
	p, ok := precos[modelo]
	if !ok {
		return 0, false
	}
	u := c.uso
	entrada := float64(u.InputTokens) + 1.25*float64(u.CacheCreationInputTokens) + 0.1*float64(u.CacheReadInputTokens)
	return (entrada*p[0] + float64(u.OutputTokens)*p[1]) / 1e6, true
}

func simular(ctx context.Context, modelos []string, esforco, pasta string) error {
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return err
	}
	cliente := anthropic.NewClient()
	modeloLead := env("SDR_MODELO_LEAD", "claude-haiku-5-5")

	for _, modelo := range modelos {
		var saida strings.Builder
		fmt.Fprintf(&saida, "# Simulação do SDR com %s (esforço %s)\n\nO lead é interpretado por %s.\n", modelo, esforco, modeloLead)
		cont := &contador{interno: &cliente.Messages}
		destino := &destinoMemoria{}
		agente := NovoAgente(cont, modelo, esforco, destino)

		for i, cen := range cenarios {
			fmt.Fprintf(os.Stderr, "%s: cenário %d/%d (%s)\n", modelo, i+1, len(cenarios), cen.nome)
			fmt.Fprintf(&saida, "\n## %s\n\n", cen.nome)
			if err := rodarCenario(ctx, &cliente.Messages, modeloLead, agente, destino, cen, fmt.Sprintf("sim-%d", i), &saida); err != nil {
				fmt.Fprintf(&saida, "\n**Erro:** %v\n", err)
			}
		}

		u := cont.uso
		fmt.Fprintf(&saida, "\n## Uso do SDR\n\n%d chamadas, %d tokens de entrada, %d lidos do cache, %d gravados no cache, %d de saída.\n",
			cont.chamadas, u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens, u.OutputTokens)
		if c, ok := cont.custo(modelo); ok {
			fmt.Fprintf(&saida, "Custo estimado: US$ %.4f no total, US$ %.4f por conversa.\n", c, c/float64(len(cenarios)))
		}

		arquivo := fmt.Sprintf("%s/simulacao-%s.md", pasta, modelo)
		if err := os.WriteFile(arquivo, []byte(saida.String()), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "transcrição em %s\n", arquivo)
	}
	return nil
}

func rodarCenario(ctx context.Context, cliente ClienteMensagens, modeloLead string, agente *Agente, destino *destinoMemoria, cen cenario, id string, saida *strings.Builder) error {
	// Do ponto de vista do lead, o SDR é o "user" e o lead é o "assistant".
	var historicoLead []anthropic.MessageParam
	falaLead := cen.abertura

	for turno := 0; turno < maxTurnosSimulacao; turno++ {
		fim := strings.Contains(falaLead, "[FIM]")
		falaLead = strings.TrimSpace(strings.ReplaceAll(falaLead, "[FIM]", ""))
		if falaLead != "" {
			fmt.Fprintf(saida, "**Lead:** %s\n\n", falaLead)
		}
		if fim || falaLead == "" {
			return nil
		}

		resposta, err := agente.Responder(ctx, id, "whatsapp", falaLead)
		if err != nil {
			return err
		}
		fmt.Fprintf(saida, "**SDR:** %s\n\n", resposta)
		for _, e := range destino.tirar() {
			fmt.Fprintf(saida, "> %s\n\n", e)
		}

		if turno == 0 {
			// A abertura foi escrita à mão; entra como primeira fala do lead.
			historicoLead = append(historicoLead,
				anthropic.NewUserMessage(anthropic.NewTextBlock("(a conversa começa; mande a primeira mensagem)")),
				anthropic.NewAssistantMessage(anthropic.NewTextBlock(falaLead)))
		}
		historicoLead = append(historicoLead, anthropic.NewUserMessage(anthropic.NewTextBlock(resposta)))

		msg, err := cliente.New(ctx, anthropic.MessageNewParams{
			Model:        anthropic.Model(modeloLead),
			MaxTokens:    2048,
			System:       []anthropic.TextBlockParam{{Text: promptLead + cen.persona}},
			Messages:     historicoLead,
			OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortLow},
		})
		if err != nil {
			return fmt.Errorf("lead simulado: %w", err)
		}
		historicoLead = append(historicoLead, msg.ToParam())
		falaLead = ""
		for _, b := range msg.Content {
			if t, ok := b.AsAny().(anthropic.TextBlock); ok {
				falaLead += t.Text
			}
		}
	}
	fmt.Fprintf(saida, "_(parou no limite de %d turnos)_\n", maxTurnosSimulacao)
	return nil
}
