import { useEffect, useMemo, useState } from "react";
import { api } from "../services/api";
import { listar } from "../services/listas";

import { diasAte } from "../utils/dashboardFormatters";
import { normalizarEpi } from "../utils/dashboardNormalizers";

export const DIAS_ALERTA_CA = 30;
export const DIAS_ALERTA_TROCA = 7;

const RESUMO_VAZIO = { entregas_mes: 0, devolucoes_hoje: 0, entradas_registradas: 0, estoque: [], estoque_baixo: [] };

// Estoque, entregas do mês e estoque baixo chegam somados de /dashboard-resumo; as listas que
// ainda vêm inteiras são pequenas (EPIs, trocas e faltas pendentes, unidades).
export function useDashboardResumo() {
  const [servidor, setServidor] = useState(RESUMO_VAZIO);
  const [epis, setEpis] = useState([]);
  const [trocas, setTrocas] = useState([]);
  const [faltasKit, setFaltasKit] = useState([]);
  const [unidades, setUnidades] = useState([]);
  const [carregandoResumo, setCarregandoResumo] = useState(true);

  const carregarResumo = async () => {
    setCarregandoResumo(true);
    try {
      const [resumo, listaEpis, listaTrocas, listaFaltasKit, listaUnidades] = await Promise.all([
        api.get("/dashboard-resumo").catch(() => RESUMO_VAZIO), // o api.js já mostrou o erro
        listar("/epis-dashbord"),
        listar(`/trocas-pendentes?dias=${DIAS_ALERTA_TROCA}`),
        listar("/faltas-kit"),
        listar("/unidades"),
      ]);
      setServidor(resumo ?? RESUMO_VAZIO);
      setEpis(listaEpis.map(normalizarEpi));
      setTrocas(listaTrocas);
      setFaltasKit(listaFaltasKit);
      setUnidades(listaUnidades);
    } finally {
      setCarregandoResumo(false);
    }
  };

  useEffect(() => {
    carregarResumo();
  }, []);

  const estoque = useMemo(
    () =>
      servidor.estoque.map((s) => ({
        id: `${s.id_epi}-${s.id_tamanho}`,
        item: s.item,
        tamanho: s.tamanho,
        quantidade: s.quantidade,
        valorTotal: s.valor_total,
      })),
    [servidor]
  );

  // já vem ordenado por item e tamanho
  const estoqueDetalhado = useMemo(() => estoque.filter((s) => s.quantidade >= 0), [estoque]);

  const valorEstoqueDetalhado = useMemo(
    () => estoque.filter((s) => s.quantidade > 0).sort((a, b) => b.valorTotal - a.valorTotal),
    [estoque]
  );

  // estoque baixo por unidade, EPI e tamanho (soma dos lotes contra o alerta mínimo do EPI)
  const alertasDetalhados = useMemo(
    () =>
      servidor.estoque_baixo.map((s) => ({
        id: `${s.id_unidade}-${s.id_epi}-${s.id_tamanho}`,
        idUnidade: s.id_unidade,
        item: s.item,
        tamanho: s.tamanho,
        unidade: s.unidade,
        quantidade: s.quantidade,
        alertaMinimo: s.alerta_minimo,
      })),
    [servidor]
  );

  // CA vencido, vencendo nos próximos DIAS_ALERTA_CA dias, ou cancelado/suspenso no MTE
  const caVencendoDetalhado = useMemo(() => {
    return epis
      .map((epi) => ({
        id: epi.id, item: epi.nome, ca: epi.ca, validade: epi.validade_ca, dias: diasAte(epi.validade_ca),
        bloqueadoMte: ["CANCELADO", "SUSPENSO"].includes(epi.situacao_ca) ? epi.situacao_ca : null,
      }))
      .filter((item) => item.bloqueadoMte || (item.dias !== null && item.dias <= DIAS_ALERTA_CA))
      .sort((a, b) => Boolean(b.bloqueadoMte) - Boolean(a.bloqueadoMte) || a.dias - b.dias);
  }, [epis]);

  // já vem filtrado e ordenado pelo back-end (/trocas-pendentes)
  const trocasDetalhadas = useMemo(() => {
    return trocas.map((t) => ({
      id: `${t.funcionario_id}-${t.epi_id}`,
      funcionario: t.funcionario_nome,
      matricula: t.matricula,
      item: t.epi_nome,
      emPosse: t.em_posse,
      ultimaEntrega: t.ultima_entrega,
      venceEm: t.vence_em,
      dias: diasAte(t.vence_em),
    }));
  }, [trocas]);

  // funcionários com menos EPI em posse do que o kit da função pede (/faltas-kit)
  const faltasKitDetalhadas = useMemo(() => {
    return faltasKit.map((f) => ({
      id: `${f.funcionario_id}-${f.epi_id}`,
      funcionario: f.funcionario_nome,
      matricula: f.matricula,
      funcao: f.funcao_nome,
      item: f.epi_nome,
      exigido: f.exigido,
      emPosse: f.em_posse,
    }));
  }, [faltasKit]);

  const resumo = useMemo(
    () => ({
      totalItens: estoque.reduce((acc, s) => acc + s.quantidade, 0),
      valorTotal: estoque.reduce((acc, s) => acc + s.valorTotal, 0),
      entregasMes: servidor.entregas_mes,
      devolucoesHoje: servidor.devolucoes_hoje,
      entradasRegistradas: servidor.entradas_registradas,
      alertas: alertasDetalhados.length,
      caVencendo: caVencendoDetalhado.length,
      trocas: trocasDetalhadas.length,
      faltasKit: new Set(faltasKit.map((f) => f.funcionario_id)).size,
    }),
    [servidor, estoque, alertasDetalhados, caVencendoDetalhado, trocasDetalhadas, faltasKit]
  );

  return {
    epis,
    faltasKit,
    unidades,
    carregandoResumo,
    resumo,
    estoqueDetalhado,
    alertasDetalhados,
    caVencendoDetalhado,
    trocasDetalhadas,
    faltasKitDetalhadas,
    valorEstoqueDetalhado,
    carregarResumo,
  };
}
