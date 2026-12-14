package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/conectores"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 25: conectores (MCP) por sessão, desligados por padrão e ligados só quando o dono pedir.
//
// Regra para sessões que já existem: nenhuma tem linha em session_connector, então na próxima abertura (resume, reinício do daemon,
// Histórico) todas abrem SÓ com o MCP do Podium (que o papel de orquestradora/executora usa; ele nunca aparece na lista e nunca é
// desligado) e, com --chrome, o do Chrome. Quem dependia de um MCP do usuário liga de novo pelo menu + › Conectores.
//
// Trocar com a sessão parada reabre o agente com --resume na hora; com a sessão trabalhando (ou esperando o dono) a troca fica
// guardada e entra na próxima parada. O turno em andamento nunca é cortado.

// ConectoresOpt agrupa o que o Manager precisa para conectores, login de conector e skills (tudo opcional).
type ConectoresOpt struct {
	Descobridor *conectores.Descobridor
	Login       *conectores.Login
	Skills      *conectores.Skills
	// Icones (plano 43, opcional): ícone de cada conector, baixado pelo daemon e guardado em cache; nil = sempre sem ícone.
	Icones *conectores.Icones
	// ConfigDir devolve o diretório de configuração do Claude da conta (onde ficam skills e plugins); "" = ~/.claude.
	ConfigDir func(account string) string
	// Gerenciador (opcional): cadastra e remove servidores MCP pela configuração do Claude Code; nil = rotas de cadastro indisponíveis.
	Gerenciador *conectores.Gerenciador
}

// ErrConectorNaoExiste: o id não é de nenhum conector desta sessão.
var ErrConectorNaoExiste = errors.New("conector não encontrado")

// AvisoCodexSemConectores é o aviso de GET /connectors numa sessão Codex (lista vazia).
const AvisoCodexSemConectores = "O Codex não tem conectores por sessão no Podium: os servidores MCP dele ficam no config.toml do próprio Codex."

// RegrasConectores devolve, para o launcher, os conectores que o dono ligou na sessão. O banco guarda só nome + Ref (hash): a URL do
// remoto (que pode ter chave) é resolvida aqui pela descoberta, na hora de abrir. Remoto que a descoberta não acha, ou cujo alvo mudou
// desde que foi ligado (Ref diferente), NÃO entra (falha fechada: não libera servidor que o dono nunca viu) e o motivo vai para a
// linha do tempo da sessão.
func (m *Manager) RegrasConectores(id string) ([]conectores.Regra, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second) // descoberta fria leva ~15 s; só roda se há remoto ligado
	defer cancel()
	ls, err := m.st.ConectoresLigados(ctx, id)
	if err != nil {
		return nil, err
	}
	var achados map[string]conectores.Item
	out := make([]conectores.Regra, 0, len(ls))
	for _, c := range ls {
		r := conectores.Regra{Nome: c.Nome, Origem: c.Origem, Tipo: c.Tipo}
		if c.Tipo == conectores.TipoRemoto {
			if achados == nil {
				achados = m.itensDoDono(ctx, id)
			}
			it, ok := achados[c.ID]
			switch {
			case !ok:
				m.conectorPulado(ctx, id, c.Nome, "o servidor não aparece mais na conta ou na pasta")
				continue
			case conectores.Ref(it.Tipo, it.Alvo) != c.Ref:
				m.conectorPulado(ctx, id, c.Nome, "o endereço do servidor mudou desde que você o ligou: desligue e ligue de novo")
				continue
			}
			r.Alvo = it.Alvo
		}
		out = append(out, r)
	}
	return out, nil
}

// itensDoDono lista os conectores que a conta e a pasta da sessão enxergam agora, por id (vazio se a descoberta falha).
func (m *Manager) itensDoDono(ctx context.Context, id string) map[string]conectores.Item {
	achados := map[string]conectores.Item{}
	x, err := m.st.GetSession(ctx, id)
	if err != nil || m.opt.Conectores.Descobridor == nil {
		return achados
	}
	itens, err := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
	if err != nil {
		log.Printf("podiumd: conectores da sessão %s: descoberta falhou: %v", id, err)
		return achados
	}
	for _, it := range itens {
		achados[it.ID] = it
	}
	return achados
}

