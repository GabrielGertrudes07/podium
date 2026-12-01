package session

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

// Cronômetro por etapa de Manager.List (plano de otimização 01, frente 0). Desligado por padrão:
// PODIUM_LIST_TIMING=1 liga. Desligado, newListTimer devolve nil e cada método é só um teste de nil
// (sem relógio, sem alocação). O log traz só nomes de etapa e durações: nada de ids, caminhos ou conteúdo.

// listTimingLog é o destino do log; os testes trocam.
var listTimingLog = log.Printf

func listTimingFromEnv() bool {
	switch strings.ToLower(os.Getenv("PODIUM_LIST_TIMING")) {
	case "1", "true", "on", "sim":
		return true
	}
	return false
}

type listTimer struct {
	db       *sql.DB
	start    time.Time
	last     time.Time
	waitN0   int64
	wait0    time.Duration
	etapas   []string
	duracoes []time.Duration
}

func newListTimer(on bool, db *sql.DB) *listTimer {
	if !on {
		return nil
	}
	now := time.Now()
	t := &listTimer{db: db, start: now, last: now}
	if db != nil {
		s := db.Stats()
		t.waitN0, t.wait0 = s.WaitCount, s.WaitDuration
	}
	return t
}

// etapa fecha a etapa que acabou de terminar.
func (t *listTimer) etapa(nome string) {
	if t == nil {
		return
	}
	now := time.Now()
	t.etapas = append(t.etapas, nome)
	t.duracoes = append(t.duracoes, now.Sub(t.last))
	t.last = now
}

// fim registra uma linha com o total, cada etapa e a espera acumulada do pool do store durante a chamada
// (db.Stats: inclui esperas de outras goroutines no mesmo intervalo, então é um limite superior).
func (t *listTimer) fim() {
	if t == nil {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "podiumd: list_timing total=%s", time.Since(t.start).Round(10*time.Microsecond))
	for i, n := range t.etapas {
		fmt.Fprintf(&b, " %s=%s", n, t.duracoes[i].Round(10*time.Microsecond))
	}
	if t.db != nil {
		s := t.db.Stats()
		fmt.Fprintf(&b, " pool_espera=%s pool_esperas=%d", (s.WaitDuration - t.wait0).Round(10*time.Microsecond), s.WaitCount-t.waitN0)
	}
	listTimingLog("%s", b.String())
}
