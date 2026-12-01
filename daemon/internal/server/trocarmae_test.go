package server

import (
	"encoding/json"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 91.4: POST /v1/sessions/{id}/parent pela API real.
func TestTrocarMaePelaAPI(t *testing.T) {
	o := setupOrq(t, "cat", 0)
	a, b := o.mk("pessoal", true, ""), o.mk("pessoal", true, "")
	f := o.mk("pessoal", false, a)
	tokA, tokB := o.sc.Issue(a), o.sc.Issue(b)

	// token de escopo (até o da própria mãe) não troca nada
	for _, tk := range []string{tokA, tokB} {
		if code, _ := o.do(tk, "POST", "/v1/sessions/"+f+"/parent", `{"parent_id":"`+b+`"}`); code != 403 {
			t.Fatalf("troca com token de escopo = %d, quer 403", code)
		}
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+f+"/parent", `{"parent_id":"`+f+`"}`); code != 400 {
		t.Fatalf("destino = a própria executora = %d, quer 400", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+f+"/parent", `{"parent_id":"`+o.mk("pessoal", false, a)+`"}`); code != 400 {
		t.Fatalf("destino que não é orquestradora = %d, quer 400", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/nao-existe/parent", `{"parent_id":"`+b+`"}`); code != 404 {
		t.Fatalf("executora inexistente = %d, quer 404", code)
	}
	if code, _ := o.do(tokA, "GET", "/v1/sessions/"+f, ""); code != 200 {
		t.Fatalf("a mãe lê a filha antes da troca = %d", code)
	}

	code, raw := o.do(tok, "POST", "/v1/sessions/"+f+"/parent", `{"parent_id":"`+b+`"}`)
	var s api.Session
	_ = json.Unmarshal(raw, &s)
	if code != 200 || s.ParentID == nil || *s.ParentID != b {
		t.Fatalf("troca = %d %s", code, raw)
	}
	if code, _ := o.do(tokA, "GET", "/v1/sessions/"+f, ""); code != 404 {
		t.Fatalf("a antiga lê a executora depois da troca = %d, quer 404", code)
	}
	if code, _ := o.do(tokB, "GET", "/v1/sessions/"+f, ""); code != 200 {
		t.Fatalf("a nova mãe lê a executora = %d, quer 200", code)
	}

	// encerrada = 409; 9ª = 409 (limite padrão 8)
	if code, _ := o.do(tok, "DELETE", "/v1/sessions/"+f, ""); code != 204 {
		t.Fatalf("encerrar = %d", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+f+"/parent", `{"parent_id":"`+a+`"}`); code != 409 {
		t.Fatalf("executora encerrada = %d, quer 409", code)
	}
}
