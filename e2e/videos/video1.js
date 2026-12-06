// Vídeo 1 do SGEPI (visão geral), gravado sozinho: cada cena tem um texto, a voz gerada pelo Piper e
// a ação no navegador, que roda no tempo da fala. Legenda e cursor são desenhados na própria página.
// Voz: Thalita (neural da Microsoft) pelo edge-tts. É grátis, mas não oficial: se parar, a mesma voz existe
// no Azure (plano gratuito de 500 mil caracteres por mês).
// Precisa da empresa de demonstração (node videos/demo.js) e de um venv com edge-tts e imageio-ffmpeg:
//   VENV=/caminho/do/venv node videos/video1.js saida/
const { chromium } = require("@playwright/test");
const { execFileSync } = require("child_process");
const fs = require("fs");
const path = require("path");
const { entrar } = require("../tests/apoio");

const SAIDA = path.resolve(process.argv[2] || "video-saida");
const VENV = process.env.VENV;
const VOZ = process.env.VOZ || "pt-BR-ThalitaMultilingualNeural";
const FFMPEG = execFileSync(`${VENV}/bin/python`, ["-c", "import imageio_ffmpeg;print(imageio_ffmpeg.get_ffmpeg_exe())"]).toString().trim();
const URL_EMPRESA = "http://metalurgica-horizonte.localhost/";
const TELA = { width: 1280, height: 720 };

// a legenda mostra o texto; a voz lê a versão com as siglas soletradas
// (escolhidas ouvindo a Thalita; PDF ela já fala certo)
const PRONUNCIA = [
  [/radaptech\.com\.br/g, "radaptéc ponto com ponto bê érre"],
  [/SGEPI/g, "ésse gê é pê í"],
  [/\bEPIs\b/g, "é pê ís"],
  [/\bEPI\b/g, "é pê í"],
  [/\bCAs\b/g, "cê ás"],
  [/\bCA\b/g, "cê á"],
];
const falado = (t) => PRONUNCIA.reduce((s, [de, para]) => s.replace(de, para), t);

const espera = (ms) => new Promise((r) => setTimeout(r, ms));

// ---- o que é desenhado na página: cursor, clique, legenda, destaque e telas cheias ----
function camadas() {
  const montar = () => {
    if (document.getElementById("v-cursor")) return;
    const css = document.createElement("style");
    css.textContent = `
      #v-cursor{position:fixed;left:0;top:0;width:22px;height:22px;z-index:2147483647;pointer-events:none;transition:transform .05s linear}
      #v-cursor svg{filter:drop-shadow(0 2px 3px rgba(0,0,0,.35))}
      .v-clique{position:fixed;width:36px;height:36px;margin:-18px 0 0 -18px;border-radius:50%;border:3px solid #1660f5;z-index:2147483646;pointer-events:none;animation:v-onda .5s ease-out forwards}
      @keyframes v-onda{from{transform:scale(.3);opacity:1}to{transform:scale(1.4);opacity:0}}
      #v-legenda{position:fixed;left:50%;bottom:28px;transform:translateX(-50%);max-width:86%;z-index:2147483645;pointer-events:none;
        background:rgba(11,13,16,.88);color:#fff;font:600 22px/1.35 system-ui,sans-serif;padding:10px 20px;border-radius:8px;text-align:center;opacity:0;transition:opacity .25s}
      .v-destaque{position:fixed;z-index:2147483644;pointer-events:none;border:3px solid #1660f5;border-radius:10px;box-shadow:0 0 0 9999px rgba(11,13,16,.18);transition:all .35s ease}
      #v-tela{position:fixed;inset:0;z-index:2147483643;display:flex;align-items:center;justify-content:center;opacity:0;transition:opacity .5s;pointer-events:none}`;
    document.head.appendChild(css);
    const c = document.createElement("div");
    c.id = "v-cursor";
    c.innerHTML = '<svg width="22" height="22" viewBox="0 0 24 24"><path d="M4 2l16 10-7 1.5L9.5 21z" fill="#fff" stroke="#0b0d10" stroke-width="1.6" stroke-linejoin="round"/></svg>';
    document.body.appendChild(c);
    const l = document.createElement("div");
    l.id = "v-legenda";
    document.body.appendChild(l);
    addEventListener("mousemove", (e) => (c.style.transform = `translate(${e.clientX - 3}px,${e.clientY - 2}px)`), true);
    addEventListener("mousedown", (e) => {
      const o = document.createElement("div");
      o.className = "v-clique";
      o.style.left = e.clientX + "px";
      o.style.top = e.clientY + "px";
      document.body.appendChild(o);
      setTimeout(() => o.remove(), 600);
    }, true);
  };
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", montar);
  else montar();
}

