package funcionario

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Rotas HTTP dos funcionários (plano 65). O mesmo registro serve o daemon e o fake (que usa um Service sobre SQLite em memória).

// Publicar liga o Emitir do núcleo ao WS: traduz cada Evento do Service nos eventos funcionario.* do contrato e entrega a pub.
// Passe o resultado em Options.Emitir.
func Publicar(pub func(tipo string, data any)) func(Evento) {
	return func(e Evento) {
		d := api.FuncionarioEvento{FuncionarioID: e.FuncionarioID, ExecucaoID: e.ExecucaoID, Estado: e.Estado}
		switch e.Tipo {
		case "funcionario.criado", "funcionario.editado":
			pub(api.EventFuncionarioAlterado, d)
		case "funcionario.estado":
			pub(api.EventFuncionarioAlterado, d)
			if e.Estado == EstadoPausado {
				pub(api.EventFuncionarioPausado, d)
			}
		case "funcionario.execucao":
			switch e.Estado {
			case ExecRodando:
				pub(api.EventFuncionarioExecucaoIniciada, d)
			case ExecAgendada:
				// ainda não começou
			case ExecAguardando:
				pub(api.EventFuncionarioAlterado, d) // plano 142: espera o dono; a lista e a inbox recarregam
			case ExecPuladaSobrepos, ExecPuladaCota, ExecAdiadaReinicio, ExecPerdida:
				pub(api.EventFuncionarioNaoRodou, d)
			default:
				pub(api.EventFuncionarioExecucaoTerminada, d)
			}
		}
	}
}

// RegisterRoutes monta /v1/funcionarios* no mux.
func RegisterRoutes(mux *http.ServeMux, s *Service) {
	h := &rotas{s: s}
	// As rotas fixas (resumo, teto-global, execucoes/...) têm mais segmentos literais que {id}: o mux do Go escolhe a mais específica.
	mux.HandleFunc("GET /v1/funcionarios", h.listar)
	mux.HandleFunc("POST /v1/funcionarios", h.criar)
	mux.HandleFunc("GET /v1/funcionarios/resumo", h.resumo)
	mux.HandleFunc("GET /v1/funcionarios/metricas", h.metricas)
	mux.HandleFunc("PUT /v1/funcionarios/teto-global", h.tetoGlobal)
	mux.HandleFunc("GET /v1/funcionarios/inbox", h.inbox)
	mux.HandleFunc("POST /v1/funcionarios/aprovacoes/{id}/decidir", h.decidir)
	mux.HandleFunc("POST /v1/funcionarios/execucoes/{eid}/cancelar", h.cancelar)
	mux.HandleFunc("POST /v1/funcionarios/execucoes/{eid}/conversa", h.conversa)
	registrarPassos(mux, h) // plano 139: GET .../execucoes/{eid}/passos
	mux.HandleFunc("GET /v1/funcionarios/{id}", h.obter)
	mux.HandleFunc("PATCH /v1/funcionarios/{id}", h.editar)
	mux.HandleFunc("POST /v1/funcionarios/{id}/estado", h.estado)
	mux.HandleFunc("POST /v1/funcionarios/{id}/executar", h.executar)
	// GET /{a}/{b}: o mux recusa registrar /execucoes/{eid} junto de /{id}/execucoes e /{id}/caderno (casam em /execucoes/execucoes), então um
	// despachante só: a == "execucoes" é a entrega de uma execução; senão a é o id.
	mux.HandleFunc("GET /v1/funcionarios/{a}/{b}", h.get2)
	mux.HandleFunc("DELETE /v1/funcionarios/{id}/estado-memoria", h.esquecer)
	mux.HandleFunc("PUT /v1/funcionarios/{id}/notas", h.notas)
	registrarGatilho(mux, s) // plano 156: gatilho por webhook e encadeamento
	registrarVersoes(mux, h)
}

type rotas struct{ s *Service }

