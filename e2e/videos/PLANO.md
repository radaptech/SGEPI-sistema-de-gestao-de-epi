# Vídeos do SGEPI

Série de vídeos curtos (1 a 2 minutos) para vender o SGEPI sem aparecer: tela do sistema gravada sozinha,
voz de IA e legenda. Ficam na página radaptech.com.br/sistema-epi (repositório do site, `public/videos/`).

## Situação

| # | Assunto | Situação |
|---|---------|----------|
| 1 | Visão geral: do cadastro do EPI à ficha em PDF | Publicado em 06/12/2026 (1min20) |
| 2 | Entrega com assinatura no celular | A fazer |
| 3 | Cadastro de EPI pelo CA | A fazer |
| 4 | Estoque por lote e bloqueio de CA vencido | Publicado em 06/12/2026 (1min43) |
| 5 | Ficha de EPI em PDF e fiscalização | A fazer |
| 6 | Painel e alertas | A fazer |

## O que cada vídeo mostra

1. **Visão geral.** Painel, cadastro pelo CA, entrega com assinatura, ficha em PDF, estoque baixo e chamada
   para a demonstração.
2. **Entrega com assinatura.** Passo a passo de uma entrega: o kit da função sugerido na tela, o saldo por
   tamanho, a assinatura do trabalhador e o comprovante.
3. **Cadastro de EPI pelo CA.** Digitar o número do CA e o nome, o fabricante e a validade virem da base do
   MTE; o aviso de CA cancelado ou suspenso.
4. **Estoque por lote e CA vencido.** Entrada pela nota fiscal, lotes com validade, a entrega saindo do lote
   que vence primeiro e o sistema recusando entregar EPI com CA vencido. É o argumento mais forte para quem
   tem medo de multa.
5. **Ficha em PDF e fiscalização.** Onde achar a ficha de cada funcionário, o que ela traz e por que protege a
   empresa na fiscalização e no processo trabalhista.
6. **Painel e alertas.** Custo com EPI por mês e por departamento, kit incompleto, CA vencendo, troca
   periódica pendente e estoque acabando.

Os vídeos 2, 3 e 5 detalham partes que já aparecem no 1. O 4 e o 6 mostram o que o 1 ainda não mostra.

## Como gravar

1. Ambiente de dev no ar (`docker-compose.dev.yml`).
2. Empresa de demonstração, uma vez só (as credenciais do super admin estão no `.env` do back):
   `E2E_EMAIL=... E2E_SENHA=... node videos/demo.js`
3. Um venv com `edge-tts` e `imageio-ffmpeg`, e `pdftoppm` instalado (ficha em PDF).
4. `VENV=/caminho/do/venv node videos/video1.js saida/` gera `saida/sgepi-visao-geral.mp4` e `saida/capa.jpg`
   (o 4 é `video4.js` e gera `sgepi-estoque-lote-ca.mp4`).

O `gravador.js` faz a parte comum (voz, cursor, legenda, gravação e montagem); cada `videoN.js` só traz o
roteiro. Cada cena tem `texto` (legenda e fala) e `acao` (o que o navegador faz durante a fala). O
`preparar` opcional arruma dados antes de gravar: o vídeo 4 cria um avental com CA vencido de verdade
(44784) e, como o cadastro recusa data passada, acerta a validade direto no banco do dev.

## Decisões

- **Voz:** Thalita (`pt-BR-ThalitaMultilingualNeural`), pelo edge-tts. É grátis, mas não oficial; se parar, a
  mesma voz existe no Azure, com plano gratuito de 500 mil caracteres por mês. O Piper foi descartado (voz
  ruim) e o ElevenLabs também (caro para o volume).
- **Pronúncia** (tabela `PRONUNCIA` no script): SGEPI = "ésse gê e pê í", EPI = "é pê í", CA = "cê á",
  radaptech.com.br = "radaptéc ponto com ponto bê érre". PDF ela já fala certo.
- **Dados:** só a empresa fictícia "Metalúrgica Horizonte"; nunca gravar com dado de cliente. Cada gravação
  registra uma entrega de verdade nessa empresa (só no dev).
- **Onde publicar:** só no site por enquanto. Um canal no YouTube fica para depois.
- **Para revisar antes de publicar:** não há player de vídeo instalado; copiar para `~/Vídeos/SGEPI` e abrir
  no Chrome.
