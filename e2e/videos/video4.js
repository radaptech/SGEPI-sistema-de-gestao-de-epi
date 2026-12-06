// Vídeo 4 do SGEPI: estoque por lote, entrega pelo lote que vence primeiro e bloqueio de CA vencido.
// Como rodar: ver gravador.js. Cada gravação dá entrada num lote de respirador e entrega 4 dele (só no dev).
const { chamarApi } = require("../tests/apoio");
const gravar = require("./gravador");

const AVENTAL = "Avental de proteção";
const CA_VENCIDO = "44784"; // real, VENCIDO na base do MTE desde 18/09/2025
// nota e lote mudam a cada gravação: o sistema recusa a mesma nota duas vezes do mesmo fornecedor
const n = Date.now() % 900;
const NOTA = String(18100 + n);
const LOTE = `L${2700 + n}`;

const lista = (r) => (Array.isArray(r) ? r : Object.values(r || {}).find(Array.isArray) || []);

gravar({
  arquivo: "sgepi-estoque-lote-ca.mp4",

  // um EPI comprado com o CA em dia e que venceu depois, com saldo no estoque
  preparar: async (page, sql) => {
    const api = (m, r, c) => chamarApi(page, m, r, c);
    if (!lista(await api("GET", "/epis")).some((e) => e.nome === AVENTAL)) {
      const protecao = lista(await api("GET", "/protecoes")).find((p) => p.nome === "Proteção do tronco");
      const unico = lista(await api("GET", "/tamanhos")).find((t) => t.tamanho === "Único");
      // o cadastro recusa CA vencido: entra com validade futura e o banco recebe a real logo abaixo
      await api("POST", "/gerencial/cadastro-epi", {
        nome: AVENTAL, ca: CA_VENCIDO, fabricante: "Tres Fortes EPIs", descricao: "", id_protecao: protecao.id,
        alerta_minimo: 3, vida_util_dias: 180, data_validade_ca: "31/12/2029", id_tamanho: [unico.id],
      });
      const epi = lista(await api("GET", "/epis")).find((e) => e.nome === AVENTAL);
      const fornecedor = lista(await api("GET", "/fornecedores"))[0];
      await api("POST", "/gerencial/cadastrar-entrada", {
        idfornecedor: fornecedor.id, nota_fiscal_numero: "16021", nota_fiscal_serie: "1", data_emissao: "10/03/2025",
        itens: [{ id_epi: epi.id, id_tamanho: unico.id, quantidade: 15, data_fabricacao: "01/02/2025", data_validade: "31/01/2030", lote: "L2290", valor_unitario: "32.50" }],
      });
    }
    // tira os lotes de respirador das gravações anteriores: na tela ficam só o de 2029 e o que o vídeo lança
    sql(`UPDATE entrada_epi_item SET ativo = false WHERE data_validade = '2027-03-31'
         AND tenant_id = (SELECT id FROM empresas WHERE subdominio = 'metalurgica-horizonte')`);
    sql(`UPDATE epi SET validade_ca = (SELECT validade FROM caepi WHERE ca = '${CA_VENCIDO}')
         WHERE ca = '${CA_VENCIDO}' AND tenant_id = (SELECT id FROM empresas WHERE subdominio = 'metalurgica-horizonte')`);
  },

  roteiro: ({ page, clicar, digitar, destacar, tirarDestaque, telaCheia, irPara, modal, escolher, assinar, marca }) => {
    const data = async (campo, valor) => {
      await clicar(campo, 200);
      await campo.fill(valor);
      await page.waitForTimeout(300);
    };
    const linhasDoLote = () => page.locator("tbody tr").filter({ hasText: LOTE });
    async function buscarNoEstoque(texto) {
      await irPara("Estoque");
      await digitar(page.getByPlaceholder("Pesquisar lotes, nomes ou fabricantes..."), texto);
      await page.waitForTimeout(800);
    }
    async function novaEntrega(nome, epi) {
      await irPara("Entregas");
      await clicar(page.getByRole("button", { name: "Nova Entrega" }));
      const m = modal("Nova entrega");
      await digitar(m.getByPlaceholder("Buscar nome ou matrícula..."), nome.split(" ")[0]);
      await clicar(m.getByRole("button", { name: nome }));
      const selects = m.getByRole("combobox");
      await escolher(selects.nth(0), epi);
      await escolher(selects.nth(1), /^Único \(Estoque/);
      return m;
    }

    return [
      {
        texto: "Entregar EPI com CA vencido dá multa na fiscalização. Veja como o SGEPI cuida do estoque para isso não acontecer.",
        acao: async () => {
          await telaCheia(marca("Estoque por lote e CA sempre em dia"), "#0b0d10");
          await page.waitForTimeout(3500);
          await telaCheia("", "#0b0d10");
        },
      },
      {
        texto: "Chegou material? Lance a nota fiscal: o fornecedor e o número da nota.",
        acao: async () => {
          await irPara("Entradas");
          await clicar(page.getByRole("button", { name: "Nova Entrada" }));
          const m = modal("Nova Entrada");
          await escolher(m.getByRole("combobox").nth(0), "Distribuidora Segura");
          await digitar(m.getByPlaceholder("Ex: 12345"), NOTA);
        },
      },
      {
        texto: "Cada item entra com o seu lote, a data de fabricação e a validade.",
        acao: async () => {
          const m = modal("Nova Entrada");
          const selects = m.getByRole("combobox");
          await escolher(selects.nth(1), "Respirador PFF2");
          await escolher(selects.nth(2), "Único");
          const qtd = m.locator('input[type="number"]').first();
          await clicar(qtd, 200);
          await qtd.fill("");
          await qtd.pressSequentially("100", { delay: 85 });
          await digitar(m.getByPlaceholder("0.00"), "4.90");
          await digitar(m.getByPlaceholder("Ex: L001"), LOTE);
          const datas = m.locator('input[type="date"]');
          await data(datas.nth(1), "2026-09-01");
          await data(datas.nth(2), "2027-03-31");
          await clicar(m.getByRole("button", { name: "Incluir Item" }));
        },
      },
      {
        texto: "Finalizou, e o saldo já está no estoque.",
        acao: async () => {
          await clicar(modal("Nova Entrada").getByRole("button", { name: "Finalizar Entrada" }));
          await page.getByRole("heading", { name: "Nova Entrada", exact: true }).waitFor({ state: "hidden", timeout: 15000 });
        },
      },
      {
        texto: "No estoque, cada lote aparece separado, com a validade e o saldo. O respirador agora tem dois lotes: um vence em 2027, o outro em 2029.",
        acao: async () => {
          await buscarNoEstoque("Respirador");
          await destacar(linhasDoLote().first());
          await page.waitForTimeout(2500);
          await destacar(page.locator("tbody tr").filter({ hasText: "Respirador" }).filter({ hasNotText: LOTE }).first());
          await page.waitForTimeout(2000);
          await tirarDestaque();
        },
      },
      {
        texto: "Na entrega, ninguém precisa escolher o lote.",
        acao: async () => {
          const m = await novaEntrega("Rafael Nogueira", "Respirador PFF2");
          const qtd = m.locator('input[type="number"]');
          await clicar(qtd, 200);
          await qtd.fill("4");
          await clicar(m.getByRole("button", { name: "Adicionar" }));
        },
      },
      {
        texto: "O trabalhador assina, e o sistema tira sempre do lote que vence primeiro.",
        acao: async () => {
          await assinar();
          await clicar(modal("Nova entrega").getByRole("button", { name: "Confirmar Entrega" }));
          await page.getByRole("heading", { name: "Nova entrega", exact: true }).waitFor({ state: "hidden", timeout: 15000 });
        },
      },
      {
        texto: "Os quatro respiradores saíram do lote de 2027. O de 2029 continua guardado. Nada vence esquecido no almoxarifado.",
        acao: async () => {
          await buscarNoEstoque("Respirador");
          await destacar(linhasDoLote().first());
          await page.waitForTimeout(3000);
          await tirarDestaque();
        },
      },
      {
        texto: "E se o CA do EPI venceu? Este avental foi comprado com o CA em dia, mas o certificado venceu depois.",
        acao: async () => {
          const m = await novaEntrega("Diego Antunes", AVENTAL);
          await clicar(m.getByRole("button", { name: "Adicionar" }));
          await assinar();
        },
      },
      {
        texto: "Na hora de confirmar, o sistema bloqueia a entrega e diz qual EPI e quando o CA venceu.",
        acao: async () => {
          await clicar(modal("Nova entrega").getByRole("button", { name: "Confirmar Entrega" }));
          const aviso = page.locator(".Toastify__toast--error").first();
          await aviso.waitFor();
          await page.waitForTimeout(300);
          await destacar(aviso);
          await page.waitForTimeout(3500);
          await tirarDestaque();
        },
        depois: async () => {
          await page.keyboard.press("Escape");
          await page.waitForTimeout(300);
        },
      },
      {
        texto: "SGEPI: estoque por lote e CA sempre em dia. Agende uma demonstração em radaptech.com.br.",
        acao: async () => {
          await telaCheia(marca("Agende uma demonstração<br><span style='color:#fff;font-weight:700'>radaptech.com.br/sistema-epi</span>"), "#0b0d10");
          await page.waitForTimeout(2000);
        },
        final: 1500,
        semLegenda: true,
      },
    ];
  },
});
