import { calcularIndicadores, indicadoresPorUnidade, ultimosMeses } from "./indicadores";

test("janela de meses", () => {
  expect(ultimosMeses(3, "2026-01-15")).toEqual(["2025-11", "2025-12", "2026-01"]);
});

test("monta a série, as comparações e o top N com o que o back somou", () => {
  const ind = calcularIndicadores({
    hojeISO: "2026-11-07",
    meses: 3,
    servidor: {
      serie: [
        { mes: "2026-09", custo: 50, entregas: 2, itens: 5, sem_preco: 1 },
        { mes: "2026-11", custo: 30, entregas: 1, itens: 3, sem_preco: 0 },
      ],
      mes_anterior_ate_hoje: { custo: 10, entregas: 1 },
      custo_por_departamento: Array.from({ length: 9 }, (_, i) => ({ nome: `D${i}`, valor: 9 - i })).concat({ nome: "Zero", valor: 0 }),
      epis_mais_entregues: [{ nome: "Luva", valor: 4 }],
      funcionarios_por_unidade: [{ id_unidade: 1, total: 3 }, { id_unidade: 2, total: 1 }],
      estoque_acabando: [{ id_epi: 7, item: "Luva", saldo: 3, dias: 27 }],
    },
    faltasKit: [{ funcionario_id: 10 }, { funcionario_id: 10 }],
    epis: [
      { id: 1, nome: "Bota", ca: "1", validade_ca: "01/01/2030", situacao_ca: "SUSPENSO" },
      { id: 2, nome: "Óculos", ca: "2", validade_ca: "01/01/2030", situacao_ca: "" },
    ],
  });

  // outubro sem entrega entra zerado; o mês atual é parcial
  expect(ind.serie.map((s) => [s.mes, s.custo, s.parcial])).toEqual([
    ["2026-09", 50, false],
    ["2026-10", 0, false],
    ["2026-11", 30, true],
  ]);
  expect(ind.mesAtual).toMatchObject({ rotulo: "nov/26", custo: 30, entregas: 1 });
  expect(ind.mesAnteriorAteHoje).toEqual({ rotulo: "1–7 out", custo: 10, entregas: 1 });
  expect(ind.totalFuncionarios).toBe(4);
  expect(ind.funcionariosComFalta).toBe(1);
  expect(ind.conformidade).toBe(75);
  // 9 departamentos com valor: 7 primeiros + "Outros" (2 + 1); o de valor zero sai
  expect(ind.custoPorDepartamento).toHaveLength(8);
  expect(ind.custoPorDepartamento.at(-1)).toEqual({ nome: "Outros", valor: 3, outros: true });
  expect(ind.caProximos.map((c) => c.item)).toEqual(["Bota"]);
  expect(ind.estoqueAcabando).toEqual([{ id: "est-7", item: "Luva", saldo: 3, dias: 27 }]);
  expect(ind.itensSemPreco).toBe(1);
});

test("visão da rede: custo, kit e estoque baixo por unidade", () => {
  const r = indicadoresPorUnidade({
    unidades: [{ id: 1, nome: "Loja 1" }, { id: 2, nome: "Loja 2" }, { id: 3, nome: "Loja 3" }],
    servidor: {
      custo_por_unidade: [{ id_unidade: 1, custo: 10 }, { id_unidade: 2, custo: 40 }],
      funcionarios_por_unidade: [{ id_unidade: 1, total: 2 }, { id_unidade: 2, total: 1 }],
    },
    faltasKit: [{ funcionario_id: 11, id_unidade: 1 }, { funcionario_id: 11, id_unidade: 1 }],
    estoqueBaixo: [{ idUnidade: 2 }],
  });

  expect(r).toEqual([
    { id: 2, nome: "Loja 2", custo: 40, funcionarios: 1, comFalta: 0, estoqueBaixo: 1, conformidade: 100 },
    { id: 1, nome: "Loja 1", custo: 10, funcionarios: 2, comFalta: 1, estoqueBaixo: 0, conformidade: 50 },
    { id: 3, nome: "Loja 3", custo: 0, funcionarios: 0, comFalta: 0, estoqueBaixo: 0, conformidade: null },
  ]);
});
