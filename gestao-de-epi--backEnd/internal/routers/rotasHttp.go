package routers

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/controller"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	_ "github.com/davi-fernandesx/sistema-de-gestao-de-epi/docs"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/consultaca"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/service"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/middleware"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"golang.org/x/time/rate"
)

type Container struct {
	Usuario         controller.LoginController
	Departamento    controller.DepartamentoController
	Unidade         controller.UnidadeController
	Transferencia   controller.TransferenciaController
	Funcao          controller.FuncaoController
	Funcionario     controller.FuncionarioController
	Tamanho         controller.TamanhoController
	Protecao        controller.TipoProtecaoController
	Epi             controller.EpiController
	Entrada         controller.EntradaController
	Fornecedor      controller.FornecedorController
	Entrega         controller.EntregaController
	Estoque         controller.EstoqueController
	MotivoDevolucao controller.MotivoController
	Devolucao       controller.DevolucaoController
	Planos          controller.PlanosController
	Empresas        controller.EmpresaController
}

func NewContainer(db *pgxpool.Pool) *Container {

	repoUsuario := repository.NewUsuarioRepository(db)
	repoDepartamento := repository.NewDepartamentoRepository(db)
	repoUnidade := repository.NewUnidadeRepository(db)
	repoFuncao := repository.NewFuncaoRepository(db)
	repoFuncionario := repository.NewFuncionarioRepository(db)
	repoTamanho := repository.NewTamanhoRepository(db)
	repoTipoProtecao := repository.NewProtecaoRepository(db)
	repoEpi := repository.NewEpiRepository(db)
	repoEntrada := repository.NewEntradaRepository(db)
	repoFornecedor := repository.NewFornecedorRepository(db)
	repoEntrega := repository.NewEntregaRepository(db)
	repoEstoque := repository.NewEstoqueRepository(db)
	repoMotivo := repository.NewMotivoDevolucaoRepository(db)
	repoDevolucao := repository.NewDevolucaoRepository(db)
	repoPlanos := repository.NewPlanosRepository(db)
	repoEmpresas := repository.NewEmpresaRepository(db)

	ServiceEmail := service.NewEmail()
	serviceUsuario := service.NewUsuarioService(repoUsuario, *ServiceEmail, db)
	departamentoService := service.NewDepartamentoService(repoDepartamento)
	unidadeService := service.NewUnidadeService(repoUnidade)
	funcaoService := service.NewFuncaoService(repoFuncao)
	FornecedorService := service.NewFornecedorService(repoFornecedor)
	funcionarioService := service.NewFuncionarioService(repoFuncionario, db)
	tamanhoService := service.NewTamanhoService(repoTamanho)
	TipoProtecaoService := service.NewProtecaoService(repoTipoProtecao)
	epiService := service.NewEpiService(repoEpi, db)
	entradaService := service.NewEntradaService(repoEntrada, db)
	entregaService := service.NewEntregaService(repoEntrega, db)
	estoqueService := service.NewEstoqueService(repoEstoque)
	motivoService := service.NewMotivoDevolucaoRepositoryServe(repoMotivo)
	devolucaoService := service.NewDevolucaoService(repoDevolucao, db, *entregaService, repoMotivo)
	planosService := service.NewPlanoService(repoPlanos)
	empresaService := service.NewEmpresaService(repoEmpresas, repoPlanos)

	return &Container{
		Usuario:         *controller.NewLoginController(serviceUsuario),
		Departamento:    *controller.NewDepartamentoController(departamentoService),
		Unidade:         *controller.NewUnidadeController(unidadeService),
		Transferencia:   *controller.NewTransferenciaController(service.NewTransferenciaService(db)),
		Funcao:          *controller.NewFuncaoController(funcaoService),
		Funcionario:     *controller.NewFuncionarioController(funcionarioService),
		Tamanho:         *controller.NewTamanhoControle(tamanhoService),
		Protecao:        *controller.NewTipoProtecaoController(TipoProtecaoService),
		Epi:             *controller.NewEpiController(epiService),
		Entrada:         *controller.NewEntradaController(entradaService),
		Fornecedor:      *controller.NewFornecedorController(FornecedorService),
		Entrega:         *controller.NewEntregaController(entregaService),
		Estoque:         *controller.NewEstoqueController(estoqueService),
		MotivoDevolucao: *controller.NewMotivoController(motivoService),
		Devolucao:       *controller.NewDevolucaoController(devolucaoService),
		Planos:          *controller.NewPlanoController(planosService),
		Empresas:        *controller.NewEmpresaController(empresaService),
	}
}

