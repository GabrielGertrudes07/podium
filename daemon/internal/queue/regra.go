package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 106: sugestão de regra de permissão. O daemon vê o dono aprovar à mão, de novo e de novo, o mesmo comando sem recusar nunca
// e pergunta (item de fila genérico, tipo automacao) se pode permitir sempre. A regra é GLOBAL no daemon (decisão do dono; o
// settings.json do projeto não é tocado) e vale na hora do hook de permissão. Nada aqui executa comando.
//
// Postura: na dúvida, não sugere e não permite. Só entra o que normaliza com segurança para "comando + subcomando" (tabela escrita
// à mão abaixo) com, no máximo, argumentos de uma lista fechada; qualquer outro argumento, pipe, ;, &&, redirecionamento,
// substituição ou quebra de linha tira o comando da conta. Item classificado como alto nunca conta nem é liberado.

// Limites da sugestão (plano 106).
const (
	sugestaoJanela      = 7 * 24 * time.Hour
	sugestaoMinAprov    = 5
	sugestaoMinPastas   = 2
	sugestaoSilencio    = 30 * 24 * time.Hour // recusada (ou revogada) não volta por 30 dias
	prefixoMetaRegra    = "regra_permissao:"
	estadoRegraAtiva    = "ativa"
	estadoRegraSugerida = "sugerida"
	estadoRegraRecusada = "recusada"
)

// Padrões permitidos: comando + subcomando fixos. Ficam de fora o que o classificador já trata como alto e o que executa
// programa arbitrário por flag.
var padroesRegra = map[string]bool{
	"go test": true, "go vet": true, "go build": true,
	"pnpm test": true, "pnpm build": true, "pnpm lint": true, "pnpm typecheck": true,
	"npm test": true, "yarn test": true,
	"cargo test": true, "cargo build": true, "cargo check": true,
	"gh pr view": true, "gh pr list": true, "gh pr checks": true, "gh pr diff": true, "gh pr status": true,
	"gh issue view": true, "gh issue list": true, "gh run list": true, "gh run view": true,
}

// Argumentos aceitos depois do padrão: lista fechada, sem valor variável (nada de -run=x, -exec, caminhos livres).
var argsRegra = map[string]bool{"./...": true, ".": true, "-v": true, "-race": true, "-count=1": true, "--no-color": true}

func slugRegra(padrao string) string { return strings.ReplaceAll(padrao, " ", "-") }

// padraoSolto acha o padrão pelo início do comando, sem olhar o resto. Serve para contar RECUSAS: recusar "go test ./x -exec y"
// pesa contra a regra "go test" mesmo que esse comando nunca normalize.
func padraoSolto(cmd string) string {
	f := strings.Fields(cmd)
	for n := 3; n >= 2; n-- {
		if len(f) >= n {
			if p := strings.Join(f[:n], " "); padroesRegra[p] {
				return p
			}
		}
	}
	return ""
}

// NormalizarRegra devolve o padrão ("go test") se o comando é SÓ ele, com no máximo argumentos da lista fechada; "" se não
// normaliza com segurança.
func NormalizarRegra(cmd string) string {
	if len(cmd) > 200 {
		return ""
	}
	for _, r := range cmd { // só ASCII simples: espaço Unicode, tab, quebra de linha e controle tiram o comando da conta
		if !(r == ' ' || r == '.' || r == '/' || r == '=' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return ""
		}
	}
	p := padraoSolto(cmd)
	if p == "" {
		return ""
	}
	f := strings.Fields(cmd)
	for _, a := range f[len(strings.Fields(p)):] {
		if !argsRegra[a] {
			return ""
		}
	}
	if risco, _ := ClassifyBash(cmd); risco == api.RiscoAlto {
		return ""
	}
	return p
}

type regraMeta struct {
	Estado string `json:"estado"`
	Item   string `json:"item,omitempty"` // id do item de fila da sugestão
	Em     string `json:"em"`
}

func (s *Service) regraGet(ctx context.Context, padrao string) (regraMeta, bool) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, prefixoMetaRegra+slugRegra(padrao)).Scan(&v)
	var m regraMeta
	if err != nil || json.Unmarshal([]byte(v), &m) != nil {
		return m, false
	}
	return m, true
}