func (h *rotas) get2(w http.ResponseWriter, r *http.Request) {
	a, b := r.PathValue("a"), r.PathValue("b")
	switch {
	case a == "execucoes":
		h.execucao(w, r, b)
	case b == "execucoes":
		h.execucoes(w, r, a)
	case b == "caderno":
		h.caderno(w, r, a)
	case b == "gatilho": // plano 156
		h.gatilhoVer(w, r, a)
	case b == "encadeamento":
		h.encadeamentoVer(w, r, a)
	case b == "versoes":
		h.versoes(w, r, a)
	default:
		falhar(w, http.StatusNotFound, api.FuncErrNaoEncontrado, "rota inexistente")
	}
}

func escrever(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func falhar(w http.ResponseWriter, status int, codigo, msg string) {
	escrever(w, status, api.FuncionarioErro{Erro: msg, Codigo: codigo})
}

// erro traduz o erro do núcleo no status e no código do contrato.
func erro(w http.ResponseWriter, err error) {
	var inv *InvalidError
	var so *SobreposicaoError
	var jd *JaDecididoError
	switch {
	case errors.As(err, &so):
		escrever(w, http.StatusConflict, api.FuncionarioErro{Erro: so.Error(), Codigo: api.FuncErrRodando, Desde: so.Desde})
	case errors.Is(err, ErrPedidoExpirado):
		falhar(w, http.StatusGone, api.FuncErrExpirado, "o pedido de aprovação expirou sem decisão")
	case errors.As(err, &jd):
		falhar(w, http.StatusConflict, api.FuncErrJaDecidido, jd.Error())
	case errors.Is(err, ErrNaoEncontrado):
		falhar(w, http.StatusNotFound, api.FuncErrNaoEncontrado, "agente ou execução não encontrado")
	case errors.Is(err, ErrIndisponivel):
		falhar(w, http.StatusUnprocessableEntity, api.FuncErrTipoIndisponivel, "este tipo de agente ainda não está disponível")
	case errors.As(err, &inv):
		falhar(w, http.StatusUnprocessableEntity, api.FuncErrInvalido, inv.Msg)
	default:
		falhar(w, http.StatusInternalServerError, api.FuncErrInterno, "falha interna do daemon")
	}
}

func corpo(w http.ResponseWriter, r *http.Request, v any, vazioOK bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if vazioOK && err.Error() == "EOF" {
			return true
		}
		falhar(w, http.StatusBadRequest, api.FuncErrCorpoInvalido, "corpo JSON inválido: "+err.Error())
		return false
	}
	return true
}

func paraAPI(f Funcionario) api.Funcionario {
	return api.Funcionario{ID: f.ID, Nome: f.Nome, Papel: f.Papel, Instrucoes: f.Instrucoes, Tipo: f.Tipo, ComandoColeta: f.ComandoColeta,
		Modelo: f.Modelo, Esforco: f.Esforco, Conta: f.Conta, Pasta: f.Pasta, PerfilLeitura: f.PerfilLeitura, PastasLeitura: f.PastasLeitura,
		AgendaCron: f.AgendaCron, Fuso: f.Fuso, PoliticaPerdida: f.PoliticaPerdida, JanelaRecuperacaoS: f.JanelaRecuperacaoS, PrazoS: f.PrazoS,
		TetoExecucaoUSD: f.TetoExecucaoUSD, TetoDiaUSD: f.TetoDiaUSD, TetoMesUSD: f.TetoMesUSD, Aviso: f.Aviso,
		ConversaInatividadeS: f.ConversaInatividadeS, Avatar: f.Avatar, Cor: f.Cor, Estado: f.Estado, MotivoPausa: f.MotivoPausa, Versao: f.Versao,
		FalhasSeguidas: f.FalhasSeguidas, ProximaExecucao: f.ProximaExecucao, CriadoEm: f.CriadoEm, AtualizadoEm: f.AtualizadoEm}
}

func execParaAPI(e Execucao, entrega string) api.FuncionarioExecucao {
	return api.FuncionarioExecucao{ID: e.ID, FuncionarioID: e.FuncionarioID, Versao: e.Versao, Gatilho: e.Gatilho, AgendadaPara: e.AgendadaPara,
		IniciouEm: e.IniciouEm, TerminouEm: e.TerminouEm, Estado: e.Estado, ClasseFalha: e.ClasseFalha, Motivo: e.Motivo, CustoUSD: e.CustoUSD,
		TokensIn: e.TokensIn, TokensOut: e.TokensOut, Conta: e.Conta, Alertas: e.Alertas, AvisoFalhou: e.AvisoFalhou,
		SessaoConversaID: e.SessaoConversaID, Entrega: entrega}
}