// Versao vem da tag do release (-ldflags "-X .../internal/routers.Versao=1.2.3" no Dockerfile).
// GET /api mostra qual versão está no ar.
var Versao = "dev"

func ConfigurarRotas(r *gin.Engine, c *Container, db *pgxpool.Pool) {

	queries := repository.New(db)

	// Montados uma vez só, reaproveitados em todo Use() abaixo.
	authSessao := middleware.Sessao(queries)
	tenant := middleware.Tenant(func(ctx context.Context, subdominio string) (int64, error) {
		empresa, err := queries.GetTenantBySubdomain(ctx, subdominio)
		if err == nil && empresa.TesteVencido {
			err = middleware.ErrTesteVencido
		}
		return int64(empresa.ID), err
	}, pgx.ErrNoRows)

	// --- GRUPO 1: Rotas Públicas (Aberta) ---
	// Qualquer um acessa sem sessão

	// Consulta de CA pública (ca.radaptech.com.br/ca), em HTML para o Google: ver internal/consultaca
	r.Use(consultaca.RedirecionarRaiz())
	consultaca.Registrar(r, queries, consultaca.RemetenteResend{})

	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	// Na imagem única "/" é o front; só a API sozinha responde a mensagem de boas-vindas.
	if !servirFront(r, os.Getenv("FRONT_DIR")) {
		r.GET("/", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"status":  "online",
				"message": "Bem-vindo à API do Sistema de Gestão de EPIs - Radaptech",
				"version": Versao,
			})
		})
	}
	r.GET("/api", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "online",
			"message": "API operando normalmente. Acesse a documentação do Swagger para ver as rotas.",
			"version": Versao,
		})
	})
	api := r.Group("/api")
	painel := r.Group("/api/painel")
	painel.Use(authSessao, middleware.Require("super_admin"))
	{

		//empresas
		painel.POST("/cadastrar-empresa", c.Empresas.Salvar())
	}

	master := r.Group("/api/master")
	master.Use(authSessao, middleware.Require("super_admin"))
	{
		master.GET("/dashboard/resumo", c.Empresas.ResumoDashboard())
		master.GET("/dashboard/empresas-recentes", c.Empresas.EmpresaRecentes())
		master.GET("/dashboard/alertas", c.Empresas.Alertas())
		master.GET("/dashboard/dados-empresas", c.Empresas.DadosEmpresas())
		master.GET("/dashboard/dados-usuarios", c.Usuario.MostrarUsuariosPainel())
		master.POST("/dashboard/salvar-usuarios", c.Usuario.Registrar())
		master.PATCH("/dashboard/editar/:id", c.Usuario.EditarUsuario())
		master.PATCH("/dashboard/usuario/:id/status", c.Usuario.EditarStatusUsuario())
		master.GET("/dashboard/planos", c.Planos.MostrarPlanos())
		master.PATCH("/dashboard/planos/:id", c.Planos.Atualizar())
		master.POST("/dashboard/cadastrar-planos", c.Planos.SalvarPlano())
		master.PATCH("/dashboard/planos/:id/status", c.Planos.AtualizaStatus())
		master.PATCH("/dashboard/:id/empresa", c.Empresas.EditarEmpresa())
	}

	// --- GRUPO 2: Rotas que precisam do tenentId (SaaS) ---
	// Precisa do tenant Id para passar
	api.Use(tenant)
	{

		// Rate limit: 5 tentativas de imediato, depois 1 nova a cada 12s por IP
		api.POST("/login", middleware.RateLimit(rate.Every(12*time.Second), 5), c.Usuario.Login())

		api.POST("/logout", c.Usuario.Logout())
		// Rate limit: 3 tentativas de imediato, depois 1 nova por minuto por IP (evita spam de e-mail)
		api.POST("/esqueci-minha-senha", middleware.RateLimit(rate.Every(time.Minute), 3), c.Usuario.SalvarToken())
		api.POST("/redefinir-senha", c.Usuario.RedefinirSenha())
	}

	// --- GRUPO 3: Rotas Protegidas (SaaS) ---
	// Precisa de sessão válida (cookie) para passar
	api.Use(authSessao, middleware.LimitarUnidade())
	{

		//colaborador e adm tem acesso a essas rotas

		api.GET("/me", c.Usuario.VerPerfil())
		api.GET("/empresa/logo", c.Empresas.Logo())
		//departamentos
		api.GET("/departamentos", c.Departamento.ListarDepartamentos())
		//unidades (lojas, obras, almoxarifados)
		api.GET("/unidades", c.Unidade.Listar())

		//quantidade de todos os epis cadastrados
		api.GET("/quantidade-epi", c.Estoque.MostrarQuantidades())

		//valor totas dos epis
		api.GET("/saldo-epi", c.Estoque.MostrarSaldo())
		//funcao
		api.GET("/funcoes", c.Funcao.ListarFuncoes())
		api.GET("/funcao/:id/kit", c.Funcao.ListarKitFuncao())

		//funcionario
		api.GET("/funcionarios", c.Funcionario.ListarFuncionarios())
		api.GET("/funcionario/:matricula", c.Funcionario.ListarFuncionarioPorMatricula())
		api.GET("/funcionario-estoque", c.Funcionario.FuncionarioCompleto())

		//tamanhos disponiveis para vincular a um epi
		api.GET("/tamanhos", c.Tamanho.ListarTodosTamanhos())
		api.GET("/tamanhos-id-epi/:id", c.Tamanho.ListarTamanhoPorIdEpi())
		api.GET("/tamanho/:id", c.Tamanho.ListarTamanhoPorId())

		//proteções dedicada a cada epi
		api.GET("/protecoes", c.Protecao.ListarProtecoes())

		//Epi´s
		api.GET("/epis", c.Epi.ListarEpis())
		api.GET("/epi/:id", c.Epi.ListarEpiPorId())
		api.GET("/epis-dashbord", c.Epi.ListarEpiDashborController())
		api.GET("/funcionarios/:id/epis", c.Epi.ListarEpiFuncionario())

		//entradas
		api.GET("/entradas", c.Entrada.ListarEntradas())
		api.GET("/entradas-estoque", c.Entrada.BuscaEntradaEstoque())

		//fornecedores
		api.GET("/fornecedores", c.Fornecedor.ListarFornecedores())

		//entregas
		api.GET("/entregas", c.Entrega.ListarEntregas())
		api.POST("/cadastro-entregas", c.Entrega.Adicionar())
		api.GET("/trocas-pendentes", c.Entrega.ListarTrocasPendentes())
		api.GET("/faltas-kit", c.Entrega.ListarFaltasKit())
		api.GET("/dashboard-resumo", c.Entrega.DashboardResumo())
		api.GET("/dashboard-indicadores", c.Entrega.DashboardIndicadores())

		//devolucao
		api.POST("/cadastro-devolucao", c.Devolucao.Adicionar())
		api.GET("/devolucao", c.Devolucao.Listar())

		//transferência entre unidades (a origem passa pela trava da Fase 6)
		api.GET("/transferencias", c.Transferencia.Listar())
		api.POST("/transferencias", c.Transferencia.Transferir())

		//motivo da Motivo da Devolucao
		api.GET("/motivos", c.MotivoDevolucao.ListarMotivo())

		//rotas que apenas o "admin" tem acesso
		rotasAdm := api.Group("/gerencial")
		rotasAdm.Use(middleware.Require("admin"))
		{

			//departamentos
			rotasAdm.DELETE("/departamento/:id", c.Departamento.DeletarDepartamento())
			rotasAdm.PUT("/departamento/:id", c.Departamento.AtualizarDepartamento())
			rotasAdm.POST("/cadastro-departamento", c.Departamento.RegistraDepartamento())
			rotasAdm.POST("/importar-departamentos", c.Departamento.ImportDepartamentoXLSX())

			//unidades
			rotasAdm.POST("/unidades", c.Unidade.Criar())
			rotasAdm.PATCH("/unidades/:id", c.Unidade.Renomear())
			rotasAdm.DELETE("/unidades/:id", c.Unidade.Desativar())
			rotasAdm.GET("/unidades/acessos", c.Unidade.Acessos())
			rotasAdm.PUT("/usuarios/:id/unidades", c.Unidade.DefinirAcesso())
			rotasAdm.DELETE("/transferencias/:id", c.Transferencia.Cancelar())

			//funçoes
			rotasAdm.DELETE("/funcao/:id", c.Funcao.DeletarFuncao())
			rotasAdm.PUT("/funcao/:id", c.Funcao.AtualizarFuncao())
			rotasAdm.PUT("/funcao/:id/kit", c.Funcao.SalvarKitFuncao())
			rotasAdm.POST("/cadastro-funcao", c.Funcao.RegistraFuncao())
			rotasAdm.POST("/importar-funcoes", c.Funcao.ImportarFuncaoXLSX())

			//funcionarios
			rotasAdm.DELETE("/funcionario/:id", c.Funcionario.DeletarFuncionaioId())
			rotasAdm.PATCH("/funcionario/:id", c.Funcionario.AtualizaFuncionario())
			rotasAdm.POST("/cadastro-funcionario", c.Funcionario.Adicionar())

			//tamanhos
			rotasAdm.POST("/cadastro-tamanho", c.Tamanho.Adicionar())
			rotasAdm.DELETE("/tamanho/:id", c.Tamanho.DeletarTamanho())

			//proteções epis

			//epis
			rotasAdm.DELETE("/epi/:id", c.Epi.DeletarEpi())
			rotasAdm.PATCH("/epi/:id", c.Epi.AtualizaEpi())
			rotasAdm.POST("/cadastro-epi", c.Epi.AdicionarEpi())
			rotasAdm.GET("/caepi/:ca", c.Epi.BuscarCaepi())

			//entrada
			rotasAdm.POST("/cadastrar-entrada", c.Entrada.AdicionarEntrada())
			rotasAdm.DELETE("/entrada/:id", c.Entrada.CancelarEntrada())

			//fornecedor
			rotasAdm.POST("/cadastro-fornecedores", c.Fornecedor.Adicionar())
			rotasAdm.DELETE("/fornecedor/:id", c.Fornecedor.CancelarFornecedor())
			rotasAdm.PATCH("/fornecedor/:id", c.Fornecedor.AtualizaFornecedor())
			rotasAdm.POST("/importar-fornecedores", c.Fornecedor.ImportFornecedor())

			//entregas
			rotasAdm.DELETE("/entrega/:id", c.Entrega.CancelarEntrega())
			rotasAdm.GET("/:matricula/ficha-pdf/:id", c.Entrega.GerarFichaEpiPDF())

			//usuarios
			rotasAdm.GET("/usuarios", c.Usuario.ListarUsuario())

			//devolucao
			rotasAdm.GET("/devolucoes/:id/pdf", c.Devolucao.GerarFichaPDF())
			rotasAdm.PUT("/empresa/logo", c.Empresas.SalvarLogo())
			rotasAdm.DELETE("/empresa/logo", c.Empresas.RemoverLogo())

		}
	}

}
