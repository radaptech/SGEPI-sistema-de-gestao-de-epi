import { useEffect, useState } from "react";
import { carregarDadosFuncionarios } from "../services/funcionarioService";

const ITENS_POR_PAGINA = 6;

// Busca e página vão para o back (/funcionario-estoque paginado): a tela não baixa mais
// todos os funcionários com o histórico de entregas.
export function useFuncionarios() {
  const [funcionariosVisiveis, setFuncionariosVisiveis] = useState([]);
  const [resumo, setResumo] = useState({ totalFuncionarios: 0, departamentosAtivos: 0, comMovimentacao: 0 });
  const [totalPaginas, setTotalPaginas] = useState(1);
  const [busca, setBuscaDigitada] = useState("");
  const [buscaAplicada, setBuscaAplicada] = useState("");
  const [paginaAtual, setPaginaAtual] = useState(1);
  const [carregando, setCarregando] = useState(true);
  const [erroTela, setErroTela] = useState("");

  const [funcionarioDetalhe, setFuncionarioDetalhe] = useState(null);

  // espera a pessoa parar de digitar antes de consultar o back
  useEffect(() => {
    const t = setTimeout(() => setBuscaAplicada(busca.trim()), 300);
    return () => clearTimeout(t);
  }, [busca]);

  useEffect(() => {
    let atual = true; // resposta de uma busca antiga não sobrescreve a nova
    setCarregando(true);
    setErroTela("");
    carregarDadosFuncionarios({ pagina: paginaAtual, quantidade: ITENS_POR_PAGINA, busca: buscaAplicada })
      .then((dados) => {
        if (!atual) return;
        setFuncionariosVisiveis(dados.funcionarios);
        setTotalPaginas(dados.totalPaginas);
        setResumo(dados.resumo);
      })
      .catch(() => {
        if (!atual) return;
        setErroTela("Não foi possível carregar a tela de funcionários.");
        setFuncionariosVisiveis([]);
      })
      .finally(() => atual && setCarregando(false));
    return () => { atual = false; };
  }, [paginaAtual, buscaAplicada]);

  function atualizarBusca(valor) {
    setBuscaDigitada(valor);
    setPaginaAtual(1);
  }

  return {
    busca,
    setBusca: atualizarBusca,
    paginaAtual,
    setPaginaAtual,
    totalPaginas,
    carregando,
    erroTela,
    funcionarioDetalhe,
    setFuncionarioDetalhe,
    funcionariosVisiveis,
    resumo,
  };
}
