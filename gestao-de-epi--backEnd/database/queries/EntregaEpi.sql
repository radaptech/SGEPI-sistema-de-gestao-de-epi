-- name: AddEntregaEpi :one
INSERT INTO entrega_epi (
    tenant_id, 
    IdFuncionario, data_entrega, assinatura, IdTroca, token_validacao, id_usuario_entrega, id_unidade
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: AddItemEntregue :one
INSERT INTO epis_entregues (
    tenant_id, 
    id_entrega_cabecalho, id_entrada_item, id_epi, id_tamanho, quantidade
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, id_entrega_cabecalho;

-- name: CancelaItemEntregue :many
UPDATE epis_entregues
SET ativo = FALSE, deletado_em = NOW()
WHERE id_entrega_cabecalho = $1 
  AND tenant_id = $2
RETURNING id_entrada_item, quantidade;

-- name: ListarEntregas :many
SELECT 
    ee.id as entrega_id, ee.data_entrega, ee.assinatura, ee.token_validacao, ee.id_usuario_entrega,    
    f.id as func_id, f.nome as func_nome, f.matricula,
    d.id as dep_id, d.nome as dep_nome,
    ff.id as funcao_id, ff.nome as funcao_nome
FROM entrega_epi ee
INNER JOIN funcionario f ON ee.idfuncionario = f.id
INNER JOIN departamento d ON f.iddepartamento = d.id
INNER JOIN funcao ff ON f.idfuncao = ff.id
WHERE 
    ee.tenant_id = sqlc.arg('tenant_id')
    AND (
        (sqlc.arg('canceladas')::boolean IS FALSE AND ee.cancelada_em IS NULL) OR
        (sqlc.arg('canceladas')::boolean IS TRUE AND ee.cancelada_em IS NOT NULL)
    )
    AND (sqlc.narg('id_entrega')::int IS NULL OR ee.id = sqlc.narg('id_entrega'))
    AND (sqlc.narg('idfuncionario')::int IS NULL OR ee.idfuncionario = sqlc.narg('idfuncionario'))
    AND (sqlc.narg('id_unidade')::int IS NULL OR ee.id_unidade = sqlc.narg('id_unidade')::int)
    AND (sqlc.narg('data_inicio')::date IS NULL OR ee.data_entrega >= sqlc.narg('data_inicio')::date)
    AND (sqlc.narg('data_fim')::date IS NULL OR ee.data_entrega <= sqlc.narg('data_fim')::date)
    -- busca da tela: funcionário (nome/matrícula), código de validação ou nome de um EPI entregue
    AND (sqlc.narg('busca')::text IS NULL
        OR f.nome ILIKE '%' || sqlc.narg('busca') || '%'
        OR f.matricula::text LIKE '%' || sqlc.narg('busca') || '%'
        OR ee.token_validacao ILIKE '%' || sqlc.narg('busca') || '%'
        -- IN, não EXISTS correlacionado: os EPIs que batem com a busca saem uma vez só
        OR ee.id IN (
            SELECT ie.id_entrega_cabecalho FROM epis_entregues ie
            WHERE ie.tenant_id = sqlc.arg('tenant_id') AND ie.ativo = TRUE
              AND ie.id_epi IN (SELECT ep.id FROM epi ep WHERE ep.tenant_id = sqlc.arg('tenant_id')
                                  AND ep.nome ILIKE '%' || sqlc.narg('busca') || '%')
        ))
ORDER BY ee.data_entrega DESC, ee.id DESC -- id desempata: sem ele o OFFSET repete/pula entregas do mesmo dia
LIMIT $1 OFFSET $2;

-- Total e números dos cards da listagem acima, com os mesmos filtros. Fica à parte porque o
-- COUNT(*) OVER() obrigava a montar o join de todas as entregas a cada página.
-- name: ResumoEntregas :one
WITH filtradas AS (
    SELECT ee.id FROM entrega_epi ee
    INNER JOIN funcionario f ON ee.idfuncionario = f.id
    WHERE
    ee.tenant_id = sqlc.arg('tenant_id')
    AND (
        (sqlc.arg('canceladas')::boolean IS FALSE AND ee.cancelada_em IS NULL) OR
        (sqlc.arg('canceladas')::boolean IS TRUE AND ee.cancelada_em IS NOT NULL)
    )
    AND (sqlc.narg('id_entrega')::int IS NULL OR ee.id = sqlc.narg('id_entrega'))
    AND (sqlc.narg('idfuncionario')::int IS NULL OR ee.idfuncionario = sqlc.narg('idfuncionario'))
    AND (sqlc.narg('id_unidade')::int IS NULL OR ee.id_unidade = sqlc.narg('id_unidade')::int)
    AND (sqlc.narg('data_inicio')::date IS NULL OR ee.data_entrega >= sqlc.narg('data_inicio')::date)
    AND (sqlc.narg('data_fim')::date IS NULL OR ee.data_entrega <= sqlc.narg('data_fim')::date)
    -- busca da tela: funcionário (nome/matrícula), código de validação ou nome de um EPI entregue
    AND (sqlc.narg('busca')::text IS NULL
        OR f.nome ILIKE '%' || sqlc.narg('busca') || '%'
        OR f.matricula::text LIKE '%' || sqlc.narg('busca') || '%'
        OR ee.token_validacao ILIKE '%' || sqlc.narg('busca') || '%'
        -- IN, não EXISTS correlacionado: os EPIs que batem com a busca saem uma vez só
        OR ee.id IN (
            SELECT ie.id_entrega_cabecalho FROM epis_entregues ie
            WHERE ie.tenant_id = sqlc.arg('tenant_id') AND ie.ativo = TRUE
              AND ie.id_epi IN (SELECT ep.id FROM epi ep WHERE ep.tenant_id = sqlc.arg('tenant_id')
                                  AND ep.nome ILIKE '%' || sqlc.narg('busca') || '%')
        ))
)
-- uma linha por EPI+tamanho: a soma dá os itens e a contagem dá os tipos, numa passada só
-- (COUNT(DISTINCT) ordenava em disco). JOIN e não IN: com IN o plano virava um loop por entrega.
-- com_cards = false pula a soma (~70 ms com 120 mil itens): o service só pede na 1ª página,
-- as outras precisam só do total. ponytail: a 1ª página ainda soma o histórico do filtro inteiro;
-- se pesar, guardar os totais por dia.
SELECT
    (SELECT COUNT(*) FROM filtradas)::bigint AS total,
    COALESCE(SUM(t.quantidade), 0)::bigint AS total_itens,
    COUNT(t.quantidade)::bigint AS total_tipos
FROM (
    SELECT SUM(i.quantidade) AS quantidade
    FROM epis_entregues i
    INNER JOIN filtradas fl ON fl.id = i.id_entrega_cabecalho
    WHERE sqlc.arg('com_cards')::boolean AND i.tenant_id = sqlc.arg('tenant_id') AND i.ativo = TRUE
    GROUP BY i.id_epi, i.id_tamanho
) t;

-- name: CancelarEntrega :one
UPDATE entrega_epi
SET cancelada_em = CURRENT_DATE,
    ativo = FALSE,
    id_usuario_entrega_cancelamento = $2
WHERE id = $1 
  AND tenant_id = $3
  AND cancelada_em IS NULL
RETURNING id;

-- name: BuscarTodosItensEntrega :many
SELECT 
    i.id_entrega_cabecalho as entrega_id, i.id as item_id, i.quantidade,
    e.id as epi_id, e.nome as epi_nome, e.fabricante, e.ca, e.descricao as epi_desc, e.validade_ca,
    tp.id as tp_id, tp.nome as tp_nome,
    t.id as tam_id, t.tamanho as tam_nome
FROM epis_entregues i
INNER JOIN epi e ON i.id_epi = e.id
INNER JOIN tipo_protecao tp ON e.idtipoprotecao = tp.id
INNER JOIN tamanho t ON i.id_tamanho = t.id
WHERE 
    i.tenant_id = sqlc.arg('tenant_id') 
    AND i.id_entrega_cabecalho = ANY(sqlc.arg('ids_entrega')::int[])
    AND i.ativo = TRUE;

-- name: ListarItensEntregueCancelados :many
SELECT quantidade, id_entrada_item
FROM epis_entregues
WHERE id_entrega_cabecalho = $1 
  AND tenant_id = $2
  AND ativo = FALSE 
  AND deletado_em IS NOT NULL;

-- name: CancelaEntregaPorIdTroca :one
UPDATE entrega_epi
SET cancelada_em = CURRENT_DATE,
    ativo = FALSE,
    id_usuario_entrega_cancelamento = $2
WHERE IdTroca = $1 
  AND tenant_id = $3
  AND cancelada_em IS NULL
RETURNING id;

-- name: ListarHistoricoEntregasPorMatricula :many
-- Dados da ficha de entrega (PDF): uma linha por lote consumido.
SELECT 
    emp.razao_social as razao_social, emp.cnpj, COALESCE(emp.logo_key, '')::text as logo_key,
    f.id as func_id, f.nome as func_nome, f.cpf ,f.matricula,
    d.id as dep_id, d.nome as dep_nome,
    ff.id as funcao_id, ff.nome as funcao_nome,
    ee.id as entrega_id, ee.data_entrega, ee.token_validacao,
    un.nome as unidade_nome, COALESCE(u.nome, '')::text as entregue_por,
    i.quantidade, e.ca, e.nome AS epi_nome, e.descricao,
    i.id_tamanho, t.tamanho, ee.assinatura
FROM entrega_epi ee
INNER JOIN empresas emp ON ee.tenant_id = emp.id
INNER JOIN funcionario f ON ee.IdFuncionario = f.id
INNER JOIN departamento d ON f.IdDepartamento = d.id
INNER JOIN funcao ff ON f.IdFuncao = ff.id
INNER JOIN unidade un ON un.id = ee.id_unidade AND un.tenant_id = ee.tenant_id
LEFT JOIN usuarios u ON u.id = ee.id_usuario_entrega
INNER JOIN epis_entregues i ON i.id_entrega_cabecalho = ee.id
INNER JOIN epi e ON e.id = i.id_epi
INNER JOIN tamanho t ON t.id = i.id_tamanho
WHERE f.matricula = $1
AND ee.tenant_id = $2
and ee.id = $3
AND ee.ativo = TRUE
ORDER BY i.id;

-- name: ListarTrocasPendentes :many
-- EPIs com vida útil cadastrada que o funcionário ainda tem em posse (entregue − devolvido > 0)
-- e cuja última entrega + vida_util_dias vence até a data informada. A troca na devolução gera
-- uma entrega nova, então ela reinicia a contagem.
WITH entregue AS (
    SELECT ee.idfuncionario, ie.id_epi, SUM(ie.quantidade)::int AS quantidade, MAX(ee.data_entrega)::date AS ultima_entrega
    FROM entrega_epi ee
    JOIN epis_entregues ie ON ie.id_entrega_cabecalho = ee.id AND ie.tenant_id = ee.tenant_id AND ie.ativo = TRUE
    WHERE ee.tenant_id = sqlc.arg('tenant_id') AND ee.ativo = TRUE
    GROUP BY ee.idfuncionario, ie.id_epi
), devolvido AS (
    SELECT d.idfuncionario, d.idepi, SUM(d.quantidadeadevolver)::int AS quantidade
    FROM devolucao d
    WHERE d.tenant_id = sqlc.arg('tenant_id') AND d.ativo = TRUE
    GROUP BY d.idfuncionario, d.idepi
)
SELECT
    f.id AS funcionario_id, f.nome AS funcionario_nome, f.matricula,
    e.id AS epi_id, e.nome AS epi_nome,
    (en.quantidade - COALESCE(dv.quantidade, 0))::int AS em_posse,
    en.ultima_entrega,
    (en.ultima_entrega + e.vida_util_dias)::date AS vence_em
FROM entregue en
JOIN epi e ON e.id = en.id_epi AND e.tenant_id = sqlc.arg('tenant_id') AND e.ativo = TRUE AND e.vida_util_dias IS NOT NULL
JOIN funcionario f ON f.id = en.idfuncionario AND f.tenant_id = sqlc.arg('tenant_id') AND f.ativo = TRUE
LEFT JOIN devolvido dv ON dv.idfuncionario = en.idfuncionario AND dv.idepi = en.id_epi
WHERE en.quantidade - COALESCE(dv.quantidade, 0) > 0
  AND (sqlc.narg('id_unidade')::int IS NULL OR f.id_unidade = sqlc.narg('id_unidade')::int)
  AND en.ultima_entrega + e.vida_util_dias <= sqlc.arg('ate')::date
ORDER BY vence_em, f.nome;

-- name: ListarFaltasKit :many
-- Funcionários ativos com menos EPI em posse (entregue − devolvido) do que o kit da função pede.
-- Quem nunca recebeu o EPI aparece com em_posse = 0.
WITH entregue AS (
    SELECT ee.idfuncionario, ie.id_epi, SUM(ie.quantidade)::int AS quantidade
    FROM entrega_epi ee
    JOIN epis_entregues ie ON ie.id_entrega_cabecalho = ee.id AND ie.tenant_id = ee.tenant_id AND ie.ativo = TRUE
    WHERE ee.tenant_id = sqlc.arg('tenant_id') AND ee.ativo = TRUE
    GROUP BY ee.idfuncionario, ie.id_epi
), devolvido AS (
    SELECT d.idfuncionario, d.idepi, SUM(d.quantidadeadevolver)::int AS quantidade
    FROM devolucao d
    WHERE d.tenant_id = sqlc.arg('tenant_id') AND d.ativo = TRUE
    GROUP BY d.idfuncionario, d.idepi
)
SELECT
    f.id AS funcionario_id, f.nome AS funcionario_nome, f.matricula, f.id_unidade,
    fn.nome AS funcao_nome,
    e.id AS epi_id, e.nome AS epi_nome,
    fe.quantidade AS exigido,
    (COALESCE(en.quantidade, 0) - COALESCE(dv.quantidade, 0))::int AS em_posse
FROM funcionario f
JOIN funcao fn ON fn.id = f.idfuncao AND fn.tenant_id = sqlc.arg('tenant_id')
JOIN funcao_epi fe ON fe.id_funcao = f.idfuncao AND fe.tenant_id = sqlc.arg('tenant_id')
JOIN epi e ON e.id = fe.id_epi AND e.tenant_id = sqlc.arg('tenant_id') AND e.ativo = TRUE
LEFT JOIN entregue en ON en.idfuncionario = f.id AND en.id_epi = fe.id_epi
LEFT JOIN devolvido dv ON dv.idfuncionario = f.id AND dv.idepi = fe.id_epi
WHERE f.tenant_id = sqlc.arg('tenant_id') -- SEGURANÇA
  AND f.ativo = TRUE
  AND (sqlc.narg('id_unidade')::int IS NULL OR f.id_unidade = sqlc.narg('id_unidade')::int)
  AND COALESCE(en.quantidade, 0) - COALESCE(dv.quantidade, 0) < fe.quantidade
ORDER BY f.nome, e.nome;
