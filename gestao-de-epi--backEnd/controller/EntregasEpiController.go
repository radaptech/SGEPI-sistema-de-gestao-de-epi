package controller

import (
	"context"
	"encoding/json"

	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/helper"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/model"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/service"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/middleware"
	"github.com/gin-gonic/gin"
)

type EntregasService interface {
	Salvar(ctx context.Context, model model.EntregaParaInserir, tenantid int32, token string) error
	ListaEntregas(ctx context.Context, f service.FiltroEntregas, tenantId int32) (service.EntregaPaginada, error)
	CancelarEntrega(ctx context.Context, tenantId, id, iduser int) error
	GerarDadosPdfService(ctx context.Context, matricula string, idEntrega, tenantId int32) (helper.DadosPdf, error)
	TokenEntrega(ctx context.Context, tenantId, idFuncionario int32) (string, error)
	ListarTrocasPendentes(ctx context.Context, tenantId, unidade int32, dias int) ([]model.TrocaPendenteDto, error)
	ListarFaltasKit(ctx context.Context, tenantId, unidade int32) ([]model.FaltaKitDto, error)
	DashboardResumo(ctx context.Context, tenantId, unidade int32) (json.RawMessage, error)
	DashboardIndicadores(ctx context.Context, tenantId, unidade int32, meses int) (json.RawMessage, error)
}

type EntregaController struct {
	Service EntregasService
}

func NewEntregaController(service EntregasService) *EntregaController {

	return &EntregaController{
		Service: service,
	}
}

// Adicionar godoc
// @Summary      Registrar entrega de EPI
// @Description  Registra uma nova entrega de EPI com assinatura digital e auditoria
// @Tags         Entregas
// @Accept       json
// @Produce      json
// @Param        entrega body model.EntregaParaInserir true "Dados da entrega"
// @Success      200  {object}  map[string]string "Entrega cadastrada"
// @Failure      400  {object}  helper.HTTPError "Dados inválidos"
// @Failure      422  {object}  helper.HTTPError "Erro de validação (Estoque, Funcionário)"
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /entregas [post]
// @Security     BearerAuth
func (e *EntregaController) Adicionar() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var input model.EntregaParaInserir

		if err := ctx.ShouldBindJSON(&input); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"error":    "dados invalidos",
				"detalhes": err.Error(),
			})
			return
		}

		tenantId64, ok := middleware.TenantID(ctx)
		tenantId := int32(tenantId64)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno de tenant"})
			return
		}

		userId, ok := middleware.UserID(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{
				"erro": "erro ao setar usuario",
			})
			return
		}

		// 1. Gera o Token de Auditoria
		token, errToken := e.Service.TokenEntrega(ctx, tenantId, input.ID_funcionario)
		if errToken != nil {
			responderErro(ctx, errToken, "erro ao gerar token de auditoria")
			return
		}

		// 2. Faz o Upload da Assinatura para o Bucket
		urlAssinatura, errA := helper.UploadAssinaturaSupabase(input.Assinatura_Digital, token, "entregas")
		if errA != nil {
			responderErro(ctx, errA, "falha ao salvar assinatura digital")
			return
		}

		// 3. Atualiza o input com a URL do bucket antes de mandar para o Service
		input.Assinatura_Digital = urlAssinatura
		input.Id_user = int32(userId)

		// 4. Salva no Banco de Dados (Transação)
		err := e.Service.Salvar(ctx, input, tenantId, token)
		if err != nil {
			// Tratamento de erros específicos
			if errors.Is(err, helper.ErrNaoEncontrado) {
				ctx.JSON(http.StatusUnprocessableEntity, gin.H{"error": "funcionario ou registro não encontrado"})
				return
			}
			if errors.Is(err, helper.ErrCaVencido) {
				ctx.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			if errors.Is(err, helper.ErrUnidadeSemAcesso) {
				ctx.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
				return
			}
			if errors.Is(err, helper.ErrUnidadeInvalida) {
				ctx.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			if strings.Contains(err.Error(), "estoque insuficiente") {
				ctx.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
				return
			}
			responderErro(ctx, err, "erro ao salvar entrega")
			return
		}

		ctx.JSON(http.StatusOK, gin.H{
			"mensagem": "entrega cadastrada com sucesso",
		})
	}
}

