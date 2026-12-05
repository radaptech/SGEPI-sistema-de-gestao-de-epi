import { api } from "./api";
import { normalizarFuncionario } from "../utils/funcionarios";

// Uma página da tela de funcionários. Os cards (total_geral, departamentos_ativos,
// com_movimentacao) contam todos os funcionários da unidade, não só os da busca.
export async function carregarDadosFuncionarios({ pagina, quantidade, busca }) {
  const resp = await api.get(
    `/funcionario-estoque?${new URLSearchParams({ pagina, quantidade, ...(busca && { busca }) })}`
  );
  return {
    funcionarios: (resp?.funcionarios ?? []).map(normalizarFuncionario),
    totalPaginas: Math.max(1, resp?.pagina_final ?? 1),
    resumo: {
      totalFuncionarios: resp?.total_geral ?? 0,
      departamentosAtivos: resp?.departamentos_ativos ?? 0,
      comMovimentacao: resp?.com_movimentacao ?? 0,
    },
  };
}
