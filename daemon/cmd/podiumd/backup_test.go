package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
	"github.com/GabrielGertrudes07/podium/daemon/internal/versao"
)

type copiadorFalso struct {
	nomes   []string
	nova    time.Time
	chamou  int
	erro    error
	listaEr error
}

func (c *copiadorFalso) BackupDiario(_ context.Context, manter int) (store.Resultado, error) {
	c.chamou++
	if c.erro != nil {
		return store.Resultado{}, c.erro
	}
	c.nova = time.Time{} // o relógio do teste decide; o vigia usa agora() como ultimo_em
	return store.Resultado{Caminho: "/x/mesa-diario-20261201.db", Criada: true, Copias: 3}, nil
}

func (c *copiadorFalso) ListaDiarios() ([]string, time.Time, error) {
	return c.nomes, c.nova, c.listaEr
}

func novoTeste(c *copiadorFalso, agora time.Time) (*vigiaBackup, *[]string) {
	var logs []string
	v := novoVigiaBackup(c)
	v.agora = func() time.Time { return agora }
	v.logf = func(f string, a ...any) { logs = append(logs, f) }
	return v, &logs
}

func TestVigiaBackupRodaSoQuandoACopiaTemMaisDe24h(t *testing.T) {
	agora := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	casos := []struct {
		nome   string
		nova   time.Time
		chamar int
	}{
		{"sem nenhuma cópia", time.Time{}, 1},
		{"cópia de 23h59 atrás", agora.Add(-24*time.Hour + time.Minute), 0},
		{"cópia de exatas 24h atrás", agora.Add(-24 * time.Hour), 1},
		{"cópia de 3 dias atrás (Mac dormiu)", agora.Add(-72 * time.Hour), 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := &copiadorFalso{nova: c.nova}
			if !c.nova.IsZero() {
				f.nomes = []string{"mesa-diario-20261130.db"}
			}
			v, _ := novoTeste(f, agora)
			v.Tique(context.Background())
			if f.chamou != c.chamar {
				t.Fatalf("BackupDiario chamado %d vezes, quero %d", f.chamou, c.chamar)
			}
			s := v.Saude()
			if !s.Ok || s.UltimoEm == nil || s.Erro != "" {
				t.Fatalf("saúde: %+v", s)
			}
		})
	}
}

func TestVigiaBackupFalhaVaiParaOHealthEOLog(t *testing.T) {
	f := &copiadorFalso{erro: errors.New("sem espaço para o backup diário: 100 MB livres, preciso de 180 MB")}
	v, logs := novoTeste(f, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	v.Tique(context.Background())
	s := v.Saude()
	if s.Ok || !strings.Contains(s.Erro, "sem espaço para o backup diário") || s.UltimoEm != nil {
		t.Fatalf("saúde: %+v", s)
	}
	if len(*logs) != 1 || !strings.Contains((*logs)[0], "FALHOU") {
		t.Fatalf("log: %v", *logs)
	}
	// Na hora seguinte tenta de novo e, dando certo, o erro some.
	f.erro = nil
	v.Tique(context.Background())
	if s := v.Saude(); !s.Ok || s.Erro != "" || s.Copias != 3 || s.UltimoEm == nil {
		t.Fatalf("depois de recuperar: %+v", s)
	}
}

func TestMontarSaudeTrazOBackup(t *testing.T) {
	bk := api.BackupSaude{Ok: false, Erro: "x", Copias: 2}
	m := versao.NovoMonitorDe(filepath.Join(t.TempDir(), "podiumd"))
	if s := montarSaude(hook.Saude{OK: true}, m, time.Now(), nil, bk); s.Backup != bk {
		t.Fatalf("backup = %+v", s.Backup)
	}
}
