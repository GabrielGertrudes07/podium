package orchestrator

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

type scopeKey struct{}

// ScopeFrom devolve a sessão orquestradora dona do token de escopo da requisição ("" = token mestre).
func ScopeFrom(ctx context.Context) string {
	s, _ := ctx.Value(scopeKey{}).(string)
	return s
}

// Kinship responde se child é executora direta de parent.
type Kinship interface {
	IsChildOf(ctx context.Context, parent, child string) (bool, error)
}

// Irmas é opcional em Kinship (plano 07, K): diz se id é executora viva de OUTRA orquestradora da mesma pasta de owner.
type Irmas interface {
	IsSiblingOf(ctx context.Context, owner, id string) (bool, error)
}

// Pendencia é opcional em Kinship: diz se a executora espera uma decisão (pedido de permissão ou diálogo). Com token de escopo
// o `input` nela é recusado: a mãe decide pelos pedidos (decidir_pedido) ou encaminha ao dono, nunca digitando "1"/"y" no diálogo.
type Pendencia interface {
	AguardaDecisao(ctx context.Context, id string) bool
}

// Guard substitui api.RequireToken: o token mestre passa em tudo; o token de escopo só alcança as
// rotas abaixo, e só sobre a própria sessão e as executoras diretas dela.
//
//	POST   /v1/sessions               criar executora (o servidor força parent_id = a orquestradora)
//	GET    /v1/sessions?parent_id=<ela>   lista das próprias executoras
//	GET    /v1/sessions/{id}          a própria sessão ou uma executora dela
//	GET    /v1/sessions/{id}/output   executora
//	GET    /v1/search?scope=conteudo  buscar_historico: texto das conversas (plano 147; só orquestradora, não executora)
//	GET    /v1/sessions/{id}/sibling  executora viva de OUTRA orquestradora da mesma pasta (plano 07; só leitura)
//	POST   /v1/sessions/{id}/move     executora (plano 10: troca de conta; o servidor nunca deixa interromper o turno: executora
//	                                  trabalhando ou esperando o dono é 409)
//	POST   /v1/sessions/{id}/input    executora (409 se ela espera decisão de um pedido: use decidir_pedido ou pedir_ao_dono)
//	PATCH  /v1/sessions/{id}          a própria sessão ou uma executora dela (plano 103: modelo e esforço)
//	DELETE /v1/sessions/{id}          executora (sem cascade)
//	POST   /v1/queue/requests         pedir ao dono (plano 05, item E; só em nome da própria sessão)
//	GET    /v1/queue/{id}             o próprio pedido
//	POST   /v1/sessions/{ela}/report         relato da própria sessão (plano 21; único que o token de executora alcança)
//	POST   /v1/sessions/{ela}/orchestrate    a própria sessão se marca orquestradora (plano 58; token de executora não alcança)
//	GET    /v1/sessions/{ela}/child-events   avisos das próprias executoras (plano 21; só token de orquestradora)
//	GET    /v1/sessions/{ela}/child-requests              pedidos de permissão pendentes das próprias executoras (plano 57)
//	POST   /v1/sessions/{ela}/child-requests/{item}/decide  aprovar/negar um pedido de executora dela (plano 57; a rota confere o dono,
//	                                                         o risco e a política: pedido de outra árvore é 403)
//
// POST /v1/sessions/{id}/parent (trocar a orquestradora de uma executora, plano 91.4) é só do token mestre: cai no default (403).
//
// Sessão que não é executora dela responde 404, igual a sessão inexistente (não revela que existe).
// Qualquer outra rota: 403 forbidden. Token desconhecido, expirado ou revogado: 401.
func Guard(master string, sc *Scopes, kin Kinship, next http.Handler) http.Handler {
	base := api.RequireToken(master, next)
	want := []byte(master)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		tok := api.TokenFromRequest(r)
		if tok == "" || subtle.ConstantTimeCompare([]byte(tok), want) == 1 {
			base.ServeHTTP(w, r)
			return
		}
		owner, limited, ok := sc.LookupScope(tok)
		if !ok {
			base.ServeHTTP(w, r) // 401 padrão
			return
		}
		if !allowed(w, r, owner, limited, kin) {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), scopeKey{}, owner)))
	})
}

