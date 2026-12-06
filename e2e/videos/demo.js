// Empresa fictícia para gravar os vídeos do SGEPI: "Metalúrgica Horizonte", com funcionários,
// EPIs (CAs reais da base do MTE), estoque e entregas dos últimos meses para o dashboard ter o que mostrar.
// Roda contra o docker-compose.dev.yml. Se a empresa já existe, não faz nada.
//   node videos/demo.js
const { chromium } = require("@playwright/test");
const { SUPER_EMAIL, SUPER_SENHA, entrar, chamarApi, gerarCnpj } = require("../tests/apoio");

const EMPRESA = "Metalúrgica Horizonte";
const SUB = "metalurgica-horizonte";
const ADMIN = { nome: "Carla Mendes", email: "carla@horizonte.demo", senha: "Demo@2026" };
const BASE = "http://painel-homologacao.localhost";
const urlEmpresa = `http://${SUB}.localhost/`;

const lista = (r) => (Array.isArray(r) ? r : Object.values(r || {}).find(Array.isArray) || []);
const br = (d) => d.toLocaleDateString("pt-BR", { timeZone: "UTC" });
const diasAtras = (n) => new Date(Date.now() - n * 864e5);

function gerarCpf(i) {
  const n = String(31415926 + i * 7919).padStart(9, "0").slice(0, 9).split("").map(Number);
  const dv = (b) => {
    const r = (b.reduce((s, d, k) => s + d * (b.length + 1 - k), 0) * 10) % 11;
    return r === 10 ? 0 : r;
  };
  n.push(dv(n));
  n.push(dv(n));
  return n.join("");
}

const DEPARTAMENTOS = {
  Produção: { Soldador: ["Rafael Nogueira", "Thiago Barros", "Leandro Pires"], "Operador de prensa": ["Marcos Vieira", "Diego Antunes", "Patrícia Lopes"] },
  Manutenção: { Mecânico: ["Eduardo Campos", "Fábio Rezende"], Eletricista: ["Gustavo Teles"] },
  Almoxarifado: { Almoxarife: ["Juliana Freitas", "Renata Moraes"] },
};

// [nome, CA, protecao (início do nome do tipo), tamanhos, preço, vida útil em dias]
const EPIS = [
  ["Capacete classe B", "45392", "Proteção da cabeça", ["Único"], 38.9, 730],
  ["Óculos de proteção incolor", "52997", "Proteção dos olhos", ["Único"], 9.5, 90],
  ["Protetor auricular tipo plug", "39812", "Proteção auditiva", ["Único"], 2.3, 30],
  ["Botina de segurança", "42748", "Proteção dos membros inferiores", ["38", "40", "42", "44"], 119.0, 365],
  ["Luva de vaqueta", "53535", "Proteção dos membros superiores", ["M", "G"], 14.8, 60],
  ["Respirador PFF2", "39218", "Proteção respiratória", ["Único"], 4.9, 15],
  ["Luva anticorte", "47048", "Proteção dos membros superiores", ["M", "G"], 22.0, 90], // CA vence em dezembro
];

// kit de cada função (nome do EPI → quantidade)
const KITS = {
  Soldador: ["Capacete classe B", "Óculos de proteção incolor", "Botina de segurança", "Luva de vaqueta", "Respirador PFF2"],
  "Operador de prensa": ["Capacete classe B", "Protetor auricular tipo plug", "Botina de segurança", "Luva anticorte"],
  Mecânico: ["Óculos de proteção incolor", "Botina de segurança", "Luva de vaqueta"],
  Eletricista: ["Capacete classe B", "Botina de segurança"],
  Almoxarife: ["Botina de segurança", "Luva de vaqueta"],
};

// assinatura desenhada num canvas, em data URL, como o front manda
async function assinatura(page, semente) {
  return page.evaluate((s) => {
    const c = document.createElement("canvas");
    c.width = 400;
    c.height = 150;
    const g = c.getContext("2d");
    g.lineWidth = 3;
    g.strokeStyle = "#1a1a2e";
    g.beginPath();
    g.moveTo(40, 90);
    for (let x = 40; x < 340; x += 12) g.lineTo(x, 75 + Math.sin(x / (14 + s)) * 30 + Math.cos(x / 9) * 8);
    g.stroke();
    return c.toDataURL("image/png");
  }, semente % 7);
}

