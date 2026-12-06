package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/configs"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/helper"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type FuncionarioRepository interface {
	Adicionar(ctx context.Context, qtx *repository.Queries, args repository.AddFuncionarioParams) error
	ListarFuncionario(ctx context.Context, arg repository.BuscaFuncionarioParams) (repository.BuscaFuncionarioRow, error)
	ListarFuncionarios(ctx context.Context, args repository.BuscarTodosFuncionariosParams) ([]repository.BuscarTodosFuncionariosRow, error)
	CancelarFuncionario(ctx context.Context, arg repository.DeletarFuncionarioParams) (int64, error)
	AtualizarFuncionarioNome(ctx context.Context, arg repository.UpdateFuncionarioNomeParams, qtx *repository.Queries) (int64, error)
	AtualizarFuncionarioCpf(ctx context.Context, arg repository.UpdateFuncionarioCpfParams, qtx *repository.Queries) (int64, error)
	AtualizarFuncionarioDepartamento(ctx context.Context, arg repository.UpdateFuncionarioDepartamentoParams, qtx *repository.Queries) (int64, error)
	AtualizarFuncionarioFuncao(ctx context.Context, arg repository.UpdateFuncionarioFuncaoParams, qtx *repository.Queries) (int64, error)
	TotalFuncionarios(ctx context.Context, qtx *repository.Queries, id int32) (int64, error)
}

type FuncionarioService struct {
	repo    FuncionarioRepository
	db      *pgxpool.Pool
	queries *repository.Queries
}

func NewFuncionarioService(f FuncionarioRepository, pool *pgxpool.Pool) *FuncionarioService {
	return &FuncionarioService{repo: f, db: pool, queries: repository.New(pool)}
}

func (f *FuncionarioService) SalvarFuncionario(ctx context.Context, model model.FuncionarioInserir, tenantId int32) error {

	model.Nome = strings.TrimSpace(model.Nome)

	args := repository.AddFuncionarioParams{
		Nome:           model.Nome,
		Iddepartamento: int32(model.ID_departamento),
		Idfuncao:       int32(model.ID_funcao),
		TenantID:       tenantId,
		Cpf:            pgtype.Text{String: model.Cpf, Valid: model.Cpf != ""},
	}
	if model.IdUnidade != nil {
		args.IDUnidade = pgtype.Int4{Int32: *model.IdUnidade, Valid: true}
	}

	tx, err := f.db.Begin(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "iniciar transação de cadastro de funcionário", "tenant", tenantId, "err", err)
		return err
	}

	defer tx.Rollback(ctx)

	qtx := f.queries.WithTx(tx)

	if model.IdUnidade != nil {
		if err := unidadeAtiva(ctx, qtx, *model.IdUnidade, tenantId); err != nil {
			return err
		}
	}

	totalFuncionarioPlano, err := qtx.ValidaTotalFuncionarios(ctx, tenantId)
	if err != nil {
		return err
	}

	totalFuncionarioAtual, err := f.repo.TotalFuncionarios(ctx, qtx, tenantId)
	if err != nil {
		return err
	}

	// limite NULL = ilimitado
	if totalFuncionarioPlano.LimiteFuncionarios.Valid && totalFuncionarioAtual >= int64(totalFuncionarioPlano.LimiteFuncionarios.Int32) {

		return helper.ErrLimiteExcedido
	}

	err = f.repo.Adicionar(ctx, qtx, args)
	if err != nil {

		if errors.Is(err, helper.ErrConflitoIntegridade) {

			return helper.ErroDeNegocio("departamento ou função não encontrado")

		}

		if errors.Is(err, helper.ErrDadoDuplicado) {

			return fmt.Errorf("matrícula já cadastrada: %w", helper.ErrDadoDuplicado)
		}

		return err

	}

	return tx.Commit(ctx)
}

func (f *FuncionarioService) ListarFuncionario(ctx context.Context, matricula string, tenantId int32) (model.Funcionario_Dto, error) {

	if matricula <= "" {

		return model.Funcionario_Dto{}, helper.ErrId
	}

	Matricula, err := strconv.Atoi(matricula)
	if err != nil {
		return model.Funcionario_Dto{}, err
	}

	funcionario, err := f.repo.ListarFuncionario(ctx, repository.BuscaFuncionarioParams{
		Matricula: int32(Matricula),
		TenantID:  tenantId,
	})
	if err != nil {

		if errors.Is(err, pgx.ErrNoRows) {

			return model.Funcionario_Dto{}, helper.ErrNaoEncontrado
		}
		return model.Funcionario_Dto{}, err
	}

	funcDto := model.Funcionario_Dto{
		ID:        funcionario.ID,
		Nome:      funcionario.Nome,
		Matricula: funcionario.Matricula,
		Funcao: model.FuncaoDto{
			ID:     int(funcionario.Idfuncao),
			Funcao: funcionario.FuncaoNome,
			Departamento: model.DepartamentoDto{
				ID:           int(funcionario.Iddepartamento),
				Departamento: funcionario.DepartamentoNome,
			},
		},
	}

	return funcDto, nil

}

