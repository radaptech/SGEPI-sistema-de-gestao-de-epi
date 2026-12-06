-- Consulta de CA pública: cada página lista os outros CAs do mesmo fabricante.
CREATE INDEX IF NOT EXISTS idx_caepi_fabricante ON caepi (fabricante);
