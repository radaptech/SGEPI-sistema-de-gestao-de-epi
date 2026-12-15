-- Consulta de CA pública: "me avise quando este CA vencer". Quem se inscreve deixa o e-mail e
-- confirma pelo link (dupla confirmação, LGPD). Não referencia caepi por FK porque a importação
-- apaga e recarrega a tabela inteira.
CREATE TABLE alerta_ca (
    id BIGSERIAL PRIMARY KEY,
    ca VARCHAR(20) NOT NULL,              -- só dígitos, como em caepi
    email TEXT NOT NULL,                  -- minúsculo
    nome TEXT NOT NULL DEFAULT '',
    empresa TEXT NOT NULL DEFAULT '',
    -- vencimento: avisa 30 dias antes de vencer, ou se for cancelado/suspenso.
    -- renovacao: o CA estava vencido/cancelado ao se inscrever; avisa quando voltar a valer.
    tipo VARCHAR(20) NOT NULL CHECK (tipo IN ('vencimento', 'renovacao')),
    token VARCHAR(64) NOT NULL UNIQUE,    -- vai nos links de confirmar e cancelar
    criado_em TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmado_em TIMESTAMPTZ,
    avisado_em TIMESTAMPTZ,
    cancelado_em TIMESTAMPTZ,
    UNIQUE (ca, email)
);

CREATE INDEX idx_alerta_ca_pendente ON alerta_ca (ca) WHERE confirmado_em IS NOT NULL AND avisado_em IS NULL AND cancelado_em IS NULL;