type FiltroFuncionario struct {
	ID_funcionario int32  `form:"idFuncionario"`
	Matricula      string `form:"matricula"`
	Nome           string `form:"nome"`
	Cancelados     bool   `form:"cancelados"`
	IdUnidade      int32  `form:"id_unidade"`
	FiltroPaginacao
}

type FuncionarioPaginado struct {
	Funcionarios []model.Funcionario_Dto `json:"funcionarios"`
	Total        int64                   `json:"total"`
	Pagina       int32                   `json:"pagina"`
	PaginaFinal  int32                   `json:"pagina_final"`
}

func (funcio *FuncionarioService) ListaTodosFuncionarios(ctx context.Context, f FiltroFuncionario, tenantId int32) (FuncionarioPaginado, error) {

	p := Paginacao(f.FiltroPaginacao)

	filtro := repository.BuscarTodosFuncionariosParams{
		Limit:      p.Limit,
		Offset:     p.Offset,
		TenantID:   tenantId,
		ID:         pgtype.Int4{Int32: f.ID_funcionario, Valid: f.ID_funcionario > 0},
		Matricula:  pgtype.Text{String: f.Matricula, Valid: f.Matricula != ""},
		Nome:       pgtype.Text{String: f.Nome, Valid: f.Nome != ""},
		IDUnidade:  pgtype.Int4{Int32: f.IdUnidade, Valid: f.IdUnidade > 0},
		Cancelados: f.Cancelados,
	}

	funcionarios, err := funcio.repo.ListarFuncionarios(ctx, filtro)
	if err != nil {

		return FuncionarioPaginado{}, err
	}

	dto := make([]model.Funcionario_Dto, 0, len(funcionarios))

	for _, funcionario := range funcionarios {

		funcs := model.Funcionario_Dto{
			ID:        funcionario.ID,
			Nome:      funcionario.Nome,
			Matricula: funcionario.Matricula,
			Funcao: model.FuncaoDto{
				ID:     int(funcionario.Idfuncao),
				Funcao: funcionario.FuncaoNome,
				Departamento: model.DepartamentoDto{
					ID:           int(funcionario.Iddepartamento),
					Departamento: funcionario.DepartamentoNome,
				},
			},
			Cpf:     funcionario.Cpf.String,
			Unidade: model.UnidadeResumo{ID: funcionario.IDUnidade, Nome: funcionario.UnidadeNome},
		}

		dto = append(dto, funcs)
	}

	var total int64
	if len(funcionarios) > 0 {
		total = funcionarios[0].TotalGeral
	}

	//numero da ultima pagina
	ultimaPagina := int32(math.Ceil(float64(total) / float64(p.Limit)))

	return FuncionarioPaginado{

		Funcionarios: dto,
		Total:        total,
		Pagina:       p.PaginaAtual,
		PaginaFinal:  ultimaPagina,
	}, nil
}

func (f *FuncionarioService) DeletarFuncionario(ctx context.Context, id int, tenantId int32) error {

	linhas, err := f.repo.CancelarFuncionario(ctx, repository.DeletarFuncionarioParams{
		ID:       int32(id),
		TenantID: tenantId,
	})
	if err != nil {

		return fmt.Errorf("erro ao deletar funcionario, %w, funcionario ja pode estar inativo", err)
	}

	if linhas == 0 {

		return helper.ErrNaoEncontrado
	}

	return nil

}

func (f *FuncionarioService) AtualizaNomeFuncionario(ctx context.Context, id int, nome string, tenantId int32, qtx *repository.Queries) error {

	if id <= 0 {
		return helper.ErrId
	}

	nomeLimpo := strings.TrimSpace(nome)

	if len(nomeLimpo) < 2 {

		return helper.ErrNomeCurto
	}
	args := repository.UpdateFuncionarioNomeParams{
		ID:       int32(id),
		Nome:     nomeLimpo,
		TenantID: tenantId,
	}

	linha, err := f.repo.AtualizarFuncionarioNome(ctx, args, qtx)
	if err != nil {

		return fmt.Errorf("erro tecnico ao realizar o update: %w", err)
	}

	if linha == 0 {
		return helper.ErrNaoEncontrado
	}

	return nil
}

