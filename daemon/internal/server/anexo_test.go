package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/anexo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

var pngMin = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

// servidor com a rota de anexos ligada, sobre a mesma sessão de teste.
func comAnexos(t *testing.T) (*env, string, func(path string, corpo []byte, token string) (int, []byte)) {
	t.Helper()
	e := setup(t, "cat")
	dir := filepath.Join(t.TempDir(), "anexos")
	ts := httptest.NewServer(New(e.m, Options{Token: tok, AnexosDir: dir}).Handler())
	t.Cleanup(ts.Close)
	post := func(path string, corpo []byte, token string) (int, []byte) {
		r, _ := http.NewRequest("POST", ts.URL+path, bytes.NewReader(corpo))
		r.Header.Set("Content-Type", "application/octet-stream")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	return e, dir, post
}

func TestAnexoPelaAPI(t *testing.T) {
	e, dir, post := comAnexos(t)
	s := e.create()
	code, b := post("/v1/sessions/"+s.ID+"/anexos?name=Screenshot%202026-11-29%20at%2000.27.03.png", pngMin, tok)
	if code != 201 {
		t.Fatalf("%d %s", code, b)
	}
	var r api.AnexoSalvo
	_ = json.Unmarshal(b, &r)
	if filepath.Dir(r.Path) != filepath.Join(dir, s.ID) || r.Type != "image/png" || r.Bytes != int64(len(pngMin)) || strings.ContainsAny(r.Name, "  ") {
		t.Fatalf("resposta: %+v", r)
	}
	if got, _ := os.ReadFile(r.Path); !bytes.Equal(got, pngMin) {
		t.Errorf("cópia diferente do original")
	}
}

func TestAnexoErros(t *testing.T) {
	e, dir, post := comAnexos(t)
	s := e.create()
	base := "/v1/sessions/" + s.ID + "/anexos?name=a.png"
	if code, _ := post(base, pngMin, ""); code != 401 {
		t.Errorf("sem token = %d", code)
	}
	if code, b := post("/v1/sessions/nao-existe/anexos?name=a.png", pngMin, tok); code != 404 || errCode(b) != api.CodeNotFound {
		t.Errorf("sessão inexistente = %d %s", code, b)
	}
	if code, b := post(base, nil, tok); code != 400 {
		t.Errorf("vazio = %d %s", code, b)
	}
	grande := append(append([]byte{}, pngMin...), make([]byte, anexo.MaxBytes)...)
	if code, b := post(base, grande, tok); code != 413 || errCode(b) != api.CodeTooLarge {
		t.Errorf("grande = %d %s", code, b)
	}
	// nada dos envios recusados ficou no disco
	if es, _ := os.ReadDir(filepath.Join(dir, s.ID)); len(es) != 0 {
		t.Errorf("sobrou arquivo de envio recusado: %v", es)
	}
	// sessão encerrada: 409
	if code, _, b := e.do("DELETE", "/v1/sessions/"+s.ID, ""); code != 204 {
		t.Fatalf("encerrar = %d %s", code, b)
	}
	if code, b := post(base, pngMin, tok); code != 409 || errCode(b) != api.CodeSessionEnded {
		t.Errorf("sessão encerrada = %d %s", code, b)
	}
}

// Plano 25: qualquer tipo é aceito; o que não é imagem nem PDF vai para <pasta da sessão>/.podium/anexos.
func TestAnexoQualquerTipoVaiParaPastaDaSessao(t *testing.T) {
	e, dir, post := comAnexos(t)
	s := e.create()
	code, b := post("/v1/sessions/"+s.ID+"/anexos?name=dados%20de%20maio.csv", []byte("a,b\n1,2\n"), tok)
	if code != 201 {
		t.Fatalf("%d %s", code, b)
	}
	var r api.AnexoSalvo
	_ = json.Unmarshal(b, &r)
	if want := filepath.Join(s.Folder, ".podium", "anexos"); filepath.Dir(r.Path) != want || !strings.HasSuffix(r.Name, "-dados-de-maio.csv") {
		t.Fatalf("resposta: %+v (esperava em %s)", r, want)
	}
	if got, _ := os.ReadFile(r.Path); string(got) != "a,b\n1,2\n" {
		t.Errorf("cópia diferente: %q", got)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, s.ID)); len(es) != 0 {
		t.Errorf("foi também para o data-dir: %v", es)
	}
}

func TestAnexoSemDiretorioResponde501(t *testing.T) {
	e := setup(t, "cat")
	s := e.create()
	if code, _, _ := e.do("POST", "/v1/sessions/"+s.ID+"/anexos?name=a.png", string(pngMin)); code != 501 {
		t.Errorf("= %d", code)
	}
}
