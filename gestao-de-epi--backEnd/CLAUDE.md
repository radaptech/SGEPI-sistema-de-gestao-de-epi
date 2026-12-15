# CLAUDE.md

Back-end do **SGEPI** (Sistema de Gestão de EPIs) — API REST em Go, multi-tenant (SaaS), para
controle de estoque, entrega e devolução de Equipamentos de Proteção Individual.

Módulo Go: `github.com/davi-fernandesx/sistema-de-gestao-de-epi` · Go 1.26 · Gin · pgx/v5 · sqlc · PostgreSQL.

> O código, comentários, nomes de variáveis e mensagens de erro estão em **português**. Mantenha esse
> padrão ao escrever código novo.

---

## Comandos

```bash
# Build / run local (precisa de Postgres acessível e .env preenchido)
go build -o main .
go run .

# Testes (unitários + integração; -p 1 é obrigatório, testcontainers sobe Docker)
go test -v ./... -p 1

# Apenas um pacote
go test -v ./internal/helper/...
go test -v ./auth/...

# Gerar código do sqlc a partir de database/queries/*.sql + database/migrate/*.up.sql
sqlc generate

# Criar nova migração (gera par .up.sql / .down.sql numerado)
make migration nome-da-migracao

# Gerar docs Swagger (anotações nos controllers + main.go)
swag init

# Backup do banco no Cloudflare R2 (pg_dump + upload). Precisa do pg_dump no PATH —
# localmente ele só existe dentro da imagem de produção, ver docs/BACKUP.md
make backup-banco    # = go run . backup-banco
./main backup-banco  # binário compilado (é o que roda no cron do Railway)

# Atualiza a base de CAs do MTE (tabela caepi) baixando o .zip do FTP do governo.
# Com um caminho, lê um .zip local. Deve rodar num cron diário/semanal, como o backup.
go run . atualizar-caepi [arquivo.zip]
```

### Subir o ambiente completo (Docker)

O `docker-compose.dev.yml` vive **um nível acima**, em `sgeepi-infra/`, junto do front-end:

```bash
cd /home/davi/sge/sgeepi-infra
docker compose -f docker-compose.dev.yml --env-file gestao-de-epi--backEnd/.env up -d --build
# ou: make init
```

Sobe Traefik (roteia por subdomínio `*.localhost`), Postgres 16, pgAdmin (`:5050`),
Mailpit (`:8025`), a API (`Dockerfile.dev`, hot-reload via CompileDaemon) e o front React.

A API sozinha escuta em `:8080` (ou no `PORT`, quando definido). Em produção é uma imagem só
(`Dockerfile` da raiz): com `FRONT_DIR` apontando para o build do Vite, o Go também entrega o front
(`internal/routers/front.go`: fallback do SPA, cache dos assets e uma CSP própria do front). Via Traefik: `http://api.localhost` ou qualquer host com `/api`.

---

## Arquitetura

Fluxo em camadas, com injeção de dependência manual num container:

```
main.go
  └─ configs.Init          → conecta no Postgres (pgxpool) a partir do .env
  └─ RunMigrationPostgress → aplica golang-migrate no boot
  └─ SeedEmpresaMatriz     → cria plano/empresa/super_admin iniciais se não existirem
  └─ registra validator custom "cnpj"
  └─ routers.NewContainer(db) → monta repos → services → controllers
  └─ routers.ConfigurarRotas(router, container, db)

HTTP → middleware → controller/ → internal/service/ → database/repository/ → Postgres
```

