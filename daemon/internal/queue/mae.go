package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 57 (F): a orquestradora decide os pedidos de permissão das PRÓPRIAS executoras. O que ela pode aprovar depende do risco
// do item e da política da mãe (session.child_approval); negar é sempre permitido. Quem decidiu fica no item (decided_by).

var (
	ErrNotChild   = errors.New("o pedido não é de uma executora desta orquestradora")
	ErrPolicy     = errors.New("a política desta orquestradora não permite aprovar este pedido: negue ou encaminhe ao dono (pedir_ao_dono)")
	ErrBadPolicy  = errors.New("policy deve ser padrao, so_baixo ou so_dono")
	ErrNotOrch    = errors.New("a sessão não é uma orquestradora viva")
	ErrNativeOnly = errors.New("este pedido é um diálogo do Claude Code que não passa pela fila: a orquestradora só pode negar (Esc) ou encaminhar ao dono")
)

// ByOrquestradora é o decided_by das decisões tomadas pela mãe.
func ByOrquestradora(mae string) string { return "orquestradora:" + mae }

// PodeAprovar diz se a política deixa a mãe aprovar um pedido deste risco. Risco alto nunca: vai ao dono.
func PodeAprovar(policy, risk string) bool {
	switch policy {
	case api.AprovacaoSoDono:
		return false
	case api.AprovacaoSoBaixo:
		return risk == api.RiscoBaixo
	default: // padrão: baixo e médio
		return risk == api.RiscoBaixo || risk == api.RiscoMedio
	}
}

// RotuloPolitica é o nome da política na API ("" no banco = padrao).
func RotuloPolitica(policy string) string {
	if policy == api.AprovacaoPadrao {
		return "padrao"
	}
	return policy
}

func politicaDoRotulo(r string) (string, bool) {
	switch r {
	case "padrao":
		return api.AprovacaoPadrao, true
	case api.AprovacaoSoBaixo, api.AprovacaoSoDono:
		return r, true
	}
	return "", false
}

// Policy devolve a política da orquestradora ("" = padrão).
func (s *Service) Policy(ctx context.Context, mae string) (string, error) {
	var p string
	err := s.db.QueryRowContext(ctx, `SELECT child_approval FROM session WHERE id=?`, mae).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return p, err
}

// SetPolicy grava a política (só o dono chama). Só orquestradora tem política.
func (s *Service) SetPolicy(ctx context.Context, mae, rotulo string) error {
	p, ok := politicaDoRotulo(rotulo)
	if !ok {
		return ErrBadPolicy
	}
	res, err := s.db.ExecContext(ctx, `UPDATE session SET child_approval=? WHERE id=? AND orchestrator=1`, p, mae)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotOrch
	}
	return nil
}

// HasItemSince diz se a sessão tem algum item na fila (de qualquer tipo e situação) criado a partir de `desde`. Um pedido que
// passou pela fila (aprovação, pergunta, já decidido ou não) nunca é "diálogo nativo": a mãe não pode cancelá-lo com o Esc.
func (s *Service) HasItemSince(sessionID string, desde time.Time) bool {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(1) FROM queue_item WHERE session_id=? AND created_at >= ?`, sessionID, desde.UTC().Format(time.RFC3339)).Scan(&n)
	return err != nil || n > 0 // sem conseguir ler, na dúvida não é nativo (a mãe não cancela nada)
}

// HasPendingApproval diz se a sessão tem um pedido de aprovação (permissão de ferramenta) pendente na fila.
func (s *Service) HasPendingApproval(sessionID string) bool {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(1) FROM queue_item WHERE session_id=? AND status='pendente' AND kind=?`, sessionID, api.QueueAprovacao).Scan(&n)
	return err != nil || n > 0 // sem conseguir ler, na dúvida a mãe não digita na filha
}