func (h *rotas) listar(w http.ResponseWriter, r *http.Request) {
	fs, err := h.s.Listar(r.Context())
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioLista{Funcionarios: []api.Funcionario{}}
	for _, f := range fs {
		out.Funcionarios = append(out.Funcionarios, paraAPI(f))
	}
	escrever(w, http.StatusOK, out)
}

func (h *rotas) obter(w http.ResponseWriter, r *http.Request) {
	f, err := h.s.Obter(r.Context(), r.PathValue("id"))
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, paraAPI(f))
}

// bloqueado devolve true (já respondendo 422) se a entrada traz instruções grandes.
func bloqueado(w http.ResponseWriter, e api.FuncionarioEntrada) bool {
	if e.Instrucoes != nil && len(*e.Instrucoes) > MaxInstrucoes {
		falhar(w, http.StatusUnprocessableEntity, api.FuncErrInstrucoesGrandes, "as instruções passam de 8 KB")
		return true
	}
	for _, v := range []*string{e.Avatar, e.Cor} {
		if v != nil && !tokenValido(*v) {
			falhar(w, http.StatusBadRequest, api.FuncErrIdentidadeInvalida, "avatar e cor aceitam até 32 caracteres de a-z, 0-9 e hífen")
			return true
		}
	}
	return false
}

// tokenValido: vazio (padrão do app) ou até 32 caracteres [a-z0-9-]. O daemon não conhece a galeria nem a paleta.
func tokenValido(s string) bool {
	if len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func (h *rotas) criar(w http.ResponseWriter, r *http.Request) {
	var e api.FuncionarioEntrada
	if !corpo(w, r, &e, false) || bloqueado(w, e) {
		return
	}
	n := Novo{Tipo: TipoScript}
	str := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	str(&n.Tipo, e.Tipo)
	str(&n.Nome, e.Nome)
	str(&n.Papel, e.Papel)
	str(&n.Instrucoes, e.Instrucoes)
	str(&n.ComandoColeta, e.ComandoColeta)
	str(&n.Modelo, e.Modelo)
	str(&n.Esforco, e.Esforco)
	str(&n.Conta, e.Conta)
	str(&n.Pasta, e.Pasta)
	str(&n.AgendaCron, e.AgendaCron)
	str(&n.Fuso, e.Fuso)
	str(&n.PoliticaPerdida, e.PoliticaPerdida)
	str(&n.Aviso, e.Aviso)
	str(&n.PerfilLeitura, e.PerfilLeitura)
	str(&n.Avatar, e.Avatar)
	str(&n.Cor, e.Cor)
	if e.PastasLeitura != nil {
		n.PastasLeitura = *e.PastasLeitura
	}
	if e.JanelaRecuperacaoS != nil {
		n.JanelaRecuperacaoS = *e.JanelaRecuperacaoS
	}
	if e.PrazoS != nil {
		n.PrazoS = *e.PrazoS
	}
	if e.TetoExecucaoUSD != nil {
		n.TetoExecucaoUSD = *e.TetoExecucaoUSD
	}
	if e.TetoDiaUSD != nil {
		n.TetoDiaUSD = *e.TetoDiaUSD
	}
	if e.TetoMesUSD != nil {
		n.TetoMesUSD = *e.TetoMesUSD
	}
	f, err := h.s.Criar(r.Context(), n)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusCreated, paraAPI(f))
}