func (m *Manager) conectorPulado(ctx context.Context, id, nome, motivo string) {
	log.Printf("podiumd: sessão %s abre sem o conector %q: %s", id, nome, motivo)
	data, _ := json.Marshal(map[string]any{"nome": nome, "motivo": motivo})
	_ = m.st.AddEvent(ctx, id, "connector_skipped", string(data), store.Now())
}

// conectoresDaCriacao decide, ANTES de criar qualquer coisa, quais conectores a sessão nova nasce com: os da origem (a sessão de que ela
// renasce pelo Renovar/rotação/Fork; senão a mãe) mais os que o pedido listou em `conectores`. Só Claude. Nome desconhecido é 400.
func (m *Manager) conectoresDaCriacao(ctx context.Context, req api.CreateSessionRequest, replay bool, renewedFrom, forkedFrom *string) ([]store.ConectorLigado, error) {
	if replay {
		return nil, nil // repetição da mesma Idempotency-Key devolve a sessão de antes
	}
	if req.Agent != api.AgentClaude {
		if len(req.Conectores) > 0 {
			return nil, &InvalidError{AvisoCodexSemConectores}
		}
		return nil, nil
	}
	var out []store.ConectorLigado
	vistos := map[string]bool{}
	add := func(c store.ConectorLigado) {
		if !vistos[c.ID] {
			vistos[c.ID] = true
			out = append(out, c)
		}
	}
	origem := ""
	switch {
	case renewedFrom != nil:
		origem = *renewedFrom
	case forkedFrom != nil:
		origem = *forkedFrom
	case req.ParentID != nil && !req.SemHerdarConectores:
		origem = *req.ParentID
	}
	if origem != "" {
		ls, err := m.st.ConectoresLigados(ctx, origem)
		if err != nil {
			return nil, err
		}
		for _, c := range ls {
			add(c)
		}
	}
	if len(req.Conectores) == 0 {
		return out, nil
	}
	if err := m.conectoresAtivos(); err != nil {
		return nil, err
	}
	itens, err := m.opt.Conectores.Descobridor.Listar(ctx, req.Account, req.Folder)
	if err != nil {
		return nil, err
	}
	for _, q := range req.Conectores {
		q = strings.TrimSpace(q)
		if q == "" || q == conectores.NomePodium {
			continue // o MCP do Podium sempre vem
		}
		achou := false
		for _, it := range itens {
			if it.ID == q || it.Nome == q {
				add(store.ConectorLigado{ID: it.ID, Nome: it.Nome, Origem: it.Origem, Tipo: it.Tipo, Ref: conectores.Ref(it.Tipo, it.Alvo)})
				achou = true
				break
			}
		}
		if !achou {
			return nil, &InvalidError{"conector “" + q + "” não existe para esta conta e pasta (use o nome como aparece em GET /v1/sessions/{id}/connectors)"}
		}
	}
	return out, nil
}

// gravarConectoresIniciais liga na sessão recém-criada os conectores decididos por conectoresDaCriacao.
func (m *Manager) gravarConectoresIniciais(ctx context.Context, id string, ls []store.ConectorLigado, now string) error {
	for _, c := range ls {
		if err := m.st.LigarConector(ctx, id, c, now); err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"id": c.ID, "nome": c.Nome, "ligado": true})
		_ = m.st.AddEvent(ctx, id, "connector", string(data), now)
	}
	return nil
}

func (m *Manager) limparConectoresPend(id string) {
	m.mu.Lock()
	delete(m.conectoresPend, id)
	m.mu.Unlock()
}

func (m *Manager) conectoresAtivos() error {
	if m.opt.Conectores.Descobridor == nil {
		return &InvalidError{"conectores não estão disponíveis neste daemon"}
	}
	return nil
}

