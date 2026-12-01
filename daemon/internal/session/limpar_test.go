package session

import (
	"strings"
	"testing"
)

func TestCleanOutput(t *testing.T) {
	t.Parallel()
	cases := []struct{ nome, in, want string }{
		{"cores e CRLF", "\x1b[31mola\x1b[0m\r\nmundo\r\n", "ola\nmundo"},
		{"retorno de carro duplo no fim da linha não apaga a linha", "ola\r\r\nmundo", "ola\nmundo"},
		{"repintura com \\r vale o último trecho", "10%\r50%\r100%\nfim", "100%\nfim"},
		{"linhas repetidas em sequência", "a\na\na\nb\na", "a\nb\na"},
		{"OSC de título", "\x1b]0;titulo\x07texto", "texto"},
		{"movimento de cursor", "\x1b[2K\x1b[1Gtexto\x1b[?25h", "texto"},
		{"controle solto", "a\x00b\x07c", "abc"},
		{"linhas em branco em excesso", "a\n\n\n\nb", "a\n\nb"},
		{"acentos", "ação concluída", "ação concluída"},
	}
	for _, c := range cases {
		if got := CleanOutput([]byte(c.in)); got != c.want {
			t.Errorf("%s: CleanOutput(%q) = %q, quer %q", c.nome, c.in, got, c.want)
		}
	}
}

func TestMaskSecrets(t *testing.T) {
	t.Parallel()
	segredos := []string{
		"sk-ant-api03-ABCDEFGHIJKLMNOP",
		"sk-abcdefghijklmnopqrstuvwxyz",
		"Bearer abcdefghijklmnop1234567",
		"pst_" + strings.Repeat("a1", 32),
		strings.Repeat("0123456789abcdef", 4),
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghij",
		"ghp_abcdefghijklmnopqrstuvwxyz0123",
		"AKIAABCDEFGHIJKLMNOP",
		"token=abc123def456",
		`"password": "hunter2hunter2"`,
		"senha: minhasenha1",
		"Authorization: Basic dXNlcjpwYXNz",
	}
	for _, s := range segredos {
		got := MaskSecrets("antes " + s + " depois")
		if !strings.Contains(got, "[segredo omitido]") || strings.Contains(got, s[len(s)-6:]) {
			t.Errorf("segredo %q passou: %q", s, got)
		}
	}
	// texto comum não pode ser mutilado
	for _, ok := range []string{"o token do usuário expirou", "commit 1a2b3c4", "sk-curto", "a senha é difícil"} {
		if got := MaskSecrets(ok); got != ok {
			t.Errorf("texto comum alterado: %q -> %q", ok, got)
		}
	}
}

// Defeito visto na prova real: a TUI do Claude avança o cursor (CSI n C) em vez de escrever espaços.
func TestCleanOutputAvancoDeCursorViraEspaco(t *testing.T) {
	t.Parallel()
	got := CleanOutput([]byte("Claude\x1b[1CCode\x1b[3Cv2.1\x1b[C!"))
	if want := "Claude Code   v2.1 !"; got != want {
		t.Fatalf("CleanOutput = %q, quer %q", got, want)
	}
}
