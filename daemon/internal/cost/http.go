package cost

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// RegisterRoutes liga GET /v1/cost/summary e GET /v1/cost/sessions/{id} ao mux. A autenticação
// (token em toda rota) é do mux de quem chama: embrulhe com api.RequireToken.
// Acréscimos ao contrato v1: summary aceita ?days=N (1–90, padrão 30) e ?account=<id> (plano 66).
func RegisterRoutes(mux *http.ServeMux, s *Service) {
	mux.HandleFunc("GET /v1/cost/summary", func(w http.ResponseWriter, r *http.Request) {
		days := 30
		if v := r.URL.Query().Get("days"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 90 {
				api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "days deve ser um número de 1 a 90")
				return
			}
			days = n
		}
		// Plano 66: ?account=<id> filtra por conta ("_sem_conta" = sessões sem conta; ausente = todas).
		account := r.URL.Query().Get("account")
		if len(account) > 100 {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "account inválida")
			return
		}
		// Nunca espera sem limite: passando de ~1,5 s, devolve o último resumo bom (ou vazio) com importing=true.
		api.WriteJSON(w, http.StatusOK, s.SummaryFastFor(r.Context(), days, account))
	})
	mux.HandleFunc("GET /v1/cost/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.SessionCost(r.Context(), r.PathValue("id"))
		if errors.Is(err, ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
			return
		}
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha ao calcular o custo da sessão")
			return
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
}
