// Vídeo 1 do SGEPI: visão geral, do cadastro do EPI à ficha em PDF. Como rodar: ver gravador.js.
const { execFileSync } = require("child_process");
const fs = require("fs");
const path = require("path");
const gravar = require("./gravador");

gravar({
  arquivo: "sgepi-visao-geral.mp4",
  roteiro: ({ page, SAIDA, clicar, digitar, destacar, tirarDestaque, telaCheia, irPara, modal, escolher, assinar, marca }) => [
    {
      texto: "Ainda controla a entrega de EPI em ficha de papel ou planilha? Veja como o SGEPI resolve isso.",
      acao: async () => {
        await telaCheia(marca("Gestão de EPI com assinatura digital"), "#0b0d10");
        await page.waitForTimeout(3200);
        await telaCheia("", "#0b0d10");
      },
    },
    {
      texto: "Logo na entrada, o painel mostra quanto a empresa gastou com EPI, quem está com o kit completo da função e quais CAs vão vencer.",
      acao: async () => {
        await destacar(page.getByText(/^Custo em EPI ·/).locator("xpath=../.."));
        await page.waitForTimeout(2300);
        await destacar(page.getByText("Kit completo", { exact: true }).locator("xpath=../.."));
        await page.waitForTimeout(2300);
        await destacar(page.getByText("CAs a vencer em 90 dias", { exact: true }).locator("xpath=../.."));
        await page.waitForTimeout(1800);
        await tirarDestaque();
        await page.mouse.wheel(0, 900);
        await page.waitForTimeout(1200);
        await page.mouse.wheel(0, -900);
      },
    },
    {
      texto: "Para cadastrar um EPI, basta digitar o número do CA. O sistema consulta a base do Ministério do Trabalho e preenche o fabricante e a validade sozinho.",
      acao: async () => {
        await irPara("Administração");
        await clicar(page.getByRole("tab", { name: "EPIs" }));
        await clicar(page.getByRole("button", { name: "Cadastrar Novo EPI" }));
        const m = modal("Cadastrar Novo EPI");
        await digitar(m.getByPlaceholder("Apenas números"), "39218");
        await clicar(m.getByRole("button", { name: "Buscar", exact: true }));
        await page.waitForTimeout(900);
        await destacar(m.getByPlaceholder("Ex: Capacete de segurança"));
        await page.waitForTimeout(1500);
        await destacar(m.getByPlaceholder("Ex: 3M"));
        await page.waitForTimeout(1500);
        await destacar(m.locator('input[type="date"]').first());
        await page.waitForTimeout(1800);
        await tirarDestaque();
      },
      depois: async () => {
        await page.keyboard.press("Escape");
        await page.waitForTimeout(300);
        if (await modal("Cadastrar Novo EPI").isVisible()) await clicar(modal("Cadastrar Novo EPI").getByRole("button", { name: "Cancelar" }));
      },
    },
    {
      texto: "Na hora da entrega, escolha o funcionário e os EPIs. O saldo de cada tamanho aparece na tela.",
      acao: async () => {
        await irPara("Entregas");
        await clicar(page.getByRole("button", { name: "Nova Entrega" }));
        const m = modal("Nova entrega");
        await digitar(m.getByPlaceholder("Buscar nome ou matrícula..."), "Diego");
        await clicar(m.getByRole("button", { name: "Diego Antunes" }));
        const selects = m.getByRole("combobox");
        await escolher(selects.nth(0), "Botina de segurança");
        await escolher(selects.nth(1), /^42 \(Estoque/);
        await clicar(m.getByRole("button", { name: "Adicionar" }));
      },
    },
    {
      texto: "O trabalhador assina com o dedo, no celular ou no tablet. Sem papel e sem caneta.",
      acao: assinar,
    },
    {
      texto: "Confirmou, está registrado: data, quantidade, lote e assinatura. E se o CA estiver vencido, o sistema bloqueia a entrega.",
      acao: async () => {
        await clicar(modal("Nova entrega").getByRole("button", { name: "Confirmar Entrega" }));
        await page.getByRole("heading", { name: "Nova entrega", exact: true }).waitFor({ state: "hidden", timeout: 15000 });
        await page.waitForTimeout(800);
        await destacar(page.locator("tbody tr").first());
        await page.waitForTimeout(2500);
        await tirarDestaque();
      },
    },
    {
      texto: "A ficha de EPI sai em PDF na hora, pronta para a fiscalização e para a defesa em processo trabalhista.",
      acao: async () => {
        const [download] = await Promise.all([page.waitForEvent("download"), clicar(page.locator("tbody tr").first().getByRole("button").last())]);
        const pdf = path.join(SAIDA, "ficha.pdf");
        await download.saveAs(pdf);
        execFileSync("pdftoppm", ["-png", "-r", "110", "-f", "1", "-l", "1", "-singlefile", pdf, path.join(SAIDA, "ficha")]);
        const img = fs.readFileSync(path.join(SAIDA, "ficha.png")).toString("base64");
        await telaCheia(
          `<div style="position:absolute;inset:0;overflow:hidden;display:flex;justify-content:center">
             <img src="data:image/png;base64,${img}" style="width:62%;margin-top:30px;box-shadow:0 20px 60px rgba(0,0,0,.5);border-radius:4px;animation:v-sobe .6s ease-out,v-desce 5s 1s ease-in-out forwards">
           </div>
           <style>@keyframes v-sobe{from{transform:translateY(40px);opacity:0}to{transform:none;opacity:1}}
             @keyframes v-desce{to{transform:translateY(-38%)}}</style>`,
          "rgba(11,13,16,.82)"
        );
        await page.waitForTimeout(5500);
      },
      depois: () => telaCheia("", "rgba(11,13,16,.82)"),
    },
    {
      texto: "O estoque é controlado por lote e validade, e o sistema avisa quando um item está acabando.",
      acao: async () => {
        await irPara("Estoque");
        await page.waitForTimeout(1200);
        await destacar(page.getByText("Estoque baixo", { exact: true }).locator("xpath=../.."));
        await page.waitForTimeout(1500);
        await tirarDestaque();
        await clicar(page.getByText("Estoque baixo", { exact: true }));
      },
    },
    {
      texto: "SGEPI: gestão de EPI com assinatura digital. Agende uma demonstração em radaptech.com.br.",
      acao: async () => {
        await telaCheia(marca("Agende uma demonstração<br><span style='color:#fff;font-weight:700'>radaptech.com.br/sistema-epi</span>"), "#0b0d10");
        await page.waitForTimeout(2000);
      },
      final: 1500,
      semLegenda: true,
    },
  ],
});
