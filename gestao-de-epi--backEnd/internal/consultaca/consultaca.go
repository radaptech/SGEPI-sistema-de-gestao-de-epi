// Package consultaca serve a consulta pública de CA (ca.radaptech.com.br/ca): uma página por
// Certificado de Aprovação da base do MTE (tabela caepi), em HTML pronto para o Google indexar,
// com chamada para o SGEPI. Não tem login nem tenant: a caepi é pública e global.
package consultaca

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/middleware"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"golang.org/x/time/rate"
)

// Endereço oficial das páginas: vai no <link rel="canonical"> e no sitemap. A mesma rota responde em
// qualquer subdomínio (o curinga *.radaptech.com.br cai todo na API), e o canonical diz ao Google qual vale.
const Base = "https://ca.radaptech.com.br"

// para onde a chamada leva quem chega pela consulta (com UTM para medir no analytics do site)
const urlSGEPI = "https://radaptech.com.br/sistema-epi?utm_source=consulta-ca&utm_medium=organico"

// botão de teste grátis: abre o WhatsApp de vendas já dizendo que veio da consulta de CA
var linkTeste = "https://wa.me/5534998972788?text=" + url.QueryEscape("Olá! Vi o SGEPI na consulta de CA e quero fazer o teste grátis de 14 dias. Pode liberar o acesso para a minha empresa?")

// limite do Google por arquivo de sitemap é 50 mil URLs
const porSitemap = 40000

//go:embed paginas/*.html paginas/estilo.css paginas/favicon.png
var arquivos embed.FS

var (
	tplCA       = template.Must(template.New("").Funcs(funcoes).ParseFS(arquivos, "paginas/layout.html", "paginas/ca.html"))
	tplBusca    = template.Must(template.New("").Funcs(funcoes).ParseFS(arquivos, "paginas/layout.html", "paginas/busca.html"))
	tplNaoAchou = template.Must(template.New("").Funcs(funcoes).ParseFS(arquivos, "paginas/layout.html", "paginas/nao-encontrado.html"))
	estilo, _   = arquivos.ReadFile("paginas/estilo.css")
	favicon, _  = arquivos.ReadFile("paginas/favicon.png") // símbolo da RadapTech, 96x96
	naoDigito   = regexp.MustCompile(`\D`)
)

var funcoes = template.FuncMap{
	"data":      func(t time.Time) string { return t.Format("02/01/2006") },
	"frase":     frase,
	"linkSGEPI": func(ca string) string { return urlSGEPI + "&utm_campaign=ca-" + url.QueryEscape(ca) },
	"linkTeste": func() string { return linkTeste },
}

// Consultas é o pedaço do *repository.Queries que a consulta usa
type Consultas interface {
	ConsultaCaPublica(ctx context.Context, ca string) (repository.ConsultaCaPublicaRow, error)
	CasDoMesmoFabricante(ctx context.Context, arg repository.CasDoMesmoFabricanteParams) ([]repository.CasDoMesmoFabricanteRow, error)
	BuscarCaPorTexto(ctx context.Context, palavras []string) ([]repository.BuscarCaPorTextoRow, error)
	ContarCaepi(ctx context.Context) (int64, error)
	ListarCasSitemap(ctx context.Context, arg repository.ListarCasSitemapParams) ([]string, error)
	Alertas
}

// Registrar põe as rotas no engine. A busca por texto tem rate limit (ILIKE na base inteira); as
// páginas de CA não, porque são busca por chave e o robô do Google passa por milhares delas.
// O Remetente manda os e-mails do "me avise quando este CA vencer" (ver alerta.go).
func Registrar(r *gin.Engine, q Consultas, rem Remetente) {
	r.GET("/ca/estilo.css", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "text/css; charset=utf-8", estilo)
	})
	r.GET("/ca/favicon.png", func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=604800")
		c.Data(http.StatusOK, "image/png", favicon)
	})
	r.GET("/ca", middleware.RateLimit(rate.Every(time.Second), 30), busca(q))
	r.GET("/ca/sitemap.xml", indiceSitemap(q))
	r.GET("/ca/:arquivo", pagina(q)) // /ca/12345 ou /ca/sitemap-1.xml (o gin não aceita os dois como rota)
	registrarAlertas(r, q, rem)
}

// RedirecionarRaiz leva ca.radaptech.com.br/ para /ca (sem isso, a raiz mostraria a tela de login do sistema)
func RedirecionarRaiz() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/" && strings.HasPrefix(c.Request.Host, "ca.") {
			c.Redirect(http.StatusMovedPermanently, "/ca")
			c.Abort()
		}
	}
}