(async () => {
  fs.mkdirSync(SAIDA, { recursive: true });
  const browser = await chromium.launch();

  // login fora da gravação
  const ctxLogin = await browser.newContext({ viewport: TELA });
  const pLogin = await ctxLogin.newPage();
  await pLogin.goto(URL_EMPRESA);
  await entrar(pLogin, "carla@horizonte.demo", "Demo@2026");
  await pLogin.getByRole("button", { name: "Estoque" }).first().waitFor();
  const sessao = await ctxLogin.storageState();
  await ctxLogin.close();

  const ctx = await browser.newContext({
    viewport: TELA, storageState: sessao, acceptDownloads: true,
    recordVideo: { dir: SAIDA, size: TELA },
  });
  await ctx.addInitScript(camadas);
  const page = await ctx.newPage();
  const inicioVideo = Date.now();
  await page.goto(URL_EMPRESA);
  await page.getByRole("button", { name: "Nova entrega" }).first().waitFor();
  await page.waitForTimeout(1500); // gráficos

  // ---- ajudantes de cena ----
  let mouse = { x: TELA.width / 2, y: TELA.height / 2 };
  async function mover(x, y, passos = 28) {
    await page.mouse.move(x, y, { steps: passos });
    mouse = { x, y };
  }
  async function clicar(alvo, pausa = 350) {
    await alvo.waitFor();
    await alvo.scrollIntoViewIfNeeded();
    const b = await alvo.boundingBox();
    await mover(b.x + b.width / 2, b.y + b.height / 2);
    await page.waitForTimeout(pausa);
    await page.mouse.down();
    await page.mouse.up();
  }
  async function digitar(alvo, texto) {
    await clicar(alvo, 200);
    await alvo.pressSequentially(texto, { delay: 85 });
  }
  const legenda = (t) =>
    page.evaluate((t) => {
      const l = document.getElementById("v-legenda");
      l.textContent = t;
      l.style.opacity = t ? 1 : 0;
    }, t);
  const destacar = (alvo) =>
    alvo.boundingBox().then((b) =>
      page.evaluate((b) => {
        let d = document.querySelector(".v-destaque");
        if (!d) {
          d = document.createElement("div");
          d.className = "v-destaque";
          document.body.appendChild(d);
        }
        Object.assign(d.style, { left: b.x - 8 + "px", top: b.y - 8 + "px", width: b.width + 16 + "px", height: b.height + 16 + "px" });
      }, b)
    );
  const tirarDestaque = () => page.evaluate(() => document.querySelector(".v-destaque")?.remove());
  // tela cheia por cima do sistema (abertura, ficha em PDF, encerramento)
  const telaCheia = (html, fundo) =>
    page.evaluate(({ html, fundo }) => {
      let t = document.getElementById("v-tela");
      if (!t) {
        t = document.createElement("div");
        t.id = "v-tela";
        document.body.appendChild(t);
      }
      t.style.background = fundo;
      t.innerHTML = html;
      requestAnimationFrame(() => (t.style.opacity = html ? 1 : 0));
      document.getElementById("v-cursor").style.opacity = html ? 0 : 1;
    }, { html, fundo });
  async function irPara(item) {
    const direto = page.getByRole("button", { name: item, exact: true }).first();
    if (!(await direto.isVisible())) await clicar(page.getByRole("button", { name: "Mais" }));
    await clicar(direto);
  }
  const modal = (titulo) => page.locator("div.fixed").filter({ has: page.getByRole("heading", { name: titulo, exact: true }) }).last();
  async function escolher(campo, opcao) {
    await clicar(campo);
    await page.waitForTimeout(300);
    await clicar(typeof opcao === "string" ? page.getByRole("option", { name: opcao, exact: true }) : page.getByRole("option").filter({ hasText: opcao }).first());
  }

  const marca = (sub) => `
    <div style="text-align:center;color:#fff;font-family:system-ui,sans-serif">
      <div style="font-size:84px;font-weight:800;letter-spacing:-2px">SGEPI</div>
      <div style="font-size:30px;color:#b8c2d6;margin-top:8px">${sub}</div>
    </div>`;

  // ---- roteiro ----
  const cenas = [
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
      acao: async () => {
        await clicar(page.getByRole("button", { name: "Assinar" }));
        await page.waitForTimeout(500);
        const b = await page.locator("canvas").last().boundingBox();
        const p = (fx, fy) => [b.x + b.width * fx, b.y + b.height * fy];
        // rubrica: laçadas de letra cursiva (trocoide) e um risco por baixo
        const traco = [];
        for (let u = 0; u <= 1; u += 0.012) {
          const k = u * Math.PI * 2 * 5.5;
          traco.push([0.2 + 0.5 * u - 0.045 * Math.sin(k), 0.5 - 0.17 * Math.cos(k) * (1 - 0.5 * u) - 0.06 * u]);
        }
        await mover(...p(...traco[0]));
        await page.mouse.down();
        for (const pt of traco.slice(1)) await page.mouse.move(...p(...pt), { steps: 2 });
        await page.mouse.up();
        await mover(...p(0.24, 0.74), 8);
        await page.mouse.down();
        await page.mouse.move(...p(0.8, 0.68), { steps: 18 });
        await page.mouse.up();
        await page.waitForTimeout(500);
        await clicar(page.getByRole("button", { name: "Concluir", exact: true }));
      },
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
  ];

  // ---- voz de cada cena (antes de gravar, para saber quanto tempo cada uma dura) ----
  for (const [i, c] of cenas.entries()) {
    c.wav = path.join(SAIDA, `fala-${i + 1}.wav`);
    const mp3 = c.wav.replace(/wav$/, "mp3");
    execFileSync(`${VENV}/bin/edge-tts`, ["--voice", VOZ, "--rate=-3%", "--text", falado(c.texto), "--write-media", mp3], { stdio: "ignore" });
    execFileSync(FFMPEG, ["-y", "-loglevel", "error", "-i", mp3, "-ac", "1", "-ar", "24000", c.wav]);
    const wav = fs.readFileSync(c.wav);
    c.duracao = (wav.length - 44) / wav.readUInt32LE(28); // bytes de dados / bytes por segundo
  }

  // capa do vídeo: o painel limpo, sem cursor nem legenda
  await page.evaluate(() => (document.getElementById("v-cursor").style.opacity = 0));
  await page.screenshot({ path: path.join(SAIDA, "capa.jpg"), quality: 85 });
  await page.evaluate(() => (document.getElementById("v-cursor").style.opacity = 1));

  // ---- gravação ----
  const inicio = (Date.now() - inicioVideo) / 1000;
  for (const c of cenas) {
    c.em = (Date.now() - inicioVideo) / 1000;
    await legenda(c.semLegenda ? "" : c.texto);
    await Promise.all([c.acao(), espera(c.duracao * 1000 + 300)]);
    await legenda("");
    if (c.depois) await c.depois();
    await page.waitForTimeout(c.final || 450);
  }
  const fim = (Date.now() - inicioVideo) / 1000;
  const bruto = await page.video().path();
  await ctx.close();
  await browser.close();

  // ---- montagem: corta o começo, põe cada fala no instante da sua cena ----
  const entradas = cenas.flatMap((c) => ["-i", c.wav]);
  const atrasos = cenas.map((c, i) => `[${i + 1}:a]adelay=${Math.round((c.em - inicio) * 1000)}:all=1[a${i}]`).join(";");
  const mix = `${atrasos};${cenas.map((_, i) => `[a${i}]`).join("")}amix=inputs=${cenas.length}:normalize=0,loudnorm=I=-16:TP=-1.5:LRA=11,apad[voz]`;
  const final = path.join(SAIDA, "sgepi-visao-geral.mp4");
  execFileSync(FFMPEG, [
    "-y", "-loglevel", "error", "-ss", String(inicio), "-to", String(fim), "-i", bruto, ...entradas,
    "-filter_complex", mix, "-map", "0:v", "-map", "[voz]",
    "-c:v", "libx264", "-preset", "slow", "-crf", "22", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-ar", "44100", "-ac", "2",
    "-shortest", "-movflags", "+faststart", final,
  ], { stdio: ["ignore", "ignore", "inherit"] });
  console.log(`${final} (${(fim - inicio).toFixed(1)} s)`);
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
