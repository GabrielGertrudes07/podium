package orchestrator

import (
	"strings"
	"testing"
	"time"
)

func TestScopesTokenExpiraEDesliza(t *testing.T) {
	agora := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	s := NewScopes(time.Hour)
	s.now = func() time.Time { return agora }
	tk := s.Issue("m1")
	if !strings.HasPrefix(tk, TokenPrefix) || len(tk) != len(TokenPrefix)+64 {
		t.Fatalf("formato do token = %q", tk)
	}
	agora = agora.Add(50 * time.Minute)
	if id, ok := s.Lookup(tk); !ok || id != "m1" { // usar renova o prazo
		t.Fatalf("token no prazo = %q %v", id, ok)
	}
	agora = agora.Add(50 * time.Minute) // 100 min desde a emissão, 50 desde o último uso
	if _, ok := s.Lookup(tk); !ok {
		t.Fatal("o prazo deslizante não renovou")
	}
	agora = agora.Add(61 * time.Minute)
	if _, ok := s.Lookup(tk); ok {
		t.Fatal("token vencido ainda vale")
	}
}

func TestScopesEmitirDeNovoSubstituiEOutrosNaoSeAfetam(t *testing.T) {
	s := NewScopes(0)
	a1 := s.Issue("a")
	b := s.Issue("b")
	a2 := s.Issue("a")
	if _, ok := s.Lookup(a1); ok {
		t.Error("o token antigo da mesma sessão continua valendo")
	}
	if id, ok := s.Lookup(a2); !ok || id != "a" {
		t.Errorf("token novo = %q %v", id, ok)
	}
	s.Revoke("a")
	if _, ok := s.Lookup(a2); ok {
		t.Error("revogar não valeu")
	}
	if id, ok := s.Lookup(b); !ok || id != "b" {
		t.Error("revogar a sessão a afetou a b")
	}
	s.Revoke("nao-existe") // não pode quebrar
	if _, ok := s.Lookup(""); ok {
		t.Error("token vazio valeu")
	}
	if _, ok := s.Lookup("pst_"); ok {
		t.Error("prefixo sozinho valeu")
	}
}
