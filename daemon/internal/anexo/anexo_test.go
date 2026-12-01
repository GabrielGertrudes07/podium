package anexo

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Bytes mínimos que o detector reconhece (conteúdo decide o tipo, não o nome nem o Content-Type).
var (
	png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	jpg = append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF"), make([]byte, 32)...)
	pdf = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n")
)

func novo(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "anexos")
	return &Store{Dir: dir, Now: func() time.Time { return time.Date(2026, 11, 29, 3, 40, 12, 0, time.UTC) }}, dir
}

const sid = "019ad8a0-1111-7222-8333-444455556666"

func TestSalvaBytesNaPastaEstavelDaSessao(t *testing.T) {
	s, dir := novo(t)
	r, err := s.Save(sid, "Screenshot 2026-11-29 at 00.27.03.png", bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(r.Path) != filepath.Join(dir, sid) {
		t.Errorf("fora da pasta da sessão: %s", r.Path)
	}
	got, _ := os.ReadFile(r.Path)
	if !bytes.Equal(got, png) || r.Bytes != int64(len(png)) || r.Tipo != "image/png" {
		t.Errorf("conteúdo/metadados: %+v", r)
	}
	// permissões: pasta 700, arquivo 600
	for p, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, sid): 0o700, r.Path: 0o600} {
		st, err := os.Stat(p)
		if err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v (queria %o)", p, st, err, want)
		}
	}
}

func TestNomeSaneado(t *testing.T) {
	s, _ := novo(t)
	casos := []struct{ entrada, contem string }{
		{"Captura de Tela 2026.png", "Captura-de-Tela-2026.png"},
		{"Screenshot 2026-11-29 at 00.27.03.png", "Screenshot-2026-11-29-at-00.27.03.png"}, // NNBSP (U+202F) antes de "at"/AM
		{"relatório ação.png", "relatório-ação.png"},
		{`it's "x"(1)&b;$HOME.png`, "it-s-x-1-b-HOME.png"},
		{"../../etc/passwd.png", "passwd.png"},
		{`..\..\win.png`, "win.png"},
		{".oculto.png", "oculto.png"},
		{"a\nb\x1b[201~.png", "a-b-201.png"},
		{"", "anexo.png"},
		{"foto.jpg", "foto.png"}, // a extensão segue o conteúdo, não o que o nome diz
	}
	for _, c := range casos {
		r, err := s.Save(sid, c.entrada, bytes.NewReader(png))
		if err != nil {
			t.Fatalf("%q: %v", c.entrada, err)
		}
		base := filepath.Base(r.Path)
		if !strings.HasSuffix(base, "-"+c.contem) {
			t.Errorf("%q → %q (esperava terminar em %q)", c.entrada, base, "-"+c.contem)
		}
		if strings.ContainsAny(base, "   '\"\\\n\x1b$`&;()") || strings.Contains(base, "..") {
			t.Errorf("nome com caractere perigoso: %q", base)
		}
		if filepath.Dir(r.Path) != filepath.Join(s.Dir, sid) {
			t.Errorf("escapou da pasta: %s", r.Path)
		}
	}
}

func TestSemPastaDeProjetoSoImagemEPDF(t *testing.T) {
	s, _ := novo(t)
	for nome, b := range map[string][]byte{"a.jpg": jpg, "doc.pdf": pdf} {
		if _, err := s.Save(sid, nome, bytes.NewReader(b)); err != nil {
			t.Errorf("%s: %v", nome, err)
		}
	}
	// Save (sem pasta do projeto) segue recusando o que não é imagem nem PDF, pelo conteúdo e não pelo nome
	for nome, b := range map[string][]byte{"x.png": []byte("#!/bin/sh\nrm -rf ~\n"), "y.png": []byte("<html><script>1</script>"), "z.pdf": []byte("texto qualquer")} {
		if _, err := s.Save(sid, nome, bytes.NewReader(b)); !errors.Is(err, ErrTipo) {
			t.Errorf("%s: esperava ErrTipo, veio %v", nome, err)
		}
	}
	if _, err := s.Save(sid, "vazio.png", bytes.NewReader(nil)); !errors.Is(err, ErrVazio) {
		t.Errorf("vazio: %v", err)
	}
}