func (f *FuncionarioService) AtualizaCpfFuncionario(ctx context.Context, id int, cpf string, tenantId int32, qtx *repository.Queries) error {

	if id <= 0 {
		return helper.ErrId
	}

	cpfLimpo := strings.TrimSpace(cpf)

	if len(cpfLimpo) != 11 {

		return helper.ErrCpfInvalido
	}
	args := repository.UpdateFuncionarioCpfParams{
		ID:       int32(id),
		Cpf:      pgtype.Text{String: cpfLimpo, Valid: cpfLimpo != ""},
		TenantID: tenantId,
	}

	linha, err := f.repo.AtualizarFuncionarioCpf(ctx, args, qtx)
	if err != nil {

		return fmt.Errorf("erro tecnico ao realizar o update: %w", err)
	}

	if linha == 0 {
		return helper.ErrNaoEncontrado
	}

	return nil
}

func (f *FuncionarioService) AtualizaDepartamentoFuncionario(ctx context.Context, id, iddepartamento, tenantId int, qtx *repository.Queries) error {

	if id <= 0 {
		return helper.ErrId
	}

	args := repository.UpdateFuncionarioDepartamentoParams{
		ID:             int32(id),
		Iddepartamento: int32(iddepartamento),
		TenantID:       int32(tenantId),
	}

	linha, err := f.repo.AtualizarFuncionarioDepartamento(ctx, args, qtx)
	if err != nil {

		return fmt.Errorf("erro tecnico ao realizar o update: %w", err)
	}

	if linha == 0 {
		return helper.ErrNaoEncontrado
	}

	return nil
}

func (f *FuncionarioService) AtualizaFuncaoFuncionario(ctx context.Context, id, idfuncao, tenantID int, qtx *repository.Queries) error {

	if id <= 0 {
		return helper.ErrId
	}

	args := repository.UpdateFuncionarioFuncaoParams{
		ID:       int32(id),
		Idfuncao: int32(idfuncao),
		TenantID: int32(tenantID),
	}
	linha, err := f.repo.AtualizarFuncionarioFuncao(ctx, args, qtx)
	if err != nil {

		return fmt.Errorf("erro tecnico ao realizar o update: %w", err)
	}

	if linha == 0 {
		return helper.ErrNaoEncontrado
	}

	return nil
}

func (f *FuncionarioService) AtualizarFuncionarioCompleto(ctx context.Context, id int, req model.UpdateFuncionarioRequest, tenantId int) error {

	// Validação básica de ID acontece uma vez só
	if id <= 0 {
		return helper.ErrId
	}
	tx, err := f.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	qtx := f.queries.WithTx(tx)
	// 1. Atualiza Nome (se foi enviado)
	if req.Nome != nil {
		// Reutiliza sua lógica existente que já valida tamanho, trim, etc.
		err := f.AtualizaNomeFuncionario(ctx, id, *req.Nome, int32(tenantId), qtx)
		if err != nil {
			return err
		}
	}

	// 2. Atualiza Departamento (se foi enviado)
	if req.IdDepartamento != nil {
		err := f.AtualizaDepartamentoFuncionario(ctx, id, int(*req.IdDepartamento), tenantId, qtx)
		if err != nil {
			return err
		}
	}

	// 3. Atualiza Função (se foi enviado)
	if req.IdFuncao != nil {
		err := f.AtualizaFuncaoFuncionario(ctx, id, int(*req.IdFuncao), tenantId, qtx)
		if err != nil {
			return err
		}
	}

	if req.Cpf != nil {
		err := f.AtualizaCpfFuncionario(ctx, id, *req.Cpf, int32(tenantId), qtx)
		if err != nil {
			return err
		}
	}

	// mudar de unidade não mexe no histórico: entregas e devoluções guardam a unidade delas
	if req.IdUnidade != nil {
		if err := unidadeAtiva(ctx, qtx, *req.IdUnidade, int32(tenantId)); err != nil {
			return err
		}
		linhas, err := qtx.UpdateFuncionarioUnidade(ctx, repository.UpdateFuncionarioUnidadeParams{
			ID: int32(id), IDUnidade: *req.IdUnidade, TenantID: int32(tenantId),
		})
		if err != nil {
			return helper.TraduzErroPostgres(err)
		}
		if linhas == 0 {
			return helper.ErrNaoEncontrado
		}
	}

	return tx.Commit(ctx)
}