func busca(q Consultas) gin.HandlerFunc {
	return func(c *gin.Context) {
		termo := strings.TrimSpace(c.Query("q"))
		// número de CA ("34105", "CA 34.105", "ca-34105"): vai direto para a página dele
		if numero := numeroDoCA(termo); numero != "" {
			c.Redirect(http.StatusFound, "/ca/"+numero)
			return
		}

		dados := gin.H{"Termo": termo, "Canonical": Base + "/ca", "NoIndex": termo != ""}
		if termo == "" {
			dados["Titulo"] = "Consulta de CA de EPI: validade e situação do Certificado de Aprovação"
			dados["Descricao"] = "Consulte grátis o CA de qualquer EPI: validade, situação no Ministério do Trabalho, fabricante e equipamento. Base oficial do MTE."
		} else {
			if p := palavras(termo); utf8.RuneCountInString(strings.Join(p, "")) < 3 {
				dados["Aviso"] = "Digite pelo menos 3 letras ou o número do CA."
			} else {
				itens, err := q.BuscarCaPorTexto(c, p)
				if err != nil {
					erroInterno(c, err)
					return
				}
				dados["Resultados"] = itens
			}
			dados["Titulo"] = fmt.Sprintf("Busca por “%s” · Consulta de CA", termo)
			dados["Descricao"] = "Resultado da busca na base de CAs do Ministério do Trabalho."
		}
		renderizar(c, http.StatusOK, tplBusca, dados)
	}
}