// Plano 25: qualquer outro tipo vai para <pasta da sessão>/.podium/anexos (com .gitignore), nome seguro, extensão do nome.
func TestQualquerTipoVaiParaPastaDoProjeto(t *testing.T) {
	zip := append([]byte("PK\x03\x04"), make([]byte, 40)...)
	casos := []struct {
		nome, sufixo string
		corpo        []byte
	}{
		{"relatório final.zip", "-relatório-final.zip", zip},
		{"dados.CSV", "-dados.csv", []byte("a,b\n1,2\n")},
		{"notas", "-notas", []byte("só texto\n")},
		{"script.sh", "-script.sh", []byte("#!/bin/sh\necho oi\n")},
		{"../../etc/passwd", "-passwd", []byte("root:x:0:0\n")},
		{`..\..\win\hosts.txt`, "-hosts.txt", []byte("127.0.0.1\n")},
		{"estranho.t$x", "-estranho.t-x", []byte("texto\n")},
	}
	for _, c := range casos {
		s, dir := novo(t)
		proj := t.TempDir()
		r, err := s.SaveEm(sid, c.nome, bytes.NewReader(c.corpo), proj)
		if err != nil {
			t.Fatalf("%q: %v", c.nome, err)
		}
		if filepath.Dir(r.Path) != filepath.Join(proj, ".podium", "anexos") {
			t.Errorf("%q: foi para %s", c.nome, r.Path)
		}
		if !strings.HasSuffix(r.Nome, c.sufixo) {
			t.Errorf("%q: nome %q sem o sufixo %q", c.nome, r.Nome, c.sufixo)
		}
		if got, _ := os.ReadFile(r.Path); !bytes.Equal(got, c.corpo) {
			t.Errorf("%q: cópia diferente", c.nome)
		}
		if gi, _ := os.ReadFile(filepath.Join(proj, ".podium", ".gitignore")); !strings.Contains(string(gi), "*") {
			t.Errorf("%q: sem .gitignore na pasta de anexos", c.nome)
		}
		if _, err := os.Stat(filepath.Join(dir, sid)); err == nil {
			t.Errorf("%q: gravou também no data-dir", c.nome)
		}
	}
	// imagem e PDF seguem no data-dir mesmo com pasta de projeto
	s, dir := novo(t)
	proj := t.TempDir()
	r, err := s.SaveEm(sid, "a.png", bytes.NewReader(png), proj)
	if err != nil || filepath.Dir(r.Path) != filepath.Join(dir, sid) {
		t.Fatalf("imagem: %v %+v", err, r)
	}
	if _, err := os.Stat(filepath.Join(proj, ".podium")); err == nil {
		t.Error("imagem criou .podium no projeto")
	}
}