| Camada | Pasta | Responsabilidade |
|---|---|---|
| Rotas + DI | `internal/routers/rotasHttp.go` | `Container` com todos os controllers; `ConfigurarRotas` define os grupos e middlewares |
| Controller | `controller/` | Bind/validação do JSON, extrai `tenantId`/`userId` do contexto, mapeia erro de domínio → status HTTP, anotações Swagger |
| Service | `internal/service/` | Regra de negócio, transações (`db.Begin` + `queries.WithTx`), montagem de DTOs, paginação |
| Repository | `database/repository/` | Wrapper fino sobre o sqlc; traduz erro do Postgres via `helper.TraduzErroPostgres` |
| SQL gerado | `database/repository/*.sql.go` | **Gerado pelo sqlc — nunca editar à mão** |
| Queries | `database/queries/*.sql` | Fonte de verdade das consultas (`-- name: X :one/:many/:exec/:execrows`) |
| Migrações | `database/migrate/` | golang-migrate, numeradas `NNNNNN_nome.up.sql` / `.down.sql` |
| Models/DTOs | `internal/model/` | Structs de entrada (`...Inserir`, binding tags) e saída (`...Dto`) |
| Helpers | `internal/helper/` | Erros de domínio, PDF (maroto), upload Supabase, tokens de auditoria, validador de CNPJ |
| Auth | `auth/` | Hash argon2id + token de sessão |
| Config | `configs/` | Conexão, variáveis de ambiente, tipo `DataBr` |

### Distinção importante: `*_repository.go` vs `*.sql.go`

Em `database/repository/` convivem dois tipos de arquivo:

- `Epi.sql.go`, `Departamento.sql.go`, … → **gerados pelo sqlc**, sobrescritos a cada `sqlc generate`.
- `Epi_repository.go`, `Departamento_repository.go`, … → **escritos à mão**. Encapsulam o `*Queries`,
  expõem os métodos que o service consome e traduzem erros. É aqui que você mexe.

O construtor típico é `NewXRepository(pool *pgxpool.Pool)` guardando `q: New(pool)` e `db: pool`.

---

## Multi-tenancy — a regra mais importante do projeto

Cada empresa cliente é um **tenant** (`tabela empresas`). Praticamente toda tabela tem
`tenant_id INT NOT NULL REFERENCES empresas(id)`.

Como o tenant chega até a query:

1. O front envia o header **`X-Tenant-ID`** com o **subdomínio** da empresa (ex.: `acme`), não o ID.
2. `middleware.TenantMiddleware` resolve o subdomínio via `GetTenantBySubdomain` e faz
   `c.Set("tenantId", empresa.ID)`. Rejeita `www` e `api` como reservados.
3. O controller lê com `middleware.GetTenantID(c) (int32, bool)`.
4. O service repassa `tenantId` como parâmetro de **toda** query.

**Ao escrever qualquer query nova em `database/queries/`, o `WHERE` precisa incluir
`tenant_id = $N`.** As exceções são as tabelas globais, iguais para todos os tenants e sem `tenant_id`:
`caepi` (base pública de CAs do MTE), `tipo_protecao` (os 9 grupos da NR-6) e `motivo_devolucao`
(lista pronta de motivos; `gera_descarte` diz se o EPI volta ao estoque). Os tenants só leem essas três. Não existe RLS no banco — o isolamento é feito 100% na aplicação. Um `WHERE`
sem tenant vaza dados entre empresas.

O `userId` logado sai da sessão e é lido com `middleware.UserID(c)` (usado para auditoria:
`id_usuario_criacao`, `id_usuario_cancelamento`, etc.).

---

## Autenticação e autorização

- **Hash de senha**: argon2id (`auth.HashPassword` / `auth.HashCompare`).
- **Sessão no servidor** (sem JWT): o login gera um token aleatório (`auth.GerarTokenSessao`) e
  grava só o **SHA-256** dele na tabela `sessoes` (`usuario_id`, `expira_em` = 24 h). O token vai
  no **cookie `sessao`** (HttpOnly, `Secure`, `SameSite=None`). Não existe header `Authorization`.
- `middleware.Sessao` busca a sessão a cada request (join com `usuarios`, exige `ativo = TRUE` e
  `expira_em > now()`) e popula as chaves lidas por `middleware.UserID`/`TenantID`/`Role` (usadas por
  `middleware.Require`) + `user_nome`. Desativar o usuário derruba a sessão na hora.
- **Unidades permitidas** (`usuario_unidade`, sem linha = todas; admin sempre todas): a `Sessao` põe em
  `middleware.UnidadesKey`, o `middleware.LimitarUnidade` dá 403 para unidade de fora no header/URL, e
  `unidadeDaOperacao` (entrega/devolução) recusa com `ErrUnidadeSemAcesso`. Ver `docs/PLANO-UNIDADES.md`, Fase 6.
