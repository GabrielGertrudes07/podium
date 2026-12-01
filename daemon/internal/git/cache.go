package git

import (
	"sync"
	"time"
)

// cache guarda o último resultado por chave com validade curta e junta chamadas simultâneas da mesma
// chave numa só execução (rajada de listagens não vira rajada de git/gh). Erro também fica em cache pela
// validade de erro, para não martelar um serviço que está falhando. Em falha, devolve o último valor bom.
type cache[T any] struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[string]*entry[T]
}

type entry[T any] struct {
	val     T
	err     error
	hasVal  bool // val é um resultado bom (não é só zero)
	exp     time.Time
	loading chan struct{}
	last    T
	hasLast bool
}

func newCache[T any](now func() time.Time) *cache[T] {
	return &cache[T]{now: now, m: map[string]*entry[T]{}}
}

// do devolve o valor em cache se ainda vale; senão executa load (uma vez por chave, mesmo com vários
// chamadores). ttlErr é a validade de uma falha. Na falha devolve (último valor bom, erro).
func (c *cache[T]) do(key string, ttl, ttlErr time.Duration, load func() (T, error)) (T, error) {
	c.mu.Lock()
	e := c.m[key]
	if e == nil {
		e = &entry[T]{}
		c.m[key] = e
	}
	for {
		if e.loading != nil {
			ch := e.loading
			c.mu.Unlock()
			<-ch
			c.mu.Lock()
			continue
		}
		if !e.exp.IsZero() && c.now().Before(e.exp) {
			v, err := e.result()
			c.mu.Unlock()
			return v, err
		}
		break
	}
	ch := make(chan struct{})
	e.loading = ch
	c.mu.Unlock()

	v, err := load()

	c.mu.Lock()
	e.loading = nil
	if err != nil {
		e.err, e.hasVal, e.exp = err, false, c.now().Add(ttlErr)
	} else {
		e.val, e.err, e.hasVal, e.exp = v, nil, true, c.now().Add(ttl)
		e.last, e.hasLast = v, true
	}
	out, oerr := e.result()
	c.mu.Unlock()
	close(ch)
	return out, oerr
}

// doStale é como do, mas nunca faz o chamador esperar uma recarga quando já existe um valor bom (mesmo vencido):
// devolve-o na hora e relê em segundo plano (uma vez por chave). Sem valor anterior, espera a carga como do.
func (c *cache[T]) doStale(key string, ttl, ttlErr time.Duration, load func() (T, error)) (T, error) {
	c.mu.Lock()
	e := c.m[key]
	if e != nil && e.hasLast {
		venceu := e.exp.IsZero() || !c.now().Before(e.exp)
		if venceu && e.loading == nil {
			go c.do(key, ttl, ttlErr, load)
		}
		if venceu || e.loading != nil {
			v := e.last
			c.mu.Unlock()
			return v, nil
		}
	}
	c.mu.Unlock()
	return c.do(key, ttl, ttlErr, load)
}

func (e *entry[T]) result() (T, error) {
	if e.err != nil {
		var zero T
		if e.hasLast {
			return e.last, e.err
		}
		return zero, e.err
	}
	return e.val, nil
}

// peek devolve o que há em cache (mesmo vencido) sem executar nada.
func (c *cache[T]) peek(key string) (T, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.m[key]
	var zero T
	if e == nil || (e.exp.IsZero() && !e.hasLast) {
		return zero, nil, false
	}
	v, err := e.result()
	return v, err, true
}

// drop esquece a chave (depois de criar/remover um worktree ou de uma ação do dono).
func (c *cache[T]) drop(key string) {
	c.mu.Lock()
	delete(c.m, key)
	c.mu.Unlock()
}
