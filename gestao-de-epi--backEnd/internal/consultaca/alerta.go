package consultaca

// "Me avise quando este CA vencer": quem consulta um CA deixa o e-mail, confirma pelo link e recebe
// um aviso 30 dias antes do vencimento (ou quando um CA vencido volta a valer). Cada inscrição
// confirmada é também um contato que aceitou ouvir da RadapTech sobre o SGEPI.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/middleware"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/resend/resend-go/v2"
	"golang.org/x/time/rate"
)

// Remetente manda um e-mail HTML. Em produção é o Resend; nos testes, um falso.
type Remetente interface {
	Enviar(ctx context.Context, para, assunto, html string) error
}

// RemetenteResend usa a RESEND_API_KEY, a mesma do e-mail de recuperação de senha. Sem a chave
// (ambiente local), só registra no log.
type RemetenteResend struct{}

func (RemetenteResend) Enviar(ctx context.Context, para, assunto, html string) error {
	chave := os.Getenv("RESEND_API_KEY")
	if chave == "" {
		slog.WarnContext(ctx, "alerta de CA: RESEND_API_KEY vazia, e-mail não enviado", "para", para, "assunto", assunto)
		return nil
	}
	_, err := resend.NewClient(chave).Emails.SendWithContext(ctx, &resend.SendEmailRequest{
		From:    "Consulta de CA · SGEPI <contato@radaptech.com.br>",
		To:      []string{para},
		Subject: assunto,
		Html:    html,
	})
	return err
}

// Alertas é o pedaço do *repository.Queries que a inscrição usa
type Alertas interface {
	InscreverAlertaCa(ctx context.Context, arg repository.InscreverAlertaCaParams) (int64, error)
	ConfirmarAlertaCa(ctx context.Context, token string) (repository.ConfirmarAlertaCaRow, error)
	CancelarAlertaCa(ctx context.Context, token string) (repository.CancelarAlertaCaRow, error)
}

// Avisos é o que o cron usa para mandar os alertas que chegaram na hora
type Avisos interface {
	AlertasCaParaAvisar(ctx context.Context) ([]repository.AlertasCaParaAvisarRow, error)
	MarcarAlertaCaAvisado(ctx context.Context, id int64) error
}

const diasAntesDoAviso = 30

var tplAlerta = template.Must(template.New("").Funcs(funcoes).ParseFS(arquivos, "paginas/layout.html", "paginas/alerta.html"))

func registrarAlertas(r *gin.Engine, q Consultas, rem Remetente) {
	// inscrição manda e-mail: limite apertado por IP para ninguém usar o formulário como canhão
	r.POST("/alerta-ca", middleware.RateLimit(rate.Every(20*time.Second), 5), inscrever(q, rem))
	r.GET("/alerta-ca/confirmar", confirmar(q))
	r.GET("/alerta-ca/cancelar", cancelar(q))
}

func inscrever(q Consultas, rem Remetente) gin.HandlerFunc {
	return func(c *gin.Context) {
		// campo escondido: gente não preenche, robô preenche. Finge que deu certo.
		if c.PostForm("site") != "" {
			paginaAlerta(c, http.StatusOK, "Quase lá", "Enviamos um e-mail para confirmar o aviso.", "")
			return
		}
		numero := strings.TrimLeft(naoDigito.ReplaceAllString(c.PostForm("ca"), ""), "0")
		email := strings.ToLower(strings.TrimSpace(c.PostForm("email")))
		if numero == "" || !emailValido(email) || c.PostForm("aceite") == "" {
			paginaAlerta(c, http.StatusBadRequest, "Faltou alguma coisa",
				"Confira o e-mail e marque que aceita receber o aviso.", voltar(numero))
			return
		}

		ca, err := q.ConsultaCaPublica(c, numero)
		if errors.Is(err, pgx.ErrNoRows) {
			naoEncontrado(c, numero)
			return
		}
		if err != nil {
			erroInterno(c, err)
			return
		}
		tipo := "vencimento"
		if situacaoDoCA(ca.Situacao, ca.Dias).Classe == "erro" {
			tipo = "renovacao"
		}

		token, err := novoToken()
		if err != nil {
			erroInterno(c, err)
			return
		}
		if _, err := q.InscreverAlertaCa(c, repository.InscreverAlertaCaParams{
			Ca: ca.Ca, Email: email, Tipo: tipo, Token: token,
			Nome: limitar(c.PostForm("nome"), 120), Empresa: limitar(c.PostForm("empresa"), 160),
		}); err != nil {
			erroInterno(c, err)
			return
		}

		html, err := emailConfirmacao(ca.Ca, frase(ca.Equipamento), tipo, token)
		if err == nil {
			err = rem.Enviar(c, email, fmt.Sprintf("Confirme o aviso do CA %s", ca.Ca), html)
		}
		if err != nil {
			slog.ErrorContext(c, "alerta de CA: falha ao mandar a confirmação", "ca", ca.Ca, "err", err)
			paginaAlerta(c, http.StatusBadGateway, "Não conseguimos mandar o e-mail",
				"Tente de novo em alguns minutos.", voltar(ca.Ca))
			return
		}
		slog.InfoContext(c, "alerta de CA: inscrição", "ca", ca.Ca, "tipo", tipo)
		paginaAlerta(c, http.StatusOK, "Confira seu e-mail",
			fmt.Sprintf("Mandamos um link para %s. O aviso do CA %s só fica ativo depois que você clicar nele.", email, ca.Ca), voltar(ca.Ca))
	}
}