// Conectores é GET /v1/sessions/{id}/connectors. Devolve também o aviso geral ("" = nenhum; só o Codex tem). Nunca devolve URL,
// comando, env nem header.
func (m *Manager) Conectores(ctx context.Context, id string) ([]api.Conector, string, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if x.Agent != api.AgentClaude {
		return []api.Conector{}, AvisoCodexSemConectores, nil
	}
	if err := m.conectoresAtivos(); err != nil {
		return nil, "", err
	}
	ligados, err := m.st.ConectoresLigados(ctx, id)
	if err != nil {
		return nil, "", err
	}
	on := map[string]store.ConectorLigado{}
	for _, c := range ligados {
		on[c.ID] = c
	}
	itens, derr := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
	out := make([]api.Conector, 0, len(itens)+len(ligados))
	vistos := map[string]bool{}
	for _, it := range itens {
		_, ligado := on[it.ID]
		vistos[it.ID] = true
		out = append(out, api.Conector{ID: it.ID, Nome: it.Nome, Origem: it.Origem, Ligado: ligado, Estado: it.Estado, Aviso: it.Aviso})
	}
	for _, c := range ligados { // ligado mas fora da descoberta (removido da conta, ou a descoberta falhou): continua na lista para o dono poder desligar
		if vistos[c.ID] {
			continue
		}
		aviso := "Não está mais na sua conta ou na pasta; desligue ou reconecte."
		if derr != nil {
			aviso = "Não consegui verificar o estado agora."
		}
		out = append(out, api.Conector{ID: c.ID, Nome: c.Nome, Origem: c.Origem, Ligado: true, Estado: api.ConectorErro, Aviso: aviso})
	}
	if derr != nil && len(itens) == 0 && len(ligados) == 0 {
		return nil, "", derr
	}
	return out, "", nil
}

// IconeConector é GET /v1/sessions/{id}/connectors/{connId}/icon (plano 43). conectores.ErrSemIcone = não há ícone (o app mostra
// a inicial do serviço). Só conector da descoberta tem alvo; o que sumiu da conta não tem ícone.
func (m *Manager) IconeConector(ctx context.Context, id, connID string) (conectores.Icone, error) {
	if !conectores.IDValido(connID) {
		return conectores.Icone{}, ErrConectorNaoExiste
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return conectores.Icone{}, err
	}
	if x.Agent != api.AgentClaude {
		return conectores.Icone{}, ErrConectorNaoExiste
	}
	if err := m.conectoresAtivos(); err != nil {
		return conectores.Icone{}, err
	}
	itens, err := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
	if err != nil {
		return conectores.Icone{}, err
	}
	it, ok := conectores.Achar(itens, connID)
	if !ok {
		if _, ligado, err := m.st.ConectorLigadoDe(ctx, id, connID); err == nil && ligado {
			return conectores.Icone{}, conectores.ErrSemIcone
		}
		return conectores.Icone{}, ErrConectorNaoExiste
	}
	if m.opt.Conectores.Icones == nil {
		return conectores.Icone{}, conectores.ErrSemIcone
	}
	return m.opt.Conectores.Icones.Do(ctx, it)
}

