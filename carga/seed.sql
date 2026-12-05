-- Tenant "carga" com volume realista para o teste de carga. Rode num banco SEPARADO (ver carga/teste.js).
-- Login: admin@carga.local / Carga@123 (o hash abaixo é dessa senha).
\set ON_ERROR_STOP on
BEGIN;
INSERT INTO empresas (nome_fantasia, razao_social, cnpj, subdominio, plano_id, status, vencimento)
VALUES ('Carga','Carga LTDA','11222333000181','carga',1,'Ativa','2099-01-01');
select id as t from empresas where subdominio='carga' \gset
INSERT INTO usuarios (tenant_id,nome,email,senha_hash,role) VALUES (:t,'Admin Carga','admin@carga.local','$argon2id$v=19$m=65536,t=1,p=12$YG7wUEUMhQzwzqt0BmPb2w$AQjoKTktVMgz1OICx+90HTE5rlvj1gKJ+oLzh+IvyV8','admin');
INSERT INTO unidade (tenant_id,nome) SELECT :t,'Unidade '||g FROM generate_series(1,5) g;
INSERT INTO departamento (tenant_id,nome) SELECT :t,'Depto '||g FROM generate_series(1,10) g;
INSERT INTO funcao (tenant_id,nome,iddepartamento) SELECT :t,'Funcao '||g,(select min(id) from departamento where tenant_id=:t)+(g%10) FROM generate_series(1,40) g;
INSERT INTO funcionario (tenant_id,nome,matricula,idfuncao,iddepartamento,cpf,id_unidade)
SELECT :t,'Funcionario '||g,100000+g,f.id,f.iddepartamento,lpad(g::text,11,'0'),(select min(id) from unidade where tenant_id=:t)+(g%5)
FROM generate_series(1,3000) g JOIN LATERAL (select id,iddepartamento from funcao where tenant_id=:t order by id offset (g%40) limit 1) f ON true;
INSERT INTO tamanho (tenant_id,tamanho) SELECT :t,x FROM unnest(array['P','M','G','GG','UN']) x;
INSERT INTO epi (tenant_id,nome,fabricante,ca,descricao,validade_ca,idtipoprotecao,alerta_minimo,vida_util_dias)
SELECT :t,'EPI '||g,'Fabricante '||(g%15),(10000+g)::text,'descricao do epi '||g,'2030-01-01',1+(g%9),10,180 FROM generate_series(1,200) g;
INSERT INTO tamanhos_epis (tenant_id,idepi,idtamanho) SELECT :t,e.id,ta.id FROM epi e CROSS JOIN tamanho ta WHERE e.tenant_id=:t AND ta.tenant_id=:t;
INSERT INTO fornecedores (tenant_id,razao_social,nome_fantasia,cnpj,inscricao_estadual,ativo) SELECT :t,'Fornecedor '||g,'Forn '||g,lpad(g::text,14,'9'),'ISENTO',true FROM generate_series(1,20) g;
INSERT INTO entrada_nf (tenant_id,nota_fiscal_numero,data_emissao,id_usuario_criacao,idfornecedor,id_unidade)
SELECT :t,'NF'||g,current_date-(g%300),(select id from usuarios where tenant_id=:t),(select min(id) from fornecedores where tenant_id=:t)+(g%20),(select min(id) from unidade where tenant_id=:t)+(g%5) FROM generate_series(1,1000) g;
-- um lote por (epi,tamanho,unidade): 200*5*5 = 5000 lotes
INSERT INTO entrada_epi_item (tenant_id,entrada_nf_id,id_epi,id_tamanho,quantidade,quantidade_atual,data_fabricacao,data_validade,lote,valor_unitario,id_usuario_criacao,id_unidade)
SELECT :t,(select min(id) from entrada_nf where tenant_id=:t)+(row_number() over ()%1000),te.idepi,te.idtamanho,100000,100000,current_date-100,current_date+900,'L'||te.id||'-'||u.id,25.50,(select id from usuarios where tenant_id=:t),u.id
FROM tamanhos_epis te CROSS JOIN unidade u WHERE te.tenant_id=:t AND u.tenant_id=:t;
INSERT INTO entrega_epi (tenant_id,idfuncionario,data_entrega,assinatura,id_usuario_entrega,id_unidade)
SELECT :t,f.id,current_date-(g%365),'assinatura',(select id from usuarios where tenant_id=:t),f.id_unidade
FROM generate_series(1,60000) g JOIN funcionario f ON f.tenant_id=:t AND f.matricula=100001+(g%3000);
INSERT INTO epis_entregues (tenant_id,id_entrega_cabecalho,id_entrada_item,id_epi,id_tamanho,quantidade)
SELECT :t,en.id,l.id,l.id_epi,l.id_tamanho,1
FROM entrega_epi en, generate_series(0,1) k,
LATERAL (select id,id_epi,id_tamanho from entrada_epi_item where tenant_id=:t and id_unidade=en.id_unidade order by id offset ((en.id*7+k*131)%1000) limit 1) l
WHERE en.tenant_id=:t;
COMMIT;
ANALYZE;
