package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 259: a executora criada pela mãe (token de escopo) nasce na conta da mãe, salvo se ela está no limite; o evento "created"
// diz qual conta foi escolhida e por quê.
func TestContaDaExecutoraNaCriacao(t *testing.T) {
	livre := func(_ context.Context, provider, exclude string) (string, string, bool) {
		if provider == api.ProviderAnthropic && exclude != "reserva" {
			return "reserva", "Reserva", true
		}
		return "", "", false
	}
	conta := func(id string, uso float64, quota string) api.Account {
		return api.Account{ID: id, Name: "Conta " + id, Provider: api.ProviderAnthropic, Quota: quota, Window5h: api.QuotaWindow{UsedPct: uso}}
	}
	casos := []struct {
		nome   string
		contas []api.Account
		livre  session.ContaLivre
		quer   string
		motivo string
	}{
		{"mãe com folga", []api.Account{conta("principal", 20, api.QuotaOK), conta("reserva", 5, api.QuotaOK)}, livre, "principal", "com folga"},
		{"mãe cheia e há conta livre", []api.Account{conta("principal", 97, api.QuotaOK), conta("reserva", 5, api.QuotaOK)}, livre, "reserva", "mais livre"},
		{"mãe cheia e nenhuma livre", []api.Account{conta("principal", 97, api.QuotaOK)}, func(context.Context, string, string) (string, string, bool) { return "", "", false }, "principal", "nenhuma outra"},
		{"cota da mãe indisponível", []api.Account{conta("principal", 0, api.QuotaDegradada), conta("reserva", 5, api.QuotaOK)}, livre, "principal", "indisponível"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			dir := t.TempDir()
			st, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Migrate(context.Background()); err != nil {
				t.Fatal(err)
			}
			sc := orchestrator.NewScopes(0)
			m := session.New(st, session.Options{Launcher: shLauncher{"cat"}, PendingAfter: 200 * time.Millisecond,
				EnterDelay: 10 * time.Millisecond, StopGrace: time.Second, OnRevoke: sc.Revoke,
				CheckAccount: func(string, string) error { return nil }})
			contas := c.contas
			h := New(m, Options{Token: tok, Contas: func(context.Context) []api.Account { return contas }, ContaLivre: c.livre,
				Auth: func(next http.Handler) http.Handler { return orchestrator.Guard(tok, sc, m, next) }}).Handler()
			ts := httptest.NewServer(h)
			t.Cleanup(func() { ts.Close(); m.Shutdown(); st.Close() })
			o := &orq{t: t, ts: ts, m: m, sc: sc, dir: dir, logs: &syncBuf{}}

			mae := o.mk("pessoal", true, "")
			tokMae := o.sc.Issue(mae)
			// o corpo pede outra conta de propósito: o servidor ignora e usa a da mãe (ou a escolhida)
			corpo := strings.Replace(o.body("pessoal", o.dir, false, ""), `"principal"`, `"qualquer"`, 1)
			code, raw := o.do(tokMae, "POST", "/v1/sessions", corpo, "Idempotency-Key", "k1")
			var s api.Session
			if code != 201 || json.Unmarshal(raw, &s) != nil {
				t.Fatalf("criar executora = %d %s", code, raw)
			}
			if s.Account != c.quer {
				t.Fatalf("conta da executora = %q, quer %q", s.Account, c.quer)
			}
			evs, err := st.Events(context.Background(), s.ID)
			if err != nil {
				t.Fatal(err)
			}
			var achou bool
			for _, e := range evs {
				if e.Type != "created" {
					continue
				}
				var d map[string]any
				_ = json.Unmarshal([]byte(e.Data), &d)
				achou = d["account"] == c.quer && strings.Contains(d["account_reason"].(string), c.motivo)
				if !achou {
					t.Errorf("evento created = %s, quer account=%s e motivo com %q", e.Data, c.quer, c.motivo)
				}
			}
			if !achou {
				t.Fatal("sem evento created com a conta e o porquê")
			}
			// Defeito nomeado: repetir a Idempotency-Key com a cota mudada dava 409 (a conta escolhida entrava no hash do corpo).
			contas = []api.Account{conta("principal", 20, api.QuotaOK), conta("reserva", 99, api.QuotaOK)}
			code, raw = o.do(tokMae, "POST", "/v1/sessions", corpo, "Idempotency-Key", "k1")
			var rep api.Session
			if code != 200 || json.Unmarshal(raw, &rep) != nil || rep.ID != s.ID {
				t.Fatalf("repetir a mesma Idempotency-Key = %d %s, quer 200 com a mesma sessão", code, raw)
			}
		})
	}
}