// SetConector é PUT /v1/sessions/{id}/connectors/{connId}.
func (m *Manager) SetConector(ctx context.Context, id, connID string, ligado bool) (api.ConectorLigarResponse, error) {
	if !conectores.IDValido(connID) {
		return api.ConectorLigarResponse{}, ErrConectorNaoExiste
	}
	if err := m.recusaSeMovendo(id); err != nil {
		return api.ConectorLigarResponse{}, err
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.ConectorLigarResponse{}, err
	}
	if x.Agent != api.AgentClaude {
		return api.ConectorLigarResponse{}, &InvalidError{AvisoCodexSemConectores}
	}
	if err := m.conectoresAtivos(); err != nil {
		return api.ConectorLigarResponse{}, err
	}
	atual, jaLigado, err := m.st.ConectorLigadoDe(ctx, id, connID)
	if err != nil {
		return api.ConectorLigarResponse{}, err
	}
	var novo store.ConectorLigado
	if ligado && !jaLigado {
		itens, err := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
		if err != nil {
			return api.ConectorLigarResponse{}, err
		}
		it, ok := conectores.Achar(itens, connID)
		if !ok {
			return api.ConectorLigarResponse{}, ErrConectorNaoExiste
		}
		novo = store.ConectorLigado{ID: it.ID, Nome: it.Nome, Origem: it.Origem, Tipo: it.Tipo, Ref: conectores.Ref(it.Tipo, it.Alvo)} // só o hash: a URL e o comando não vão ao banco
	}
	if ligado == jaLigado { // nada muda: não reinicia nada
		return api.ConectorLigarResponse{AplicaEm: api.AplicaAgora}, nil
	}

	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	if x, err = m.st.GetSession(ctx, id); err != nil {
		return api.ConectorLigarResponse{}, err
	}
	if ligado {
		err = m.st.LigarConector(ctx, id, novo, store.Now())
	} else {
		_, err = m.st.DesligarConector(ctx, id, connID)
	}
	if err != nil {
		return api.ConectorLigarResponse{}, err
	}
	desfazer := func() {
		if ligado {
			_, _ = m.st.DesligarConector(ctx, id, connID)
		} else {
			_ = m.st.LigarConector(ctx, id, atual, store.Now())
		}
	}
	nome := novo.Nome
	if !ligado {
		nome = atual.Nome
	}
	data, _ := json.Marshal(map[string]any{"id": connID, "nome": nome, "ligado": ligado})
	_ = m.st.AddEvent(ctx, id, "connector", string(data), store.Now())

	l := m.liveOf(id)
	if x.EndedAt != nil || l == nil {
		return api.ConectorLigarResponse{AplicaEm: api.AplicaAgora}, nil // vale quando a sessão abrir de novo
	}
	// parada por StopBackground é trabalho (espera tarefa de fundo): reabrir mataria a tarefa, então fica para a próxima parada de verdade
	if st, _ := m.statusVivo(id, l); st != api.StatusParada || x.StoppedReason == StopBackground {
		m.mu.Lock()
		if m.conectoresPend == nil {
			m.conectoresPend = map[string]bool{}
		}
		m.conectoresPend[id] = true
		m.mu.Unlock()
		return api.ConectorLigarResponse{AplicaEm: api.AplicaProximoTurno}, nil
	}
	if err := m.reabrirComConectores(ctx, id, x); err != nil {
		desfazer()
		// a sessão pode ter ficado encerrada; reabre com o que valia antes (melhor esforço) e conta o que houve
		if m.encerradaAgora(ctx, id) {
			if _, rerr := m.reabrir(ctx, id, "", "", m.canResume(x)); rerr != nil {
				log.Printf("podiumd: não consegui reabrir %s com os conectores de antes: %v", id, rerr)
			}
		}
		return api.ConectorLigarResponse{}, err
	}
	return api.ConectorLigarResponse{AplicaEm: api.AplicaAgora}, nil
}

// reabrirComConectores encerra o processo parado e sobe de novo com --resume (o histórico é o jsonl do claude, que não se perde).
// Chamar com lifeMu preso e a sessão parada.
func (m *Manager) reabrirComConectores(ctx context.Context, id string, x store.Session) error {
	resume := m.canResume(x) // sem conversa ainda, o --resume sairia com erro: sobe como nova com o mesmo id
	if err := m.endAsSemGuarda(ctx, id, endReasonDono, ""); err != nil {
		return err
	}
	_, err := m.reabrir(ctx, id, "", "", resume)
	return err
}

