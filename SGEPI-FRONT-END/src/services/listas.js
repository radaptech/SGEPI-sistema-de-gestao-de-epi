import { api } from "./api";

// Contrato das rotas de listagem: as paginadas devolvem um objeto e a lista fica nesta chave.
// As outras (/tamanhos, /motivos, /devolucao, os *-dashbord...) devolvem o array direto.
const CHAVE_DA_LISTA = {
  "/departamentos": "departamentos",
  "/entradas": "entradas",
  "/entregas": "entregas",
  "/epis": "epis",
  "/fornecedores": "fornecedores",
  "/funcionarios": "funcionarios",
  "/funcoes": "funcoes",
};

// Busca uma listagem e devolve sempre um array. Erro vira lista vazia: o api.js já mostrou o toast.
// O "?? []" cobre slice nil do Go, que sai como null no JSON.
// Rota paginada: o back entrega no máximo 100 por página, então busca a 1ª e depois as outras
// em paralelo (selects e telas que filtram no front precisam da lista inteira).
// Com { todas: false } fica só na 1ª página.
// ponytail: tenant com milhares de funcionários baixa tudo (~30 páginas); se pesar, trocar os
// selects por busca no servidor (?busca=).
export async function listar(rota, { todas = true } = {}) {
  try {
    const [caminho, consulta] = rota.split("?");
    const chave = CHAVE_DA_LISTA[caminho];
    if (!chave) return (await api.get(rota)) ?? [];

    const params = new URLSearchParams(consulta);
    if (!params.has("quantidade")) params.set("quantidade", "100");
    const pagina = (n) => {
      params.set("pagina", n);
      return api.get(`${caminho}?${params}`);
    };

    const primeira = await pagina(1);
    const ultima = todas ? (primeira?.pagina_final ?? 1) : 1;
    const resto = await Promise.all(Array.from({ length: Math.max(0, ultima - 1) }, (_, i) => pagina(i + 2)));
    return [primeira, ...resto].flatMap((resp) => resp?.[chave] ?? []);
  } catch {
    return [];
  }
}