- `POST /api/logout` apaga a linha da sessão. Sessões vencidas são limpas a cada login.

### Roles

| Role | Acesso |
|---|---|
| `colaborador` (default) | Rotas de leitura sob `/api` + cadastro de entrega/devolução |
| `admin` | Tudo acima + grupo `/api/gerencial` (`middleware.VerificaRole("admin")`) |
| `super_admin` | Grupos `/api/painel` e `/api/master` (`middleware.VerificaSuperAdmin`) |

### Os três grupos de rota

```go
/api/painel   → Sessao + Require("super_admin")       // cadastro de empresas
/api/master   → Sessao + Require("super_admin")       // dashboard global, planos, usuários
/api          → TenantMiddleware                            // login, logout, recuperação de senha
/api          → + Sessao                                    // operação do dia a dia
/api/gerencial→ + VerificaRole("admin")                     // escrita/cadastros
```

Atenção ao `gin.RouterGroup`: `api.Use(...)` é aplicado em cascata — as rotas registradas **depois**
de um `Use` herdam o middleware. `/api/painel` e `/api/master` são grupos separados de `r`, então
**não passam pelo `TenantMiddleware`** (super admin é global, não pertence a um tenant).

Rotas públicas: `GET /`, `GET /api` (health) e `GET /swagger/*any`.

---

## Domínio e regras de negócio

### Modelo de dados (principais tabelas)

```
empresas (tenant) ──┬── usuarios (role, ultimo_acesso, token_recuperacao_senha)
                    ├── departamento ── funcao ── funcionario (matricula, cpf)
                    ├── epi ── tamanhos_epis ── tamanho   (epi → tipo_protecao, global: 9 grupos da NR-6)
                    ├── fornecedor
                    ├── entrada_nf ── entrada_epi_item   (o "lote": quantidade_atual, validade)
                    ├── entrega_epi ── epis_entregues    (aponta para o lote de origem)
                    ├── motivo_devolucao (eh_descarte)
                    ├── devolucao (opcionalmente com troca: epi/tamanho/quantidade novos)
                    └── planos (limite_funcionarios / limite_usuarios / limite_unidades, mensalidade)
```

### Estoque: controle por lote, FEFO

O saldo **não** é um contador único — vive em `entrada_epi_item.quantidade_atual`, por lote.

- **Entrada** (`EntradaService.Adicionar`): cria `entrada_nf` (cabeçalho) + N `entrada_epi_item`
  numa transação. `quantidade_atual` começa igual a `quantidade`. Valida data de emissão não futura
  e `data_validade >= data_fabricacao`.
- **Entrega** (`EntregaService.RegistrarEntrega`): para cada item pedido, `ListarLotesParaConsumo`
  seleciona lotes com `quantidade_atual > 0 AND data_validade >= CURRENT_DATE`, ordenados por
  `data_validade ASC` (**FEFO**) e com `FOR UPDATE` (trava a linha dentro da transação). Consome
  lote a lote via `AbaterEstoqueLote`, gerando uma linha em `epis_entregues` por lote consumido —
  ou seja, **um item pedido pode virar várias linhas entregues**. Se o saldo não fechar, retorna
  erro contendo `"estoque insuficiente"` e a transação sofre rollback.
- **Cancelamento de entrega**: marca a entrega e os itens como cancelados e **repõe** cada
  quantidade no lote exato de origem (`ReporEstoqueLote`).
- **Devolução** (`DevolucaoService.SalvarDevolucao`): valida o saldo em posse do funcionário
  (`ConsultarSaldoEpiFuncionario` = entregue − devolvido). Se o motivo tiver `eh_descarte = false`,
  repõe nos lotes respeitando o espaço disponível (`quantidade - quantidade_atual`); se for descarte,
  o item não volta ao estoque. Com `houve_troca = true`, dispara uma nova entrega na mesma transação.

### Assinatura digital e token de auditoria

Entregas e devoluções exigem assinatura. O fluxo no controller é sempre:

1. Gerar token de auditoria — `helper.GerarTokenAuditoria` (`ENT-…`) ou `GerarTokenDevolucao`
   (`DEVO-…`): SHA-256 de `NOME|FUNÇÃO|DEPTO|YYYY-MM-DD`, truncado em 16 caracteres.
