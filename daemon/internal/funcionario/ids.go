package funcionario

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// gerador de UUIDv7 (48 bits de milissegundos + contador monotônico de 12 bits + aleatório): os ids ordenam por criação,
// mesmo dentro do mesmo milissegundo ou com relógio falso parado.
type gerador struct {
	mu      sync.Mutex
	ultimo  int64
	contado uint16
}

func (g *gerador) novo(agora time.Time) string {
	g.mu.Lock()
	ms := agora.UnixMilli()
	if ms <= g.ultimo {
		ms = g.ultimo
		g.contado++
		if g.contado > 0xfff { // estouro do contador: avança 1 ms
			ms++
			g.contado = 0
		}
	} else {
		g.contado = 0
	}
	g.ultimo = ms
	c := g.contado
	g.mu.Unlock()

	var b [16]byte
	b[0], b[1], b[2], b[3], b[4], b[5] = byte(ms>>40), byte(ms>>32), byte(ms>>24), byte(ms>>16), byte(ms>>8), byte(ms)
	_, _ = rand.Read(b[8:])
	b[6] = 0x70 | byte(c>>8)
	b[7] = byte(c)
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
