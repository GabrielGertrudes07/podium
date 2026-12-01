package credencial

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// segredoTeste é o valor que nunca pode aparecer fora do arquivo da credencial.
const segredoTeste = "s3gr3d0-QUE-NAO-PODE-VAZAR-9f8e7d"

func novoCofre(t *testing.T) *Cofre {
	t.Helper()
	// HOME temporário: o teste nunca toca o ~/.config/credenciais real
	return &Cofre{Dir: filepath.Join(t.TempDir(), "config", "credenciais"), Agora: func() time.Time { return time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC) }}
}

func perm(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// Defeito: credencial nascendo legível por outros usuários (pasta 755 ou arquivo 644 pelo umask).
func TestGravarCriaPasta700EArquivo600(t *testing.T) {
	c := novoCofre(t)
	caminho, nomes, err := c.Gravar("loja", map[string]string{"LOJA_TOKEN": segredoTeste})
	if err != nil {
		t.Fatal(err)
	}
	if caminho != filepath.Join(c.Dir, "loja.env") || strings.Join(nomes, ",") != "LOJA_TOKEN" {
		t.Fatalf("caminho %q nomes %v", caminho, nomes)
	}
	if p := perm(t, c.Dir); p != 0o700 {
		t.Errorf("pasta nasceu %o, quer 700", p)
	}
	if p := perm(t, caminho); p != 0o600 {
		t.Errorf("arquivo nasceu %o, quer 600", p)
	}
	if p := perm(t, filepath.Join(c.Dir, "INDEX.md")); p != 0o600 {
		t.Errorf("INDEX.md nasceu %o, quer 600", p)
	}
	b, _ := os.ReadFile(caminho)
	if string(b) != "LOJA_TOKEN="+segredoTeste+"\n" {
		t.Errorf("conteúdo = %q", b)
	}
	sobras, _ := filepath.Glob(filepath.Join(c.Dir, ".podium-credencial-*"))
	if len(sobras) != 0 {
		t.Errorf("temporários ficaram para trás: %v", sobras)
	}
}

// Defeito: pasta já existente com permissão aberta continuava aberta.
func TestGravarFechaPastaExistenteEm700(t *testing.T) {
	c := novoCofre(t)
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Gravar("x", map[string]string{"A": "1"}); err != nil {
		t.Fatal(err)
	}
	if p := perm(t, c.Dir); p != 0o700 {
		t.Errorf("pasta ficou %o, quer 700", p)
	}
}

// Defeito: a segunda gravação apagava as outras variáveis (e comentários) do arquivo do serviço.
func TestSegundaGravacaoPreservaOutrasVariaveis(t *testing.T) {
	c := novoCofre(t)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	antigo := "# conta principal\nLOJA_CLIENT_ID=abc\nexport LOJA_TOKEN=velho\nOUTRA='com espaco'\n"
	if err := os.WriteFile(filepath.Join(c.Dir, "loja.env"), []byte(antigo), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Gravar("loja", map[string]string{"LOJA_TOKEN": "novo", "LOJA_SECRET": "sec"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(c.Dir, "loja.env"))
	quer := "# conta principal\nLOJA_CLIENT_ID=abc\nLOJA_TOKEN=novo\nOUTRA='com espaco'\nLOJA_SECRET=sec\n"
	if string(b) != quer {
		t.Errorf("arquivo depois da 2ª gravação:\n%s\nquer:\n%s", b, quer)
	}
}

// Defeito: nome de serviço com barra ou .. gravava fora da pasta de credenciais (path traversal).
func TestServicoInvalidoERecusadoSemGravarNada(t *testing.T) {
	c := novoCofre(t)
	for _, s := range []string{"../fora", "a/b", "..", ".", "", "Loja", "loja.env", "-x", "a b", "x\n", strings.Repeat("a", 65)} {
		if _, _, err := c.Gravar(s, map[string]string{"A": "1"}); err == nil {
			t.Errorf("serviço %q aceito", s)
		}
	}
	if _, err := os.Stat(c.Dir); !os.IsNotExist(err) {
		t.Errorf("a pasta foi criada por um pedido recusado: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.Dir), "fora.env")); !os.IsNotExist(err) {
		t.Error("gravou fora da pasta de credenciais")
	}
}

// Defeito: nome de variável aceitando = ou quebra de linha injetava outra variável no arquivo.
func TestNomeDeVariavelInvalidoERecusado(t *testing.T) {
	c := novoCofre(t)
	for _, n := range []string{"token", "1A", "A-B", "A=B", "A\nB", "A B", "", "Á", strings.Repeat("A", 65)} {
		if _, _, err := c.Gravar("x", map[string]string{n: "1"}); err == nil {
			t.Errorf("variável %q aceita", n)
		}
	}
	vars := map[string]string{}
	for i := 0; i < 11; i++ {
		vars["V"+string(rune('A'+i))] = "1"
	}
	if _, _, err := c.Gravar("x", vars); err == nil {
		t.Error("11 variáveis aceitas (máx. 10)")
	}
}

// Defeito: quebra de linha no valor injetava uma linha nova (outra variável) no .env; e o erro citava o valor.
func TestQuebraDeLinhaNoValorERecusadaSemCitarOValor(t *testing.T) {
	c := novoCofre(t)
	if _, _, err := c.Gravar("x", map[string]string{"A": "velho"}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{segredoTeste + "\nB=injetado", segredoTeste + "\r", segredoTeste + "\x00", ""} {
		_, _, err := c.Gravar("x", map[string]string{"A": v})
		if err == nil {
			t.Fatalf("valor %q aceito", v)
		}
		if strings.Contains(err.Error(), segredoTeste) {
			t.Errorf("o erro cita o valor: %v", err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(c.Dir, "x.env"))
	if string(b) != "A=velho\n" {
		t.Errorf("valor recusado mexeu no arquivo: %q", b)
	}
}

// Defeito: valor com espaço, $ ou aspas gravado cru quebrava (ou executava) ao dar source no arquivo.
func TestValorEspecialSaiIgualNoSource(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sem sh")
	}
	c := novoCofre(t)
	casos := map[string]string{
		"SIMPLES":  "abc-123_x.y",
		"ESPACO":   "a b; touch /tmp/podium-nao-pode",
		"DOLAR":    "p$HOME`id`\\n",
		"APOSTROF": "it's #1",
		"IGUAL":    "k=v==",
	}
	if _, _, err := c.Gravar("especiais", casos); err != nil {
		t.Fatal(err)
	}
	for nome, quer := range casos {
		got, err := exec.Command("sh", "-c", `. "$1" && eval "printf %s \"\$$2\""`, "sh", filepath.Join(c.Dir, "especiais.env"), nome).Output()
		if err != nil {
			t.Fatalf("source falhou: %v", err)
		}
		if string(got) != quer {
			t.Errorf("%s: source deu %q, quer %q", nome, got, quer)
		}
	}
	if _, err := os.Stat("/tmp/podium-nao-pode"); err == nil {
		t.Error("o valor executou um comando no source")
	}
	// aspas dos dois tipos + $: não dá para citar com segurança; recusa e manda gravar à mão
	if _, _, err := c.Gravar("especiais", map[string]string{"RUIM": `a'b"$c`}); err == nil {
		t.Error("valor sem citação segura aceito")
	}
}

// Defeito: INDEX.md com o valor, ou com linha duplicada a cada gravação, ou mexendo nas linhas escritas à mão.
func TestIndexSemValorSemDuplicarEPreservaLinhasManuais(t *testing.T) {
	c := novoCofre(t)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manual := "# Credenciais\n- loja: LOJA_CLIENT_ID — 01/11/2026 — escrita à mão\n"
	if err := os.WriteFile(filepath.Join(c.Dir, "INDEX.md"), []byte(manual), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Gravar("loja", map[string]string{"LOJA_TOKEN": segredoTeste}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Gravar("loja", map[string]string{"LOJA_SECRET": segredoTeste + "2"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(c.Dir, "INDEX.md"))
	quer := manual + "- loja: LOJA_SECRET, LOJA_TOKEN — 30/11/2026 — salva pelo Podium\n"
	if string(b) != quer {
		t.Errorf("INDEX.md:\n%s\nquer:\n%s", b, quer)
	}
	if strings.Contains(string(b), segredoTeste) {
		t.Error("INDEX.md contém o valor")
	}
}

// Defeito: arquivo da credencial trocado por link simbólico fazia o daemon ler/gravar o alvo do link.
func TestLinkSimbolicoERecusado(t *testing.T) {
	c := novoCofre(t)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	alvo := filepath.Join(t.TempDir(), "alvo")
	if err := os.WriteFile(alvo, []byte("X=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alvo, filepath.Join(c.Dir, "x.env")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Gravar("x", map[string]string{"A": "1"}); err == nil {
		t.Fatal("gravou por cima de link simbólico")
	}
	if b, _ := os.ReadFile(alvo); string(b) != "X=1\n" {
		t.Errorf("o alvo do link mudou: %q", b)
	}
}

// Defeito: sem HOME, a pasta "~/.config/credenciais" virava caminho relativo à pasta de trabalho do daemon.
func TestPastaRelativaERecusada(t *testing.T) {
	c := &Cofre{Dir: "~/.config/credenciais"}
	if _, _, err := c.Gravar("x", map[string]string{"A": "1"}); err == nil {
		t.Fatal("gravou em pasta relativa")
	}
}