func (s *Service) regraSet(ctx context.Context, padrao string, m regraMeta) error {
	b, _ := json.Marshal(m)
	_, err := s.db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		prefixoMetaRegra+slugRegra(padrao), string(b))
	return err
}

// RegraPermite diz se uma regra global ativa libera este pedido. Só Bash, nunca alto, e só o comando que normaliza para um padrão
// com regra ATIVA. Lê o banco a cada pedido: revogar vale na hora.
func (s *Service) regraPermite(ctx context.Context, req Request, input json.RawMessage) bool {
	// Só "command" (e "description"): outro campo (dangerouslyDisableSandbox, timeout…) muda o que roda e volta para o dono.
	var campos map[string]json.RawMessage
	if json.Unmarshal(input, &campos) != nil {
		return false
	}
	for k := range campos {
		if k != "command" && k != "description" {
			return false
		}
	}
	if req.Tool != "Bash" || req.Risk == api.RiscoAlto || req.Kind != api.QueueAprovacao {
		return false
	}
	p := NormalizarRegra(req.Command)
	if p == "" {
		return false
	}
	m, ok := s.regraGet(ctx, p)
	return ok && m.Estado == estadoRegraAtiva
}

// sugerirLocked roda depois de uma aprovação do dono. Exige s.mu. Cria, no máximo, uma sugestão pendente por padrão.
func (s *Service) sugerirLocked(ctx context.Context, it api.QueueItem) {
	if it.Kind != api.QueueAprovacao || it.Status != api.QueueAprovado || it.Risk == api.RiscoAlto {
		return
	}
	p := NormalizarRegra(it.Command)
	if p == "" {
		return
	}
	if m, ok := s.regraGet(ctx, p); ok {
		switch m.Estado {
		case estadoRegraAtiva:
			return
		case estadoRegraRecusada:
			if t, err := time.Parse(time.RFC3339, m.Em); err != nil || time.Since(t) < sugestaoSilencio {
				return
			}
		case estadoRegraSugerida:
			if cur, err := s.Get(ctx, m.Item); err == nil && cur.Status == api.QueuePendente {
				return // já espera o dono
			}
		}
	}
	aprov, pastas, recus, err := s.contarRegra(ctx, p)
	if err != nil {
		log.Printf("podiumd: sugestão de regra: %v", err)
		return
	}
	if recus > 0 || aprov < sugestaoMinAprov || pastas < sugestaoMinPastas {
		return
	}
	texto := fmt.Sprintf("Você aprovou %s %d× em %d pastas: permitir sempre?", p, aprov, pastas)
	prev := "Regra global do Podium (vale em qualquer pasta e sessão): " + p + ". Só este comando, sem pipes nem argumentos variáveis. Nunca vale para itens de risco alto. Dá para revogar a qualquer momento (DELETE /v1/regras-permissao/" + slugRegra(p) + ")."
	novo, created, err := s.enqueueLocked(ctx, it.SessionID, Request{Kind: api.QueueAutomacao, Risk: api.RiscoBaixo, Command: texto,
		Preview: prev, Key: "regra:" + slugRegra(p), SemPrazo: true})
	if err != nil || !created {
		return
	}
	if err := s.regraSet(ctx, p, regraMeta{Estado: estadoRegraSugerida, Item: novo.ID, Em: now()}); err != nil {
		log.Printf("podiumd: sugestão de regra: %v", err)
	}
}

