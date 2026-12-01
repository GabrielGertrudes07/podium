package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 58: a rota que a ferramenta tornar_orquestradora usa e o que o token de escopo alcança nela.

func TestOrchestrateSoOTokenDaPropriaSessao(t *testing.T) {
	o, _ := setupVirar(t, time.Minute)
	avulsa := o.mk("pessoal", false, "")
	outra := o.mk("pessoal", false, "")
	tokAvulsa := o.sc.Issue(avulsa)
	tokOutra := o.sc.Issue(outra)
	corpo := `{"motivo":"2 frentes independentes","titulo":"Frentes A e B"}`

	t.Run("token mestre é recusado (usa /orchestrator)", func(t *testing.T) {
		if code, b := o.do(tok, "POST", "/v1/sessions/"+avulsa+"/orchestrate", corpo); code != http.StatusForbidden {
			t.Fatalf("mestre = %d %s, queria 403", code, b)
		}
	})
	t.Run("token de outra sessão é recusado", func(t *testing.T) {
		if code, b := o.do(tokOutra, "POST", "/v1/sessions/"+avulsa+"/orchestrate", corpo); code != http.StatusForbidden {
			t.Fatalf("alheio = %d %s, queria 403", code, b)
		}
		if x, _ := o.m.Get(t.Context(), avulsa); x.Orchestrator {
			t.Fatal("virou orquestradora por token alheio")
		}
	})
	t.Run("token de executora (limitado) é recusado", func(t *testing.T) {
		mae := o.mk("pessoal", true, "")
		f := o.mk("pessoal", false, mae)
		if code, b := o.do(o.sc.IssueFilha(f), "POST", "/v1/sessions/"+f+"/orchestrate", corpo); code != http.StatusForbidden {
			t.Fatalf("executora = %d %s, queria 403", code, b)
		}
	})
	t.Run("a própria sessão PEDE ao dono (202) e ainda não vira", func(t *testing.T) {
		code, b := o.do(tokAvulsa, "POST", "/v1/sessions/"+avulsa+"/orchestrate", corpo)
		if code != http.StatusAccepted {
			t.Fatalf("próprio token = %d %s, queria 202", code, b)
		}
		var it api.QueueItem
		_ = json.Unmarshal(b, &it)
		if it.Kind != api.QueueVirarOrquestradora || it.Status != api.QueuePendente || it.SessionID != avulsa || it.Command != "2 frentes independentes" {
			t.Fatalf("item = %+v", it)
		}
		if x, _ := o.m.Get(t.Context(), avulsa); x.Orchestrator {
			t.Fatal("virou orquestradora sem o dono aprovar")
		}
	})
	t.Run("corpo inválido e campo desconhecido são 400", func(t *testing.T) {
		novo := o.mk("pessoal", false, "")
		tk := o.sc.Issue(novo)
		for _, c := range []string{`{"motivo":""}`, `{"motivo":"x","extra":1}`, `nao json`} {
			if code, _ := o.do(tk, "POST", "/v1/sessions/"+novo+"/orchestrate", c); code != http.StatusBadRequest {
				t.Errorf("%s = %d, queria 400", c, code)
			}
		}
	})
	t.Run("com a chave desligada: 409 e nada muda", func(t *testing.T) {
		novo := o.mk("pessoal", false, "")
		tk := o.sc.Issue(novo)
		if code, _ := o.do(tok, "PUT", "/v1/auto-orchestration", `{"modo":"desligada"}`); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
		code, b := o.do(tk, "POST", "/v1/sessions/"+novo+"/orchestrate", corpo)
		if code != http.StatusConflict || !strings.Contains(string(b), "desligada") {
			t.Fatalf("desligada = %d %s, queria 409 explicando", code, b)
		}
	})
}

func TestAutoOrchestrationRotasSoMestre(t *testing.T) {
	o := setupOrq(t, "cat", 8)
	if code, b := o.do(tok, "GET", "/v1/auto-orchestration", ""); code != http.StatusOK || !strings.Contains(string(b), `"modo":"ligada"`) {
		t.Fatalf("padrão = %d %s, queria ligada", code, b)
	}
	if code, _ := o.do(tok, "PUT", "/v1/auto-orchestration", `{"modo":"perguntar"}`); code != http.StatusOK {
		t.Fatalf("PUT perguntar = %d", code)
	}
	if code, b := o.do(tok, "GET", "/v1/auto-orchestration", ""); !strings.Contains(string(b), `"modo":"perguntar"`) {
		t.Fatalf("depois do PUT = %d %s", code, b)
	}
	if code, _ := o.do(tok, "PUT", "/v1/auto-orchestration", `{"modo":"nunca"}`); code != http.StatusBadRequest {
		t.Errorf("modo inválido = %d, queria 400", code)
	}
	// uma sessão não liga/desliga a própria permissão
	id := o.mk("pessoal", false, "")
	tk := o.sc.Issue(id)
	if code, _ := o.do(tk, "PUT", "/v1/auto-orchestration", `{"modo":"ligada"}`); code != http.StatusForbidden {
		t.Errorf("PUT com token de escopo = %d, queria 403", code)
	}
	if code, _ := o.do(tk, "GET", "/v1/auto-orchestration", ""); code != http.StatusForbidden {
		t.Errorf("GET com token de escopo = %d, queria 403", code)
	}
}