(async () => {
  const browser = await chromium.launch();
  const page = await (await browser.newContext()).newPage();

  await page.goto(BASE);
  await entrar(page, SUPER_EMAIL, SUPER_SENHA);
  await page.getByRole("heading", { name: "Gestão da Plataforma" }).waitFor();
  const empresas = await chamarApi(page, "GET", "/master/dashboard/dados-empresas");
  if (empresas.some((e) => e.nome === EMPRESA)) {
    console.log(`"${EMPRESA}" já existe: ${urlEmpresa} (${ADMIN.email} / ${ADMIN.senha})`);
    return browser.close();
  }

  await chamarApi(page, "POST", "/painel/cadastrar-empresa", {
    nome_fantasia: EMPRESA, cnpj: gerarCnpj(), responsavel: ADMIN.nome, email: "contato@horizonte.demo",
    plano: "plano de testes", status: "Ativa", vencimento: "31/12/2099",
  });
  const empresa = (await chamarApi(page, "GET", "/master/dashboard/dados-empresas")).find((e) => e.nome === EMPRESA);
  await chamarApi(page, "POST", "/master/dashboard/salvar-usuarios", { ...ADMIN, role: "admin", empresa_id: empresa.id });

  await page.goto(urlEmpresa);
  await entrar(page, ADMIN.email, ADMIN.senha);
  await page.getByRole("button", { name: "Estoque" }).first().waitFor();
  const api = (m, r, c) => chamarApi(page, m, r, c);

  // tamanhos, fornecedor, departamentos, funções, funcionários
  const nomesTamanho = [...new Set(EPIS.flatMap((e) => e[3]))];
  for (const t of nomesTamanho) await api("POST", "/gerencial/cadastro-tamanho", { tamanho: t });
  const tamanhos = Object.fromEntries(lista(await api("GET", "/tamanhos")).map((t) => [t.tamanho, t.id]));
  await api("POST", "/gerencial/cadastro-fornecedores", {
    razao_social: "Distribuidora Segura EPI LTDA", nome_fantasia: "Distribuidora Segura", cnpj: gerarCnpj(), inscricao_estadual: "123456789",
  });
  const fornecedor = lista(await api("GET", "/fornecedores"))[0];

  const protecoes = lista(await api("GET", "/protecoes"));
  const epis = {};
  for (const [nome, ca, protecao, tams, , vida] of EPIS) {
    const p = protecoes.find((x) => x.nome.startsWith(protecao));
    if (!p) throw new Error(`proteção "${protecao}" não encontrada: ${protecoes.map((x) => x.nome)}`);
    const caepi = await api("GET", `/gerencial/caepi/${ca}`).catch(() => null);
    await api("POST", "/gerencial/cadastro-epi", {
      nome, ca, fabricante: caepi?.fabricante || "Fabricante", descricao: "", id_protecao: p.id,
      alerta_minimo: nome.startsWith("Respirador") ? 80 : 10, vida_util_dias: vida,
      data_validade_ca: caepi?.validade || "31/12/2029", id_tamanho: tams.map((t) => tamanhos[t]),
    });
  }
  for (const e of lista(await api("GET", "/epis"))) epis[e.nome] = e;

  const funcionarios = [];
  let i = 0;
  for (const [dep, funcoes] of Object.entries(DEPARTAMENTOS)) {
    await api("POST", "/gerencial/cadastro-departamento", { departamento: dep });
    const idDep = lista(await api("GET", "/departamentos")).find((d) => d.departamento === dep).id;
    for (const [funcao, pessoas] of Object.entries(funcoes)) {
      await api("POST", "/gerencial/cadastro-funcao", { funcao, id_departamento: idDep });
      const idFuncao = lista(await api("GET", "/funcoes")).find((f) => f.cargo === funcao).id;
      await api("PUT", `/gerencial/funcao/${idFuncao}/kit`, { itens: KITS[funcao].map((n) => ({ id_epi: epis[n].id, quantidade: 1 })) });
      for (const nome of pessoas) {
        await api("POST", "/gerencial/cadastro-funcionario", { nome, id_departamento: idDep, id_funcao: idFuncao, cpf: gerarCpf(i++) });
        funcionarios.push({ nome, funcao });
      }
    }
  }
  const idsFuncionario = Object.fromEntries(lista(await api("GET", "/funcionarios")).map((f) => [f.nome, f.id]));

  // estoque: uma nota há 6 meses com tudo
  const itensEntrada = EPIS.flatMap(([nome, , , tams, preco]) =>
    tams.map((t) => ({
      id_epi: epis[nome].id, id_tamanho: tamanhos[t], quantidade: nome.startsWith("Respirador") ? 120 : nome.startsWith("Protetor") ? 200 : 40,
      data_fabricacao: br(diasAtras(260)), data_validade: br(new Date(Date.UTC(2029, 5, 30))), lote: `L${2600 + epis[nome].id}`, valor_unitario: String(preco),
    }))
  );
  await api("POST", "/gerencial/cadastrar-entrada", {
    idfornecedor: fornecedor.id, nota_fiscal_numero: "18452", nota_fiscal_serie: "1", data_emissao: br(diasAtras(180)), itens: itensEntrada,
  });

  // entregas: o kit de cada funcionário ao longo dos últimos 5 meses, e reposições de descartáveis
  const tamanhoDe = (nome, k) => {
    const t = EPIS.find((e) => e[0] === nome)[3];
    return tamanhos[t[k % t.length]];
  };
  let s = 0;
  for (const [k, f] of funcionarios.entries()) {
    const dias = [170 - k * 11, 100 - k * 6, 45 - k * 3, k % 5]; // kit espalhado de jul a out; reposições até esta semana
    for (const [j, d] of dias.entries()) {
      const nomes = j === 0 ? KITS[f.funcao] : KITS[f.funcao].filter((n) => /Respirador|Protetor|Luva|Óculos/.test(n));
      if (!nomes.length) continue;
      await api("POST", "/cadastro-entregas", {
        id_funcionario: idsFuncionario[f.nome], data_entrega: br(diasAtras(d)), assinatura_digital: await assinatura(page, s++),
        itens: nomes.map((n) => ({ id_epi: epis[n].id, id_tamanho: tamanhoDe(n, k), quantidade: /Respirador|Protetor/.test(n) ? 4 : 1 })),
      });
    }
  }

  console.log(`Pronto: ${urlEmpresa} (${ADMIN.email} / ${ADMIN.senha}), ${funcionarios.length} funcionários, ${EPIS.length} EPIs`);
  await browser.close();
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
