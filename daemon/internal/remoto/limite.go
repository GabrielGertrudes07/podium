package remoto

import (
	"sync"
	"time"
)

// Limiter é uma janela deslizante por chave (origem): no máximo `max` tentativas em `window`. Conta todas as tentativas,
// as certas e as erradas (6ª tentativa no minuto = 429).
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	hits   map[string][]time.Time
}

// NewLimiter cria o limitador; now nil usa o relógio real.
func NewLimiter(max int, window time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{max: max, window: window, now: now, hits: map[string][]time.Time{}}
}

// Allow registra uma tentativa de key. Negada: devolve ok=false e em quantos segundos a mais antiga sai da janela.
func (l *Limiter) Allow(key string) (ok bool, retryAfter int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cut := now.Add(-l.window)
	if len(l.hits) > 4096 { // teto de memória: varre as chaves vazias
		for k, v := range l.hits {
			if len(v) == 0 || !v[len(v)-1].After(cut) {
				delete(l.hits, k)
			}
		}
	}
	h := l.hits[key]
	i := 0
	for i < len(h) && !h[i].After(cut) {
		i++
	}
	h = h[i:]
	if len(h) >= l.max {
		l.hits[key] = h
		wait := int(h[0].Add(l.window).Sub(now).Seconds()) + 1
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	l.hits[key] = append(h, now)
	return true, 0
}
