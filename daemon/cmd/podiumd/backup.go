package main

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 51: backup diário do mesa.db. O Mac dorme, então um ticker de 24 h deriva: a cada hora (e na subida) o vigia
// confere se a cópia mais nova tem mais de 24 h e, se tiver, roda store.BackupDiario.
const (
	intervaloBackup = time.Hour
	idadeBackup     = 24 * time.Hour
)

// copiadorDiario é o pedaço do *store.Store que o vigia usa (trocável nos testes).
type copiadorDiario interface {
	BackupDiario(ctx context.Context, manter int) (store.Resultado, error)
	ListaDiarios() ([]string, time.Time, error)
}

type vigiaBackup struct {
	st     copiadorDiario
	agora  func() time.Time
	manter int
	logf   func(format string, args ...any)

	mu     sync.Mutex
	estado api.BackupSaude
}

func novoVigiaBackup(st copiadorDiario) *vigiaBackup {
	return &vigiaBackup{st: st, agora: time.Now, manter: store.ManterDiarios, logf: log.Printf, estado: api.BackupSaude{Ok: true}}
}

// Saude é o campo `backup` de GET /v1/health.
func (v *vigiaBackup) Saude() api.BackupSaude {
	v.mu.Lock()
	defer v.mu.Unlock()
	e := v.estado
	if e.UltimoEm != nil {
		c := *e.UltimoEm
		e.UltimoEm = &c
	}
	return e
}

func (v *vigiaBackup) atualiza(f func(e *api.BackupSaude)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f(&v.estado)
}

// Tique roda o backup se a cópia mais nova tem mais de 24 h (ou não há nenhuma). Falha vai ao log e ao health.
func (v *vigiaBackup) Tique(ctx context.Context) {
	nomes, nova, err := v.st.ListaDiarios()
	if err != nil {
		v.registraErro("listar cópias do backup diário: " + err.Error())
		return
	}
	if !nova.IsZero() && v.agora().Sub(nova) < idadeBackup {
		v.atualiza(func(e *api.BackupSaude) {
			t := nova.UTC().Format(time.RFC3339)
			e.UltimoEm, e.Copias = &t, len(nomes)
		})
		return
	}
	r, err := v.st.BackupDiario(ctx, v.manter)
	if err != nil {
		v.registraErro(err.Error())
		return
	}
	v.atualiza(func(e *api.BackupSaude) {
		t := v.agora().UTC().Format(time.RFC3339)
		e.UltimoEm, e.Ok, e.Erro, e.Copias = &t, true, "", r.Copias
	})
	if r.Criada {
		v.logf("podiumd: backup diário %s (%d cópias, %d podadas, %s)", r.Caminho, r.Copias, len(r.Removidas), r.Duracao.Round(time.Millisecond))
	}
}

func (v *vigiaBackup) registraErro(msg string) {
	v.logf("podiumd: backup diário FALHOU: %s", msg)
	v.atualiza(func(e *api.BackupSaude) { e.Ok, e.Erro = false, msg })
}

// Rodar faz um tique agora e outro a cada hora até o contexto acabar.
func (v *vigiaBackup) Rodar(ctx context.Context, intervalo time.Duration) {
	v.Tique(ctx)
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			v.Tique(ctx)
		}
	}
}
