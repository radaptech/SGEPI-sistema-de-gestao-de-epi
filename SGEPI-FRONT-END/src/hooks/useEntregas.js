import { useEffect, useState } from "react";
import { temPermissao } from "../utils/permissoes";

import { listarEntregas } from "../services/entregaService";
import { normalizarEntrega } from "../utils/entregaNormalizers";

const ITENS_POR_PAGINA = 6;

// Busca, página e os números dos cards vêm do back (/entregas paginado): a tela não baixa
// mais todas as entregas do tenant.
export function useEntregas({ usuarioLogado }) {
  const [entregasVisiveis, setEntregasVisiveis] = useState([]);
  const [estatisticasTela, setEstatisticasTela] = useState({ totalEntregas: 0, totalItens: 0, totalTipos: 0 });
  const [totalPaginas, setTotalPaginas] = useState(1);

  const [busca, setBuscaDigitada] = useState("");
  const [buscaAplicada, setBuscaAplicada] = useState("");
  const [paginaAtual, setPaginaAtual] = useState(1);
  const [carregando, setCarregando] = useState(true);
  const [erroTela, setErroTela] = useState("");
  const [recarregar, setRecarregar] = useState(0);

  const [modalAberto, setModalAberto] = useState(false);

  const podeVisualizar = !usuarioLogado
    ? true
    : temPermissao(usuarioLogado, "visualizar_entregas") || temPermissao(usuarioLogado, "visualizar_estoque");

  const perfilUsuario = usuarioLogado?.role;
  const podeCadastrar = !usuarioLogado ? true : perfilUsuario === "admin" || perfilUsuario === "gerente";

  // espera a pessoa parar de digitar antes de consultar o back
  useEffect(() => {
    const t = setTimeout(() => setBuscaAplicada(busca.trim()), 300);
    return () => clearTimeout(t);
  }, [busca]);

  useEffect(() => {
    let atual = true; // resposta de uma busca antiga não sobrescreve a nova
    setCarregando(true);
    setErroTela("");
    listarEntregas({ pagina: paginaAtual, quantidade: ITENS_POR_PAGINA, busca: buscaAplicada })
      .then((resp) => {
        if (!atual) return;
        setEntregasVisiveis((resp?.entregas ?? []).map(normalizarEntrega));
        setTotalPaginas(Math.max(1, resp?.pagina_final ?? 1));
        // itens e tipos só vêm na 1ª página (o back não soma o histórico a cada página)
        setEstatisticasTela((ant) => resp?.pagina === 1
          ? { totalEntregas: resp.total ?? 0, totalItens: resp.total_itens ?? 0, totalTipos: resp.total_tipos ?? 0 }
          : { ...ant, totalEntregas: resp?.total ?? 0 });
      })
      .catch((erro) => {
        if (!atual) return;
        console.error("Erro ao carregar dados:", erro);
        setErroTela("Não foi possível carregar os dados. Verifique a conexão.");
      })
      .finally(() => atual && setCarregando(false));
    return () => { atual = false; };
  }, [paginaAtual, buscaAplicada, recarregar]);

  const setBusca = (valor) => {
    setBuscaDigitada(valor);
    setPaginaAtual(1);
  };

  const finalizarSalvamento = () => {
    setPaginaAtual(1);
    setRecarregar((n) => n + 1);
    setModalAberto(false);
  };

  return {
    busca, setBusca,
    paginaAtual, setPaginaAtual, carregando, erroTela,
    entregasVisiveis, totalPaginas,
    podeVisualizar, podeCadastrar,
    estatisticasTela,
    modalAberto, setModalAberto,
    aoSalvarEntrega: finalizarSalvamento,
  };
}