func confirmar(q Consultas) gin.HandlerFunc {
	return func(c *gin.Context) {
		a, err := q.ConfirmarAlertaCa(c, c.Query("t"))
		if errors.Is(err, pgx.ErrNoRows) {
			paginaAlerta(c, http.StatusNotFound, "Link inválido ou cancelado",
				"Se quiser o aviso, inscreva-se de novo na página do CA.", "/ca")
			return
		}
		if err != nil {
			erroInterno(c, err)
			return
		}
		msg := fmt.Sprintf("Vamos avisar %s %d dias antes de o CA %s vencer, ou se ele for cancelado ou suspenso.", a.Email, diasAntesDoAviso, a.Ca)
		if a.Tipo == "renovacao" {
			msg = fmt.Sprintf("Vamos avisar %s quando o CA %s voltar a valer.", a.Email, a.Ca)
		}
		paginaAlerta(c, http.StatusOK, "Aviso confirmado", msg, voltar(a.Ca))
	}
}

func cancelar(q Consultas) gin.HandlerFunc {
	return func(c *gin.Context) {
		a, err := q.CancelarAlertaCa(c, c.Query("t"))
		if errors.Is(err, pgx.ErrNoRows) {
			paginaAlerta(c, http.StatusNotFound, "Link inválido", "Não achamos esse aviso.", "/ca")
			return
		}
		if err != nil {
			erroInterno(c, err)
			return
		}
		paginaAlerta(c, http.StatusOK, "Aviso cancelado",
			fmt.Sprintf("Você não vai mais receber o aviso do CA %s.", a.Ca), voltar(a.Ca))
	}
}

func paginaAlerta(c *gin.Context, status int, titulo, mensagem, link string) {
	renderizar(c, status, tplAlerta, gin.H{
		"Titulo": titulo + " · Consulta de CA", "NoIndex": true, "Canonical": Base + "/ca",
		"Cabecalho": titulo, "Mensagem": mensagem, "Voltar": link,
	})
}

func voltar(ca string) string {
	if ca == "" {
		return "/ca"
	}
	return "/ca/" + ca
}

func emailValido(e string) bool {
	if len(e) > 254 || strings.ContainsAny(e, " <>") {
		return false
	}
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && strings.Contains(e[strings.LastIndex(e, "@"):], ".")
}

