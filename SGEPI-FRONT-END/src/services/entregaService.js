import { api } from "./api";
import { listar } from "./listas";

// página do back: {entregas, total, pagina, pagina_final, total_itens, total_tipos}
export const listarEntregas = ({ pagina, quantidade, busca }) =>
  api.get(`/entregas?${new URLSearchParams({ pagina, quantidade, ...(busca && { busca }) })}`);
export const listarFuncionariosEntrega = () => listar("/funcionarios");
export const listarEpisEntrega = () => listar("/epis");

// a resposta é só {"mensagem"}: quem chama recarrega a lista
export const criarEntrega = (payload) => api.post("/cadastro-entregas", payload);