2. `helper.UploadAssinaturaSupabase(base64, token, pasta)` — decodifica o base64, sobe como PNG no
   bucket Supabase e devolve a **URL pública**.
3. Substituir `input.Assinatura_Digital` pela URL antes de chamar o service. **O banco guarda a URL,
   nunca o base64.**

Com `SUPABASE_BUCKET` vazio (dev, CI, e2e) o upload é pulado: o formato ainda é validado, mas o banco
recebe `sem-upload://<pasta>/<token>_<unix>.<ext>` e a ficha PDF sai sem a imagem da assinatura.

### Geração de PDF

`internal/helper/pdfHelperEntrega.go` e `pdfHelperDevolucao.go` usam **maroto/v2** para montar as
fichas sobre as peças de `pdfHelperComum.go` (cabeçalho com nº e código de validação, seções com rótulo,
tabela que quebra linha, rodapé com QR code e página em toda folha). A imagem da assinatura é baixada
da URL e rotacionada quando necessário. Os PDFs do front (comprovante de entrada, detalhes do lote) usam
jsPDF com o mesmo visual, em `SGEPI-FRONT-END/src/utils/pdfDocumento.js`. A logo da empresa (`empresas.logo_key`, chave
no bucket `R2_BUCKET_NAME_LOGOS`) é enviada pelo admin em `PUT /api/gerencial/empresa/logo`, reduzida a
800x400 PNG (`helper.PrepararLogo`) e lida por `GET /api/empresa/logo` (204 sem logo). Se o R2 falhar, a ficha
sai sem logo em vez de dar erro. Rotas: `GET /api/gerencial/:matricula/ficha-pdf/:id` e
`GET /api/gerencial/devolucoes/:id/pdf`.

### Matrícula do funcionário

Gerada por **trigger no Postgres** (`trigger_gerar_matricula`, migração 000016): antes do INSERT,
se `matricula IS NULL`, calcula `MAX(matricula)+1` dentro do mesmo `tenant_id`. Não gere matrícula
na aplicação.

### Backup do banco (Cloudflare R2)

`main.go` despacha um subcomando: `./main backup-banco` chama `ExecutarBackupBanco` (`cli_bancoBackup.go`)
e **encerra sem subir a API**; sem argumento, sobe a API normalmente. O fluxo é
`pg_dump --format=custom` → arquivo temporário → `helper.UploadArquivo` (`internal/helper/R2_backups.go`,
`aws-sdk-go-v2` apontado pro endpoint do R2) na key `backups/YYYYMMDD-HHMMSS.dump`.

`InitR2_cloudflare` lê as credenciais com `os.Getenv`, então **precisa rodar depois de
`configs.NewVariaveisAmbiente()`** (que é quem chama o `godotenv.Load`) — invertendo a ordem, a chave
vem vazia e o R2 devolve 401.

O `pg_dump` vem do pacote `postgresql17-client` instalado no `Dockerfile` de produção (raiz do monorepo); na máquina de
dev ele normalmente não existe, então teste pela imagem:

```bash
# na raiz do monorepo (o Dockerfile de produção fica lá); pesado: pare a stack de dev antes
docker build -t sgepi-backup-test .
docker run --rm --network sgepi-sistema-de-getao-de-epi_default --env-file gestao-de-epi--backEnd/.env sgepi-backup-test ./main backup-banco
```

Nada no código agenda o backup — quem chama `./main backup-banco` é o cron do Railway. Retenção dos dumps
é regra de lifecycle no bucket. Detalhes, verificação do upload e restauração: `docs/BACKUP.md`.

### Base de CAs do MTE (CAEPI)

`cli_atualizarCaepi.go`: `./main atualizar-caepi` baixa `tgg_export_caepi.zip` do FTP do MTE
(`ftp.mtps.gov.br`, via `jlaffaye/ftp`), lê o `.txt` separado por `|` e, numa transação, troca todo o
conteúdo da tabela `caepi` (`DELETE` + `COPY`). Depois roda `RenovarValidadeCaEpis`, que estende o
`epi.validade_CA` de **todos os tenants** quando o MTE tem uma validade mais nova. Só usa as 8
primeiras colunas porque a descrição às vezes tem `|` no meio. O mesmo CA aparece uma vez por laudo,
e fica a linha com a validade mais recente.

