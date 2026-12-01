package artifact

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbutirImagemCSSeScript(t *testing.T) {
	pasta := raiz(t)
	escrever(t, filepath.Join(pasta, "img", "a.png"), png1x1)
	escrever(t, filepath.Join(pasta, "estilo.css"), []byte(`body{background:url("img/a.png")} /* </style> */`))
	escrever(t, filepath.Join(pasta, "app.js"), []byte(`console.log("</script>")`))
	html := `<html><head><link rel="stylesheet" href="estilo.css"><script type="module" src="app.js"></script></head>` +
		`<body><img alt="x" src="img/a.png"><div style="background:url('img/a.png')"></div></body></html>`
	out, omitidos := Embutir([]byte(html), pasta, pasta)
	s := string(out)
	b64 := base64.StdEncoding.EncodeToString(png1x1)
	if omitidos != 0 {
		t.Fatalf("omitidos = %d", omitidos)
	}
	if strings.Contains(s, `style="background:url("`) {
		t.Fatalf("o url() embutido no style=\"\" não pode fechar o atributo:\n%s", s)
	}
	if strings.Count(s, "data:image/png;base64,"+b64) != 3 {
		t.Fatalf("esperava 3 imagens embutidas (img, css e style=):\n%s", s)
	}
	if strings.Contains(s, `href="estilo.css"`) || strings.Contains(s, `src="app.js"`) {
		t.Fatalf("css e js deveriam ter sido embutidos:\n%s", s)
	}
	if !strings.Contains(s, `<script type="module" >`) || !strings.Contains(s, `<\/script>`) {
		t.Fatalf("o script em linha mantém type e não pode fechar a própria tag:\n%s", s)
	}
}

// Defeito nomeado: asset relativo que foge da pasta (../, link simbólico, absoluto) não pode ser embutido.
func TestEmbutirNaoEmbuteForaDaPasta(t *testing.T) {
	base := raiz(t)
	pasta := filepath.Join(base, "sessao")
	escrever(t, filepath.Join(base, "segredo.png"), png1x1)
	escrever(t, filepath.Join(pasta, "x.html"), []byte("x"))
	if err := os.Symlink(filepath.Join(base, "segredo.png"), filepath.Join(pasta, "atalho.png")); err != nil {
		t.Fatal(err)
	}
	html := `<img src="../segredo.png"><img src="atalho.png"><img src="/etc/passwd.png"><img src="https://x.test/a.png"><img src="data:image/png;base64,AAAA">`
	out, omitidos := Embutir([]byte(html), pasta, pasta)
	if strings.Contains(string(out), base64.StdEncoding.EncodeToString(png1x1)) {
		t.Fatalf("embutiu arquivo de fora:\n%s", out)
	}
	if omitidos != 2 { // "../" e o atalho; o absoluto e o http não são da pasta
		t.Fatalf("omitidos = %d, quer 2", omitidos)
	}
}

func TestEmbutirLimites(t *testing.T) {
	pasta := raiz(t)
	escrever(t, filepath.Join(pasta, "enorme.png"), append(append([]byte{}, png1x1...), bytes.Repeat([]byte{0}, MaxAssetBytes)...))
	escrever(t, filepath.Join(pasta, "script.exe"), []byte("MZ"))
	out, omitidos := Embutir([]byte(`<img src="enorme.png"><img src="script.exe">`), pasta, pasta)
	if omitidos != 2 || strings.Contains(string(out), "base64") {
		t.Fatalf("asset grande ou de tipo não permitido não entra: omitidos=%d\n%s", omitidos, out)
	}
	// conjunto: passa do total de bytes
	for i := 0; i < 5; i++ {
		escrever(t, filepath.Join(pasta, "g"+string(rune('a'+i))+".png"), append(append([]byte{}, png1x1...), bytes.Repeat([]byte{0}, MaxAssetBytes-100)...))
	}
	var h strings.Builder
	for i := 0; i < 5; i++ {
		h.WriteString(`<img src="g` + string(rune('a'+i)) + `.png">`)
	}
	_, omitidos = Embutir([]byte(h.String()), pasta, pasta)
	if omitidos != 2 { // 3 x ~2 MB cabem em 6 MB; os 2 seguintes não
		t.Fatalf("omitidos = %d, quer 2 (teto do conjunto)", omitidos)
	}
}

func TestEmbutirTiraMetaRefresh(t *testing.T) {
	out, _ := Embutir([]byte(`<head><meta http-equiv="refresh" content="0;url=https://evil.test"><title>t</title></head>`), "/", "/")
	if strings.Contains(strings.ToLower(string(out)), "refresh") || !strings.Contains(string(out), "<title>t</title>") {
		t.Fatalf("meta refresh deveria sair: %s", out)
	}
}

// Achados da revisão Opus (plano 67d).

func TestEmbutirRemoveMetaHttpEquivMesmoComEntidade(t *testing.T) {
	raiz := t.TempDir()
	for _, tag := range []string{
		`<meta http-equiv="refresh" content="0;url=https://evil.example">`,
		`<meta http-equiv="&#114;efresh" content="0;url=https://evil.example">`,
		`<META HTTP-EQUIV=&#x72;efresh CONTENT="0;url=https://evil.example">`,
		`<meta content="0;url=https://evil.example" http-equiv='refresh'>`,
	} {
		out, _ := Embutir([]byte("<html><head>"+tag+"</head><body>ok</body></html>"), raiz, raiz)
		if strings.Contains(strings.ToLower(string(out)), "http-equiv") || strings.Contains(string(out), "evil.example") {
			t.Errorf("meta http-equiv sobrou: %q", tag)
		}
		if !strings.Contains(string(out), "ok") {
			t.Errorf("o corpo sumiu: %q", out)
		}
	}
}

func TestEmbutirLimitaTentativasDeReferenciasQueFalham(t *testing.T) {
	raiz := t.TempDir()
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString(`<img src="nao-existe.png">`)
	}
	_, omitidos := Embutir([]byte(b.String()), raiz, raiz)
	if omitidos != MaxFalhas {
		t.Fatalf("omitidos = %d, quer %d (o trabalho por pedido tem teto)", omitidos, MaxFalhas)
	}
}

func TestLerComLimiteNaoSegueLinkParaForaDaRaiz(t *testing.T) {
	raiz := t.TempDir()
	fora := filepath.Join(t.TempDir(), "segredo.txt")
	if err := os.WriteFile(fora, []byte("segredo"), 0o600); err != nil {
		t.Fatal(err)
	}
	elo := filepath.Join(raiz, "elo.js")
	if err := os.Symlink(fora, elo); err != nil {
		t.Fatal(err)
	}
	// Simula a corrida: o arquivo foi validado como "dentro" e, antes da abertura, virou link para fora.
	if b, err := lerComLimite(raiz, elo, 1<<20); err == nil {
		t.Fatalf("leu %q através de link para fora da pasta", b)
	}
	// Arquivo comum dentro da raiz continua abrindo.
	ok := filepath.Join(raiz, "a.js")
	if err := os.WriteFile(ok, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(ok)
	if b, err := lerComLimite(raiz, real, 1<<20); err != nil || string(b) != "x" {
		t.Fatalf("arquivo comum: %q %v", b, err)
	}
}