type FiltroFuncionarioCompleto struct {
	Busca string `form:"busca"` // nome, matrícula, CPF, função ou departamento
	FiltroPaginacao
}

type FuncionariosCompletoPaginado struct {
	Funcionarios []model.FuncionarioCompletoDto `json:"funcionarios"`
	Total        int64                          `json:"total"` // o que a busca achou
	Pagina       int32                          `json:"pagina"`
	PaginaFinal  int32                          `json:"pagina_final"`
	// cards da tela: todos os funcionários ativos da unidade, sem a busca
	TotalGeral          int64 `json:"total_geral"`
	DepartamentosAtivos int64 `json:"departamentos_ativos"`
	ComMovimentacao     int64 `json:"com_movimentacao"`
}

// FuncionarioCompleto: página da tela de funcionários, com os totais de movimentação de cada um
// (o histórico de entregas inteiro, que a tela não mostrava, pesava dezenas de MB por chamada).
func (f *FuncionarioService) FuncionarioCompleto(ctx context.Context, filtro FiltroFuncionarioCompleto, tenantId, unidade int32) (FuncionariosCompletoPaginado, error) {
	if filtro.Quantidade <= 0 {
		filtro.Quantidade = 10 // o Paginacao cairia em 1
	}
	pag := Paginacao(filtro.FiltroPaginacao) // máx. 100
	busca := strings.TrimSpace(filtro.Busca)
	params := repository.BuscaFuncionarioCompletoParams{
		TenantID:  tenantId,
		IDUnidade: pgtype.Int4{Int32: unidade, Valid: unidade > 0},
		Busca:     pgtype.Text{String: busca, Valid: busca != ""},
		Limite:    pag.Limit,
		Pular:     pag.Offset,
	}

	funcionarios, err := f.queries.BuscaFuncionarioCompleto(ctx, params)
	if err != nil {
		return FuncionariosCompletoPaginado{}, helper.TraduzErroPostgres(err)
	}
	resumo, err := f.queries.ResumoFuncionarios(ctx, repository.ResumoFuncionariosParams{
		TenantID: params.TenantID, IDUnidade: params.IDUnidade, Busca: params.Busca,
	})
	if err != nil {
		return FuncionariosCompletoPaginado{}, helper.TraduzErroPostgres(err)
	}

	dto := make([]model.FuncionarioCompletoDto, 0, len(funcionarios))
	for _, fn := range funcionarios {
		var ultima *configs.DataBr
		if fn.UltimaEntrega.Valid {
			ultima = configs.NewDataBrPtr(fn.UltimaEntrega.Time)
		}
		dto = append(dto, model.FuncionarioCompletoDto{
			ID:        fn.ID,
			Nome:      fn.Nome,
			Matricula: fn.Matricula,
			Cpf:       fn.Cpf.String,
			Funcao: model.FuncaoDto{
				ID:     int(fn.Idfuncao),
				Funcao: fn.FuncaoNome,
				Departamento: model.DepartamentoDto{
					ID:           int(fn.Iddepartamento),
					Departamento: fn.DepartamentoNome,
				},
			},
			Unidade:         model.UnidadeResumo{ID: fn.IDUnidade, Nome: fn.UnidadeNome},
			TotalEntregas:   fn.TotalEntregas,
			TotalDevolucoes: fn.TotalDevolucoes,
			UltimaEntrega:   ultima,
		})
	}

	return FuncionariosCompletoPaginado{
		Funcionarios: dto, Total: resumo.Total, Pagina: pag.PaginaAtual,
		PaginaFinal:         int32(math.Ceil(float64(resumo.Total) / float64(pag.Limit))),
		TotalGeral:          resumo.TotalGeral,
		DepartamentosAtivos: resumo.DepartamentosAtivos,
		ComMovimentacao:     resumo.ComMovimentacao,
	}, nil
}

// unidadeAtiva recusa unidade inexistente, desativada ou de outro tenant
// (a FK composta já barra outro tenant, mas não a desativada).
func unidadeAtiva(ctx context.Context, qtx *repository.Queries, idUnidade, tenantId int32) error {
	ativa, err := qtx.UnidadeAtiva(ctx, repository.UnidadeAtivaParams{ID: idUnidade, TenantID: tenantId})
	if err != nil {
		return err
	}
	if !ativa {
		return helper.ErrUnidadeInvalida
	}
	return nil
}
