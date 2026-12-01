package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 41: POST /v1/sessions/{id}/fork pela API real (token mestre; Codex, sem conversa e token de escopo recusados).
func TestForkPelaAPI(t *testing.T) {
	tem := map[string]bool{}
	o := setupOrqComTranscript(t, "cat", 0, func(x store.Session) string {
		if tem[x.AgentSessionID] {
			return filepath.Join("/conv", x.AgentSessionID+".jsonl")
		}
		return ""
	})
	mae := o.mk("pessoal", true, "")
	fil := o.mk("pessoal", false, mae)

	// sem conversa gravada: 400 em português
	code, raw := o.do(tok, "POST", "/v1/sessions/"+fil+"/fork", "")
	if code != 400 || !strings.Contains(string(raw), "conversa") {
		t.Fatalf("fork sem conversa = %d %s, quer 400", code, raw)
	}

	tem[fil] = true
	code, raw = o.do(tok, "POST", "/v1/sessions/"+fil+"/fork", `{"title":"Plano B"}`)
	if code != 201 {
		t.Fatalf("fork = %d %s", code, raw)
	}
	var f api.Session
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.ID == fil || f.Title != "Plano B" || f.ForkedFrom == nil || *f.ForkedFrom != fil || f.ParentID == nil || *f.ParentID != mae {
		t.Fatalf("fork = %+v, quer sessão nova, filha de %s, forked_from %s", f, mae, fil)
	}
	if o.session(fil).Status == api.StatusEncerrada {
		t.Fatal("a origem foi encerrada pelo fork")
	}

	// o token de escopo da orquestradora não alcança o fork (nem da própria executora)
	if code, _ := o.do(o.sc.Issue(mae), "POST", "/v1/sessions/"+fil+"/fork", ""); code != 403 {
		t.Fatalf("fork com token de escopo = %d, quer 403", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/nao-existe/fork", ""); code != 404 {
		t.Fatalf("fork de inexistente = %d, quer 404", code)
	}
	if code, _ := o.do(tok, "POST", "/v1/sessions/"+fil+"/fork", `{"campo_que_nao_existe":1}`); code != 400 {
		t.Fatalf("corpo com campo desconhecido = %d, quer 400", code)
	}

	// Codex: 400 com a razão
	cb, _ := json.Marshal(api.CreateSessionRequest{Title: "cx", Area: "pessoal", Agent: "codex", Model: "m", Effort: "low", Account: "principal", Folder: o.dir})
	code, raw = o.do(tok, "POST", "/v1/sessions", string(cb))
	if code != 201 {
		t.Fatalf("criar codex = %d %s", code, raw)
	}
	var cx api.Session
	_ = json.Unmarshal(raw, &cx)
	if code, raw := o.do(tok, "POST", "/v1/sessions/"+cx.ID+"/fork", ""); code != 400 || !strings.Contains(string(raw), "Codex") {
		t.Fatalf("fork de Codex = %d %s, quer 400", code, raw)
	}
}
