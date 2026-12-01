package session

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 99: executora em outro repositório (aprovação do dono na 1ª vez por repositório) e worktree automático por concorrência.
//
// Regra: a orquestradora abre executoras dentro da pasta dela sem perguntar. Fora dela, o repositório (raiz git, caminho canônico sem
// links simbólicos) precisa ter sido aprovado pelo dono: na 1ª vez nasce um item de fila `pasta_externa` e criar_sessao responde que
// aguarda; aprovado, a raiz fica gravada (pasta_aprovada) e as próximas vezes abrem sem perguntar; recusado, criar_sessao devolve
// erro e não pergunta de novo até o próximo prompt do dono.

// PastaExterna é o resultado de conferir uma pasta fora da pasta da orquestradora.
type PastaExterna int

const (
	PastaAprovada PastaExterna = iota // já aprovada: pode abrir
	PastaPendente                     // item de fila criado (ou já pendente): aguardar o dono
	PastaRecusada                     // o dono recusou neste turno
)

type ctxWorktreeAuto struct{}

// ComWorktreeAuto marca o contexto de um pedido de orquestradora (token de escopo): o Manager cria o worktree sozinho se outra sessão viva
// usa a mesma pasta/repositório e o pedido não decidiu (worktree:true ou no_worktree). Vai no contexto, e não no corpo, para não ser
// forjável pelo cliente nem entrar no hash da Idempotency-Key.
func ComWorktreeAuto(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxWorktreeAuto{}, true)
}

func worktreeAuto(ctx context.Context) bool { v, _ := ctx.Value(ctxWorktreeAuto{}).(bool); return v }

// CanonicalDir devolve o caminho absoluto de uma pasta existente, sem links simbólicos. Caminho relativo, inexistente ou que não é
// pasta é recusado (InvalidError).
func CanonicalDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || !filepath.IsAbs(p) {
		return "", &InvalidError{"a pasta precisa ser um caminho absoluto"}
	}
	c, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", &InvalidError{"a pasta não existe: " + p}
	}
	if st, err := os.Stat(c); err != nil || !st.IsDir() {
		return "", &InvalidError{"não é uma pasta: " + p}
	}
	return c, nil
}

