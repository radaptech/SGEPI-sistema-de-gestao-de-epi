package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/davi-fernandesx/sistema-de-gestao-de-epi/database/repository"
	"github.com/stretchr/testify/require"
)

// O dashboard não baixa mais as listas inteiras: as somas saem do banco (database/queries/Dashboard.sql).
func TestDashboardSomadoNoBanco(t *testing.T) {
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
	// capacete: 100 em estoque a R$ 10, sem alerta; luva: 3 de 50 a R$ 2, alerta em 10
	exec(`UPDATE epi SET nome = 'Capacete X', alerta_minimo = 0 WHERE id = $1`, capacete)
	exec(`UPDATE epi SET nome = 'Luva Y', alerta_minimo = 10 WHERE id = $1`, luva)
	exec(`UPDATE entrada_epi_item SET quantidade = 100, quantidade_atual = 100, valor_unitario = 10 WHERE id = $1`, loteCapacete)
	exec(`UPDATE entrada_epi_item SET quantidade = 50, quantidade_atual = 3, valor_unitario = 2 WHERE id = $1`, loteLuva)

	// o mesmo "hoje" da query (São Paulo), para o teste não falhar perto da meia-noite UTC
	var hoje time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT (now() AT TIME ZONE 'America/Sao_Paulo')::date`).Scan(&hoje))
	inicioMesAnterior := time.Date(hoje.Year(), hoje.Month()-1, 1, 0, 0, 0, 0, time.UTC)

	entrega := func(func_, epi, lote int64, data time.Time) {
		id := CreateEntregaEpi(t, db, func_, user, empresa)
		CreateEpiEntregues(t, db, id, lote, epi, tamanho, empresa) // 10 unidades
		exec(`UPDATE entrega_epi SET data_entrega = $1 WHERE id = $2`, data, id)
	}
	entrega(ana, capacete, loteCapacete, hoje)                       // R$ 100, mês atual
	entrega(ana, luva, loteLuva, inicioMesAnterior)                  // R$ 20, dia 1 do mês anterior
	entrega(bruno, capacete, loteCapacete, hoje.AddDate(0, 0, -400)) // fora da janela de 12 meses

	t.Run("resumo: cards, estoque e estoque baixo", func(t *testing.T) {
		raw, err := serv.DashboardResumo(ctx, int32(empresa), 0)
		require.NoError(t, err)
		var r struct {
			EntregasMes         int `json:"entregas_mes"`
			DevolucoesHoje      int `json:"devolucoes_hoje"`
			EntradasRegistradas int `json:"entradas_registradas"`
			Estoque             []struct {
				Item       string  `json:"item"`
				Quantidade int     `json:"quantidade"`
				ValorTotal float64 `json:"valor_total"`
			} `json:"estoque"`
			EstoqueBaixo []struct {
				Item         string `json:"item"`
				Unidade      string `json:"unidade"`
				Quantidade   int    `json:"quantidade"`
				AlertaMinimo int    `json:"alerta_minimo"`
			} `json:"estoque_baixo"`
		}
		require.NoError(t, json.Unmarshal(raw, &r))

		require.Equal(t, 1, r.EntregasMes)
		require.Equal(t, 0, r.DevolucoesHoje)
		require.Equal(t, 2, r.EntradasRegistradas)
		require.Len(t, r.Estoque, 2)
		require.Equal(t, "Capacete X", r.Estoque[0].Item)
		require.Equal(t, 100, r.Estoque[0].Quantidade)
		require.InDelta(t, 1000, r.Estoque[0].ValorTotal, 0.001)
		require.InDelta(t, 6, r.Estoque[1].ValorTotal, 0.001)
		require.Len(t, r.EstoqueBaixo, 1, "capacete não tem alerta")
		require.Equal(t, "Luva Y", r.EstoqueBaixo[0].Item)
		require.Equal(t, 3, r.EstoqueBaixo[0].Quantidade)
		require.Equal(t, 10, r.EstoqueBaixo[0].AlertaMinimo)
		require.NotEmpty(t, r.EstoqueBaixo[0].Unidade)
	})

	t.Run("indicadores: custo pelo preço médio, janela e rankings", func(t *testing.T) {
		raw, err := serv.DashboardIndicadores(ctx, int32(empresa), 0, 12)
		require.NoError(t, err)
		type valor struct {
			Nome  string  `json:"nome"`
			Valor float64 `json:"valor"`
		}
		var r struct {
			Serie []struct {
				Mes      string  `json:"mes"`
				Custo    float64 `json:"custo"`
				Entregas int     `json:"entregas"`
				Itens    int     `json:"itens"`
			} `json:"serie"`
			MesAnteriorAteHoje struct {
				Custo    float64 `json:"custo"`
				Entregas int     `json:"entregas"`
			} `json:"mes_anterior_ate_hoje"`
			CustoPorDepartamento []valor `json:"custo_por_departamento"`
			EpisMaisEntregues    []valor `json:"epis_mais_entregues"`
			CustoPorUnidade      []struct {
				Custo float64 `json:"custo"`
			} `json:"custo_por_unidade"`
			FuncionariosPorUnidade []struct {
				Total int `json:"total"`
			} `json:"funcionarios_por_unidade"`
			EstoqueAcabando []struct {
				Item  string `json:"item"`
				Saldo int    `json:"saldo"`
				Dias  int    `json:"dias"`
			} `json:"estoque_acabando"`
		}
		require.NoError(t, json.Unmarshal(raw, &r))

		require.Len(t, r.Serie, 2, "a entrega de 400 dias atrás fica fora")
		require.Equal(t, inicioMesAnterior.Format("2006-01"), r.Serie[0].Mes)
		require.InDelta(t, 20, r.Serie[0].Custo, 0.001)
		require.Equal(t, hoje.Format("2006-01"), r.Serie[1].Mes)
		require.InDelta(t, 100, r.Serie[1].Custo, 0.001)
		require.Equal(t, 1, r.Serie[1].Entregas)
		require.Equal(t, 10, r.Serie[1].Itens)

		require.InDelta(t, 20, r.MesAnteriorAteHoje.Custo, 0.001)
		require.Equal(t, 1, r.MesAnteriorAteHoje.Entregas)

		require.Len(t, r.CustoPorDepartamento, 1)
		require.InDelta(t, 120, r.CustoPorDepartamento[0].Valor, 0.001)
		require.ElementsMatch(t, []valor{{"Capacete X", 10}, {"Luva Y", 10}}, r.EpisMaisEntregues)
		require.Len(t, r.CustoPorUnidade, 1)
		require.InDelta(t, 120, r.CustoPorUnidade[0].Custo, 0.001)
		require.Equal(t, 2, r.FuncionariosPorUnidade[0].Total)

		// luva: 10 em 90 dias e 3 em estoque = 27 dias; capacete: 100 em estoque dá 900 dias
		require.Len(t, r.EstoqueAcabando, 1)
		require.Equal(t, "Luva Y", r.EstoqueAcabando[0].Item)
		require.Equal(t, 27, r.EstoqueAcabando[0].Dias)
	})

	t.Run("unidade de fora não enxerga nada", func(t *testing.T) {
		raw, err := serv.DashboardResumo(ctx, int32(empresa), 999999)
		require.NoError(t, err)
		require.JSONEq(t, `{"entregas_mes":0,"devolucoes_hoje":0,"entradas_registradas":0,"estoque":[],"estoque_baixo":[]}`, string(raw))
	})

	t.Run("outro tenant não enxerga nada", func(t *testing.T) {
		outra := CreateEmpresa(t, db, CreatePlanos(t, db))
		raw, err := serv.DashboardIndicadores(ctx, int32(outra), 0, 12)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"serie" : []`)
		require.Contains(t, string(raw), `"funcionarios_por_unidade" : []`)
	})
}