// ChildRequests lista os pedidos de aprovação pendentes das executoras diretas e vivas da mãe.
func (s *Service) ChildRequests(ctx context.Context, mae string) (string, []api.ChildRequest, error) {
	policy, err := s.Policy(ctx, mae)
	if err != nil {
		return "", nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT q.id, q.session_id, s.title, q.command, q.risk, q.preview, q.created_at
FROM queue_item q JOIN session s ON s.id = q.session_id
WHERE s.parent_id = ? AND s.ended_at IS NULL AND q.status = 'pendente' AND q.kind = ?
ORDER BY q.created_at, q.id`, mae, api.QueueAprovacao)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	out := []api.ChildRequest{}
	for rows.Next() {
		var r api.ChildRequest
		if err := rows.Scan(&r.ID, &r.ChildID, &r.Title, &r.Command, &r.Risk, &r.Preview, &r.CreatedAt); err != nil {
			return "", nil, err
		}
		r.Decide = "so_negar"
		if PodeAprovar(policy, r.Risk) {
			r.Decide = "decide"
		}
		out = append(out, r)
	}
	return policy, out, rows.Err()
}

// DecideAsMother decide um pedido de uma executora direta da mãe. Pedido de outra árvore: ErrNotChild (403). Aprovar contra a
// política ou com risco alto: ErrPolicy. Registra quem decidiu e o motivo.
func (s *Service) DecideAsMother(ctx context.Context, mae, itemID, decision, note string) (api.QueueItem, error) {
	return s.DecideAsMotherFull(ctx, mae, itemID, decision, note, nil)
}

// DecideAsMotherFull é DecideAsMother com as respostas de uma pergunta da executora (plano 92): a mãe responde o item
// "pergunta" (AskUserQuestion) com pergunta → resposta; a política de risco não se aplica (não é permissão de ferramenta).
func (s *Service) DecideAsMotherFull(ctx context.Context, mae, itemID, decision, note string, answers map[string]string) (api.QueueItem, error) {
	if decision != api.DecisaoAprovar && decision != api.DecisaoNegar {
		return api.QueueItem{}, ErrBadDecision
	}
	var parent sql.NullString
	var risk, kind string
	err := s.db.QueryRowContext(ctx, `SELECT s.parent_id, q.risk, q.kind FROM queue_item q JOIN session s ON s.id = q.session_id WHERE q.id=?`, itemID).Scan(&parent, &risk, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return api.QueueItem{}, ErrNotFound
	}
	if err != nil {
		return api.QueueItem{}, err
	}
	if !parent.Valid || parent.String != mae {
		return api.QueueItem{}, ErrNotChild
	}
	if kind == api.QueuePergunta {
		if decision == api.DecisaoAprovar && len(answers) == 0 {
			return api.QueueItem{}, ErrAnswersNeeded
		}
		return s.DecideFull(ctx, itemID, decision, ByOrquestradora(mae), strings.TrimSpace(note), Extra{Answers: answers})
	}
	if kind != api.QueueAprovacao {
		return api.QueueItem{}, ErrNotDecidable // pedido_orquestradora não é da mãe
	}
	if decision == api.DecisaoAprovar {
		policy, err := s.Policy(ctx, mae)
		if err != nil {
			return api.QueueItem{}, err
		}
		if !PodeAprovar(policy, risk) {
			return api.QueueItem{}, ErrPolicy
		}
	}
	return s.DecideBy(ctx, itemID, decision, ByOrquestradora(mae), strings.TrimSpace(note))
}

// Nativo é o que a mãe usa para os diálogos do Claude Code que não passam pela fila (implementado pelo Manager).
type Nativo interface {
	// PedidosNativos lista as executoras de mae paradas num diálogo nativo (id "nativo:<filha>").
	PedidosNativos(ctx context.Context, mae string) []api.ChildRequest
	// NegarNativo manda o Esc (rejeita o diálogo) à executora, se ela é filha direta da mãe e segue no diálogo.
	NegarNativo(ctx context.Context, mae, filha string) error
}

// PrefixoNativo marca o id de um diálogo nativo na lista da mãe.
const PrefixoNativo = "nativo:"

// RegisterMotherRoutes liga as rotas da orquestradora sobre os pedidos das filhas. scopeFrom é o dono do token de escopo ("" =
// mestre): a rota só serve à própria orquestradora; o mestre decide por /v1/queue/{id}/decide.
func RegisterMotherRoutes(mux *http.ServeMux, s *Service, scopeFrom func(context.Context) string, nat Nativo) {
	apenasMae := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		id := r.PathValue("id")
		if scopeFrom(r.Context()) != id {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só a própria orquestradora (token de escopo dela) usa esta rota")
			return "", false
		}
		return id, true
	}
	mux.HandleFunc("GET /v1/sessions/{id}/child-requests", func(w http.ResponseWriter, r *http.Request) {
		mae, ok := apenasMae(w, r)
		if !ok {
			return
		}
		policy, items, err := s.ChildRequests(r.Context(), mae)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
				return
			}
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return
		}
		if nat != nil {
			items = append(items, nat.PedidosNativos(r.Context(), mae)...)
		}
		api.WriteJSON(w, http.StatusOK, api.ChildRequestList{Policy: RotuloPolitica(policy), Items: items})
	})
	mux.HandleFunc("POST /v1/sessions/{id}/child-requests/{item}/decide", func(w http.ResponseWriter, r *http.Request) {
		mae, ok := apenasMae(w, r)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var req api.ChildDecideRequest
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
			return
		}
		item := r.PathValue("item")
		if strings.HasPrefix(item, PrefixoNativo) {
			s.decidirNativo(w, r, nat, mae, strings.TrimPrefix(item, PrefixoNativo), req)
			return
		}
		it, err := s.DecideAsMotherFull(r.Context(), mae, item, req.Decision, req.Note, req.Answers)
		switch {
		case err == nil:
			api.WriteJSON(w, http.StatusOK, it)
		case errors.Is(err, ErrNotChild), errors.Is(err, ErrPolicy):
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, err.Error())
		case errors.Is(err, ErrBadDecision), errors.Is(err, ErrNotDecidable), errors.Is(err, ErrAnswersNeeded):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, err.Error())
		case errors.Is(err, ErrAlreadyDecided), errors.Is(err, ErrHookGone):
			api.WriteError(w, http.StatusConflict, api.CodeAlreadyDecided, err.Error()+" (situação: "+it.Status+")")
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
	// A política é decisão do dono: só o token mestre alcança (o Guard nega o escopo).
	mux.HandleFunc("POST /v1/sessions/{id}/child-approval", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var req api.ChildApprovalRequest
		if err := dec.Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: "+err.Error())
			return
		}
		switch err := s.SetPolicy(r.Context(), r.PathValue("id"), req.Policy); {
		case err == nil:
			api.WriteJSON(w, http.StatusOK, api.ChildApprovalRequest{Policy: req.Policy})
		case errors.Is(err, ErrBadPolicy):
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		case errors.Is(err, ErrNotOrch):
			api.WriteError(w, http.StatusConflict, api.CodeConflict, err.Error())
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
}

func (s *Service) decidirNativo(w http.ResponseWriter, r *http.Request, nat Nativo, mae, filha string, req api.ChildDecideRequest) {
	if nat == nil {
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "pedido não encontrado")
		return
	}
	if req.Decision != api.DecisaoNegar {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, ErrNativeOnly.Error())
		return
	}
	switch err := nat.NegarNativo(r.Context(), mae, filha); {
	case err == nil:
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": api.QueueNegado, "decided_by": ByOrquestradora(mae)})
	case errors.Is(err, ErrNotChild):
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, err.Error())
	case errors.Is(err, ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "pedido não encontrado (a executora já saiu do diálogo)")
	default:
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}
