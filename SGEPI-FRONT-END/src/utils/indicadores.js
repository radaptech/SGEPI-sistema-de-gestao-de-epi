// Aba Indicadores do dashboard. As somas vêm prontas de /dashboard-indicadores (Dashboard.sql no back);
// aqui só se preenche a janela de meses, os rótulos, o top N e o que depende das listas pequenas
// (EPIs, faltas do kit, estoque baixo).

import { diasAte, obterHojeISO } from "./dashboardFormatters";

const MESES = ["jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"];

export function rotuloMes(anoMes) {
  const [ano, mes] = anoMes.split("-");
  return `${MESES[Number(mes) - 1]}/${ano.slice(2)}`;
}

// Os últimos `n` meses terminando no mês de `hojeISO`, do mais antigo ao atual: ["2026-06", ...]
export function ultimosMeses(n, hojeISO = obterHojeISO()) {
  const [ano, mes] = hojeISO.split("-").map(Number);
  return Array.from({ length: n }, (_, i) => {
    const d = new Date(Date.UTC(ano, mes - 1 - (n - 1 - i), 1));
    return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`;
  });
}

// Visão da rede (Fase 8 do PLANO-UNIDADES): custo no período, kit completo e estoque baixo de cada
// unidade, da que mais gasta para a que menos gasta. Só faz sentido em "Todas as unidades".
export function indicadoresPorUnidade({ unidades = [], servidor = {}, faltasKit = [], estoqueBaixo = [] }) {
  const linhas = Object.fromEntries(
    unidades.map((u) => [Number(u.id), { id: Number(u.id), nome: u.nome, custo: 0, funcionarios: 0, comFalta: 0, estoqueBaixo: 0 }])
  );
  for (const c of servidor.custo_por_unidade ?? []) if (linhas[c.id_unidade]) linhas[c.id_unidade].custo = c.custo;
  for (const f of servidor.funcionarios_por_unidade ?? []) if (linhas[f.id_unidade]) linhas[f.id_unidade].funcionarios = f.total;
  const comFalta = new Map(faltasKit.map((f) => [Number(f.funcionario_id), Number(f.id_unidade)]));
  for (const idUnidade of comFalta.values()) if (linhas[idUnidade]) linhas[idUnidade].comFalta += 1;
  for (const s of estoqueBaixo) if (linhas[s.idUnidade]) linhas[s.idUnidade].estoqueBaixo += 1;

  return Object.values(linhas)
    .map((l) => ({ ...l, conformidade: l.funcionarios ? Math.round(((l.funcionarios - l.comFalta) / l.funcionarios) * 100) : null }))
    .sort((a, b) => b.custo - a.custo || a.nome.localeCompare(b.nome));
}

function topN(linhas, n) {
  linhas = linhas.filter((l) => l.valor > 0).sort((a, b) => b.valor - a.valor);
  if (linhas.length <= n) return linhas;
  const resto = linhas.slice(n - 1).reduce((s, l) => s + l.valor, 0);
  return [...linhas.slice(0, n - 1), { nome: "Outros", valor: resto, outros: true }];
}

// `servidor` = resposta de /dashboard-indicadores?meses=N
export function calcularIndicadores({ servidor = {}, epis = [], faltasKit = [], meses = 12, hojeISO = obterHojeISO() }) {
  const janela = ultimosMeses(meses, hojeISO);
  const mesAtual = janela[janela.length - 1];
  const mesAnterior = ultimosMeses(2, hojeISO)[0];
  const doMes = Object.fromEntries((servidor.serie ?? []).map((s) => [s.mes, s]));

  const serie = janela.map((m) => ({
    mes: m,
    rotulo: rotuloMes(m),
    custo: doMes[m]?.custo ?? 0,
    entregas: doMes[m]?.entregas ?? 0,
    itens: doMes[m]?.itens ?? 0,
    parcial: m === mesAtual,
  }));
  const atual = serie[serie.length - 1];
  const diaHoje = Number(hojeISO.slice(8, 10));
  const anterior = servidor.mes_anterior_ate_hoje ?? { custo: 0, entregas: 0 };

  // Conformidade do kit: funcionários sem nenhuma falta no /faltas-kit
  const totalFuncionarios = (servidor.funcionarios_por_unidade ?? []).reduce((s, f) => s + f.total, 0);
  const comFalta = new Set(faltasKit.map((f) => Number(f.funcionario_id))).size;
  const conformidade = totalFuncionarios ? Math.round(((totalFuncionarios - comFalta) / totalFuncionarios) * 100) : null;

  // O que vem pela frente: CA vencendo em 90 dias (ou já bloqueado) e estoque que acaba em até 30 dias
  const caProximos = epis
    .map((e) => ({
      id: `ca-${e.id}`,
      item: e.nome,
      ca: e.ca,
      dias: diasAte(e.validade_ca),
      bloqueado: ["CANCELADO", "SUSPENSO"].includes(e.situacao_ca) ? e.situacao_ca : null,
    }))
    .filter((c) => c.bloqueado || (c.dias !== null && c.dias <= 90))
    .sort((a, b) => Boolean(b.bloqueado) - Boolean(a.bloqueado) || a.dias - b.dias);

  return {
    serie,
    mesAtual: { mes: mesAtual, rotulo: rotuloMes(mesAtual), custo: atual.custo, entregas: atual.entregas },
    // mesmo intervalo do mês atual (dia 1 até o dia de hoje) no mês anterior
    mesAnteriorAteHoje: {
      rotulo: `1–${diaHoje} ${MESES[Number(mesAnterior.slice(5, 7)) - 1]}`,
      custo: anterior.custo,
      entregas: anterior.entregas,
    },
    conformidade,
    totalFuncionarios,
    funcionariosComFalta: comFalta,
    custoPorDepartamento: topN(servidor.custo_por_departamento ?? [], 8),
    episMaisEntregues: topN(servidor.epis_mais_entregues ?? [], 8),
    caProximos,
    estoqueAcabando: (servidor.estoque_acabando ?? []).map((e) => ({ id: `est-${e.id_epi}`, item: e.item, saldo: e.saldo, dias: e.dias })),
    itensSemPreco: (servidor.serie ?? []).reduce((s, m) => s + m.sem_preco, 0),
  };
}