// aplicarConectores roda quando a sessão para: se uma troca ficou esperando o turno acabar, reabre o agente uma vez. Voltou a
// trabalhar antes de a trava ser pega: a troca continua pendente para a próxima parada.
func (m *Manager) aplicarConectores(id string) {
	m.mu.Lock()
	quer := m.conectoresPend[id]
	m.mu.Unlock()
	if !quer {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	l := m.liveOf(id)
	x, err := m.st.GetSession(ctx, id)
	if err != nil || x.EndedAt != nil || l == nil {
		m.limparConectoresPend(id)
		return
	}
	if st, _ := m.statusVivo(id, l); st != api.StatusParada {
		return // voltou a trabalhar: fica pendente
	}
	m.limparConectoresPend(id)
	if err := m.reabrirComConectores(ctx, id, x); err != nil {
		log.Printf("podiumd: a sessão %s parou mas não reabriu com os conectores novos: %v", id, err)
		data, _ := json.Marshal(map[string]any{"error": err.Error()})
		_ = m.st.AddEvent(ctx, id, "connector_apply_failed", string(data), store.Now())
	}
}

// AutenticarConector é POST /v1/sessions/{id}/connectors/{connId}/autenticar. Para conector claude.ai devolve o link de configuração
// do claude.ai; para servidor local com OAuth, o link do provedor (o Podium espera a volta do login por alguns minutos); sem fluxo
// possível, só a instrução de abrir a sessão como terminal e rodar /mcp.
func (m *Manager) AutenticarConector(ctx context.Context, id, connID string) (api.ConectorAutenticarResponse, error) {
	if !conectores.IDValido(connID) {
		return api.ConectorAutenticarResponse{}, ErrConectorNaoExiste
	}
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return api.ConectorAutenticarResponse{}, err
	}
	if x.Agent != api.AgentClaude {
		return api.ConectorAutenticarResponse{}, &InvalidError{AvisoCodexSemConectores}
	}
	if err := m.conectoresAtivos(); err != nil {
		return api.ConectorAutenticarResponse{}, err
	}
	itens, err := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
	if err != nil {
		return api.ConectorAutenticarResponse{}, err
	}
	it, ok := conectores.Achar(itens, connID)
	if !ok {
		return api.ConectorAutenticarResponse{}, ErrConectorNaoExiste
	}
	terminal := "Abra esta sessão como terminal e rode /mcp para autenticar “" + it.Nome + "”."
	if it.Tipo == conectores.TipoStdio {
		return api.ConectorAutenticarResponse{Instrucao: "“" + it.Nome + "” é um programa local e não tem login pelo navegador: a credencial dele fica na configuração do servidor (env ou headers). " + terminal}, nil
	}
	if m.opt.Conectores.Login == nil {
		return api.ConectorAutenticarResponse{}, &InvalidError{"o login de conectores não está disponível neste daemon"}
	}
	u, err := m.opt.Conectores.Login.Iniciar(ctx, id+"\x00"+connID, x.Account, x.Folder, it.Nome)
	if err != nil {
		if errors.Is(err, conectores.ErrSemURL) {
			return api.ConectorAutenticarResponse{Instrucao: "Não consegui iniciar o login por aqui. " + terminal}, nil
		}
		return api.ConectorAutenticarResponse{}, err
	}
	if it.Origem == api.ConectorOrigemClaudeAI {
		return api.ConectorAutenticarResponse{URL: u, Instrucao: "Abra o link, entre no serviço “" + it.Nome + "” na sua conta do claude.ai e volte. O conector passa a valer quando a sessão abrir de novo ou no próximo turno."}, nil
	}
	return api.ConectorAutenticarResponse{URL: u, Instrucao: "Abra o link neste computador, autorize “" + it.Nome + "” e volte: o Podium espera a volta do login por 5 minutos. Se o navegador estiver em outro aparelho, " + terminal}, nil
}

// configDirDe é o diretório de configuração do Claude da conta ("" = ~/.claude).
func (m *Manager) configDirDe(account string) string {
	if m.opt.Conectores.ConfigDir == nil {
		return ""
	}
	return m.opt.Conectores.ConfigDir(account)
}

// Skills é GET /v1/skills?session={id}; id "" lista só as do usuário (sem pasta de projeto).
func (m *Manager) Skills(ctx context.Context, id string) ([]api.Skill, error) {
	account, folder := "", ""
	if id != "" {
		x, err := m.st.GetSession(ctx, id)
		if err != nil {
			return nil, err
		}
		if x.Agent != api.AgentClaude || x.NoSkills {
			return []api.Skill{}, nil
		}
		account, folder = x.Account, x.Folder
	}
	if m.opt.Conectores.Skills == nil {
		return nil, &InvalidError{"a lista de skills não está disponível neste daemon"}
	}
	cfg := ""
	if m.opt.Conectores.ConfigDir != nil {
		cfg = m.opt.Conectores.ConfigDir(account)
	}
	out := m.opt.Conectores.Skills.Listar(cfg, folder)
	if out == nil {
		out = []api.Skill{}
	}
	return out, nil
}

// sessaoClaudeParaGerenciar carrega a sessão e confere que dá para cadastrar ou remover conector nela.
func (m *Manager) sessaoClaudeParaGerenciar(ctx context.Context, id string) (store.Session, error) {
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return x, err
	}
	if x.Agent != api.AgentClaude {
		return x, &InvalidError{AvisoCodexSemConectores}
	}
	if err := m.conectoresAtivos(); err != nil {
		return x, err
	}
	if m.opt.Conectores.Gerenciador == nil {
		return x, &InvalidError{"o cadastro de conectores não está disponível neste daemon"}
	}
	return x, nil
}