// ListarEntregas godoc
// @Summary      Listar entregas
// @Description  Retorna uma lista paginada de entregas de EPIs
// @Tags         Entregas
// @Produce      json
// @Param        pagina     query    int     false  "Página"
// @Param        quantidade query    int     false  "Quantidade por página (máx. 100)"
// @Param        busca      query    string  false  "Funcionário (nome/matrícula), código de validação ou nome do EPI"
// @Param        dataInicio query    string  false  "DD/MM/YYYY"
// @Param        dataFim    query    string  false  "DD/MM/YYYY"
// @Success      200  {object}  service.EntregaPaginada
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /entregas [get]
// @Security     BearerAuth
func (e *EntregaController) ListarEntregas() gin.HandlerFunc {

	return func(ctx *gin.Context) {

		filtro := service.FiltroEntregas{IdUnidade: unidadeEscolhida(ctx)}

		if err := ctx.ShouldBindQuery(&filtro); err != nil {

			ctx.JSON(http.StatusBadRequest, gin.H{

				"error":    "parametros de busca invalidos",
				"detalhes": err.Error(),
			})
			return
		}

		tenantId64, ok := middleware.TenantID(ctx)
		tenantId := int32(tenantId64)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{
				"error": "erro ao receber tenantId",
			})
			return
		}

		entregas, err := e.Service.ListaEntregas(ctx.Request.Context(), filtro, tenantId)
		if err != nil {

			responderErro(ctx, err, "erro ao realizar buscar das entregas de epi")
			return
		}

		ctx.JSON(http.StatusOK, entregas)
	}
}

// CancelarEntrega godoc
// @Summary      Cancelar entrega
// @Description  Cancela uma entrega de EPI pelo ID
// @Tags         Entregas
// @Param        id   path      int  true  "ID da entrega"
// @Success      204  "Sem conteúdo"
// @Failure      400  {object}  helper.HTTPError "ID inválido"
// @Failure      404  {object}  helper.HTTPError "Entrega não encontrada"
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /entregas/{id} [delete]
// @Security     BearerAu
func (e *EntregaController) CancelarEntrega() gin.HandlerFunc {

	return func(ctx *gin.Context) {

		idString := ctx.Param("id")
		id, err := strconv.Atoi(idString)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"error": "id deve ser um numero",
			})
			return
		}

		tenantId64, ok := middleware.TenantID(ctx)
		tenantId := int32(tenantId64)
		if !ok {
			ctx.JSON(500, gin.H{"error": "Erro interno de tenant"})
			return
		}

		idUser, existe := middleware.UserID(ctx)
		if !existe {
			ctx.JSON(http.StatusUnauthorized, gin.H{

				"error": "Token inválido ou sem id",
			})

			return
		}

		err = e.Service.CancelarEntrega(ctx, int(tenantId), id, int(idUser))
		if err != nil {

			if errors.Is(err, helper.ErrNaoEncontrado) {

				ctx.JSON(http.StatusNotFound, gin.H{

					"error":    "entrega não encontrada",
					"detalhes": err.Error(),
				})
				return
			}

			responderErro(ctx, err, "erro interno do servidor")
			return
		}

		ctx.Status(http.StatusNoContent)
	}
}

// GerarFichaEpiPDF godoc
// @Summary      Gerar ficha de entrega PDF
// @Description  Gera e faz o download da ficha de entrega em formato PDF
// @Tags         Entregas
// @Param        id   path      int    true  "ID da entrega"
// @Param        matricula path string true  "Matrícula do funcionário"
// @Produce      application/pdf
// @Success      200  {file}    binary
// @Failure      400  {object}  helper.HTTPError "ID inválido"
// @Failure      422  {object}  helper.HTTPError "Dados não encontrados"
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /entregas/pdf/{id}/{matricula} [get]
// @Security     BearerAuth
func (e *EntregaController) GerarFichaEpiPDF() gin.HandlerFunc {
	return func(ctx *gin.Context) {

		matriculaBruta := ctx.Param("matricula")
		// Remove todos os zeros à esquerda
		matricula := strings.TrimLeft(matriculaBruta, "0")

		idEntregaStr := ctx.Param("id")
		idEntrega, err := strconv.Atoi(idEntregaStr)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "id da entrega inválido"})
			return
		}
		// Prevenção de segurança: se a matrícula era literalmente "0" ou "00", ela não ficará vazia
		if matricula == "" {
			matricula = "0"
		}
		tenantId64, ok := middleware.TenantID(ctx)
		tenantId := int32(tenantId64)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{
				"error": "erro interno de tenant",
			})
			return
		}

		responsavel := ctx.GetString("user_nome") //pegando o responsavel logado no sistema

		auditoria := helper.Auditoria{
			DadosServidor: time.Now().Format("02/01/2006 às 15:04:05"),
			Ip:            ctx.ClientIP(),
		}

		entregaDadosPdf, err := e.Service.GerarDadosPdfService(ctx.Request.Context(), matricula, int32(idEntrega), tenantId)
		if err != nil {

			ctx.JSON(http.StatusUnprocessableEntity, gin.H{
				"error":    "dados nao encontrados",
				"detalhes": err.Error(),
			})
			return

		}

		documento, err := helper.CreatePdf(entregaDadosPdf, auditoria, responsavel)
		if err != nil {

			responderErro(ctx, err, "erro interno do servidor")
			return

		}

		// Baixa o arquivo direto no navegador
		ctx.Header("Content-Disposition", "attachment; filename=Ficha_EPI_"+matricula+".pdf")
		ctx.Data(http.StatusOK, "application/pdf", documento.GetBytes()) // Extrai os bytes limpos!
	}
}

