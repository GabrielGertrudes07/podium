package queue

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// AcoesPush valida o token de ação de uso único que vai no aviso de push (implementado por push.Service).
type AcoesPush interface {
	ConsumirAcao(itemID, token string) bool
}

// PushAcaoRequest é o corpo de POST /v1/queue/{id}/push-action.
type PushAcaoRequest struct {
	Token    string `json:"token"`
	Decision string `json:"decision"`
}

// RegisterPushActionRoutes liga POST /v1/queue/{id}/push-action (plano 105). Esta rota é PÚBLICA na borda (o service worker
// não tem credencial): quem autoriza é o token de ação (uso único, preso ao item, com validade). Regras:
//   - token inexistente, gasto, vencido ou de outro item: 403
//   - item de risco alto (ou que não é pedido de permissão): 403, mesmo com token válido
//   - item já decidido PELO DONO com a MESMA decisão do toque: 200 idempotente com o item (fechado pelo terminal ou pela
//     orquestradora não conta: 409, plano 57b)
//   - decisão não aplicada (hook ausente, pergunta, item já decidido de outro jeito): 409 {"codigo":"nao_decidido","mensagem":…}
//     (plano 57): o service worker só diz "Aprovado"/"Recusado" quando recebe 200 com o status decidido
func RegisterPushActionRoutes(mux *http.ServeMux, s *Service, a AcoesPush) {
	mux.HandleFunc("POST /v1/queue/{id}/push-action", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var req PushAcaoRequest
		if err := dec.Decode(&req); err != nil || (req.Decision != api.DecisaoAprovar && req.Decision != api.DecisaoNegar) {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo inválido")
			return
		}
		id := r.PathValue("id")
		if req.Token == "" || !a.ConsumirAcao(id, req.Token) {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "ação de push inválida, vencida ou já usada")
			return
		}
		it, err := s.Get(r.Context(), id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "item não encontrado")
				return
			}
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return
		}
		if it.Kind != api.QueueAprovacao || (it.Risk != api.RiscoBaixo && it.Risk != api.RiscoMedio) {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "este item só se decide no app")
			return
		}
		if it.Status != api.QueuePendente {
			respondeDecisaoPush(w, it, req.Decision)
			return
		}
		it, err = s.DecideFull(r.Context(), id, req.Decision, ByDono, "", Extra{})
		switch {
		case err == nil, errors.Is(err, ErrAlreadyDecided):
			respondeDecisaoPush(w, it, req.Decision)
		case errors.Is(err, ErrHookGone), errors.Is(err, ErrNotDecidable):
			naoDecidido(w, err.Error())
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "item não encontrado")
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
}

// respondeDecisaoPush: 200 com o item só se ele está decidido como o dono tocou E a decisão é do dono (motivo "dono" e
// decisor dono, a mesma regra de decideLocked, plano 57b). Fechado pelo terminal, pela orquestradora, por expiração etc. é 409.
func respondeDecisaoPush(w http.ResponseWriter, it api.QueueItem, decisao string) {
	doDono := it.Reason == MotivoDono && (it.DecidedBy == ByDono || it.DecidedBy == "")
	if doDono && ((decisao == api.DecisaoAprovar && it.Status == api.QueueAprovado) || (decisao == api.DecisaoNegar && it.Status == api.QueueNegado)) {
		api.WriteJSON(w, http.StatusOK, it)
		return
	}
	naoDecidido(w, "o pedido não foi decidido por este aviso: abra o Podium")
}

func naoDecidido(w http.ResponseWriter, msg string) {
	api.WriteJSON(w, http.StatusConflict, map[string]string{"codigo": "nao_decidido", "mensagem": msg})
}
