# SDR de IA do SGEPI

Assistente que conversa com leads pelo chat do site (e, no passo 3, pelo WhatsApp), segue o roteiro
comercial, dá a nota de qualificação e avisa o time quando é hora de uma pessoa assumir.

O roteiro está em `prompt.go`. Qualquer mudança de discurso, preço ou horário de demo é ali.

## Rodar local

```sh
export ANTHROPIC_API_KEY=...        # chave do Console da Anthropic (console.anthropic.com)
go run .                            # abre o chat de teste em http://localhost:8090
```

## Comparar modelos com conversas simuladas

```sh
go run . simular claude-haiku-5-5 claude-sonnet-5-5
```

Roda 4 leads de mentira (técnica de frigorífico, almoxarife desconfiado, empresa grande fora do
perfil, dono de abatedouro sem pressa) contra cada modelo e grava a transcrição e o custo em
`dados/simulacao-<modelo>.md`. O lead é interpretado pelo Haiku (`SDR_MODELO_LEAD`).

## Variáveis

| Variável | Padrão | O que é |
|---|---|---|
| `ANTHROPIC_API_KEY` | (obrigatória) | Chave da API |
| `SDR_MODELO` | `claude-haiku-5-5` | Modelo do SDR. Trocar por `claude-sonnet-5-5` se a qualidade não bastar |
| `SDR_ESFORCO` | `low` | Esforço de raciocínio: `low`, `medium`, `high` |
| `SDR_ORIGEM_PERMITIDA` | vazio | Origem que pode chamar a API do navegador, ex.: `https://radaptech.com.br` |
| `SDR_PASTA_DADOS` | `dados` | Onde gravar `leads.jsonl` e `alertas.jsonl` |
| `PORT` | `8090` | Porta HTTP (o Railway preenche) |

## API

`POST /api/chat` com `{"conversa_id": "...", "mensagem": "..."}` devolve `{"resposta": "..."}`.
Limite de 20 mensagens a cada 10 minutos por IP e 1.000 caracteres por mensagem.

## Limitações por enquanto

- As conversas ficam em memória: um novo deploy apaga as conversas em andamento (os leads já
  registrados ficam no arquivo).
- Leads e alertas vão para arquivos JSONL. A planilha do Google e o aviso no WhatsApp são o passo 4.