func (h *rotas) editar(w http.ResponseWriter, r *http.Request) {
	var e api.FuncionarioEntrada
	if !corpo(w, r, &e, false) || bloqueado(w, e) {
		return
	}
	id := r.PathValue("id")
	if e.Tipo != nil {
		atual, err := h.s.Obter(r.Context(), id)
		if err != nil {
			erro(w, err)
			return
		}
		if *e.Tipo != atual.Tipo {
			falhar(w, http.StatusUnprocessableEntity, api.FuncErrInvalido, "o tipo do agente não muda")
			return
		}
	}
	ed := Edicao{Nome: e.Nome, Papel: e.Papel, Instrucoes: e.Instrucoes, ComandoColeta: e.ComandoColeta, Modelo: e.Modelo, Esforco: e.Esforco,
		Conta: e.Conta, Pasta: e.Pasta, AgendaCron: e.AgendaCron, Fuso: e.Fuso, PoliticaPerdida: e.PoliticaPerdida, Aviso: e.Aviso,
		JanelaRecuperacaoS: e.JanelaRecuperacaoS, PrazoS: e.PrazoS, TetoExecucaoUSD: e.TetoExecucaoUSD, TetoDiaUSD: e.TetoDiaUSD, TetoMesUSD: e.TetoMesUSD,
		PerfilLeitura: e.PerfilLeitura, PastasLeitura: e.PastasLeitura, Avatar: e.Avatar, Cor: e.Cor}
	f, err := h.s.Editar(r.Context(), id, ed)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, paraAPI(f))
}

func (h *rotas) estado(w http.ResponseWriter, r *http.Request) {
	var req api.FuncionarioEstadoRequest
	if !corpo(w, r, &req, false) {
		return
	}
	if req.Estado != EstadoAtivo && req.Estado != EstadoPausado && req.Estado != EstadoAposentado {
		falhar(w, http.StatusUnprocessableEntity, api.FuncErrInvalido, "estado inválido (ativo, pausado ou aposentado)")
		return
	}
	motivo := ""
	if req.Estado == EstadoPausado {
		motivo = "pausado pelo dono"
	}
	f, err := h.s.MudarEstado(r.Context(), r.PathValue("id"), req.Estado, motivo)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, paraAPI(f))
}

func (h *rotas) executar(w http.ResponseWriter, r *http.Request) {
	var req api.FuncionarioExecutarRequest
	if !corpo(w, r, &req, true) {
		return
	}
	e, err := h.s.Executar(r.Context(), r.PathValue("id"), req.Teste, r.Header.Get("Idempotency-Key"))
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusAccepted, execParaAPI(e, ""))
}

func (h *rotas) execucoes(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := h.s.Obter(r.Context(), id); err != nil {
		erro(w, err)
		return
	}
	lim := 20
	if v := r.URL.Query().Get("limite"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			falhar(w, http.StatusUnprocessableEntity, api.FuncErrInvalido, "limite inválido")
			return
		}
		lim = min(n, 100)
	}
	l, err := h.s.Execucoes(r.Context(), id, r.URL.Query().Get("antes"), lim+1)
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioExecucoes{Execucoes: []api.FuncionarioExecucao{}}
	if len(l) > lim {
		l = l[:lim]
		out.ProximoAntes = l[lim-1].ID
	}
	for _, e := range l {
		out.Execucoes = append(out.Execucoes, execParaAPI(e, ""))
	}
	escrever(w, http.StatusOK, out)
}

func (h *rotas) execucao(w http.ResponseWriter, r *http.Request, eid string) {
	e, entrega, err := h.s.Execucao(r.Context(), eid)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, execParaAPI(e, entrega))
}

func (h *rotas) cancelar(w http.ResponseWriter, r *http.Request) {
	eid := r.PathValue("eid")
	if err := h.s.Cancelar(r.Context(), eid); err != nil {
		erro(w, err)
		return
	}
	e, _, err := h.s.Execucao(r.Context(), eid)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusAccepted, execParaAPI(e, ""))
}

func (h *rotas) conversa(w http.ResponseWriter, r *http.Request) {
	e, _, err := h.s.Execucao(r.Context(), r.PathValue("eid"))
	if err != nil {
		erro(w, err)
		return
	}
	sid, err := h.s.AbrirConversa(r.Context(), e.FuncionarioID, e.ID)
	if errors.Is(err, ErrIndisponivel) {
		falhar(w, http.StatusNotImplemented, api.FuncErrIndisponivel, "a conversa com a entrega ainda não está disponível")
		return
	}
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, api.FuncionarioConversa{SessionID: sid})
}

