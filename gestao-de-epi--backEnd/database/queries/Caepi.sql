-- A tabela caepi é global (dado público do MTE): estas queries não filtram tenant_id de propósito.
-- O CA do EPI é comparado só pelos dígitos, sem zero à esquerda, que é como a base do MTE grava.

-- name: BuscarCaepi :one
-- id_protecao_sugerida: grupo da NR-6 deduzido do nome do equipamento (NULL se nenhuma regra bater).
SELECT c.ca, c.validade, c.situacao, c.fabricante, c.equipamento, tp.id AS id_protecao_sugerida
FROM caepi c
LEFT JOIN tipo_protecao tp ON tp.codigo = protecao_por_equipamento(c.equipamento)
WHERE c.ca = ltrim(regexp_replace(sqlc.arg(ca)::text, '\D', '', 'g'), '0');

-- name: LimparCaepi :exec
DELETE FROM caepi;

-- name: InserirCaepi :copyfrom
INSERT INTO caepi (ca, validade, situacao, fabricante, equipamento) VALUES ($1, $2, $3, $4, $5);

-- name: RenovarValidadeCaEpis :execrows
-- Roda na importação, em todos os tenants: CA renovado no MTE estende a validade cadastrada no EPI.
UPDATE epi e SET validade_CA = c.validade
FROM caepi c
WHERE c.ca = ltrim(regexp_replace(e.CA, '\D', '', 'g'), '0')
  AND c.validade > e.validade_CA;

-- Consulta de CA pública (ca.radaptech.com.br/ca): páginas abertas, sem login, para o Google indexar.

-- name: ConsultaCaPublica :one
-- dias: até a validade, contando de hoje em São Paulo (negativo = venceu)
SELECT c.ca, c.validade, c.situacao, c.fabricante, c.equipamento,
       (c.validade - (now() AT TIME ZONE 'America/Sao_Paulo')::date)::int AS dias,
       COALESCE(tp.nome, '')::text AS protecao
FROM caepi c
LEFT JOIN tipo_protecao tp ON tp.codigo = protecao_por_equipamento(c.equipamento)
WHERE c.ca = sqlc.arg(ca)::text;

-- name: CasDoMesmoFabricante :many
SELECT c.ca, c.equipamento, c.validade
FROM caepi c
WHERE c.fabricante = sqlc.arg(fabricante)::text AND c.ca <> sqlc.arg(ca)::text
ORDER BY c.validade DESC, c.ca
LIMIT 10;

-- name: BuscarCaPorTexto :many
-- Busca por equipamento ou fabricante: cada palavra (já sem acento e minúscula, vinda do Go) tem
-- que aparecer em algum lugar, sem acento. Os válidos primeiro, os mais novos antes.
SELECT c.ca, c.equipamento, c.fabricante, c.validade,
       (c.validade - (now() AT TIME ZONE 'America/Sao_Paulo')::date)::int AS dias
FROM caepi c
WHERE NOT EXISTS (
    SELECT 1 FROM unnest(sqlc.arg(palavras)::text[]) p
    WHERE translate(lower(c.equipamento || ' ' || c.fabricante), 'áàâãäéèêëíìîïóòôõöúùûüç', 'aaaaaeeeeiiiiooooouuuuc')
          NOT LIKE '%' || p || '%'
)
ORDER BY (c.validade >= (now() AT TIME ZONE 'America/Sao_Paulo')::date) DESC, c.validade DESC, c.ca
LIMIT 30;

-- name: ContarCaepi :one
SELECT COUNT(*) FROM caepi;

-- name: ListarCasSitemap :many
-- ca é texto só com dígitos: ordena como número para as páginas do sitemap não mudarem de lugar
SELECT c.ca FROM caepi c
ORDER BY length(c.ca), c.ca
LIMIT sqlc.arg(limite)::int OFFSET sqlc.arg(pular)::int;

-- Alerta de vencimento de CA ("me avise quando este CA vencer"), inscrito pela consulta pública.

-- name: InscreverAlertaCa :one
-- Inscrever de novo o mesmo e-mail no mesmo CA gera token novo e reabre o alerta (precisa confirmar
-- de novo). Assim ninguém confirma no lugar do dono do e-mail e um alerta cancelado pode voltar.
INSERT INTO alerta_ca (ca, email, nome, empresa, tipo, token)
VALUES (sqlc.arg(ca)::text, lower(sqlc.arg(email)::text), sqlc.arg(nome)::text, sqlc.arg(empresa)::text, sqlc.arg(tipo)::text, sqlc.arg(token)::text)
ON CONFLICT (ca, email) DO UPDATE SET
    nome = EXCLUDED.nome, empresa = EXCLUDED.empresa, tipo = EXCLUDED.tipo, token = EXCLUDED.token,
    criado_em = now(), confirmado_em = NULL, avisado_em = NULL, cancelado_em = NULL
RETURNING id;

-- name: ConfirmarAlertaCa :one
UPDATE alerta_ca SET confirmado_em = COALESCE(confirmado_em, now())
WHERE token = sqlc.arg(token)::text AND cancelado_em IS NULL
RETURNING ca, email, tipo;

-- name: CancelarAlertaCa :one
UPDATE alerta_ca SET cancelado_em = COALESCE(cancelado_em, now())
WHERE token = sqlc.arg(token)::text
RETURNING ca, email;

-- name: AlertasCaParaAvisar :many
-- Confirmados, ainda não avisados, cujo CA chegou no ponto do aviso:
-- vencimento = vence em até 30 dias (ou já venceu), ou foi cancelado/suspenso;
-- renovacao = voltou a valer (validade futura e situação que não é cancelado/suspenso).
SELECT a.id, a.ca, a.email, a.nome, a.tipo, a.token, c.validade, c.situacao, c.equipamento, c.fabricante,
       (c.validade - (now() AT TIME ZONE 'America/Sao_Paulo')::date)::int AS dias
FROM alerta_ca a
JOIN caepi c ON c.ca = a.ca
WHERE a.confirmado_em IS NOT NULL AND a.avisado_em IS NULL AND a.cancelado_em IS NULL
  AND (
    (a.tipo = 'vencimento' AND (c.validade <= (now() AT TIME ZONE 'America/Sao_Paulo')::date + 30
                                OR c.situacao IN ('CANCELADO', 'SUSPENSO')))
    OR
    (a.tipo = 'renovacao' AND c.validade >= (now() AT TIME ZONE 'America/Sao_Paulo')::date
                          AND c.situacao NOT IN ('CANCELADO', 'SUSPENSO'))
  )
ORDER BY a.id;

-- name: MarcarAlertaCaAvisado :exec
UPDATE alerta_ca SET avisado_em = now() WHERE id = sqlc.arg(id)::bigint;