// ListarTrocasPendentes godoc
// @Summary      Trocas periódicas pendentes
// @Description  EPIs em posse dos funcionários cuja vida útil já venceu ou vence nos próximos `dias` dias (padrão 30)
// @Tags         Entregas
// @Produce      json
// @Param        dias  query    int  false  "Janela em dias a partir de hoje (0 a 365)"
// @Success      200  {array}   model.TrocaPendenteDto
// @Failure      400  {object}  helper.HTTPError "Parâmetro inválido"
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /trocas-pendentes [get]
// @Security     BearerAuth
func (e *EntregaController) ListarTrocasPendentes() gin.HandlerFunc {

	return func(ctx *gin.Context) {

		tenantId64, ok := middleware.TenantID(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno de tenant"})
			return
		}

		dias, err := strconv.Atoi(ctx.DefaultQuery("dias", "30"))
		if err != nil || dias < 0 || dias > 365 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "parâmetro dias deve ser um número entre 0 e 365"})
			return
		}

		trocas, err := e.Service.ListarTrocasPendentes(ctx, int32(tenantId64), unidadeEscolhida(ctx), dias)
		if err != nil {
			responderErro(ctx, err, "erro ao listar trocas pendentes")
			return
		}

		ctx.JSON(http.StatusOK, trocas)
	}
}

// ListarFaltasKit godoc
// @Summary      Funcionários sem o EPI do kit
// @Description  Funcionários ativos com menos EPI em posse (entregue − devolvido) do que o kit da função exige
// @Tags         Entregas
// @Produce      json
// @Success      200  {array}   model.FaltaKitDto
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /faltas-kit [get]
// @Security     BearerAuth
func (e *EntregaController) ListarFaltasKit() gin.HandlerFunc {

	return func(ctx *gin.Context) {

		tenantId64, ok := middleware.TenantID(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno de tenant"})
			return
		}

		faltas, err := e.Service.ListarFaltasKit(ctx, int32(tenantId64), unidadeEscolhida(ctx))
		if err != nil {
			responderErro(ctx, err, "erro ao listar faltas do kit")
			return
		}

		ctx.JSON(http.StatusOK, faltas)
	}
}

// DashboardResumo godoc
// @Summary      Números da aba Pendências do dashboard
// @Description  Entregas no mês, devoluções de hoje, lotes, estoque por EPI e tamanho (saldo e valor) e estoque baixo por unidade, somados no banco
// @Tags         Dashboard
// @Produce      json
// @Param        id_unidade  query  int  false  "Só esta unidade (sem ela, todas)"
// @Success      200  {object}  object
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /dashboard-resumo [get]
// @Security     BearerAuth
func (e *EntregaController) DashboardResumo() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		tenantId, ok := middleware.TenantID(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno de tenant"})
			return
		}

		resumo, err := e.Service.DashboardResumo(ctx, int32(tenantId), unidadeEscolhida(ctx))
		if err != nil {
			responderErro(ctx, err, "erro ao montar o resumo do dashboard")
			return
		}
		ctx.Data(http.StatusOK, "application/json; charset=utf-8", resumo)
	}
}

// DashboardIndicadores godoc
// @Summary      Indicadores do dashboard
// @Description  Custo e entregas por mês, comparação com o mês anterior, custo por departamento e unidade, EPIs mais entregues e estoque que acaba em 30 dias
// @Tags         Dashboard
// @Produce      json
// @Param        meses       query  int  false  "Tamanho da janela, de 1 a 24 (padrão 12)"
// @Param        id_unidade  query  int  false  "Só esta unidade (sem ela, todas)"
// @Success      200  {object}  object
// @Failure      400  {object}  helper.HTTPError "meses inválido"
// @Failure      500  {object}  helper.HTTPError "Erro interno"
// @Router       /dashboard-indicadores [get]
// @Security     BearerAuth
func (e *EntregaController) DashboardIndicadores() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		tenantId, ok := middleware.TenantID(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno de tenant"})
			return
		}

		meses, err := strconv.Atoi(ctx.DefaultQuery("meses", "12"))
		if err != nil || meses < 1 || meses > 24 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "parâmetro meses deve ser um número entre 1 e 24"})
			return
		}

		indicadores, err := e.Service.DashboardIndicadores(ctx, int32(tenantId), unidadeEscolhida(ctx), meses)
		if err != nil {
			responderErro(ctx, err, "erro ao calcular os indicadores do dashboard")
			return
		}
		ctx.Data(http.StatusOK, "application/json; charset=utf-8", indicadores)
	}
}