func (h *rotas) esquecer(w http.ResponseWriter, r *http.Request) {
	if err := h.s.EsquecerCursor(r.Context(), r.PathValue("id")); err != nil {
		erro(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *rotas) caderno(w http.ResponseWriter, r *http.Request, id string) {
	itens, err := h.s.Caderno(r.Context(), id)
	if err == nil {
		_, err = h.s.Obter(r.Context(), id)
	}
	if err != nil {
		erro(w, err)
		return
	}
	cursor, notas, err := h.s.Estado(r.Context(), id)
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioCaderno{Itens: []api.FuncionarioCadernoItem{}, Notas: notas, Cursor: cursor}
	for _, e := range itens {
		out.Itens = append(out.Itens, api.FuncionarioCadernoItem{ID: e.ID, CriadoEm: e.CriadoEm, Origem: e.Origem, ExecucaoID: e.ExecucaoID, Texto: e.Texto})
	}
	escrever(w, http.StatusOK, out)
}

func (h *rotas) notas(w http.ResponseWriter, r *http.Request) {
	var req api.FuncionarioNotasRequest
	if !corpo(w, r, &req, false) {
		return
	}
	if err := h.s.SetNotas(r.Context(), r.PathValue("id"), req.Notas); err != nil {
		erro(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *rotas) resumo(w http.ResponseWriter, r *http.Request) {
	escreverResumo(r.Context(), w, h.s)
}

func escreverResumo(ctx context.Context, w http.ResponseWriter, s *Service) {
	g, err := s.Resumo(ctx)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, api.FuncionariosResumo{GastoMesUSD: g.GastoMesUSD, TetoGlobalMesUSD: g.TetoGlobalMesUSD, Atrasados: g.Atrasados, Rodando: g.Rodando})
}

func (h *rotas) tetoGlobal(w http.ResponseWriter, r *http.Request) {
	var req api.FuncionarioTetoGlobalRequest
	if !corpo(w, r, &req, false) {
		return
	}
	if err := h.s.DefinirTetoGlobal(r.Context(), req.TetoGlobalMesUSD); err != nil {
		erro(w, err)
		return
	}
	escreverResumo(r.Context(), w, h.s)
}

// Versões da configuração (plano 157).
func registrarVersoes(mux *http.ServeMux, h *rotas) {
	// GET /v1/funcionarios/{id}/versoes/{n} é servido pelo despachante de registrarPassos (conflito de padrão no mux).
	mux.HandleFunc("POST /v1/funcionarios/{id}/versoes/{n}/restaurar", h.restaurar)
}

func (h *rotas) versoes(w http.ResponseWriter, r *http.Request, id string) {
	vs, err := h.s.Versoes(r.Context(), id)
	if err != nil {
		erro(w, err)
		return
	}
	out := api.FuncionarioVersoes{Versoes: []api.FuncionarioVersaoItem{}}
	for _, v := range vs {
		out.Versoes = append(out.Versoes, api.FuncionarioVersaoItem{Numero: v.Numero, CriadoEm: v.CriadoEm, Origem: v.Origem, Resumo: v.Resumo})
	}
	escrever(w, http.StatusOK, out)
}

func numeroVersao(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		falhar(w, http.StatusNotFound, api.FuncErrNaoEncontrado, "versão inexistente")
		return 0, false
	}
	return n, true
}

func (h *rotas) versao(w http.ResponseWriter, r *http.Request) {
	n, ok := numeroVersao(w, r)
	if !ok {
		return
	}
	v, err := h.s.VersaoN(r.Context(), r.PathValue("id"), n)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, api.FuncionarioVersao{Numero: v.Numero, CriadoEm: v.CriadoEm, Origem: v.Origem, Config: api.FuncionarioConfig(v.Config)})
}

// restaurar devolve o funcionário já com a configuração da versão n aplicada (versão nova; vale a partir da próxima execução).
func (h *rotas) restaurar(w http.ResponseWriter, r *http.Request) {
	n, ok := numeroVersao(w, r)
	if !ok {
		return
	}
	f, err := h.s.Restaurar(r.Context(), r.PathValue("id"), n)
	if err != nil {
		erro(w, err)
		return
	}
	escrever(w, http.StatusOK, paraAPI(f))
}
