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