func forbidden(w http.ResponseWriter) {
	api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "o token de escopo da orquestradora não alcança esta rota")
}

func notFound(w http.ResponseWriter) {
	api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
}

// allowed decide a rota; quando nega, já respondeu.
func allowed(w http.ResponseWriter, r *http.Request, owner string, limited bool, kin Kinship) bool {
	seg := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// plano 21: relato da própria sessão (qualquer token de escopo) e leitura dos próprios avisos (só orquestradora).
	// Token de executora (limited) não alcança nada além do relato.
	if len(seg) == 4 && seg[0] == "v1" && seg[1] == "sessions" && seg[2] == owner {
		if seg[3] == "report" && r.Method == http.MethodPost {
			return true
		}
		if seg[3] == "child-events" && r.Method == http.MethodGet && !limited {
			return true
		}
		// plano 58: a própria sessão se marca orquestradora (tornar_orquestradora); executora (token limitado) não
		if seg[3] == "orchestrate" && r.Method == http.MethodPost && !limited {
			return true
		}
	}
	// plano 59B: entrega da planejadora/cortadora (token limitado; o serviço confere o papel) e os esforços da orquestradora.
	if len(seg) >= 4 && seg[0] == "v1" && seg[1] == "sessions" && seg[2] == owner && seg[3] == "credencial" {
		// segredos no Podium: qualquer sessão (executora inclusive) pede credencial e acompanha o próprio pedido; gravar
		// (POST /v1/credenciais) continua só do token mestre
		if (len(seg) == 4 && r.Method == http.MethodPost) || (len(seg) == 5 && r.Method == http.MethodGet) {
			return true
		}
	}
	// plano 178: a orquestradora (não a executora) registra os pedidos do dono e liga pedidos ao plano que cria. A lista é do token mestre.
	if !limited && len(seg) >= 4 && seg[0] == "v1" && seg[1] == "sessions" && seg[2] == owner && seg[3] == "pedidos" && r.Method == http.MethodPost &&
		(len(seg) == 4 || (len(seg) == 5 && seg[4] == "vincular")) {
		return true
	}
	if len(seg) >= 4 && seg[0] == "v1" && seg[1] == "sessions" && seg[2] == owner {
		if seg[3] == "effort" && ((len(seg) == 4 && r.Method == http.MethodGet) || (len(seg) == 5 && seg[4] == "deliver" && r.Method == http.MethodPost)) {
			return true
		}
		if !limited && seg[3] == "efforts" &&
			((len(seg) == 4 && r.Method == http.MethodGet) || (len(seg) == 5 && r.Method == http.MethodGet) ||
				(len(seg) == 6 && r.Method == http.MethodPost && (seg[5] == "request-approval" || seg[5] == "conclude" || seg[5] == "integrate" || seg[5] == "new-request" || seg[5] == "adopt" || seg[5] == "assume"))) {
			return true // aprovar, ajustar e recusar (/v1/efforts/{id}/...) continuam só do token mestre
		}
	}
	if !limited && len(seg) >= 4 && seg[0] == "v1" && seg[1] == "sessions" && seg[2] == owner && seg[3] == "child-requests" {
		if (len(seg) == 4 && r.Method == http.MethodGet) || (len(seg) == 6 && seg[5] == "decide" && r.Method == http.MethodPost) {
			return true
		}
	}
	if limited {
		forbidden(w)
		return false
	}
	// plano 147: buscar_historico (só leitura do texto das conversas; o escopo padrão da busca global continua só do token mestre).
	if len(seg) == 2 && seg[0] == "v1" && seg[1] == "search" && r.Method == http.MethodGet && r.URL.Query().Get("scope") == "conteudo" {
		return true
	}
	// plano 91.8: o mapa de sobreposição, só em nome da própria sessão.
	if len(seg) == 2 && seg[0] == "v1" && seg[1] == "overlaps" && r.Method == http.MethodGet && r.URL.Query().Get("session") == owner {
		return true
	}
	// plano 05 (item E): pedir ao dono e acompanhar o próprio pedido. NUNCA decidir: /v1/queue/{id}/decide
	// e a lista continuam só do token mestre (a orquestradora não aprova o próprio pedido).
	if len(seg) >= 3 && seg[0] == "v1" && seg[1] == "queue" {
		if (len(seg) == 3 && seg[2] == "requests" && r.Method == http.MethodPost) ||
			(len(seg) == 3 && seg[2] != "requests" && r.Method == http.MethodGet) {
			return true // a rota confere o dono do pedido (404 igual para alheio e inexistente)
		}
		forbidden(w)
		return false
	}
	if len(seg) < 2 || seg[0] != "v1" || seg[1] != "sessions" {
		forbidden(w)
		return false
	}
	if len(seg) == 2 {
		if r.Method == http.MethodPost {
			return true
		}
		if r.Method == http.MethodGet && r.URL.Query().Get("parent_id") == owner {
			return true // só a lista das próprias executoras
		}
		forbidden(w)
		return false
	}
	id := seg[2]
	// plano 07, K: ler_irma. Só leitura, só executora viva de outra orquestradora da MESMA pasta; a própria árvore (use ler),
	// outra pasta e sessão que não existe respondem 403 igual.
	if len(seg) == 4 && seg[3] == "sibling" && r.Method == http.MethodGet {
		irm, isI := kin.(Irmas)
		if !isI {
			forbidden(w)
			return false
		}
		ok, err := irm.IsSiblingOf(r.Context(), owner, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return false
		}
		if !ok {
			api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "ler_irma só lê executoras vivas de outra orquestradora da mesma pasta (a sua própria árvore se lê com ler)")
			return false
		}
		return true
	}
	var needChild bool
	switch {
	case len(seg) == 3 && r.Method == http.MethodGet:
		needChild = id != owner // a própria sessão pode ser lida
	case len(seg) == 3 && r.Method == http.MethodPatch:
		needChild = id != owner // plano 103: troca de modelo/esforço (ajustar_sessao) da própria sessão ou de uma executora dela
	case len(seg) == 3 && r.Method == http.MethodDelete:
		if r.URL.Query().Get("cascade") != "" {
			forbidden(w)
			return false
		}
		needChild = true
	case len(seg) == 4 && seg[3] == "output" && r.Method == http.MethodGet:
		needChild = true
	case len(seg) == 4 && seg[3] == "input" && r.Method == http.MethodPost:
		needChild = true
	case len(seg) == 4 && seg[3] == "move" && r.Method == http.MethodPost: // plano 10: só a executora dela (a própria mãe não se move por aqui)
		needChild = true
	// plano 59A/59B: orçamento (a tolerância é conferida na rota) e rotação das filhas; a própria sessão só lê.
	case len(seg) == 4 && seg[3] == "budget" && r.Method == http.MethodGet, len(seg) == 4 && seg[3] == "rotation" && r.Method == http.MethodGet:
		needChild = id != owner
	case len(seg) == 4 && seg[3] == "budget" && r.Method == http.MethodPut:
		needChild = true
	case len(seg) == 4 && seg[3] == "rotate" && r.Method == http.MethodPost: // plano 91.3: a rotação mora no daemon; a mãe só a dispara
		needChild = true
	default:
		forbidden(w)
		return false
	}
	if needChild {
		ok, err := kin.IsChildOf(r.Context(), owner, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return false
		}
		if !ok {
			notFound(w)
			return false
		}
		if len(seg) == 4 && seg[3] == "input" {
			if p, isP := kin.(Pendencia); isP && p.AguardaDecisao(r.Context(), id) {
				api.WriteError(w, http.StatusConflict, api.CodeConflict, "a executora está parada num pedido de permissão: decida-o com decidir_pedido "+
					"(ou encaminhe ao dono com pedir_ao_dono); enviar texto a ela não responde o pedido e não contorna a política de aprovação")
				return false
			}
		}
	}
	return true
}
