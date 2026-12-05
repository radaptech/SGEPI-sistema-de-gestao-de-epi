import { beforeEach, expect, it, vi } from "vitest";
import { api } from "./api";
import { listar } from "./listas";

vi.mock("./api", () => ({ api: { get: vi.fn() } }));

beforeEach(() => api.get.mockReset());

it("junta todas as páginas de uma rota paginada", async () => {
  for (const pagina of [1, 2, 3]) {
    api.get.mockResolvedValueOnce({ funcionarios: [{ id: pagina }], pagina, pagina_final: 3 });
  }

  expect(await listar("/funcionarios")).toEqual([{ id: 1 }, { id: 2 }, { id: 3 }]);
  expect(api.get).toHaveBeenCalledWith("/funcionarios?quantidade=100&pagina=1");
  expect(api.get).toHaveBeenCalledWith("/funcionarios?quantidade=100&pagina=3");
  expect(api.get).toHaveBeenCalledTimes(3);
});

it("com todas:false fica na 1ª página e mantém a quantidade pedida", async () => {
  api.get.mockResolvedValue({ entradas: [{ id: 1 }], pagina: 1, pagina_final: 9 });

  expect(await listar("/entradas?quantidade=50", { todas: false })).toEqual([{ id: 1 }]);
  expect(api.get).toHaveBeenCalledOnce();
  expect(api.get).toHaveBeenCalledWith("/entradas?quantidade=50&pagina=1");
});

it("rota sem paginação devolve o array direto, e erro vira lista vazia", async () => {
  api.get.mockResolvedValueOnce([{ id: 7 }]).mockRejectedValueOnce(new Error("x"));

  expect(await listar("/tamanhos")).toEqual([{ id: 7 }]);
  expect(await listar("/epis")).toEqual([]);
});
