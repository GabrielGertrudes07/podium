package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
)

// Plano 259: as três preferências de "Trocar de conta quando a cota acaba", com o motor de automações DE VERDADE lendo a chave da meta
// (automacao:trocar_conta) e não um fake que devolve a decisão pronta.
//
//	sempre   → move para a conta livre e manda "continue"
//	perguntar → um cartão para o dono; não move
//	nunca    → não move e não pergunta (só fica parada por cota)
func TestCotaPreferenciaTrocarContaSempreNuncaPerguntar(t *testing.T) {
	casos := []struct {
		nome    string
		pref    string // "" = sem nada gravado (padrão)
		moveu   bool
		cartoes int
	}{
		{"sempre", api.AutoSempre, true, 0},
		{"perguntar", api.AutoPerguntar, false, 1},
		{"sem_nada_gravado", "", false, 1},
		{"nunca", api.AutoNunca, false, 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) { // em série: cada caso sobe um terminal de verdade
			m, dir := mgrCota(t, &autoFake{dec: automacao.Perguntar}, contaLivre("secundaria", true, nil))
			fila := &filaContada{}
			motor := automacao.New(automacao.Options{Prefs: m.st, Evento: m.st.AddEvent})
			motor.SetFila(fila)
			m.LigarAutomacao(motor, nil)
			if c.pref != "" {
				if err := m.st.SetMeta(context.Background(), "automacao:trocar_conta", c.pref); err != nil {
					t.Fatal(err)
				}
			}
			mae := parada(t, m, dir)
			if _, err := m.SetOrchestrator(context.Background(), mae, true); err != nil {
				t.Fatal(err)
			}
			f := novaFilha(t, m, dir, mae)
			limiteDaConta(t, m, f.ID)
			if c.moveu {
				esperaNaConta(t, m, "secundaria", f.ID)
			} else {
				time.Sleep(400 * time.Millisecond)
				if got := contaDe(m, f.ID); got == "secundaria" {
					t.Fatalf("preferência %q mas a sessão trocou de conta", c.pref)
				}
			}
			if got := fila.n(); got != c.cartoes {
				t.Errorf("cartões ao dono = %d, quer %d", got, c.cartoes)
			}
			if got := len(eventosDoTipo(t, m.st, f.ID, EventoTrocaCota)); (got == 1) != c.moveu {
				t.Errorf("eventos troca_cota = %d, moveu esperado = %v", got, c.moveu)
			}
		})
	}
}

// filaContada é a fila do dono que só conta os pedidos (o cartão em si é do pacote queue).
type filaContada struct {
	mu    sync.Mutex
	itens int
}

func (f *filaContada) Enqueue(_ context.Context, sessionID string, r queue.Request) (api.QueueItem, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.itens++
	return api.QueueItem{ID: "item", SessionID: sessionID}, true, nil
}

func (f *filaContada) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.itens
}
