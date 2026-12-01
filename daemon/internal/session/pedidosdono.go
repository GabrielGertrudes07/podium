package session

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 94, item D: a caixa de pedidos do dono. O pedido fica no banco ligado ao ESFORÇO (que muda de orquestradora na rotação); a
// linha [Podium] só o carrega quando a mãe vigente está viva e parada no prompt (o mesmo caminho dos demais avisos), e só então ele
// vira "entregue". O banco é a fila: o item de aviso é só o gatilho: a linha que o carrega sai quando ele está na fila (AvisarPedidoDono, e RestoreOnStart na subida,
// que refaz o gatilho de toda mãe com pedido pendente). Outros avisos NÃO levam os pedidos junto.

// chavePedidosDono é a chave do item de aviso da caixa (uma por mãe; não é id de filha).
const chavePedidosDono = "pedidos-do-dono"

const maxPedidosNaLinha = 3

// AvisarPedidoDono arma o gatilho: há pedido do dono pendente para a orquestradora mae entregar na próxima linha [Podium]. Sem mãe viva
// não faz nada (o pedido segue na caixa e vai quando houver uma mãe para o esforço).
func (m *Manager) AvisarPedidoDono(ctx context.Context, mae string) {
	row, err := m.st.GetSession(ctx, mae)
	if err != nil || row.EndedAt != nil || !row.Orchestrator {
		return
	}
	if ps, err := m.st.PedidosPendentesDaMae(ctx, mae); err != nil || len(ps) == 0 {
		return
	}
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.parado {
		return
	}
	f := a.maes[mae]
	if f == nil {
		f = &filaMae{itens: map[string]itemAviso{}, ultimo: map[string]time.Time{}}
		a.maes[mae] = f
	}
	f.itens[chavePedidosDono] = itemAviso{ID: 1<<62 + time.Now().UnixNano()%1000, FilhaID: chavePedidosDono, Estado: avPedido}
	m.armarLote(mae, f, false)
	m.salvarLote(mae, f) // plano 54: o gatilho sobrevive a um reinício (o banco dos pedidos também o refaz na subida: RestoreOnStart)
}

// materializarPedidos troca o item-gatilho da caixa pelo texto atual dos pedidos pendentes (e devolve os ids que a linha vai carregar).
// Sem pedido pendente (já entregue por outra linha) o item some da lista.
func (m *Manager) materializarPedidos(ctx context.Context, mae string, lista []itemAviso) ([]itemAviso, []int64) {
	var out []itemAviso
	var ids []int64
	for _, it := range lista {
		if it.FilhaID != chavePedidosDono {
			out = append(out, it)
			continue
		}
		ps, err := m.st.PedidosPendentesDaMae(ctx, mae)
		if err != nil || len(ps) == 0 {
			continue
		}
		var textos []string
		for i, p := range ps {
			if i == maxPedidosNaLinha {
				break
			}
			ids = append(ids, p.ID)
			textos = append(textos, fmt.Sprintf("%q", clipRunas(saneiaTexto(p.Texto), 280)))
		}
		t := fmt.Sprintf("o dono deixou %d pedido(s) para você enquanto você estava parada: %s", len(ps), strings.Join(textos, "; "))
		if len(ps) > maxPedidosNaLinha {
			t += fmt.Sprintf("; mais %d ficam na caixa (estado_esforco)", len(ps)-maxPedidosNaLinha)
		} else {
			t += " (íntegra em estado_esforco)"
		}
		it.Texto = t
		out = append(out, it)
	}
	return out, ids
}

// pedidosEntregues marca os pedidos como entregues à mãe (só um chamador vence cada pedido).
func (m *Manager) pedidosEntregues(mae string, ids []int64) {
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := m.st.EntregarPedidos(ctx, ids, mae, store.Now()); err != nil {
		log.Printf("podiumd: não marquei %d pedido(s) do dono como entregues à mãe %s: %v", len(ids), mae, err)
	}
}