O CA do EPI é comparado com a `caepi` só pelos dígitos e sem zero à esquerda
(`ltrim(regexp_replace(CA, '\D', '', 'g'), '0')`). Onde ela é usada:
- `GET /api/gerencial/caepi/:ca`: o botão "Buscar" (ou Enter) no campo CA do cadastro de EPI chama essa
  rota e sobrescreve nome, fabricante e validade. CA fora da base responde **204** sem corpo, e não 404, porque o
  `services/api.js` do front mostra toast de erro em toda resposta que não é 2xx.
- `ListarEpisCaVencido`: além da validade vencida, bloqueia a entrega de CA `CANCELADO` ou `SUSPENSO`
  (`ErrCaVencido`). `VENCIDO` na base não bloqueia sozinho, porque o arquivo pode estar desatualizado
  e a renovação ainda não ter entrado. O que vale nesse caso é a data.
- `/epis-dashbord` devolve `situacao_ca`, e o card "CA Vencendo" mostra os cancelados e suspensos.
- **Consulta de CA pública** (`internal/consultaca`): `GET /ca`, `/ca/:numero` e `/ca/sitemap*.xml`, sem login,
  em HTML montado no servidor (`html/template`, templates e CSS embutidos) para o Google indexar uma página por CA,
  com chamada para o SGEPI. O endereço oficial é `ca.radaptech.com.br` (canonical e sitemap); a mesma rota
  responde em qualquer subdomínio, e a raiz de `ca.` redireciona para `/ca`. O subdomínio `ca` é reservado.
- **Aviso de vencimento de CA** (`internal/consultaca/alerta.go`, tabela `alerta_ca`, global e sem tenant): o
  formulário da página do CA faz `POST /alerta-ca`, manda um e-mail de confirmação pelo Resend (dupla confirmação,
  `GET /alerta-ca/confirmar?t=`) e todo e-mail traz `GET /alerta-ca/cancelar?t=`. Quem roda o aviso é o próprio
  `./main atualizar-caepi`, logo depois de trocar a base: 30 dias antes de vencer ou se for cancelado/suspenso; para
  CA que já estava vencido na inscrição, quando voltar a valer. Cada inscrição confirmada é um contato que aceitou
  ouvir da RadapTech sobre o SGEPI.

Nada no código agenda o comando. Em produção ele precisa de um cron no Railway, igual ao backup.

### Limites de plano

`UsuarioService.Registrar` compara `TotalDeUsuario` com `planos.limite_usuarios` e retorna
`helper.ErrLimiteExcedido` (→ HTTP 403). Regra análoga existe para funcionários.

### Importação via XLSX

Departamentos, funções e fornecedores aceitam upload de planilha (`multipart/form-data`, campo
`file`) usando **excelize**. A leitura acontece **no controller** (`ImportDepartamentoXLSX`,
`ImportarFuncaoXLSX`, `ImportFornecedor`): abre a primeira aba, pula tudo até encontrar a linha de
cabeçalho esperada (ex.: `"Nome do Departamento"`) e insere linha a linha — sem transação única, um
erro no meio aborta com 409/500 e deixa os anteriores gravados.

### Soft delete

Quase nada é apagado de verdade. O padrão é `ativo = FALSE` + `deletado_em`/`cancelada_em`
preenchidos, e os `SELECT` filtram por `ativo = TRUE` / `deletado_em IS NULL`. Vários filtros de
listagem expõem um booleano `cancelados`/`canceladas` para consultar o oposto.

---

## Convenções de código

### Tratamento de erros

`internal/helper/Errors.go` define os erros de domínio (`ErrNaoEncontrado`, `ErrDadoDuplicado`,
`ErrConflitoIntegridade`, `ErrEstoqueInsuficiente`, `ErrDataMenor`, `ErrLimiteExcedido`, …) e
`TraduzErroPostgres` converte `pgconn.PgError` por código (`23505` → `ErrDadoDuplicado`,
`23503` → `ErrConflitoIntegridade`, `23502` → `ErrCampoObrigatorio`, …).