func pagina(q Consultas) gin.HandlerFunc {
	return func(c *gin.Context) {
		arquivo := c.Param("arquivo")
		if n, ok := strings.CutPrefix(arquivo, "sitemap-"); ok {
			sitemap(c, q, strings.TrimSuffix(n, ".xml"))
			return
		}

		numero := strings.TrimLeft(naoDigito.ReplaceAllString(arquivo, ""), "0")
		if numero == "" {
			naoEncontrado(c, arquivo)
			return
		}
		// endereço único por CA: /ca/012345 e /ca/CA-12345 viram /ca/12345
		if numero != arquivo {
			c.Redirect(http.StatusMovedPermanently, "/ca/"+numero)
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
		outros, err := q.CasDoMesmoFabricante(c, repository.CasDoMesmoFabricanteParams{Fabricante: ca.Fabricante, Ca: ca.Ca})
		if err != nil {
			erroInterno(c, err)
			return
		}

		situacao := situacaoDoCA(ca.Situacao, ca.Dias)
		equipamento := frase(ca.Equipamento)
		c.Header("Cache-Control", "public, max-age=3600")
		renderizar(c, http.StatusOK, tplCA, gin.H{
			"Titulo":    fmt.Sprintf("CA %s: %s · %s", ca.Ca, equipamento, situacao.Rotulo),
			"Descricao": fmt.Sprintf("CA %s (%s), fabricante %s: %s, validade %s. Consulta na base oficial do Ministério do Trabalho.", ca.Ca, strings.ToLower(equipamento), ca.Fabricante, strings.ToLower(situacao.Rotulo), ca.Validade.Time.Format("02/01/2006")),
			"Canonical": Base + "/ca/" + ca.Ca,
			"CA":        ca,
			"Situacao":  situacao,
			"Outros":    outros,
			"Renovacao": situacao.Classe == "erro",
			"DiasAviso": diasAntesDoAviso,
		})
	}
}

// Situacao é o que a página mostra: CANCELADO e SUSPENSO valem como o MTE diz; fora isso, manda a
// data (a situação da base pode estar desatualizada, igual à regra que bloqueia a entrega no sistema).
type Situacao struct {
	Rotulo string
	Classe string // ok, atencao, erro: cor do selo
	Texto  string
}

func situacaoDoCA(situacaoMTE string, dias int32) Situacao {
	switch {
	case situacaoMTE == "CANCELADO" || situacaoMTE == "SUSPENSO":
		r := strings.ToUpper(situacaoMTE[:1]) + strings.ToLower(situacaoMTE[1:])
		return Situacao{r, "erro", fmt.Sprintf("O CA está %s no Ministério do Trabalho. EPI com CA %s não deve ser entregue ao trabalhador.", strings.ToLower(situacaoMTE), strings.ToLower(situacaoMTE))}
	case dias < 0:
		return Situacao{"Vencido", "erro", fmt.Sprintf("O CA venceu há %s. EPI com CA vencido não deve ser entregue ao trabalhador.", duracao(-dias))}
	case dias == 0:
		return Situacao{"Vence hoje", "atencao", "O CA vence hoje."}
	case dias <= 90:
		return Situacao{"Válido", "atencao", fmt.Sprintf("O CA vence em %d dia%s.", dias, plural(dias))}
	default:
		return Situacao{"Válido", "ok", fmt.Sprintf("O CA vale por %s.", duracao(dias))}
	}
}

func plural(n int32) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// frase: "LUVA PARA PROTEÇÃO" → "Luva para proteção" (a base do MTE é toda em maiúsculas)
func frase(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

var semAcento = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c")

var soNumero = regexp.MustCompile(`^(ca)?[\s.:º°nº-]*([\d.\s]+)$`)

// numeroDoCA: o número quando o termo é só um CA ("3m" não é: é o fabricante 3M)
func numeroDoCA(termo string) string {
	m := soNumero.FindStringSubmatch(strings.ToLower(strings.TrimSpace(termo)))
	if m == nil {
		return ""
	}
	return strings.TrimLeft(naoDigito.ReplaceAllString(m[2], ""), "0")
}

// palavras: "Luvas  Químicas" → ["luv", "quimic"], no formato que a query compara (minúscula, sem
// acento). Palavra longa perde o "s" e a vogal do fim, para "química" achar "QUÍMICOS".
// % e _ saem para não virarem curinga do LIKE; no máximo 6 palavras.
// ponytail: radical ingênuo e LIKE em 42 mil linhas (~200 ms); se pesar, busca textual do Postgres
// (to_tsvector 'portuguese') com índice.
func palavras(termo string) []string {
	limpo := strings.NewReplacer("%", " ", "_", " ").Replace(semAcento.Replace(strings.ToLower(termo)))
	p := strings.Fields(limpo)
	if len(p) > 6 {
		p = p[:6]
	}
	for i, w := range p {
		if len(w) > 4 {
			w = strings.TrimSuffix(w, "s")
			w = strings.TrimRight(w, "aeo")
		}
		p[i] = w
	}
	return p
}

// duracao: "45 dias", "mais de 2 anos"
func duracao(dias int32) string {
	if dias >= 365 {
		anos := dias / 365
		return fmt.Sprintf("mais de %d ano%s", anos, plural(anos))
	}
	return fmt.Sprintf("%d dia%s", dias, plural(dias))
}

func naoEncontrado(c *gin.Context, numero string) {
	renderizar(c, http.StatusNotFound, tplNaoAchou, gin.H{
		"Titulo": "CA não encontrado · Consulta de CA", "NoIndex": true, "Numero": numero, "Canonical": Base + "/ca",
	})
}

func indiceSitemap(q Consultas) gin.HandlerFunc {
	return func(c *gin.Context) {
		total, err := q.ContarCaepi(c)
		if err != nil {
			erroInterno(c, err)
			return
		}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		for i := int64(1); (i-1)*porSitemap < max(total, 1); i++ {
			fmt.Fprintf(&b, "<sitemap><loc>%s/ca/sitemap-%d.xml</loc></sitemap>\n", Base, i)
		}
		b.WriteString("</sitemapindex>\n")
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(b.String()))
	}
}

func sitemap(c *gin.Context, q Consultas, numero string) {
	n, err := strconv.Atoi(numero)
	if err != nil || n < 1 {
		c.Status(http.StatusNotFound)
		return
	}
	cas, err := q.ListarCasSitemap(c, repository.ListarCasSitemapParams{Limite: porSitemap, Pular: int32((n - 1) * porSitemap)})
	if err != nil {
		erroInterno(c, err)
		return
	}
	if len(cas) == 0 {
		c.Status(http.StatusNotFound)
		return
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	if n == 1 {
		fmt.Fprintf(&b, "<url><loc>%s/ca</loc></url>\n", Base)
	}
	for _, ca := range cas { // só dígitos: nada para escapar no XML
		fmt.Fprintf(&b, "<url><loc>%s/ca/%s</loc></url>\n", Base, ca)
	}
	b.WriteString("</urlset>\n")
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(b.String()))
}

func renderizar(c *gin.Context, status int, tpl *template.Template, dados gin.H) {
	c.Status(status)
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := tpl.ExecuteTemplate(c.Writer, "layout", dados); err != nil {
		slog.ErrorContext(c, "consulta de CA: erro ao montar a página", "err", err)
	}
}

func erroInterno(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Data(http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Erro ao consultar o CA. Tente de novo em instantes."))
}
