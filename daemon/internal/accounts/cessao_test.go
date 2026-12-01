package accounts

import (
	"context"
	"strings"
	"testing"
)

func TestUsoAcimaContaPadraoComIDVazioBloqueia(t *testing.T) {
	f := newFetcher()
	f.pct["padrao"] = 90
	f.pct["outra"] = 10
	s, _ := newSvc(t, f, map[string]Entry{"outra": {Name: "Outra", Order: 0, ClaudeConfigDir: "/tmp/podium-outra"}, "padrao": {Name: "Padrão", Order: 1}})
	acima, motivo := s.UsoAcima(context.Background(), "", CessaoPct)
	if !acima || motivo == "" {
		t.Fatalf("conta padrão (id vazio) a 90%% = %v %q, quer bloqueado com motivo", acima, motivo)
	}
}

func TestUsoAcimaContaDesconhecidaFalhaFechado(t *testing.T) {
	s, _ := newSvc(t, newFetcher(), map[string]Entry{"a": {Name: "A"}})
	acima, motivo := s.UsoAcima(context.Background(), "nao-existe", CessaoPct)
	if !acima || !strings.Contains(motivo, "nao-existe") {
		t.Fatalf("conta desconhecida = %v %q, quer bloqueada com o id no motivo", acima, motivo)
	}
	// id vazio sem conta padrão cadastrada (todas com pasta própria): também desconhecida.
	s2, _ := newSvc(t, newFetcher(), map[string]Entry{"a": {Name: "A", ClaudeConfigDir: "/tmp/podium-a"}})
	if acima, _ := s2.UsoAcima(context.Background(), "", CessaoPct); !acima {
		t.Error("id vazio sem conta padrão cadastrada deveria bloquear")
	}
}

func TestUsoAcimaSemLeituraDeCotaNaoBloqueia(t *testing.T) {
	f := newFetcher()
	f.errs["a"] = context.DeadlineExceeded // cota degradada: sem dado, vale o teto em dólar
	s, _ := newSvc(t, f, map[string]Entry{"a": {Name: "A", ClaudeConfigDir: "/tmp/podium-a"}})
	if acima, motivo := s.UsoAcima(context.Background(), "a", CessaoPct); acima {
		t.Fatalf("cota degradada bloqueou: %q", motivo)
	}
}

func TestUsoAcimaAbaixoDoLimiteLibera(t *testing.T) {
	f := newFetcher()
	f.pct["a"] = 40
	s, _ := newSvc(t, f, map[string]Entry{"a": {Name: "A", ClaudeConfigDir: "/tmp/podium-a"}})
	if acima, _ := s.UsoAcima(context.Background(), "a", CessaoPct); acima {
		t.Error("40% bloqueou")
	}
}