Regra de ouro: **repository traduz, service propaga (`%w`), controller responde com `responderErro`**
(`controller/erros.go`):

```go
if err != nil {
    responderErro(ctx, err, "erro ao salvar a entrega") // mensagem só para o caso não previsto
    return
}
```

`statusDoErro` concentra o mapa erro → status: os `helper.Err*` (400/401/403/404/409/422), o
`pgx.ErrNoRows` (404), os códigos do Postgres e `helper.ErroDeNegocio` (422, recusa de regra com
mensagem própria, ex.: estoque insuficiente). Erro previsto responde `{"error": "<mensagem dele>"}`;
o não previsto responde 500 com a mensagem padrão e o erro técnico vai **só para o log**
(`ctx.Error`). Nunca mande `err.Error()` de erro não previsto ao cliente: o front mostra o
`detalhes` na tela. Erro novo de domínio entra no mapa de `statusDoErro`, não num `if` no controller.

### Controllers

Cada controller declara **sua própria interface de service** no topo do arquivo (interface do lado
do consumidor) e recebe a implementação por construtor. Os handlers são *closures*:
`func (c *XController) Acao() gin.HandlerFunc`.

### Contrato JSON

Toda chave de JSON (entrada e saída) é **snake_case**, inclusive em struct sem tag (sem tag o Go
sai em PascalCase — sempre ponha `json:"..."`). Listagens paginadas respondem
`{"<plural>": [...], "total", "pagina", "pagina_final"}`. `matricula` é número (a coluna é INT).
O front lê a lista de cada rota pela chave em `SGEPI-FRONT-END/src/services/listas.js`.

### Datas

`configs.DataBr` é um `time.Time` com `UnmarshalJSON`/`MarshalJSON` no formato **`DD/MM/YYYY`**.
Toda data que entra ou sai da API usa esse tipo. Helpers: `configs.NewDataBrPtr(t)`, `.Time()`,
`.IsZero()`.

### Tipos nulos e decimais

- Colunas anuláveis viram `pgtype.Text` / `pgtype.Int4` / `pgtype.Date` / `pgtype.Timestamp`.
  Padrão de preenchimento: `pgtype.Text{String: v, Valid: v != ""}`.
- `numeric` do Postgres é mapeado para `*decimal.Decimal` (shopspring) via override no `sqlc.yaml`.
- DTOs de update parcial (PATCH) usam ponteiros (`*string`, `*int32`) + `COALESCE(sqlc.narg(...))`
  na query, para distinguir "não enviado" de "enviado vazio".

### Transações

Sempre no **service** (exceto `EntradaRepository.AdicionarCompleta`, que é a exceção):

```go
tx, err := s.db.Begin(ctx)
if err != nil { return err }
defer tx.Rollback(ctx)      // no-op depois do Commit
qtx := s.queries.WithTx(tx)
// ... usa qtx ...
return tx.Commit(ctx)
```

Métodos de repository que participam de transação recebem `qtx *repository.Queries` como parâmetro;
os de leitura simples usam o pool direto.

### Paginação

`service.Paginacao(FiltroPaginacao)` normaliza `pagina`/`quantidade` (limite máximo 100) e devolve
`Limit`/`Offset`/`PaginaAtual`. As queries trazem `COUNT(*) OVER() AS total_geral`, e o service lê
`rows[0].TotalGeral` para calcular `PaginaFinal = ceil(total/limit)`.

Os filtros vêm por query string com tags `form:"..."` e `ShouldBindQuery`.

### Evitando N+1

Padrão adotado em listagens com relacionamento 1-N (entregas→itens, EPIs→tamanhos): busca a lista
principal paginada, busca **todos** os filhos do tenant numa segunda query, monta um
`map[int32][]Filho` e faz o merge em memória. Está comentado como "possível gargalo futuro" —
mantenha o padrão, mas fique atento ao volume.

### Swagger

Anotações `// @Summary`, `// @Router`, `// @Security BearerAuth` ficam acima dos handlers;
os metadados globais estão em `main.go`. Rode `swag init` após alterar rotas — `docs/docs.go`,
`swagger.json` e `swagger.yaml` são gerados.

