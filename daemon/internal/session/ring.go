package session

import "sync"

// Ring guarda os últimos N bytes da saída do terminal (scrollback para quem conecta depois).
type Ring struct {
	mu   sync.Mutex
	buf  []byte
	size int
}

// NewRing cria um buffer circular de size bytes (size < 1 vira 1).
func NewRing(size int) *Ring {
	if size < 1 {
		size = 1
	}
	return &Ring{size: size}
}

// Write acrescenta p, descartando o mais antigo quando passa do limite.
func (r *Ring) Write(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) >= r.size {
		r.buf = append(r.buf[:0], p[len(p)-r.size:]...)
		return
	}
	r.buf = append(r.buf, p...)
	if over := len(r.buf) - r.size; over > 0 {
		r.buf = append(r.buf[:0], r.buf[over:]...)
	}
}

// Snapshot devolve uma cópia do conteúdo atual.
func (r *Ring) Snapshot() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.buf...)
}
