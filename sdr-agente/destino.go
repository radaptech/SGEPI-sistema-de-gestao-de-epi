package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"sync"
)

// DestinoArquivo grava leads e alertas em arquivos JSONL e no log.
// É o destino provisório até a planilha do Google e o WhatsApp (passo 4).
type DestinoArquivo struct {
	mu            sync.Mutex
	arquivoLead   string
	arquivoAlerta string
}

func NovoDestinoArquivo(pasta string) *DestinoArquivo {
	_ = os.MkdirAll(pasta, 0o755)
	return &DestinoArquivo{
		arquivoLead:   pasta + "/leads.jsonl",
		arquivoAlerta: pasta + "/alertas.jsonl",
	}
}

func (d *DestinoArquivo) RegistrarLead(_ context.Context, l Lead) error {
	slog.Info("lead registrado", "conversa", l.ConversaID, "nome", l.Nome, "empresa", l.Empresa, "nota", l.Nota)
	return d.anexar(d.arquivoLead, l)
}

func (d *DestinoArquivo) ChamarHumano(_ context.Context, a Alerta) error {
	slog.Warn("chamar humano", "conversa", a.ConversaID, "motivo", a.Motivo, "resumo", a.Resumo)
	return d.anexar(d.arquivoAlerta, a)
}

func (d *DestinoArquivo) anexar(caminho string, v any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, err := os.OpenFile(caminho, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(v)
}
