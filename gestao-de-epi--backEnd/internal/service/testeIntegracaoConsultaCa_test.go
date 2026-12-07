package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/consultaca"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Consulta de CA pública: páginas em HTML para o Google, sem login, lendo a tabela global caepi.
func TestConsultaCaPublica(t *testing.T) {
	db := SetupTestDB(t)
	defer db.Close()
	// "hoje" em São Paulo, como a página calcula (CURRENT_DATE é UTC e vira o dia às 21h)
	_, err := db.Exec(context.Background(), `
		INSERT INTO caepi (ca, validade, situacao, fabricante, equipamento) VALUES
		('1001', (now() AT TIME ZONE 'America/Sao_Paulo')::date + 800, 'VÁLIDO', 'LUVAS ALFA LTDA', 'LUVA PARA PROTEÇÃO CONTRA AGENTES MECÂNICOS'),
		('1002', (now() AT TIME ZONE 'America/Sao_Paulo')::date + 30, 'VÁLIDO', 'LUVAS ALFA LTDA', 'LUVA PARA PROTEÇÃO CONTRA AGENTES QUÍMICOS'),
		('1003', (now() AT TIME ZONE 'America/Sao_Paulo')::date - 10, 'VÁLIDO', 'BOTAS BETA SA', 'BOTINA'),
		('1004', (now() AT TIME ZONE 'America/Sao_Paulo')::date + 100, 'CANCELADO', 'BOTAS BETA SA', 'CALÇADO'),
		('9', (now() AT TIME ZONE 'America/Sao_Paulo')::date + 100, 'VÁLIDO', 'OUTRA', 'CAPACETE')`)
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(consultaca.RedirecionarRaiz())
	consultaca.Registrar(r, repository.New(db))
	get := func(url string, host ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		if len(host) > 0 {
			req.Host = host[0]
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	t.Run("página do CA: dados, situação, canonical e outros CAs do fabricante", func(t *testing.T) {
		w := get("/ca/1001")
		require.Equal(t, http.StatusOK, w.Code)
		corpo := w.Body.String()
		for _, trecho := range []string{
			"<title>CA 1001: Luva para proteção contra agentes mecânicos · Válido</title>",
			`<link rel="canonical" href="https://ca.radaptech.com.br/ca/1001">`,
			"LUVAS ALFA LTDA", "Proteção dos membros superiores", "O CA vale por mais de 2 anos.",
			`href="/ca/1002"`, "utm_campaign=ca-1001",
			"Testar grátis por 14 dias", "https://wa.me/5534998972788?text=",
		} {
			require.Contains(t, corpo, trecho)
		}
		require.NotContains(t, corpo, "noindex")
		require.Contains(t, corpo, "Consulta de CA <span>· SGEPI</span>")

		w = get("/ca/favicon.png")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "image/png", w.Header().Get("Content-Type"))
		require.NotZero(t, w.Body.Len())
	})

	t.Run("vencido pela data, cancelado pelo MTE e perto de vencer", func(t *testing.T) {
		vencido := get("/ca/1003").Body.String()
		require.Contains(t, vencido, "O CA venceu há 10 dias.")
		require.Contains(t, vencido, "Esse EPI ainda está no estoque", "anúncio fala do CA vencido")
		require.NotContains(t, get("/ca/1001").Body.String(), "Esse EPI ainda está no estoque", "CA válido usa o anúncio geral")
		require.Contains(t, get("/ca/1004").Body.String(), "O CA está cancelado no Ministério do Trabalho.")
		require.Contains(t, get("/ca/1002").Body.String(), "O CA vence em 30 dias.")
	})

	t.Run("endereço único por CA e 404 de verdade para CA que não existe", func(t *testing.T) {
		for _, url := range []string{"/ca/01001", "/ca/CA-1001"} {
			w := get(url)
			require.Equal(t, http.StatusMovedPermanently, w.Code, url)
			require.Equal(t, "/ca/1001", w.Header().Get("Location"))
		}
		w := get("/ca/777")
		require.Equal(t, http.StatusNotFound, w.Code)
		require.Contains(t, w.Body.String(), "noindex")
	})

	t.Run("busca: número vai direto para a página, texto ignora acento e ordem das palavras", func(t *testing.T) {
		w := get("/ca?q=CA+1002")
		require.Equal(t, http.StatusFound, w.Code)
		require.Equal(t, "/ca/1002", w.Header().Get("Location"))

		corpo := get("/ca?q=Luvas+qu%C3%ADmica").Body.String() // plural, acento e gênero diferentes da base
		require.Contains(t, corpo, `href="/ca/1002"`)
		require.NotContains(t, corpo, `href="/ca/1001"`)
		require.Contains(t, corpo, "noindex", "página de busca não entra no Google")

		require.Contains(t, get("/ca?q=beta").Body.String(), `href="/ca/1003"`, "busca pelo fabricante")
		require.Equal(t, http.StatusOK, get("/ca?q=3m").Code, "3M é fabricante, não o CA 3")
		require.Equal(t, "/ca/1001", get("/ca?q=CA+1.001").Header().Get("Location"))
		require.Contains(t, get("/ca?q=lu").Body.String(), "pelo menos 3 letras")
		require.Contains(t, get("/ca?q=%25%25%25").Body.String(), "pelo menos 3 letras", "só %: nada de listar a base inteira")
	})

	t.Run("o que vem na busca sai escapado no HTML", func(t *testing.T) {
		corpo := get("/ca?q=%3Cscript%3Ealert(1)%3C/script%3E").Body.String()
		require.NotContains(t, corpo, "<script>alert(1)")
		require.Contains(t, corpo, "&lt;script&gt;")
	})

	t.Run("sitemap lista todos os CAs em ordem numérica", func(t *testing.T) {
		indice := get("/ca/sitemap.xml").Body.String()
		require.Contains(t, indice, "<loc>https://ca.radaptech.com.br/ca/sitemap-1.xml</loc>")
		require.NotContains(t, indice, "sitemap-2.xml")

		mapa := get("/ca/sitemap-1.xml").Body.String()
		require.Equal(t, 6, strings.Count(mapa, "<url>"), "a busca e os 5 CAs")
		require.Less(t, strings.Index(mapa, "/ca/9<"), strings.Index(mapa, "/ca/1001<"))
		require.Equal(t, http.StatusNotFound, get("/ca/sitemap-2.xml").Code)
	})

	t.Run("raiz de ca.radaptech.com.br leva para a consulta; a de uma empresa não", func(t *testing.T) {
		w := get("/", "ca.radaptech.com.br")
		require.Equal(t, http.StatusMovedPermanently, w.Code)
		require.Equal(t, "/ca", w.Header().Get("Location"))
		require.NotEqual(t, http.StatusMovedPermanently, get("/", "acme.radaptech.com.br").Code)
	})
}