---

## Testes

- **Unitários**: `auth/hash_test.go` (argon2id) e `internal/helper/CNPJ_test.go` (table-driven com
  testify). Rápidos, sem dependências externas.
- **Integração**: `internal/service/*_test.go` usam um **Postgres 15-alpine via testcontainers-go**
  só, que sobe uma vez por execução (`TestMain` + `SetupTestDB`): as migrations rodam uma vez num
  banco modelo e cada teste ganha um banco copiado dele (`CREATE DATABASE ... TEMPLATE`), então os
  testes seguem isolados e a suíte toda leva segundos. Schema via `criarTabelasPostgres`
  (`SetupTabelasTesteIntegracao.go`) e popula fixtures com os helpers `CreateEmpresa`,
  `CreateFuncionario`, `CreateEpi`, `CreateEntradaEpi`, … (`SetupDadosTesteIntegracao.go`).
  Cobrem entrega concorrente e consistência de estoque.
- **Requer Docker rodando.** Use sempre `-p 1` (containers não toleram pacotes em paralelo).
- Os arquivos de setup **não** têm build tag: `go test ./...` já os compila. O `oque-fazer.txt`
  menciona `-tags=integration`, mas essa tag não existe mais no código.
- **E2E**: `e2e/` na raiz do monorepo (Playwright) roda contra o `docker-compose.dev.yml` no ar:
  login/sessão e o fluxo EPI → entrada → entrega → devolução num tenant criado na hora.
  `make e2e` (passe `E2E_EMAIL`/`E2E_SENHA` se o super admin do seu `.env` não usar os defaults do
  `seed.go`). O `/login` tem rate limit: rodar a suíte várias vezes seguidas dá 429.
- CI (`.github/workflows/back-end.yml`, na raiz do monorepo): gofmt, vet e `go test -v ./... -p 1` nos
  pushes para `dev`/`homologacao` e em PRs, com a versão do Go lida do `go.mod`. Na `main` ele roda dentro
  do `release.yml`, que só gera a imagem do Docker Hub, a tag `vX.Y.Z` e o deploy no Railway se back, front e e2e passarem
  (ver "Deploy" no README da raiz). Ao subir a linha `go` do `go.mod`, atualize o `FROM golang:` do `Dockerfile` da raiz e do `Dockerfile.dev`.

---

## Variáveis de ambiente

Copie `.env-example` para `.env` (o `.env` está no `.gitignore`). Em produção as variáveis ficam no
secret `ENV_PRODUCAO` do GitHub, e o `release.yml` as grava no Railway a cada deploy.

| Variável | Uso |
|---|---|
| `DB_SERVER`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DATABASE` | Conexão pgxpool |
| `DB_SSLMODE` | Default `disable` se ausente |
| `SUPABASE_URL`, `SUPABASE_SERVICE_ROLE_KEY`, `SUPABASE_BUCKET` | Upload das assinaturas |
| `RESEND_API_KEY` | Envio de e-mail de recuperação de senha (Resend) |
| `URL_FRONTEND_FORMATO` | Template do link de redefinição, ex.: `http://%s:3000` (`%s` = subdomínio) |
| `SUPER_ADMIN_EMAIL`, `SUPER_ADMIN_PASSWORD` | Seed do super admin no boot |
| `R2_IDCLOUDFLARE`, `R2_KEYID`, `R2_SECRETKEY`, `R2_BUCKET_NAME_BACKUPS` | Backup do banco no R2 (`./main backup-banco`) |
| `R2_BUCKET_NAME_LOGOS` | Bucket R2 da logo das empresas (mesmas credenciais). Vazio: upload da logo responde 422 e os PDFs saem sem logo |

---

## Fluxos comuns de manutenção

### Adicionar um endpoint

1. `database/queries/X.sql` — nova query com `-- name:` e `WHERE tenant_id = $N`.
2. `sqlc generate`.
3. Método no `database/repository/X_repository.go` (traduzindo o erro).
4. Adicione o método à interface do repository declarada no service e implemente a regra.
5. Adicione o método à interface de service declarada no controller e escreva o handler + anotações.
6. Registre a rota no grupo correto em `internal/routers/rotasHttp.go`.
7. `swag init`.

