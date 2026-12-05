package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/configs"
	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/stretchr/testify/require"
)

// Listagens paginadas no servidor: as telas de entregas e funcionários não baixam mais tudo, então busca, datas,
// ordem, páginas e os números dos cards precisam sair certos do back.
func TestListagensPaginadasComFiltros(t *testing.T) {
	db := SetupTestDB(t)
	defer db.Close()
	ctx := context.Background()
	serv := NewEntregaService(repository.NewEntregaRepository(db), db)

	empresa := CreateEmpresa(t, db, CreatePlanos(t, db))
	user := CreateUser(t, db, empresa)
	dep := CreateDepartamento(t, db, empresa)
	funcao := CreateFuncao(t, db, dep, empresa)
	ana := CreateFuncionario(t, db, dep, funcao, empresa)
	bruno := CreateFuncionario(t, db, dep, funcao, empresa)
	carla := CreateFuncionario(t, db, dep, funcao, empresa) // sem movimentação
	protec := CreateProtecao(t, db)
	tamanho := CreateTamanho(t, db, empresa)
	capacete := CreateEpi(t, db, protec, empresa)
	luva := CreateEpi(t, db, protec, empresa)
	nf := CreateEntradaNfEpi(t, db, empresa, user, CreateFornecedor(t, db, empresa))
	loteCapacete := CreateEntradaEpi(t, db, empresa, capacete, tamanho, user, nf)
	loteLuva := CreateEntradaEpi(t, db, empresa, luva, tamanho, user, nf)

	exec := func(sql string, args ...any) {
		_, err := db.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`UPDATE funcionario SET nome = 'Ana Teste' WHERE id = $1`, ana)
	exec(`UPDATE funcionario SET nome = 'Bruno Teste', matricula = 987654, cpf = '12345678901' WHERE id = $1`, bruno)
	exec(`UPDATE funcionario SET nome = 'Carla Teste' WHERE id = $1`, carla)
	exec(`UPDATE epi SET nome = 'Capacete X' WHERE id = $1`, capacete)
	exec(`UPDATE epi SET nome = 'Luva Y' WHERE id = $1`, luva)

	hoje := time.Now().Truncate(24 * time.Hour)
	entrega := func(func_, epi, lote int64, diasAtras int) int32 {
		id := CreateEntregaEpi(t, db, func_, user, empresa)
		CreateEpiEntregues(t, db, id, lote, epi, tamanho, empresa) // 10 unidades
		exec(`UPDATE entrega_epi SET data_entrega = $1 WHERE id = $2`, hoje.AddDate(0, 0, -diasAtras), id)
		return int32(id)
	}
	e1 := entrega(ana, capacete, loteCapacete, 0)
	e2 := entrega(ana, luva, loteLuva, 10)
	e3 := entrega(bruno, capacete, loteCapacete, 40)

	listar := func(f FiltroEntregas) EntregaPaginada {
		r, err := serv.ListaEntregas(ctx, f, int32(empresa))
		require.NoError(t, err)
		return r
	}
	ids := func(r EntregaPaginada) (out []int32) {
		for _, e := range r.Entradas {
			out = append(out, e.Id)
		}
		return
	}

	t.Run("páginas em ordem de data e cards sobre o filtro inteiro", func(t *testing.T) {
		p1 := listar(FiltroEntregas{Quantidade: 2})
		require.Equal(t, []int32{e1, e2}, ids(p1))
		require.EqualValues(t, 3, p1.Total)
		require.EqualValues(t, 2, p1.PaginaFinal)
		require.EqualValues(t, 30, p1.TotalItens)
		require.EqualValues(t, 2, p1.TotalTipos)
		require.Len(t, p1.Entradas[0].Itens, 1)

		p2 := listar(FiltroEntregas{Quantidade: 2, Pagina: 2})
		require.Equal(t, []int32{e3}, ids(p2))
		require.EqualValues(t, 3, p2.Total)
		require.EqualValues(t, 2, p2.PaginaFinal)
		require.Zero(t, p2.TotalItens, "cards só na 1ª página")
	})

	t.Run("sem quantidade devolve 10 por página, não tudo", func(t *testing.T) {
		require.Len(t, listar(FiltroEntregas{}).Entradas, 3)
		require.Len(t, listar(FiltroEntregas{Quantidade: 1000}).Entradas, 3) // limite 100 não corta 3
	})

	casos := []struct {
		nome         string
		filtro       FiltroEntregas
		esperado     []int32
		itens, tipos int64
	}{
		{"nome do funcionário", FiltroEntregas{Busca: "bruno"}, []int32{e3}, 10, 1},
		{"matrícula", FiltroEntregas{Busca: "9876"}, []int32{e3}, 10, 1},
		{"nome do EPI entregue", FiltroEntregas{Busca: "luva"}, []int32{e2}, 10, 1},
		{"data início", FiltroEntregas{DataInicio: configs.DataBr(hoje.AddDate(0, 0, -15))}, []int32{e1, e2}, 20, 2},
		{"data fim", FiltroEntregas{DataFim: configs.DataBr(hoje.AddDate(0, 0, -5))}, []int32{e2, e3}, 20, 2},
		{"busca sem resultado", FiltroEntregas{Busca: "ninguém"}, nil, 0, 0},
	}
	for _, c := range casos {
		t.Run(fmt.Sprintf("busca por %s", c.nome), func(t *testing.T) {
			r := listar(c.filtro)
			require.Equal(t, c.esperado, ids(r))
			require.EqualValues(t, len(c.esperado), r.Total)
			require.EqualValues(t, c.itens, r.TotalItens)
			require.EqualValues(t, c.tipos, r.TotalTipos)
		})
	}

	// tela de funcionários: mesma paginação no servidor, com os totais no lugar do histórico
	funcionarios := NewFuncionarioService(repository.NewFuncionarioRepository(db), db)
	listarFunc := func(busca string, pagina, quantidade int32) FuncionariosCompletoPaginado {
		r, err := funcionarios.FuncionarioCompleto(ctx, FiltroFuncionarioCompleto{
			Busca: busca, FiltroPaginacao: FiltroPaginacao{Pagina: pagina, Quantidade: quantidade},
		}, int32(empresa), 0)
		require.NoError(t, err)
		return r
	}
	nomes := func(r FuncionariosCompletoPaginado) (out []string) {
		for _, f := range r.Funcionarios {
			out = append(out, f.Nome)
		}
		return
	}

	t.Run("funcionários: página por nome, totais de cada um e cards", func(t *testing.T) {
		p1 := listarFunc("", 1, 2)
		require.Equal(t, []string{"Ana Teste", "Bruno Teste"}, nomes(p1))
		require.EqualValues(t, 3, p1.Total)
		require.EqualValues(t, 2, p1.PaginaFinal)
		require.EqualValues(t, 3, p1.TotalGeral)
		require.EqualValues(t, 1, p1.DepartamentosAtivos)
		require.EqualValues(t, 2, p1.ComMovimentacao)
		require.EqualValues(t, 2, p1.Funcionarios[0].TotalEntregas)
		require.Equal(t, hoje.Format("2006-01-02"), p1.Funcionarios[0].UltimaEntrega.Time().Format("2006-01-02"))

		p2 := listarFunc("", 2, 2)
		require.Equal(t, []string{"Carla Teste"}, nomes(p2))
		require.Zero(t, p2.Funcionarios[0].TotalEntregas)
		require.Nil(t, p2.Funcionarios[0].UltimaEntrega)
	})

	t.Run("funcionários: busca filtra a página, os cards continuam contando todos", func(t *testing.T) {
		for _, busca := range []string{"bruno", "9876", "123.456"} {
			r := listarFunc(busca, 1, 10)
			require.Equal(t, []string{"Bruno Teste"}, nomes(r), "busca %q", busca)
			require.EqualValues(t, 1, r.Total)
			require.EqualValues(t, 3, r.TotalGeral)
		}
		require.Empty(t, listarFunc("ninguém", 1, 10).Funcionarios)
	})
}