// erroGerenciar traduz os erros do Gerenciador para os do Manager (400 com a mensagem para o dono).
func erroGerenciar(err error) error {
	var inv *conectores.ErrInvalido
	switch {
	case errors.As(err, &inv):
		return &InvalidError{inv.Msg}
	case errors.Is(err, conectores.ErrNomeEmUso):
		return &InvalidError{"Já existe um conector com esse nome. Escolha outro nome ou remova o antigo."}
	}
	return err
}

// AdicionarConector é POST /v1/sessions/{id}/connectors: cadastra o servidor na configuração do Claude Code da conta da sessão
// (na pasta dela) e, com Ligar, já o liga nesta sessão. Falha ao ligar não desfaz o cadastro: volta com Ligado=false e o aviso.
func (m *Manager) AdicionarConector(ctx context.Context, id string, req api.ConectorNovoRequest) (api.ConectorNovoResponse, error) {
	if err := m.recusaSeMovendo(id); err != nil {
		return api.ConectorNovoResponse{}, err
	}
	x, err := m.sessaoClaudeParaGerenciar(ctx, id)
	if err != nil {
		return api.ConectorNovoResponse{}, err
	}
	connID, err := m.opt.Conectores.Gerenciador.Adicionar(ctx, x.Account, x.Folder, req)
	if err != nil {
		return api.ConectorNovoResponse{}, erroGerenciar(err)
	}
	escopo := req.Escopo
	if escopo == "" {
		escopo = api.ConectorEscopoUsuario
	}
	log.Printf("podiumd: sessão %s: conector %q cadastrado (%s, escopo %s)", id, strings.TrimSpace(req.Nome), req.Tipo, escopo)
	out := api.ConectorNovoResponse{ID: connID}
	if !req.Ligar {
		return out, nil
	}
	r, err := m.SetConector(ctx, id, connID, true)
	if err != nil {
		out.Aviso = "Cadastrado, mas não consegui ligar nesta sessão agora: ligue pela lista."
		return out, nil
	}
	out.Ligado, out.AplicaEm = true, r.AplicaEm
	return out, nil
}

// RemoverConector é DELETE /v1/sessions/{id}/connectors/{connId}: tira o servidor da configuração do Claude Code (vale para todas as
// sessões da conta). Só servidores do usuário (escopos user/local) e do .mcp.json; conector do claude.ai ou de plugin se remove lá.
// Se estava ligado nesta sessão, desliga antes.
func (m *Manager) RemoverConector(ctx context.Context, id, connID string) error {
	if !conectores.IDValido(connID) {
		return ErrConectorNaoExiste
	}
	if err := m.recusaSeMovendo(id); err != nil {
		return err
	}
	x, err := m.sessaoClaudeParaGerenciar(ctx, id)
	if err != nil {
		return err
	}
	itens, err := m.opt.Conectores.Descobridor.Listar(ctx, x.Account, x.Folder)
	if err != nil {
		return err
	}
	it, ok := conectores.Achar(itens, connID)
	if !ok {
		return ErrConectorNaoExiste
	}
	switch it.Origem {
	case api.ConectorOrigemClaudeAI:
		return &InvalidError{"“" + it.Nome + "” é um conector do claude.ai: remova em claude.ai › Configurações › Conectores."}
	case api.ConectorOrigemPlugin:
		return &InvalidError{"“" + it.Nome + "” vem de um plugin: desinstale o plugin para tirá-lo."}
	}
	if _, ligado, err := m.st.ConectorLigadoDe(ctx, id, connID); err == nil && ligado {
		if _, err := m.SetConector(ctx, id, connID, false); err != nil {
			return err
		}
	}
	if err := m.opt.Conectores.Gerenciador.Remover(ctx, x.Account, x.Folder, it.Nome); err != nil {
		return erroGerenciar(err)
	}
	log.Printf("podiumd: sessão %s: conector %q removido da configuração", id, it.Nome)
	return nil
}