// contarRegra conta, nos últimos 7 dias, aprovações do próprio dono (decided_by=dono) que normalizam para p, as pastas distintas
// delas e as recusas (dono, terminal ou expiração) de qualquer comando que comece por p.
func (s *Service) contarRegra(ctx context.Context, p string) (aprov, pastas, recus int, err error) {
	desde := time.Now().UTC().Add(-sugestaoJanela).Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx, `SELECT q.command, q.status, q.reason, q.risk, q.decided_by, s.folder FROM queue_item q JOIN session s ON s.id=q.session_id
WHERE q.kind='aprovacao' AND q.status IN ('aprovado','negado') AND q.created_at>=? AND q.decided_by IS NOT NULL`,
		desde)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	dirs := map[string]bool{}
	for rows.Next() {
		var cmd, st, reason, risk, por, folder string
		if err := rows.Scan(&cmd, &st, &reason, &risk, &por, &folder); err != nil {
			return 0, 0, 0, err
		}
		if padraoSolto(cmd) != p {
			continue
		}
		switch {
		case st == api.QueueNegado && (reason == MotivoDono || reason == MotivoTerminal || reason == MotivoExpirou):
			recus++
		case st == api.QueueAprovado && reason == MotivoDono && por == ByDono && // só clique do dono: o 'terminal' é aproximação e a orquestradora também grava reason=dono
			risk != api.RiscoAlto && NormalizarRegra(cmd) == p:
			aprov++
			dirs[folder] = true
		}
	}
	return aprov, len(dirs), recus, rows.Err()
}

// regraDecididaLocked aplica a resposta do dono à sugestão. Só decisão do dono vale. Exige s.mu.
func (s *Service) regraDecididaLocked(ctx context.Context, it api.QueueItem) {
	if it.Kind != api.QueueAutomacao || it.DecidedBy != ByDono {
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key,value FROM meta WHERE key LIKE ?`, prefixoMetaRegra+"%")
	if err != nil {
		return
	}
	type par struct {
		k string
		m regraMeta
	}
	var alvo *par
	for rows.Next() {
		var k, v string
		var m regraMeta
		if rows.Scan(&k, &v) == nil && json.Unmarshal([]byte(v), &m) == nil && m.Estado == estadoRegraSugerida && m.Item == it.ID {
			alvo = &par{k, m}
		}
	}
	rows.Close()
	if alvo == nil {
		return
	}
	m := regraMeta{Estado: estadoRegraRecusada, Em: now()}
	if it.Status == api.QueueAprovado {
		m.Estado = estadoRegraAtiva
	}
	b, _ := json.Marshal(m)
	if _, err := s.db.ExecContext(ctx, `UPDATE meta SET value=? WHERE key=?`, string(b), alvo.k); err != nil {
		log.Printf("podiumd: regra de permissão: %v", err)
	}
}

// Regras lista as regras ativas.
func (s *Service) Regras(ctx context.Context) ([]api.RegraPermissao, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,value FROM meta WHERE key LIKE ? ORDER BY key`, prefixoMetaRegra+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.RegraPermissao{}
	for rows.Next() {
		var k, v string
		var m regraMeta
		if rows.Scan(&k, &v) != nil || json.Unmarshal([]byte(v), &m) != nil || m.Estado != estadoRegraAtiva {
			continue
		}
		id := strings.TrimPrefix(k, prefixoMetaRegra)
		out = append(out, api.RegraPermissao{ID: id, Padrao: strings.ReplaceAll(id, "-", " "), CriadaEm: m.Em})
	}
	return out, rows.Err()
}

var ErrRegraNaoEncontrada = errors.New("regra não encontrada")

// RevogarRegra desativa a regra (vale na hora) e a põe em silêncio por 30 dias: não é sugerida de novo logo em seguida.
func (s *Service) RevogarRegra(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	padrao := strings.ReplaceAll(id, "-", " ")
	if !padroesRegra[padrao] {
		return ErrRegraNaoEncontrada
	}
	m, ok := s.regraGet(ctx, padrao)
	if !ok || m.Estado != estadoRegraAtiva {
		return ErrRegraNaoEncontrada
	}
	return s.regraSet(ctx, padrao, regraMeta{Estado: estadoRegraRecusada, Em: now()})
}

// RegisterRegraRoutes liga GET /v1/regras-permissao e DELETE /v1/regras-permissao/{id}.
func RegisterRegraRoutes(mux *http.ServeMux, s *Service) {
	mux.HandleFunc("GET /v1/regras-permissao", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Regras(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return
		}
		api.WriteJSON(w, http.StatusOK, api.RegraPermissaoList{Items: items})
	})
	mux.HandleFunc("DELETE /v1/regras-permissao/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch err := s.RevogarRegra(r.Context(), r.PathValue("id")); {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, ErrRegraNaoEncontrada):
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, err.Error())
		default:
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
		}
	})
}
