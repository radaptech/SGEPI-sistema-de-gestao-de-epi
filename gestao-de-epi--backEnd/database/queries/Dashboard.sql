-- Dashboard: as somas saem prontas do banco, em JSON, numa ida só. Antes o front baixava todas as
-- entradas, entregas, itens e devoluções do tenant e somava no navegador.
-- "Hoje" é o dia em São Paulo, como no painel master. id_unidade nulo = todas as unidades.

-- name: DashboardResumo :one
-- Cards e janelas de detalhe da aba Pendências.
WITH hoje AS (
    SELECT (now() AT TIME ZONE 'America/Sao_Paulo')::date AS dia
), lote AS (
    SELECT ei.id_unidade, ei.id_epi, ei.id_tamanho, ei.quantidade_atual, ei.valor_unitario
    FROM entrada_epi_item ei
    WHERE ei.tenant_id = sqlc.arg('tenant_id') AND ei.ativo = TRUE
      AND (sqlc.narg('id_unidade')::int IS NULL OR ei.id_unidade = sqlc.narg('id_unidade')::int)
)
SELECT json_build_object(
    'entregas_mes', (
        SELECT COUNT(*) FROM entrega_epi ee, hoje h
        WHERE ee.tenant_id = sqlc.arg('tenant_id') AND ee.ativo = TRUE
          AND (sqlc.narg('id_unidade')::int IS NULL OR ee.id_unidade = sqlc.narg('id_unidade')::int)
          AND ee.data_entrega >= date_trunc('month', h.dia)
          AND ee.data_entrega < date_trunc('month', h.dia) + interval '1 month'),
    'devolucoes_hoje', (
        SELECT COUNT(*) FROM devolucao d, hoje h
        WHERE d.tenant_id = sqlc.arg('tenant_id') AND d.ativo = TRUE
          AND (sqlc.narg('id_unidade')::int IS NULL OR d.id_unidade = sqlc.narg('id_unidade')::int)
          AND d.data_devolucao = h.dia),
    'entradas_registradas', (SELECT COUNT(*) FROM lote),
    -- saldo e valor por EPI e tamanho, somando os lotes de todas as unidades do filtro
    'estoque', (
        SELECT COALESCE(json_agg(s ORDER BY s.item, s.tamanho), '[]') FROM (
            SELECT l.id_epi, l.id_tamanho, e.nome AS item, t.tamanho,
                   SUM(l.quantidade_atual) AS quantidade,
                   SUM(l.quantidade_atual * l.valor_unitario)::float8 AS valor_total
            FROM lote l
            JOIN epi e ON e.id = l.id_epi AND e.tenant_id = sqlc.arg('tenant_id')
            JOIN tamanho t ON t.id = l.id_tamanho AND t.tenant_id = sqlc.arg('tenant_id')
            GROUP BY l.id_epi, l.id_tamanho, e.nome, t.tamanho
        ) s),
    -- no alerta mínimo do EPI ou abaixo, por unidade e tamanho (saldo zero também: acabou)
    'estoque_baixo', (
        SELECT COALESCE(json_agg(s ORDER BY s.quantidade, s.item), '[]') FROM (
            SELECT l.id_unidade, u.nome AS unidade, l.id_epi, e.nome AS item, l.id_tamanho, t.tamanho,
                   SUM(l.quantidade_atual) AS quantidade, e.alerta_minimo
            FROM lote l
            JOIN epi e ON e.id = l.id_epi AND e.tenant_id = sqlc.arg('tenant_id') AND e.ativo = TRUE AND e.alerta_minimo > 0
            JOIN tamanho t ON t.id = l.id_tamanho AND t.tenant_id = sqlc.arg('tenant_id')
            JOIN unidade u ON u.id = l.id_unidade AND u.tenant_id = sqlc.arg('tenant_id')
            GROUP BY l.id_unidade, u.nome, l.id_epi, e.nome, l.id_tamanho, t.tamanho, e.alerta_minimo
            HAVING SUM(l.quantidade_atual) <= e.alerta_minimo
        ) s)
)::text AS resumo;