// GitRoot sobe de dir (canônico) até a pasta que contém `.git` (pasta, ou arquivo no caso de worktree). Sem repositório devolve "" e false.
func GitRoot(dir string) (string, bool) {
	d := filepath.Clean(dir)
	for {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// RaizDaPasta é a raiz que o dono aprova para uma pasta canônica: o toplevel git; fora de git, a própria pasta.
func RaizDaPasta(canon string) string {
	if r, ok := GitRoot(canon); ok {
		return r
	}
	return canon
}

func sob(base, dir string) bool {
	rel, err := filepath.Rel(base, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ConferirPastaExterna é chamada com a pasta já canônica e FORA da pasta da orquestradora owner. Devolve PastaAprovada se alguma raiz
// aprovada a contém; senão PastaRecusada (o dono recusou este turno) ou PastaPendente com o item da fila.
func (m *Manager) ConferirPastaExterna(ctx context.Context, owner, canon string) (PastaExterna, *api.QueueItem, error) {
	root := RaizDaPasta(canon)
	if root == string(filepath.Separator) {
		return 0, nil, &InvalidError{"a raiz do disco não pode ser aprovada como repositório"}
	}
	aprovadas, err := m.st.ListarPastasAprovadas(ctx)
	if err != nil {
		return 0, nil, err
	}
	for _, a := range aprovadas {
		if sob(a.Root, canon) {
			return PastaAprovada, nil, nil
		}
	}
	m.mu.Lock()
	recusou := m.recusouPasta[owner+"\x00"+root]
	m.mu.Unlock()
	if recusou {
		return PastaRecusada, nil, nil
	}
	if m.opt.PedirPastaExterna == nil {
		return 0, nil, &ForbiddenError{"a aprovação de pasta externa não está disponível neste daemon"}
	}
	it, criado, err := m.opt.PedirPastaExterna(ctx, owner, root)
	if err != nil {
		return 0, nil, err
	}
	if criado {
		data, _ := json.Marshal(map[string]string{"root": root, "request": it.ID})
		_ = m.st.AddEvent(ctx, owner, "pasta_externa_ask", string(data), store.Now())
	}
	return PastaPendente, &it, nil
}

// PastaExternaDecidida é o gancho da fila (queue.Options.OnDecided) do item pasta_externa, chamado com a fila presa. Só decisão do dono
// vale (expirar, cancelar e sessão encerrada não aprovam nem recusam). Aprovado: grava a raiz (it.Command). Negado: lembra a recusa até
// o próximo prompt do dono. O trabalho roda fora do gancho, que não pode bloquear.
func (m *Manager) PastaExternaDecidida(it api.QueueItem) {
	if it.Kind != api.QueuePastaExterna || it.DecidedBy != "dono" {
		return
	}
	go func() {
		ctx := context.Background()
		switch it.Status {
		case api.QueueAprovado:
			if err := m.st.AprovarPasta(ctx, it.Command, "dono", it.SessionID, store.Now()); err != nil {
				log.Printf("podiumd: o dono aprovou a pasta %s mas não consegui gravar: %v", it.Command, err)
				return
			}
			data, _ := json.Marshal(map[string]string{"root": it.Command, "request": it.ID})
			_ = m.st.AddEvent(ctx, it.SessionID, "pasta_externa_approved", string(data), store.Now())
		case api.QueueNegado:
			m.mu.Lock()
			if m.recusouPasta == nil {
				m.recusouPasta = map[string]bool{}
			}
			m.recusouPasta[it.SessionID+"\x00"+it.Command] = true
			m.mu.Unlock()
			data, _ := json.Marshal(map[string]string{"root": it.Command, "request": it.ID})
			_ = m.st.AddEvent(ctx, it.SessionID, "pasta_externa_declined", string(data), store.Now())
		}
	}()
}

// esquecerRecusasPasta libera novos pedidos da sessão (chamado a cada prompt do dono: é tarefa nova). Chamar com m.mu preso.
func (m *Manager) esquecerRecusasPastaLocked(id string) {
	pre := id + "\x00"
	for k := range m.recusouPasta {
		if strings.HasPrefix(k, pre) {
			delete(m.recusouPasta, k)
		}
	}
}

// PastasAprovadas lista as raízes que o dono aprovou.
func (m *Manager) PastasAprovadas(ctx context.Context) ([]store.PastaAprovada, error) {
	return m.st.ListarPastasAprovadas(ctx)
}

// RevogarPasta tira a aprovação de uma raiz (caminho absoluto; links simbólicos resolvidos quando a pasta existe, para casar com o que
// foi gravado). Devolve false se não estava aprovada. Revogar não encerra executoras que já estão abertas.
func (m *Manager) RevogarPasta(ctx context.Context, path string) (bool, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return false, &InvalidError{"path precisa ser um caminho absoluto"}
	}
	p := filepath.Clean(path)
	if c, err := filepath.EvalSymlinks(p); err == nil {
		p = c
	}
	ok, err := m.st.RevogarPasta(ctx, p)
	if err == nil && !ok && p != filepath.Clean(path) { // a pasta pode ter sumido ou virado link depois: tenta também o texto dado
		ok, err = m.st.RevogarPasta(ctx, filepath.Clean(path))
	}
	return ok, err
}

// outraSessaoNaPasta diz se OUTRA sessão viva (não encerrada, que não seja a própria mãe, que não executa) usa a mesma pasta ou o mesmo
// repositório git (mesmo toplevel). Pasta fora de git nunca conta (não há como criar worktree).
func (m *Manager) outraSessaoNaPasta(ctx context.Context, mae, folder string) (bool, error) {
	canon, err := filepath.EvalSymlinks(filepath.Clean(folder))
	if err != nil {
		return false, nil
	}
	root, ok := GitRoot(canon)
	if !ok {
		return false, nil
	}
	todas, err := m.st.ListSessions(ctx)
	if err != nil {
		return false, err
	}
	for _, o := range todas {
		if o.ID == mae || o.Status == api.StatusEncerrada || strings.TrimSpace(o.Folder) == "" {
			continue
		}
		c, err := filepath.EvalSymlinks(filepath.Clean(o.Folder))
		if err != nil {
			continue
		}
		if c == canon {
			return true, nil
		}
		if r, ok := GitRoot(c); ok && r == root {
			return true, nil
		}
	}
	return false, nil
}

func (m *Manager) logWorktreeAuto(mae, folder string) {
	log.Printf("podiumd: executora de %s em %s: outra sessão viva usa a mesma pasta/repositório, worktree criado automaticamente", mae, folder)
}
