// Teste de carga do SGEPI (k6): rampa de usuários navegando até a API ceder.
//
// Preparar (banco separado, não suja o de dev):
//   docker exec postgres_container psql -U postgres -c 'create database "sistema-epi-carga"'
//   # sobe a API uma vez nesse banco (migrations + seed rodam no boot), depois:
//   docker exec -i postgres_container psql -U postgres -d sistema-epi-carga < carga/seed.sql
//   cd gestao-de-epi--backEnd && go build -p 2 -o /tmp/api-carga . && \
//     SUPABASE_BUCKET= RESEND_API_KEY= DB_SERVER=localhost DATABASE=sistema-epi-carga \
//     PORT=8085 GIN_MODE=release /tmp/api-carga
//   (SUPABASE_BUCKET vazio: a assinatura da entrega não sobe pro storage de verdade)
//
// Rodar:
//   docker run --rm -i --network host -v $PWD/carga:/carga grafana/k6 run /carga/teste.js
//   BASE_URL, TENANT, EMAIL, SENHA e MAX_VUS mudam por -e (ex.: -e MAX_VUS=300).
//   Nunca aponte para produção sem combinar: o teste cria entregas e baixa estoque.
import http from "k6/http";
import { check, sleep } from "k6";

const BASE = __ENV.BASE_URL || "http://localhost:8085/api";
const TENANT = __ENV.TENANT || "carga";
const MAX = Number(__ENV.MAX_VUS || 800);
// -e SO_LEVES=1: só listagens paginadas e entrega, para medir a API sem as rotas que devolvem tudo
const SO_LEVES = !!__ENV.SO_LEVES;
const ROTAS = ["/dashboard-resumo", "/dashboard-indicadores", "/epis-dashbord", "/faltas-kit", "/trocas-pendentes",
  "/entradas-estoque", "/funcionario-estoque", "/funcionarios", "/epis", "/entregas", "/saldo-epi", "/funcionarios/:id/epis", "POST /cadastro-entregas"];

export const options = {
  stages: [
    { duration: "1m", target: Math.round(MAX * 0.06) },
    { duration: "1m", target: Math.round(MAX * 0.19) },
    { duration: "1m", target: Math.round(MAX * 0.38) },
    { duration: "1m", target: Math.round(MAX * 0.63) },
    { duration: "1m", target: MAX },
    { duration: "30s", target: 0 },
  ],
  // para sozinho quando passa do aceitável: é aí que está o limite
  thresholds: {
    http_req_failed: [{ threshold: "rate<0.05", abortOnFail: true, delayAbortEval: "20s" }],
    http_req_duration: [{ threshold: "p(95)<3000", abortOnFail: true, delayAbortEval: "20s" }],
    // sem limite: só para o resumo sair com o tempo de cada rota
    ...Object.fromEntries(ROTAS.map((r) => [`http_req_duration{name:${r}}`, ["max>=0"]])),
  },
  summaryTrendStats: ["avg", "med", "p(90)", "p(95)", "max"],
};

// O /login tem rate limit (5 por IP): uma sessão só, compartilhada pelos VUs.
// O custo por request é o mesmo (a Sessao consulta o banco a cada chamada).
export function setup() {
  const r = http.post(`${BASE}/login`, JSON.stringify({ email: __ENV.EMAIL || "admin@carga.local", senha: __ENV.SENHA || "Carga@123" }), {
    headers: { "Content-Type": "application/json", "X-Tenant-ID": TENANT },
  });
  if (r.status !== 200) throw new Error(`login falhou: ${r.status} ${r.body}`);
  const nome = `sessao_${TENANT}`;
  return { cookie: `${nome}=${r.cookies[nome][0].value}` };
}

const PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==";
const rnd = (n) => 1 + Math.floor(Math.random() * n);
// como as telas de entregas e funcionários chamam: página de 6, às vezes com busca digitada
const tela = () => `pagina=${rnd(5)}&quantidade=6` + (Math.random() < 0.2 ? `&busca=${encodeURIComponent("Funcionario " + rnd(300))}` : "");
const hoje = () => { const d = new Date(); return `${String(d.getDate()).padStart(2, "0")}/${String(d.getMonth() + 1).padStart(2, "0")}/${d.getFullYear()}`; };

export default function ({ cookie }) {
  // responseType none: o k6 baixa o corpo mas não guarda (algumas rotas passam de 30 MB)
  const p = (name) => ({ headers: { Cookie: cookie, "X-Tenant-ID": TENANT }, tags: { name }, responseType: "none" });
  const get = (rota, name = rota) => ["GET", `${BASE}${rota}`, null, p(name)];
  // SO_LEVES: 70% listagens (0.3), 30% entrega (0.9)
  const s = SO_LEVES ? (Math.random() < 0.7 ? 0.3 : 0.9) : Math.random();

  let rs;
  if (s < 0.25) {
    // abrir o dashboard como admin (aba Indicadores): somas prontas do back + as listas pequenas
    rs = http.batch([
      get("/dashboard-resumo"), get("/dashboard-indicadores?meses=12", "/dashboard-indicadores"), get("/epis-dashbord"),
      get("/trocas-pendentes?dias=7", "/trocas-pendentes"), get("/faltas-kit"), get("/unidades"),
    ]);
  } else if (s < 0.60) {
    // telas de listagem paginadas
    rs = http.batch([
      get(`/funcionarios?pagina=${rnd(30)}`, "/funcionarios"), get(`/epis?pagina=${rnd(2)}`, "/epis"),
      get(`/entregas?${tela()}`, "/entregas"), get("/saldo-epi"),
    ]);
  } else if (s < 0.75) {
    rs = http.batch([get("/entradas-estoque"), get("/epis")]);
  } else if (s < 0.80) {
    rs = http.batch([get(`/funcionario-estoque?${tela()}`, "/funcionario-estoque")]);
  } else if (s < 0.85) {
    rs = http.batch([get(`/funcionarios/${rnd(3000)}/epis`, "/funcionarios/:id/epis")]);
  } else {
    const corpo = { id_funcionario: rnd(3000), data_entrega: hoje(), assinatura_digital: PNG, itens: [{ id_epi: rnd(200), id_tamanho: rnd(5), quantidade: 1 }] };
    const o = p("POST /cadastro-entregas");
    o.headers["Content-Type"] = "application/json";
    rs = [http.post(`${BASE}/cadastro-entregas`, JSON.stringify(corpo), o)];
  }
  rs.forEach((r) => check(r, { "status 2xx": (x) => x.status >= 200 && x.status < 300 }));
  sleep(1 + Math.random() * 2); // tempo de leitura da tela
}