-- name: DashboardIndicadores :one
-- Aba Indicadores. Custo = quantidade entregue × preço médio ponderado de entrada do EPI
-- (Σ qtd × valor / Σ qtd dos lotes do filtro). A série cobre os últimos `meses` meses, do mês
-- atual para trás; o front preenche os meses sem entrega.
-- ponytail: lê os itens do período a cada abertura (~120 mil em 12 meses no teste de carga);
-- se pesar, guardar os totais por mês/EPI/unidade numa tabela atualizada na entrega.
WITH j AS (
    SELECT dia AS hoje,
           (date_trunc('month', dia) - make_interval(months => sqlc.arg('meses')::int - 1))::date AS inicio,
           (date_trunc('month', dia) - interval '1 month')::date AS inicio_anterior,
           date_trunc('month', dia)::date AS inicio_mes,
           dia - 90 AS inicio_90
    FROM (SELECT (now() AT TIME ZONE 'America/Sao_Paulo')::date AS dia) h
), preco AS (
    SELECT ei.id_epi, SUM(ei.quantidade * ei.valor_unitario) / SUM(ei.quantidade) AS preco
    FROM entrada_epi_item ei
    WHERE ei.tenant_id = sqlc.arg('tenant_id') AND ei.ativo = TRUE AND ei.quantidade > 0 AND ei.valor_unitario > 0
      AND (sqlc.narg('id_unidade')::int IS NULL OR ei.id_unidade = sqlc.narg('id_unidade')::int)
    GROUP BY ei.id_epi
), base AS (
    SELECT ee.data_entrega AS data, ee.id_unidade, ie.id_epi, ie.quantidade AS qtd,
           ie.quantidade * COALESCE(p.preco, 0) AS custo, p.preco IS NULL AS sem_preco,
           COALESCE(d.nome, 'Sem departamento') AS departamento
    FROM entrega_epi ee
    JOIN epis_entregues ie ON ie.id_entrega_cabecalho = ee.id AND ie.tenant_id = ee.tenant_id AND ie.ativo = TRUE
    LEFT JOIN preco p ON p.id_epi = ie.id_epi
    LEFT JOIN funcionario f ON f.id = ee.idfuncionario AND f.tenant_id = sqlc.arg('tenant_id')
    LEFT JOIN funcao fn ON fn.id = f.idfuncao AND fn.tenant_id = sqlc.arg('tenant_id')
    LEFT JOIN departamento d ON d.id = fn.iddepartamento AND d.tenant_id = sqlc.arg('tenant_id')
    CROSS JOIN j
    WHERE ee.tenant_id = sqlc.arg('tenant_id') AND ee.ativo = TRUE
      AND (sqlc.narg('id_unidade')::int IS NULL OR ee.id_unidade = sqlc.narg('id_unidade')::int)
      AND ee.data_entrega >= LEAST(j.inicio, j.inicio_anterior, j.inicio_90)
), soma AS (
    -- uma passada só pelos itens: cada GROUPING SET é um dos blocos da tela (g diz qual)
    SELECT GROUPING(mes, departamento, id_unidade, id_epi) AS g, mes, departamento, id_unidade, id_epi,
           SUM(custo) FILTER (WHERE no_periodo) AS custo,
           SUM(qtd) FILTER (WHERE no_periodo) AS qtd,
           COUNT(*) FILTER (WHERE no_periodo AND sem_preco) AS sem_preco,
           SUM(custo) FILTER (WHERE no_periodo AND data <= hoje) AS custo_ate_hoje,
           SUM(qtd) FILTER (WHERE data BETWEEN inicio_90 AND hoje) AS qtd_90,
           -- mês anterior do dia 1 até o dia de hoje (comparar 7 dias com 30 engana)
           SUM(custo) FILTER (WHERE data >= inicio_anterior AND data < inicio_mes
                                AND extract(day FROM data) <= extract(day FROM hoje)) AS custo_anterior
    FROM (
        SELECT b.*, j.*, b.data >= j.inicio AS no_periodo,
               CASE WHEN b.data >= j.inicio THEN date_trunc('month', b.data) END AS mes
        FROM base b, j
    ) x
    GROUP BY GROUPING SETS ((mes), (departamento), (id_unidade), (id_epi), ())
), cabecalho AS (
    -- quantas entregas: cada linha de entrega_epi já é uma (contar distinto nos itens ia para o disco)
    SELECT date_trunc('month', ee.data_entrega) AS mes,
           COUNT(*) FILTER (WHERE ee.data_entrega >= j.inicio) AS no_mes,
           COUNT(*) FILTER (WHERE ee.data_entrega < j.inicio_mes
                              AND extract(day FROM ee.data_entrega) <= extract(day FROM j.hoje)) AS anterior_ate_hoje
    FROM entrega_epi ee, j
    WHERE ee.tenant_id = sqlc.arg('tenant_id') AND ee.ativo = TRUE
      AND (sqlc.narg('id_unidade')::int IS NULL OR ee.id_unidade = sqlc.narg('id_unidade')::int)
      AND ee.data_entrega >= LEAST(j.inicio, j.inicio_anterior)
    GROUP BY 1
)
SELECT json_build_object(
    'serie', (
        SELECT COALESCE(json_agg(s ORDER BY s.mes), '[]') FROM (
            SELECT to_char(m.mes, 'YYYY-MM') AS mes, m.custo::float8 AS custo, COALESCE(c.no_mes, 0) AS entregas,
                   m.qtd AS itens, m.sem_preco
            FROM soma m LEFT JOIN cabecalho c ON c.mes = m.mes
            WHERE m.g = 7 AND m.mes IS NOT NULL
        ) s),
    'mes_anterior_ate_hoje', json_build_object(
        'custo', (SELECT COALESCE(custo_anterior, 0)::float8 FROM soma WHERE g = 15),
        'entregas', (SELECT COALESCE(SUM(anterior_ate_hoje), 0) FROM cabecalho, j WHERE mes = j.inicio_anterior)),
    'custo_por_departamento', (
        SELECT COALESCE(json_agg(s ORDER BY s.valor DESC), '[]') FROM (
            SELECT departamento AS nome, custo::float8 AS valor FROM soma WHERE g = 11 AND custo IS NOT NULL
        ) s),
    'epis_mais_entregues', (
        SELECT COALESCE(json_agg(s ORDER BY s.valor DESC), '[]') FROM (
            SELECT e.nome, m.qtd AS valor
            FROM soma m JOIN epi e ON e.id = m.id_epi AND e.tenant_id = sqlc.arg('tenant_id')
            WHERE m.g = 14 AND m.qtd > 0
        ) s),
    -- custo de cada unidade no período, até hoje
    'custo_por_unidade', (
        SELECT COALESCE(json_agg(s), '[]') FROM (
            SELECT id_unidade, custo_ate_hoje::float8 AS custo FROM soma WHERE g = 13 AND custo_ate_hoje IS NOT NULL
        ) s),
    'funcionarios_por_unidade', (
        SELECT COALESCE(json_agg(s), '[]') FROM (
            SELECT f.id_unidade, COUNT(*) AS total FROM funcionario f
            WHERE f.tenant_id = sqlc.arg('tenant_id') AND f.ativo = TRUE
              AND (sqlc.narg('id_unidade')::int IS NULL OR f.id_unidade = sqlc.narg('id_unidade')::int)
            GROUP BY f.id_unidade
        ) s),
    -- EPIs que acabam em até 30 dias no ritmo de consumo dos últimos 90
    'estoque_acabando', (
        SELECT COALESCE(json_agg(s ORDER BY s.dias), '[]') FROM (
            SELECT c.id_epi, e.nome AS item, COALESCE(sd.saldo, 0) AS saldo,
                   floor(COALESCE(sd.saldo, 0) * 90.0 / c.qtd_90)::int AS dias
            FROM soma c
            JOIN epi e ON e.id = c.id_epi AND e.tenant_id = sqlc.arg('tenant_id')
            LEFT JOIN (
                SELECT ei.id_epi, SUM(ei.quantidade_atual) AS saldo FROM entrada_epi_item ei
                WHERE ei.tenant_id = sqlc.arg('tenant_id') AND ei.ativo = TRUE
                  AND (sqlc.narg('id_unidade')::int IS NULL OR ei.id_unidade = sqlc.narg('id_unidade')::int)
                GROUP BY ei.id_epi
            ) sd ON sd.id_epi = c.id_epi
            WHERE c.g = 14 AND c.qtd_90 > 0 AND floor(COALESCE(sd.saldo, 0) * 90.0 / c.qtd_90) <= 30
        ) s)
)::text AS indicadores;