func limitar(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func novoToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// EnviarAlertas manda o aviso de cada inscrição confirmada cujo CA chegou na hora (roda no cron,
// logo depois de atualizar a base do MTE). Um e-mail que falha fica para a próxima rodada.
func EnviarAlertas(ctx context.Context, q Avisos, rem Remetente) (enviados int, err error) {
	pendentes, err := q.AlertasCaParaAvisar(ctx)
	if err != nil {
		return 0, err
	}
	for _, a := range pendentes {
		assunto, html, err := emailAviso(a)
		if err == nil {
			err = rem.Enviar(ctx, a.Email, assunto, html)
		}
		if err != nil {
			slog.ErrorContext(ctx, "alerta de CA: falha ao avisar", "id", a.ID, "ca", a.Ca, "err", err)
			continue
		}
		if err := q.MarcarAlertaCaAvisado(ctx, a.ID); err != nil {
			return enviados, err
		}
		enviados++
	}
	return enviados, nil
}

// --- e-mails ---

var tplEmail = template.Must(template.New("email").Parse(`<div style="background:#e7eaee;padding:32px 16px;font-family:Arial,Helvetica,sans-serif;color:#0b0d10">
<div style="max-width:520px;margin:0 auto;background:#fff;border:1px solid #d8d8d4;border-radius:8px;padding:28px">
<p style="margin:0 0 4px;font-size:12px;letter-spacing:1px;text-transform:uppercase;color:#5c5c57">Consulta de CA · SGEPI</p>
<h1 style="margin:0 0 16px;font-size:22px">{{.Titulo}}</h1>
{{range .Paragrafos}}<p style="font-size:15px;line-height:22px;margin:0 0 14px">{{.}}</p>{{end}}
{{with .Botao}}<p style="margin:20px 0"><a href="{{.Link}}" style="background:#1660f5;color:#fff;padding:12px 20px;border-radius:6px;text-decoration:none;font-weight:bold;display:inline-block">{{.Texto}}</a></p>{{end}}
{{with .SGEPI}}<div style="border-top:1px solid #e4e4e0;margin-top:24px;padding-top:16px">
<p style="font-size:14px;line-height:21px;margin:0 0 10px"><strong>Cansado de conferir CA um por um?</strong> O SGEPI avisa antes de qualquer CA dos seus EPIs vencer e bloqueia a entrega de EPI com CA vencido. Teste grátis por 14 dias.</p>
<p style="margin:0"><a href="{{.}}" style="color:#1660f5;font-weight:bold">Quero testar o SGEPI</a></p></div>{{end}}
<p style="font-size:12px;line-height:18px;color:#8a8a84;margin:24px 0 0">Você recebe este e-mail porque pediu o aviso do CA {{.CA}} em ca.radaptech.com.br. <a href="{{.Cancelar}}" style="color:#8a8a84">Cancelar o aviso</a>.</p>
</div></div>`))

type botaoEmail struct{ Texto, Link string }

type dadosEmail struct {
	Titulo, CA, Cancelar string
	SGEPI                string
	Paragrafos           []string
	Botao                *botaoEmail
}

func montarEmail(d dadosEmail) (string, error) {
	var b bytes.Buffer
	err := tplEmail.Execute(&b, d)
	return b.String(), err
}

func linkCancelar(token string) string { return Base + "/alerta-ca/cancelar?t=" + token }

func emailConfirmacao(ca, equipamento, tipo, token string) (string, error) {
	quando := fmt.Sprintf("%d dias antes de ele vencer, ou se for cancelado ou suspenso no Ministério do Trabalho", diasAntesDoAviso)
	if tipo == "renovacao" {
		quando = "quando ele voltar a valer"
	}
	return montarEmail(dadosEmail{
		Titulo: fmt.Sprintf("Confirme o aviso do CA %s", ca),
		CA:     ca, Cancelar: linkCancelar(token),
		Paragrafos: []string{
			fmt.Sprintf("Você pediu para ser avisado sobre o CA %s (%s). Vamos mandar um e-mail %s.", ca, strings.ToLower(equipamento), quando),
			"Para ativar, confirme no botão abaixo. Se não foi você, é só ignorar este e-mail.",
		},
		Botao: &botaoEmail{"Confirmar o aviso", Base + "/alerta-ca/confirmar?t=" + token},
	})
}

func emailAviso(a repository.AlertasCaParaAvisarRow) (assunto, html string, err error) {
	equipamento := strings.ToLower(frase(a.Equipamento))
	validade := a.Validade.Time.Format("02/01/2006")
	var titulo, texto string
	switch {
	case a.Tipo == "renovacao":
		titulo = fmt.Sprintf("O CA %s voltou a valer", a.Ca)
		texto = fmt.Sprintf("O CA %s (%s, %s) está válido de novo no Ministério do Trabalho, até %s.", a.Ca, equipamento, a.Fabricante, validade)
	case a.Situacao == "CANCELADO" || a.Situacao == "SUSPENSO":
		titulo = fmt.Sprintf("O CA %s foi %s", a.Ca, strings.ToLower(a.Situacao))
		texto = fmt.Sprintf("O CA %s (%s, %s) está %s no Ministério do Trabalho. EPI com esse CA não deve mais ser entregue ao trabalhador.", a.Ca, equipamento, a.Fabricante, strings.ToLower(a.Situacao))
	case a.Dias < 0:
		titulo = fmt.Sprintf("O CA %s venceu", a.Ca)
		texto = fmt.Sprintf("O CA %s (%s, %s) venceu em %s. EPI com CA vencido não deve ser entregue ao trabalhador.", a.Ca, equipamento, a.Fabricante, validade)
	default:
		titulo = fmt.Sprintf("O CA %s vence em %d dia%s", a.Ca, a.Dias, plural(a.Dias))
		texto = fmt.Sprintf("O CA %s (%s, %s) vence em %s. Vale conferir o estoque e programar a troca ou a compra de EPI com CA válido.", a.Ca, equipamento, a.Fabricante, validade)
	}
	html, err = montarEmail(dadosEmail{
		Titulo: titulo, CA: a.Ca, Cancelar: linkCancelar(a.Token),
		Paragrafos: []string{texto},
		Botao:      &botaoEmail{"Ver o CA " + a.Ca, Base + "/ca/" + a.Ca},
		SGEPI:      urlSGEPI + "&utm_campaign=alerta-ca-" + a.Ca,
	})
	return titulo, html, err
}
