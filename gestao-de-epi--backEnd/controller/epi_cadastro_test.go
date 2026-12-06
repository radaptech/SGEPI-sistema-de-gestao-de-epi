package controller

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/model"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/middleware"
	"github.com/gin-gonic/gin"
)

// guarda o que o controller mandou salvar; os outros métodos da interface não são chamados
type epiServiceGravador struct {
	EpiService
	salvo model.EpiInserir
}

func (s *epiServiceGravador) Salvar(_ context.Context, m model.EpiInserir, _ int32) error {
	s.salvo = m
	return nil
}

// A vida útil se perdia na cópia do input e o EPI nunca entrava nas trocas periódicas.
func TestAdicionarEpiRepassaVidaUtil(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &epiServiceGravador{}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/cadastro-epi", strings.NewReader(`{
		"nome": "Luva", "fabricante": "3M", "ca": "12345", "descricao": "", "id_protecao": 6,
		"alerta_minimo": 5, "vida_util_dias": 60, "data_validade_ca": "31/12/2099", "id_tamanho": [1]
	}`))
	ctx.Set(middleware.TenantIDKey, int64(1))

	NewEpiController(svc).AdicionarEpi()(ctx)

	if svc.salvo.VidaUtilDias != 60 {
		t.Fatalf("vida útil salva = %d, quer 60", svc.salvo.VidaUtilDias)
	}
}
