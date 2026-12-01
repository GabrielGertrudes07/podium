package queue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

const (
	// MaxPedidoBytes é o tamanho máximo do texto de um pedido_orquestradora.
	MaxPedidoBytes = 2000
	// MaxPedidosPendentes é quantos pedidos de uma orquestradora podem esperar o dono ao mesmo tempo
	// (impede que uma orquestradora inunde a fila e as notificações).
	MaxPedidosPendentes = 5
	// PreviewPedido é fixo: o texto do pedido vem de um agente e nunca vira "efeito" descrito pelo daemon.
	PreviewPedido = "A orquestradora pede uma decisão sua. Aprovar não executa comando: só responde a ela, que decide o que fazer."
)

// Pedir cria um pedido_orquestradora: uma orquestradora pede ao dono algo que só ele decide (ex.: abrir
// mais executoras que o limite). Mesmo texto ainda pendente na mesma sessão não duplica (created=false).
// O pedido expira em Timeout e então é NEGADO. Aprovar só responde à orquestradora: o daemon não
// executa nada em nome dela. Risco é sempre "baixo" porque não há comando.
func (s *Service) Pedir(ctx context.Context, sessionID, text string) (it api.QueueItem, created bool, err error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > MaxPedidoBytes || !utf8.ValidString(text) {
		return api.QueueItem{}, false, ErrBadRequest
	}
	sum := sha256.Sum256([]byte(text))
	key := "pedido:" + hex.EncodeToString(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM queue_item WHERE session_id=? AND kind=? AND status='pendente' AND dedupe_key<>?`,
		sessionID, api.QueuePedidoOrquestradora, key).Scan(&n); err != nil {
		return api.QueueItem{}, false, err
	}
	if n >= MaxPedidosPendentes {
		return api.QueueItem{}, false, ErrTooMany
	}
	return s.enqueueLocked(ctx, sessionID, Request{Kind: api.QueuePedidoOrquestradora, Command: text,
		Risk: api.RiscoBaixo, Preview: PreviewPedido, Key: key})
}

// PreviewVirar é fixo (plano 71): o motivo vem do agente, mas o que uma orquestradora é e o que aprovar faz são texto do daemon.
const PreviewVirar = "Orquestradora planeja e delega o trabalho a executoras paralelas, sem executar. Aprovar marca esta sessão como orquestradora; recusar mantém tudo como está e a sessão faz o trabalho ela mesma."

// MaxMotivoVirar é o limite do motivo do pedido de virar orquestradora (o mesmo de tornar_orquestradora).
const MaxMotivoVirar = 300

// PedirVirar cria o pedido de virar orquestradora (plano 71). Idempotente: enquanto houver um pendente da sessão devolve o mesmo
// (created=false), qualquer que seja o motivo repetido. Expira em Timeout e vale como negado. Aprovar não executa nada aqui:
// quem marca a sessão é o gancho OnDecided do daemon.
func (s *Service) PedirVirar(ctx context.Context, sessionID, motivo string) (it api.QueueItem, created bool, err error) {
	motivo = strings.TrimSpace(motivo)
	if motivo == "" || utf8.RuneCountInString(motivo) > MaxMotivoVirar || !utf8.ValidString(motivo) {
		return api.QueueItem{}, false, ErrBadRequest
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enqueueLocked(ctx, sessionID, Request{Kind: api.QueueVirarOrquestradora, Command: motivo,
		Risk: api.RiscoBaixo, Preview: PreviewVirar, Key: ChaveVirar})
}

// PedirPastaExterna cria o pedido de aprovar um repositório fora da pasta da orquestradora (plano 99). root é a raiz canônica (o que fica
// gravado se o dono aprovar); vai em Command. Um pendente por (sessão, raiz): repetir devolve o mesmo (created=false). Expira em Timeout e vale
// como negado (não grava nada). Aprovar não executa nada aqui: quem grava é o gancho OnDecided do daemon.
func (s *Service) PedirPastaExterna(ctx context.Context, sessionID, root string) (it api.QueueItem, created bool, err error) {
	if strings.TrimSpace(root) == "" || len(root) > 4096 || !utf8.ValidString(root) {
		return api.QueueItem{}, false, ErrBadRequest
	}
	sum := sha256.Sum256([]byte(root))
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enqueueLocked(ctx, sessionID, Request{Kind: api.QueuePastaExterna, Command: root, Risk: api.RiscoMedio,
		Preview: PreviewPastaExterna, Key: "pasta_externa:" + hex.EncodeToString(sum[:])})
}

// PreviewPastaExterna é fixo: o caminho vem de um agente, o que aprovar faz é texto do daemon.
const PreviewPastaExterna = "A orquestradora quer abrir executoras neste repositório, fora da pasta dela. Aprovar libera este repositório (e as pastas dentro dele) para as orquestradoras daqui em diante; você pode revogar depois. Recusar mantém tudo como está."

// ChaveVirar é a chave de repetição do pedido de virar orquestradora: um pendente por sessão.
const ChaveVirar = "virar_orquestradora"

// RegisterRequestRoutes liga as rotas que a orquestradora (token de escopo) usa para pedir ao dono e
// acompanhar o pedido. scopeFrom devolve a sessão dona do token de escopo ("" = token mestre).
// Decidir NÃO está aqui: só o token mestre alcança POST /v1/queue/{id}/decide (o Guard nega o escopo).
func RegisterRequestRoutes(mux *http.ServeMux, s *Service, scopeFrom func(context.Context) string) {
	mux.HandleFunc("POST /v1/queue/requests", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var req api.QueuePedidoRequest
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
			return
		}
		sid := req.SessionID
		if owner := scopeFrom(r.Context()); owner != "" {
			if sid != "" && sid != owner {
				api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "a orquestradora só pede em nome da própria sessão")
				return
			}
			sid = owner
		}
		if sid == "" {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "session_id é obrigatório")
			return
		}
		it, created, err := s.Pedir(r.Context(), sid, req.Text)
		switch {
		case err == nil && created:
			api.WriteJSON(w, http.StatusCreated, it)
		case err == nil:
			api.WriteJSON(w, http.StatusOK, it)
		case errors.Is(err, ErrBadRequest):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "text é obrigatório e vai até 2000 bytes")
		case errors.Is(err, ErrTooMany):
			api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, err.Error())
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
		case errors.Is(err, ErrSessionEnded):
			api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, err.Error())
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
	mux.HandleFunc("GET /v1/queue/{id}", func(w http.ResponseWriter, r *http.Request) {
		it, err := s.Get(r.Context(), r.PathValue("id"))
		if err != nil || (scopeFrom(r.Context()) != "" && (it.SessionID != scopeFrom(r.Context()) || (it.Kind != api.QueuePedidoOrquestradora && it.Kind != api.QueueVirarOrquestradora && it.Kind != api.QueuePastaExterna))) {
			if err != nil && !errors.Is(err, ErrNotFound) {
				api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
				return
			}
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "item da fila não encontrado") // igual para inexistente e alheio
			return
		}
		api.WriteJSON(w, http.StatusOK, it)
	})
}
