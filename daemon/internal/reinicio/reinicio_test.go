package reinicio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
)

func escrever(t *testing.T, p, conteudo string, mt time.Time) {
	t.Helper()
	if err := os.WriteFile(p, []byte(conteudo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func TestBinarioPendente(t *testing.T) {
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	casos := []struct {
		nome    string
		depois  func(p string) // o que acontece com o arquivo depois do início
		pendent bool
	}{
		{"igual", func(string) {}, false},
		{"só o mtime muda (touch, cópia idêntica)", func(p string) { escrever(t, p, "versao-1", base.Add(time.Hour)) }, false},
		{"conteúdo diferente, mesmo tamanho e mtime diferente", func(p string) { escrever(t, p, "versao-2", base.Add(time.Hour)) }, true},
		{"conteúdo diferente e tamanho diferente", func(p string) { escrever(t, p, "versao-10", base) }, true},
		{"arquivo sumiu (instalação no meio)", func(p string) { _ = os.Remove(p) }, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "podiumd")
			escrever(t, p, "versao-1", base)
			b, err := NovoBinario(p)
			if err != nil {
				t.Fatal(err)
			}
			if b.Pendente() {
				t.Fatal("recém-iniciado não pode estar pendente")
			}
			c.depois(p)
			if got := b.Pendente(); got != c.pendent {
				t.Fatalf("Pendente = %v, queria %v", got, c.pendent)
			}
		})
	}
}

func TestBinarioVoltaAoOriginalNaoFicaPendente(t *testing.T) {
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	p := filepath.Join(t.TempDir(), "podiumd")
	escrever(t, p, "versao-1", base)
	b, _ := NovoBinario(p)
	escrever(t, p, "versao-2", base.Add(time.Minute))
	if !b.Pendente() {
		t.Fatal("devia estar pendente")
	}
	escrever(t, p, "versao-1", base.Add(2*time.Minute))
	if b.Pendente() {
		t.Fatal("conteúdo igual ao carregado não é pendente")
	}
}

type binFalso struct{ v atomic.Bool }

func (b *binFalso) Pendente() bool { return b.v.Load() }

type motorFalso struct {
	pref       string
	decididos  []automacao.Pedido
	registrado []string
}

func (m *motorFalso) Pref(context.Context, string) (string, error) { return m.pref, nil }
func (m *motorFalso) Decidir(_ context.Context, p automacao.Pedido) (automacao.Decisao, error) {
	m.decididos = append(m.decididos, p)
	return automacao.Perguntar, nil
}
func (m *motorFalso) Registrar(_ context.Context, sessao, _, tipo, porque string) error {
	m.registrado = append(m.registrado, sessao+"|"+tipo+"|"+porque)
	return nil
}

type cena struct {
	bin   *binFalso
	motor *motorFalso
	st    Estado
	agora time.Time
	saiu  int
	v     *Vigia
}

func nova(pref string) *cena {
	c := &cena{bin: &binFalso{}, motor: &motorFalso{pref: pref}, agora: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
		st: Estado{Viva: "s1"}}
	c.bin.v.Store(true)
	c.v = &Vigia{Binario: c.bin, Motor: c.motor, Ocioso: 10 * time.Minute, Atraso: -1, Now: func() time.Time { return c.agora },
		Estado: func(context.Context) (Estado, error) { return c.st, nil }, Sair: func() { c.saiu++ }}
	return c
}

func (c *cena) passo(depois time.Duration) {
	c.agora = c.agora.Add(depois)
	c.v.Passo(context.Background())
}

func TestReinicioOcioso(t *testing.T) {
	t.Run("sempre: dispara só depois de N min ocioso e registra o motivo", func(t *testing.T) {
		c := nova(api.AutoSempre)
		c.passo(0)
		c.passo(9 * time.Minute)
		if c.saiu != 0 {
			t.Fatal("saiu antes dos 10 min")
		}
		c.passo(2 * time.Minute)
		if c.saiu != 1 {
			t.Fatalf("saídas = %d, queria 1", c.saiu)
		}
		if len(c.motor.registrado) != 1 || !strings.Contains(c.motor.registrado[0], "reiniciar_ocioso") || !strings.Contains(c.motor.registrado[0], "nenhuma sessão ativa") {
			t.Fatalf("motivo não registrado: %v", c.motor.registrado)
		}
	})
	t.Run("sessão ativa nunca dispara e zera a contagem", func(t *testing.T) {
		c := nova(api.AutoSempre)
		c.passo(0)
		c.passo(9 * time.Minute)
		c.st.Ativas = 1
		c.passo(5 * time.Minute) // zera
		c.st.Ativas = 0
		c.passo(time.Minute)
		c.passo(9 * time.Minute) // só 9 min desde que ficou ocioso de novo
		if c.saiu != 0 {
			t.Fatal("reiniciou sem completar N min de ociosidade depois da sessão ativa")
		}
		c.passo(2 * time.Minute)
		if c.saiu != 1 {
			t.Fatalf("saídas = %d, queria 1 após os N min", c.saiu)
		}
	})
	t.Run("precisa_voce também segura", func(t *testing.T) {
		c := nova(api.AutoSempre)
		c.st.PrecisaVoce = 1
		c.passo(0)
		c.passo(time.Hour)
		if c.saiu != 0 {
			t.Fatal("reiniciou com sessão esperando o dono")
		}
	})
	t.Run("turno que começa entre decidir e sair cancela a saída", func(t *testing.T) {
		c := nova(api.AutoSempre)
		c.v.Estado = func(context.Context) (Estado, error) {
			if c.saiu == 0 && len(c.motor.registrado) > 0 { // conferência feita depois do registro
				return Estado{Ativas: 1, Viva: "s1"}, nil
			}
			return c.st, nil
		}
		c.passo(0)
		c.passo(11 * time.Minute)
		if c.saiu != 0 {
			t.Fatal("saiu com turno em andamento")
		}
	})
	t.Run("desligado (nunca) não reinicia nem pergunta", func(t *testing.T) {
		c := nova(api.AutoNunca)
		c.passo(0)
		c.passo(time.Hour)
		if c.saiu != 0 || len(c.motor.decididos) != 0 {
			t.Fatalf("saiu=%d perguntas=%d", c.saiu, len(c.motor.decididos))
		}
	})
	t.Run("perguntar: cartão ao dono, sem reiniciar", func(t *testing.T) {
		c := nova(api.AutoPerguntar)
		c.passo(0)
		c.passo(11 * time.Minute)
		if c.saiu != 0 {
			t.Fatal("reiniciou sem o dono autorizar")
		}
		if len(c.motor.decididos) != 1 || c.motor.decididos[0].Tipo != api.AutoReiniciarOcioso || c.motor.decididos[0].Sessao != "s1" {
			t.Fatalf("pedido = %+v", c.motor.decididos)
		}
	})
	t.Run("perguntar sem sessão viva: não há onde mostrar o cartão", func(t *testing.T) {
		c := nova(api.AutoPerguntar)
		c.st.Viva = ""
		c.passo(0)
		c.passo(11 * time.Minute)
		if len(c.motor.decididos) != 0 || c.saiu != 0 {
			t.Fatal("não devia perguntar nem reiniciar")
		}
	})
	t.Run("sem binário novo nada acontece", func(t *testing.T) {
		c := nova(api.AutoSempre)
		c.bin.v.Store(false)
		c.passo(0)
		c.passo(time.Hour)
		if c.saiu != 0 {
			t.Fatal("reiniciou sem binário novo")
		}
	})
}

func TestAprovadoRespeitaTurno(t *testing.T) {
	c := nova(api.AutoPerguntar)
	c.st.Ativas = 2
	if err := c.v.Aprovado(context.Background(), automacao.Pedido{}); err == nil || c.saiu != 0 {
		t.Fatalf("aprovado com sessão ativa devia falhar sem sair (err=%v saiu=%d)", err, c.saiu)
	}
	c.st.Ativas = 0
	if err := c.v.Aprovado(context.Background(), automacao.Pedido{}); err != nil || c.saiu != 1 {
		t.Fatalf("aprovado ocioso devia sair (err=%v saiu=%d)", err, c.saiu)
	}
}

func TestRotas(t *testing.T) {
	c := nova(api.AutoSempre)
	mux := http.NewServeMux()
	RegisterRoutes(mux, c.v, "teste")
	chama := func(m, p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(m, p, nil))
		return w
	}
	c.bin.v.Store(false)
	if w := chama("GET", "/v1/status"); w.Code != 200 || !strings.Contains(w.Body.String(), `"restart_pending":false`) {
		t.Fatalf("status = %d %s", w.Code, w.Body)
	}
	if w := chama("POST", "/v1/daemon/restart"); w.Code != 409 || c.saiu != 0 {
		t.Fatalf("sem versão nova: %d (saiu=%d)", w.Code, c.saiu)
	}
	c.bin.v.Store(true)
	c.st.Ativas = 1
	if w := chama("GET", "/v1/status"); !strings.Contains(w.Body.String(), `"restart_pending":true`) || !strings.Contains(w.Body.String(), `"restart_blocked":true`) || !strings.Contains(w.Body.String(), `"idle_minutes":10`) {
		t.Fatalf("status = %s", w.Body)
	}
	if w := chama("POST", "/v1/daemon/restart"); w.Code != 409 || c.saiu != 0 {
		t.Fatalf("com sessão ativa: %d (saiu=%d)", w.Code, c.saiu)
	}
	c.st.Ativas = 0
	c.st.PrecisaVoce = 1 // o dono clicando assume o risco: só sessão ativa barra o manual
	if w := chama("POST", "/v1/daemon/restart"); w.Code != 202 || c.saiu != 1 {
		t.Fatalf("restart manual: %d (saiu=%d)", w.Code, c.saiu)
	}
}
