-- Listagens paginadas (entregas e funcionários):
-- filtro por tenant + ORDER BY data_entrega, itens buscados pelas entregas da página,
-- e os totais de entregas por funcionário
CREATE INDEX IF NOT EXISTS idx_entrega_epi_tenant_data ON entrega_epi (tenant_id, data_entrega DESC);
CREATE INDEX IF NOT EXISTS idx_epis_entregues_entrega ON epis_entregues (id_entrega_cabecalho);
CREATE INDEX IF NOT EXISTS idx_entrega_epi_funcionario ON entrega_epi (idfuncionario);
