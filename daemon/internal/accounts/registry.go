package accounts

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Registry é a fonte única das contas em memória (plano 53). Launcher, cota, coletor de custo e a lista leem daqui,
// e toda escrita (rota, CLI) passa por Mutate: nenhum consumidor guarda cópia própria, então adicionar, renomear ou
// remover vale na hora, sem reiniciar o daemon.
//
// O accounts.json continua sendo o arquivo de verdade: quem edita à mão ou roda `podiumd accounts add` em outro
// processo é percebido pela mudança de data/tamanho do arquivo (conferida a cada leitura). Escritas são atômicas
// (arquivo temporário + rename) e serializadas entre processos por um flock em accounts.json.lock.
type Registry struct {
	Path string // "" = só memória (testes)

	mu    sync.RWMutex
	m     map[string]Entry
	stamp fileStamp
	bad   fileStamp // última versão ilegível já registrada no log (não repete a mensagem)
}

type fileStamp struct {
	mod  time.Time
	size int64
	ok   bool
}

func statFile(path string) fileStamp {
	st, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{mod: st.ModTime(), size: st.Size(), ok: true}
}

// OpenRegistry lê o accounts.json (ausente = nenhuma conta). Arquivo ilegível é erro: o daemon não sobe com a
// lista de contas incerta.
func OpenRegistry(path string) (*Registry, error) {
	m, err := Load(path)
	if err != nil {
		return nil, err
	}
	return &Registry{Path: path, m: m, stamp: statFile(path)}, nil
}

// NewMemory cria um registro sem arquivo (testes).
func NewMemory(m map[string]Entry) *Registry {
	c := make(map[string]Entry, len(m))
	for id, e := range m {
		c[id] = Normalize(e)
	}
	return &Registry{m: c}
}

// refresh relê o arquivo se ele mudou por fora. Arquivo que ficou ilegível mantém a lista anterior (e avisa uma vez).
func (r *Registry) refresh() {
	if r.Path == "" {
		return
	}
	cur := statFile(r.Path)
	r.mu.RLock()
	same := cur == r.stamp
	r.mu.RUnlock()
	if same {
		return
	}
	m, err := Load(r.Path)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if r.bad != cur {
			log.Printf("podiumd: contas: %v (mantendo a lista anterior)", err)
			r.bad = cur
		}
		return
	}
	r.m, r.stamp = m, cur
}

// Snapshot devolve uma cópia da lista atual.
func (r *Registry) Snapshot() map[string]Entry {
	r.refresh()
	r.mu.RLock()
	defer r.mu.RUnlock()
	c := make(map[string]Entry, len(r.m))
	for id, e := range r.m {
		c[id] = e
	}
	return c
}

// Get devolve uma conta.
func (r *Registry) Get(id string) (Entry, bool) {
	r.refresh()
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.m[id]
	return e, ok
}

// Mutate aplica fn a uma cópia fresca da lista (relida do disco sob o flock) e, se fn não falhar, grava e publica.
// Erro de fn não muda nada.
func (r *Registry) Mutate(fn func(m map[string]Entry) error) error {
	if r.Path == "" {
		r.mu.Lock()
		defer r.mu.Unlock()
		c := make(map[string]Entry, len(r.m))
		for id, e := range r.m {
			c[id] = e
		}
		if err := fn(c); err != nil {
			return err
		}
		r.m = c
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(r.Path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	cur, err := Load(r.Path)
	if err != nil {
		return err
	}
	if err := fn(cur); err != nil {
		return err
	}
	if err := writeAtomic(r.Path, cur); err != nil {
		return err
	}
	r.mu.Lock()
	r.m, r.stamp = cur, statFile(r.Path)
	r.mu.Unlock()
	return nil
}

func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// writeAtomic grava o JSON (modo 600) num arquivo temporário da mesma pasta e troca por rename.
func writeAtomic(path string, m map[string]Entry) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".accounts-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error { tmp.Close(); os.Remove(name); return err }
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return fmt.Errorf("gravar %s: %w", path, err)
	}
	return nil
}
