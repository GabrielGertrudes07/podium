package server

import (
	"encoding/json"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/status"
)

// Plano 10: a orquestradora move a executora PARADA dela de conta (mover_conta). Só as dela, nunca a si mesma, e nunca
// interrompendo o turno de ninguém.
func TestMoverContaDaExecutoraPeloTokenDaMae(t *testing.T) {
	o := setupOrq(t, "cat", 0)
	a, b := o.mk("pessoal", true, ""), o.mk("pessoal", true, "")
	parada, ativa, alheia := o.mk("pessoal", false, a), o.mk("pessoal", false, a), o.mk("pessoal", false, b)
	tokA := o.sc.Issue(a)
	for _, id := range []string{parada, ativa, alheia} {
		id := id
		o.eventually("executora parada", func() bool { return o.session(id).Status == api.StatusParada })
	}
	o.setStatus(ativa, status.UserPrompt)
	mv := `{"account":"secundaria","interrupt":true}` // o interrupt do corpo é ignorado para o token de escopo

	if code, _ := o.do(tokA, "POST", "/v1/sessions/"+alheia+"/move", mv); code != 404 {
		t.Errorf("mover a executora de outra mãe = %d, quer 404", code)
	}
	if code, _ := o.do(tokA, "POST", "/v1/sessions/"+a+"/move", mv); code != 404 {
		t.Errorf("a mãe mover a si mesma por aqui = %d, quer 404", code)
	}
	if code, _ := o.do(tokA, "POST", "/v1/sessions/"+ativa+"/move", mv); code != 409 {
		t.Errorf("mover executora que trabalha = %d, quer 409 (nunca interrompe)", code)
	}
	if s := o.session(ativa); s.Status != api.StatusAtiva || s.Account != "principal" || s.MovingTo != "" {
		t.Errorf("a executora que trabalha foi mexida: %+v", s)
	}
	code, raw := o.do(tokA, "POST", "/v1/sessions/"+parada+"/move", mv)
	var s api.Session
	_ = json.Unmarshal(raw, &s)
	if code != 202 || s.MovingTo != "secundaria" {
		t.Fatalf("mover executora parada = %d %s, quer 202 movendo para secundaria", code, raw)
	}
	o.eventually("a executora chegar na conta secundaria", func() bool {
		x := o.session(parada)
		return x.MovingTo == "" && x.Account == "secundaria" && x.EndedAt == nil
	})
}