func TestPastaDeAnexosSimbolicaERecusada(t *testing.T) {
	s, _ := novo(t)
	proj, alvo := t.TempDir(), t.TempDir()
	if err := os.Symlink(alvo, filepath.Join(proj, ".podium")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveEm(sid, "a.txt", strings.NewReader("oi"), proj); !errors.Is(err, ErrPastaProjeto) {
		t.Fatalf("esperava ErrPastaProjeto, veio %v", err)
	}
	if es, _ := os.ReadDir(alvo); len(es) != 0 {
		t.Errorf("escreveu pelo link: %v", es)
	}
}

func TestLimite20MBNaPastaDoProjeto(t *testing.T) {
	s, _ := novo(t)
	proj := t.TempDir()
	grande := append([]byte("texto,"), bytes.Repeat([]byte("x"), int(MaxBytes))...)
	if _, err := s.SaveEm(sid, "g.csv", bytes.NewReader(grande), proj); !errors.Is(err, ErrGrande) {
		t.Fatalf("esperava ErrGrande, veio %v", err)
	}
	if es, _ := os.ReadDir(filepath.Join(proj, ".podium", "anexos")); len(es) != 0 {
		t.Errorf("sobrou cópia parcial: %v", es)
	}
}

func TestLimite20MB(t *testing.T) {
	s, dir := novo(t)
	ok := append(append([]byte{}, png...), make([]byte, MaxBytes-int64(len(png)))...)
	if _, err := s.Save(sid, "limite.png", bytes.NewReader(ok)); err != nil {
		t.Fatalf("exatamente 20 MB deve passar: %v", err)
	}
	grande := append(append([]byte{}, png...), make([]byte, MaxBytes)...)
	if _, err := s.Save(sid, "grande.png", bytes.NewReader(grande)); !errors.Is(err, ErrGrande) {
		t.Fatalf("esperava ErrGrande, veio %v", err)
	}
	// o arquivo parcial não fica no disco
	es, _ := os.ReadDir(filepath.Join(dir, sid))
	for _, e := range es {
		if strings.Contains(e.Name(), "grande") {
			t.Errorf("sobrou parcial: %s", e.Name())
		}
	}
}

func TestSessaoInvalidaNaoSaiDaPasta(t *testing.T) {
	s, _ := novo(t)
	for _, id := range []string{"", "..", "../x", "a/b", ".", "a b", "x\x00y"} {
		if _, err := s.Save(id, "a.png", bytes.NewReader(png)); !errors.Is(err, ErrSessao) {
			t.Errorf("id %q: esperava ErrSessao, veio %v", id, err)
		}
	}
}

func TestNaoSegueLinkSimbolico(t *testing.T) {
	s, dir := novo(t)
	fora := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// a pasta da sessão é link para fora: recusa (e nada é escrito lá)
	if err := os.Symlink(fora, filepath.Join(dir, sid)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(sid, "a.png", bytes.NewReader(png)); !errors.Is(err, ErrLink) {
		t.Fatalf("pasta-link: esperava ErrLink, veio %v", err)
	}
	if es, _ := os.ReadDir(fora); len(es) != 0 {
		t.Errorf("escreveu pelo link: %v", es)
	}
	// a pasta raiz é link
	s2, dir2 := novo(t)
	if err := os.Symlink(fora, dir2); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Save(sid, "a.png", bytes.NewReader(png)); !errors.Is(err, ErrLink) {
		t.Fatalf("raiz-link: esperava ErrLink, veio %v", err)
	}
	if es, _ := os.ReadDir(fora); len(es) != 0 {
		t.Errorf("escreveu pelo link da raiz: %v", es)
	}
}

func TestNomeDeArquivoJaExistenteNaoSobrescreve(t *testing.T) {
	s, _ := novo(t) // relógio parado: dois envios no mesmo instante
	a, err1 := s.Save(sid, "a.png", bytes.NewReader(png))
	b, err2 := s.Save(sid, "a.png", bytes.NewReader(png))
	if err1 != nil || err2 != nil || a.Path == b.Path {
		t.Fatalf("%v %v %s %s", err1, err2, a.Path, b.Path)
	}
}

func TestLimpezaApos24h(t *testing.T) {
	s, dir := novo(t)
	velho, _ := s.Save(sid, "velho.png", bytes.NewReader(png))
	novoF, _ := s.Save(sid, "novo.png", bytes.NewReader(png))
	outra, _ := s.Save("019ad8a0-9999-7222-8333-444455556666", "so-velho.png", bytes.NewReader(png))
	agora := time.Now()
	for _, p := range []string{velho.Path, outra.Path} {
		if err := os.Chtimes(p, agora.Add(-25*time.Hour), agora.Add(-25*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(novoF.Path, agora.Add(-23*time.Hour), agora.Add(-23*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// link simbólico dentro da pasta apontando para um arquivo de fora: a limpeza não o segue nem apaga o alvo
	alvo := filepath.Join(t.TempDir(), "importante.txt")
	_ = os.WriteFile(alvo, []byte("x"), 0o600)
	lnk := filepath.Join(dir, sid, "link.png")
	_ = os.Symlink(alvo, lnk)
	_ = os.Chtimes(alvo, agora.Add(-48*time.Hour), agora.Add(-48*time.Hour))

	n, err := Limpar(dir, 24*time.Hour, agora)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(velho.Path); !os.IsNotExist(err) {
		t.Errorf("velho deveria ter sumido")
	}
	if _, err := os.Stat(novoF.Path); err != nil {
		t.Errorf("novo (23 h) deveria ficar: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(outra.Path)); !os.IsNotExist(err) {
		t.Errorf("pasta de sessão vazia deveria sumir")
	}
	if _, err := os.Stat(alvo); err != nil {
		t.Errorf("a limpeza apagou o alvo do link: %v", err)
	}
	if n != 2 {
		t.Errorf("removidos = %d, esperava 2", n)
	}
	// pasta inexistente não é erro
	if _, err := Limpar(filepath.Join(dir, "nao-existe"), time.Hour, agora); err != nil {
		t.Errorf("pasta inexistente: %v", err)
	}
}
