package credencial

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// Fila é o que as rotas usam da fila "Precisa de você" (queue.Service).
type Fila interface {
	PedirCredencial(ctx context.Context, sessionID string, p api.CredencialPedido) (api.QueueItem, bool, error)
	ConcluirCredencial(ctx context.Context, id, caminho string) (api.QueueItem, error)
	Get(ctx context.Context, id string) (api.QueueItem, error)
}

// maxCorpo limita o corpo de POST /v1/credenciais (10 valores de até 16 KB cabem com folga).
const maxCorpo = 256 << 10

// RegisterRoutes liga as rotas de credencial. scopeFrom devolve a sessão dona do token de escopo ("" = token mestre).
// Gravar é só do token mestre (o app do Mac): o Guard nega o token de escopo e a borda nega o token de celular.
func RegisterRoutes(mux *http.ServeMux, c *Cofre, f Fila, scopeFrom func(context.Context) string) {
	mux.HandleFunc("POST /v1/sessions/{id}/credencial", func(w http.ResponseWriter, r *http.Request) { pedir(w, r, f, scopeFrom) })
	mux.HandleFunc("GET /v1/sessions/{id}/credencial/{qid}", func(w http.ResponseWriter, r *http.Request) { verPedido(w, r, f, scopeFrom) })
	mux.HandleFunc("POST /v1/credenciais", func(w http.ResponseWriter, r *http.Request) { salvar(w, r, c, f, scopeFrom) })
}

// pedir cria (ou devolve, se repetido) o pedido de credencial da própria sessão. Só nomes e motivo: nada de valor.
func pedir(w http.ResponseWriter, r *http.Request, f Fila, scopeFrom func(context.Context) string) {
	id := r.PathValue("id")
	if owner := scopeFrom(r.Context()); owner != "" && owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "a sessão só pede credencial em nome dela mesma")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var p api.CredencialPedido
	if err := dec.Decode(&p); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: esperado {servico, variaveis[], motivo}")
		return
	}
	p.Servico = strings.TrimSpace(p.Servico)
	p.Motivo = strings.TrimSpace(p.Motivo)
	if err := ValidarServico(p.Servico); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		return
	}
	if err := ValidarNomes(p.Variaveis); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		return
	}
	if !utf8.ValidString(p.Motivo) || utf8.RuneCountInString(p.Motivo) > MaxMotivo {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "motivo vai até 300 caracteres")
		return
	}
	it, created, err := f.PedirCredencial(r.Context(), id, p)
	switch {
	case err == nil && created:
		api.WriteJSON(w, http.StatusCreated, it)
	case err == nil:
		api.WriteJSON(w, http.StatusOK, it)
	case errors.Is(err, queue.ErrTooMany):
		api.WriteError(w, http.StatusTooManyRequests, api.CodeRateLimited, "já há pedidos de credencial demais esperando o dono nesta sessão")
	case errors.Is(err, queue.ErrNotFound):
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "sessão não encontrada")
	case errors.Is(err, queue.ErrSessionEnded):
		api.WriteError(w, http.StatusConflict, api.CodeSessionEnded, "sessão encerrada")
	default:
		api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
	}
}

// verPedido devolve um pedido de credencial da própria sessão (o agente acompanha a resposta do dono).
func verPedido(w http.ResponseWriter, r *http.Request, f Fila, scopeFrom func(context.Context) string) {
	id := r.PathValue("id")
	if owner := scopeFrom(r.Context()); owner != "" && owner != id {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "a sessão só acompanha os próprios pedidos")
		return
	}
	it, err := f.Get(r.Context(), r.PathValue("qid"))
	if err != nil || it.SessionID != id || it.Kind != api.QueueCredencial {
		if err != nil && !errors.Is(err, queue.ErrNotFound) {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
			return
		}
		api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "pedido de credencial não encontrado")
		return
	}
	api.WriteJSON(w, http.StatusOK, it)
}

// salvar grava a credencial digitada pelo dono. O corpo tem o valor: ele não é logado, não volta na resposta nem em erro, e o
// buffer é zerado ao sair (as strings do Go não dá para apagar; somem com o coletor de lixo).
func salvar(w http.ResponseWriter, r *http.Request, c *Cofre, f Fila, scopeFrom func(context.Context) string) {
	if scopeFrom(r.Context()) != "" {
		api.WriteError(w, http.StatusForbidden, api.CodeForbidden, "só o app do dono grava credenciais")
		return
	}
	corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpo))
	defer func() {
		for i := range corpo {
			corpo[i] = 0
		}
	}()
	if err != nil {
		api.WriteError(w, http.StatusRequestEntityTooLarge, api.CodeTooLarge, "corpo grande demais (até 256 KB)")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(corpo))
	dec.DisallowUnknownFields()
	var req api.SalvarCredencialRequest
	if err := dec.Decode(&req); err != nil {
		// nunca err.Error(): a mensagem do decodificador pode citar um pedaço do corpo
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "corpo JSON inválido: esperado {servico, variaveis{NOME: valor}, pedido?}")
		return
	}
	defer func() { clear(req.Variaveis) }()
	if err := ValidarServico(req.Servico); err != nil {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		return
	}
	var pedido api.QueueItem
	if req.Pedido != "" {
		it, err := f.Get(r.Context(), req.Pedido)
		if err != nil || it.Kind != api.QueueCredencial {
			if err != nil && !errors.Is(err, queue.ErrNotFound) {
				api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "falha interna do daemon")
				return
			}
			api.WriteError(w, http.StatusNotFound, api.CodeNotFound, "pedido de credencial não encontrado")
			return
		}
		if it.Status != api.QueuePendente {
			api.WriteError(w, http.StatusConflict, api.CodeAlreadyDecided, "este pedido já foi fechado ("+it.Status+"); nada foi gravado")
			return
		}
		p, ok := queue.LerPedidoCredencial(it)
		if !ok || p.Servico != req.Servico || !mesmosNomes(p.Variaveis, req.Variaveis) {
			api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "o serviço e as variáveis precisam ser os do pedido; nada foi gravado")
			return
		}
		pedido = it
	}
	caminho, nomes, err := c.Gravar(req.Servico, req.Variaveis)
	if err != nil && caminho == "" {
		api.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, err.Error())
		return
	}
	out := api.SalvarCredencialResponse{OK: true, Caminho: caminho, Variaveis: nomes}
	if err != nil {
		out.Aviso = err.Error() // só "INDEX.md não atualizado": o arquivo da credencial foi gravado
	}
	if pedido.ID != "" {
		it, derr := f.ConcluirCredencial(r.Context(), pedido.ID, caminho)
		out.PedidoStatus = it.Status
		if derr != nil && it.Status == "" {
			out.PedidoStatus = api.QueueNegado
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// mesmosNomes diz se o dono preencheu exatamente as variáveis pedidas.
func mesmosNomes(pedidas []string, vars map[string]string) bool {
	if len(pedidas) != len(vars) {
		return false
	}
	a := append([]string(nil), pedidas...)
	sort.Strings(a)
	for _, n := range a {
		if _, ok := vars[n]; !ok {
			return false
		}
	}
	return true
}
