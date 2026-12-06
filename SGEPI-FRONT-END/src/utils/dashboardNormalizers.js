// EPI de /epis-dashbord (as somas do dashboard já vêm prontas de /dashboard-resumo e /dashboard-indicadores).
export function normalizarEpi(item) {
  return {
    id: item.id,
    nome: item.nome,
    alerta_minimo: item.alerta_minimo,
    ca: item.ca,
    validade_ca: item.validade_ca, // DD/MM/YYYY
    situacao_ca: item.situacao_ca, // situação na base do MTE (vazio se o CA não está nela)
  };
}
