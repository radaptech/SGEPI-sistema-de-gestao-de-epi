// sdr-agente é o SDR de IA do SGEPI: qualifica leads que chegam pelo site e pelo
// WhatsApp, seguindo o roteiro comercial, e avisa o time quando é hora de assumir.
//
//	go run .                       # servidor HTTP com o chat de teste em http://localhost:8090
//	go run . simular [modelos...]  # conversas simuladas, para comparar modelos
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

//go:embed chat.html
var paginaChat []byte

func env(chave, padrao string) string {
	if v := strings.TrimSpace(os.Getenv(chave)); v != "" {
		return v
	}
	return padrao
}

func main() {
	modelo := env("SDR_MODELO", "claude-haiku-5-5")
	esforco := env("SDR_ESFORCO", "low")
	pasta := env("SDR_PASTA_DADOS", "dados")

	if len(os.Args) > 1 && os.Args[1] == "simular" {
		modelos := os.Args[2:]
		if len(modelos) == 0 {
			modelos = []string{modelo}
		}
		if err := simular(context.Background(), modelos, esforco, pasta); err != nil {
			slog.Error("simulação falhou", "erro", err)
			os.Exit(1)
		}
		return
	}

	cliente := anthropic.NewClient()
	agente := NovoAgente(&cliente.Messages, modelo, esforco, NovoDestinoArquivo(pasta))

	go func() {
		for range time.Tick(time.Hour) {
			agente.Limpar()
		}
	}()

	srv := &http.Server{
		Addr:              ":" + env("PORT", "8090"),
		Handler:           rotas(agente, env("SDR_ORIGEM_PERMITIDA", "")),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt)
	defer parar()
	go func() {
		<-ctx.Done()
		desligar, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelar()
		_ = srv.Shutdown(desligar)
	}()
	slog.Info("SDR no ar", "endereco", srv.Addr, "modelo", modelo, "esforco", esforco)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("servidor parou", "erro", err)
		os.Exit(1)
	}
}

const maxCaracteresMensagem = 1000

type pedidoChat struct {
	ConversaID string `json:"conversa_id"`
	Mensagem   string `json:"mensagem"`
}

func rotas(agente *Agente, origemPermitida string) http.Handler {
	limite := novoLimitador(20, 10*time.Minute)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(paginaChat)
	})
	mux.HandleFunc("GET /saude", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		if !limite.permitir(ipDe(r)) {
			responderJSON(w, http.StatusTooManyRequests, map[string]string{"erro": "muitas mensagens, tente de novo em alguns minutos"})
			return
		}
		var p pedidoChat
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&p); err != nil {
			responderJSON(w, http.StatusBadRequest, map[string]string{"erro": "json inválido"})
			return
		}
		if len([]rune(p.Mensagem)) > maxCaracteresMensagem || len(p.ConversaID) > 100 {
			responderJSON(w, http.StatusBadRequest, map[string]string{"erro": "mensagem muito longa"})
			return
		}
		resposta, err := agente.Responder(r.Context(), "site:"+p.ConversaID, "site", p.Mensagem)
		if err != nil {
			slog.Error("erro respondendo", "conversa", p.ConversaID, "erro", err)
			responderJSON(w, http.StatusBadGateway, map[string]string{"erro": "não consegui responder agora, tente de novo"})
			return
		}
		responderJSON(w, http.StatusOK, map[string]string{"resposta": resposta})
	})

	return comCORS(mux, origemPermitida)
}

// comCORS libera o chat para ser embutido no site da RadapTech (outra origem).
func comCORS(h http.Handler, origem string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origem != "" && r.Header.Get("Origin") == origem {
			w.Header().Set("Access-Control-Allow-Origin", origem)
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func responderJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ipDe(r *http.Request) string {
	// No Railway o IP real vem no X-Forwarded-For (primeiro da lista).
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitador conta mensagens por IP numa janela fixa, para ninguém gastar a API à toa.
type limitador struct {
	mu     sync.Mutex
	max    int
	janela time.Duration
	contas map[string]*contaIP
}

type contaIP struct {
	inicio time.Time
	n      int
}

func novoLimitador(max int, janela time.Duration) *limitador {
	return &limitador{max: max, janela: janela, contas: map[string]*contaIP{}}
}

func (l *limitador) permitir(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := time.Now()
	if len(l.contas) > 10000 {
		for k, c := range l.contas {
			if agora.Sub(c.inicio) > l.janela {
				delete(l.contas, k)
			}
		}
	}
	c, ok := l.contas[ip]
	if !ok || agora.Sub(c.inicio) > l.janela {
		l.contas[ip] = &contaIP{inicio: agora, n: 1}
		return true
	}
	c.n++
	return c.n <= l.max
}