### Adicionar uma coluna/tabela

1. `make migration nome-descritivo` → edite o par `.up.sql` / `.down.sql`.
2. `sqlc generate` (o sqlc lê o schema a partir das próprias migrações `.up.sql`).
3. As migrações rodam automaticamente no boot do `main.go` (`RunMigrationPostgress`).

### Registrar um validador custom

`main.go` já registra a tag `cnpj` (`helper.ValidateCNPJ`) no engine do validator do Gin. Novos
validadores entram no mesmo bloco.

---

## Armadilhas conhecidas

- **O binário compilado `main` (~58 MB) já esteve versionado no Git.** Hoje está no `.gitignore` e
  removido do índice (`git rm --cached main`) — o arquivo continua no disco. Não o adicione de volta.
- **Todas as migrações têm `.down.sql` preenchido** (validado com `up` → `down -all` → `up`, schema idêntico ao
  de um banco novo). As de 000012, 000017 e 000019 são **destrutivas nos dois sentidos**: o nome-texto do
  fornecedor e os dados de `entrada_epi`/`epis_entregues` não voltam — o down só restaura o *schema*.
- **A migração 000001 usa o nome `000001_CreateTables.sql.up.sql`** (com `.sql` extra no meio) —
  siga o padrão limpo `NNNNNN_nome.up.sql` nas novas.
- **Os targets `migrate-up`/`migrate-down` do `makefile` chamam `go run main.go Up|Down`**, mas o
  único argumento que o `main.go` reconhece é `backup-banco` — qualquer outro sobe a aplicação inteira.
  Migrações são aplicadas no boot; para reverter, use a CLI do `golang-migrate` diretamente.
- **O `FROM golang:` dos Dockerfiles precisa acompanhar a linha `go` do `go.mod`.** Com `go 1.26.5`
  no `go.mod` e uma imagem `1.26.1`, o `go mod download` falha no build (`GOTOOLCHAIN=local`).
- **`golang-migrate` procura `file://database/migrate` relativo ao working dir.** Rodar o binário de
  outra pasta quebra o boot (por isso o `Dockerfile` da raiz copia `database/migrate` para junto dele).
- **`repository.Queries` não tem `sqlc.embed` nem RLS**: repetir `tenant_id` em cada query é
  responsabilidade sua.
- **Logs são `log/slog` em JSON** (`middleware/logs.go`). `middleware.LogRequest` escreve uma linha por
  request e devolve o `X-Request-ID`; qualquer `slog.XxxContext(ctx, ...)` com o ctx do request sai com o
  mesmo `request_id`. O `router.ContextWithFallback = true` do `main.go` é o que faz isso funcionar quando o
  controller passa o `*gin.Context` direto pro service — não remova. Não use `fmt.Printf`/`log.Printf`.
  No **controller**, todo 500 com erro chama `ctx.Error(err)` antes do `ctx.JSON` — o `LogRequest` põe a
  causa no campo `erros` da linha do request. No **service**, erro de infra com contexto útil (lote, entrega)
  vira `slog.ErrorContext` com campos nomeados (`"tenant", tenantId, "err", err`).
- **Todos os middlewares são do próprio projeto** (`middleware/`): CORS, `SecurityHeaders`, `RateLimit`,
  `Tenant`, `Sessao`, `Require` e os logs. Antes vinham do módulo externo `radaptech/ginmw`, que foi removido.
- **CORS** (`middleware/cors.go`) libera `localhost`, `*.localhost` e `*.radaptech.com.br`, com
  `AllowCredentials: true` (necessário para o cookie HttpOnly). Um domínio novo precisa entrar no
  `AllowOriginFunc`.
- **`SecurityHeaders` aplica `Content-Security-Policy: default-src 'self'`** em todas as respostas,
  inclusive na UI do Swagger.

---

## Git

Branch principal: `main`. Branch de trabalho: `dev`. Existe também `homologacao` e branches de
feature (`feature/HttpOnlyCookie`, `feature/importacaoCSV/XLSX`). Mensagens de commit em português,
no imperativo ("adiciona suporte a…", "atualiza dependências e…").
