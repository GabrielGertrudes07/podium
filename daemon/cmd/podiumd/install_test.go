package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderPlistEhXMLValidoComKeepAliveELogs(t *testing.T) {
	b, err := RenderPlist(PlistSpec{Exe: "/opt/podium/podiumd", Home: "/Users/x", LogDir: "/Users/x/Library/Logs/Podium", Addr: "127.0.0.1:7420"})
	if err != nil {
		t.Fatal(err)
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("plist não é XML válido: %v\n%s", err, b)
		}
	}
	for _, quer := range []string{
		"<string>com.podium.podiumd</string>",
		"<string>/opt/podium/podiumd</string>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<string>/Users/x/Library/Logs/Podium/podiumd.log</string>",
		"<key>PODIUM_ADDR</key>",
		"<key>PODIUM_SOB_LAUNCHD</key>\n\t\t<string>1</string>", // marcador da guarda da pasta real (plano 33)
		"/opt/homebrew/bin",                                     // PATH padrão: o launchd começa com PATH mínimo
	} {
		if !strings.Contains(string(b), quer) {
			t.Errorf("plist sem %q:\n%s", quer, b)
		}
	}
	if strings.Contains(string(b), "0.0.0.0") || strings.Contains(string(b), "PODIUM_DATA_DIR") {
		t.Errorf("plist com campo que não foi pedido:\n%s", b)
	}
}

// O daemon está no caminho de cada tecla (POST /input) e de cada trecho de saída do terminal.
// Com ProcessType Background o macOS o rebaixa (prioridade ~4, timers agrupados): ocioso por
// alguns segundos, a primeira resposta leva centenas de ms, e sob carga a digitação trava.
func TestRenderPlistNaoRebaixaODaemonParaBackground(t *testing.T) {
	b, err := RenderPlist(PlistSpec{Exe: "/opt/podium/podiumd", Home: "/Users/x", LogDir: "/Users/x/Library/Logs/Podium"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "<string>Background</string>") {
		t.Errorf("plist rebaixa o daemon para Background:\n%s", s)
	}
	if !strings.Contains(s, "<key>ProcessType</key>\n\t<string>Interactive</string>") {
		t.Errorf("plist sem ProcessType Interactive:\n%s", s)
	}
}

func TestRenderPlistEscapaXMLERecusaCaminhoRelativo(t *testing.T) {
	b, err := RenderPlist(PlistSpec{Exe: "/a&b/<x>/podiumd", Home: "/h", LogDir: "/h/l"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "/a&amp;b/&lt;x&gt;/podiumd") {
		t.Errorf("sem escape:\n%s", b)
	}
	if _, err := RenderPlist(PlistSpec{Exe: "podiumd", Home: "/h", LogDir: "/h/l"}); err == nil {
		t.Error("binário relativo deveria falhar (launchd não resolve caminho relativo)")
	}
	if _, err := RenderPlist(PlistSpec{Exe: "/p", Home: "/h", LogDir: "logs"}); err == nil {
		t.Error("pasta de logs relativa deveria falhar")
	}
}

// install só gera o arquivo: não cria ~/Library/LaunchAgents (carregar é decisão do dono) e
// só escreve dentro do HOME de teste.
func TestInstallGeraPlistSemCarregarNada(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PODIUM_DATA_DIR", filepath.Join(home, "dados"))
	var out, errb bytes.Buffer
	if code := runInstall(nil, &out, &errb); code != 0 {
		t.Fatalf("código %d: %s", code, errb.String())
	}
	plist := filepath.Join(home, "dados", launchLabel+".plist")
	b, err := os.ReadFile(plist)
	if err != nil {
		t.Fatalf("plist não gerado: %v", err)
	}
	if !strings.Contains(string(b), "<key>KeepAlive</key>") {
		t.Errorf("plist sem KeepAlive:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(home, "Library", "LaunchAgents")); err == nil {
		t.Error("install criou ~/Library/LaunchAgents: não deveria instalar sozinho")
	}
	if st, err := os.Stat(filepath.Join(home, "Library", "Logs", "Podium")); err != nil || !st.IsDir() {
		t.Errorf("pasta de logs não criada: %v", err)
	}
	if !strings.Contains(out.String(), "launchctl bootstrap") || !strings.Contains(out.String(), "nada foi carregado") {
		t.Errorf("instruções ausentes na saída:\n%s", out.String())
	}
}

func TestInstallPrintNaoGravaArquivo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PODIUM_DATA_DIR", filepath.Join(home, "dados"))
	var out, errb bytes.Buffer
	if code := runInstall([]string{"--print"}, &out, &errb); code != 0 {
		t.Fatalf("código %d: %s", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "<?xml") {
		t.Errorf("saída não é o plist:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(home, "dados")); err == nil {
		t.Error("--print gravou em disco")
	}
}

// Plano 54 (auditoria 3.1): o PATH do LaunchAgent precisa conter onde o instalador nativo do Claude Code (~/.local/bin),
// o npm global e o bun põem o claude/codex, além do PATH do shell no momento da instalação, sem repetição.
func TestPathDoLaunchAgentIncluiDiretoriosDosAgentes(t *testing.T) {
	got := pathDoLaunchAgent("/Users/ana", "/Users/ana/.nvm/versions/node/v22/bin:/usr/bin:/usr/bin")
	dirs := strings.Split(got, ":")
	for _, quer := range []string{"/Users/ana/.nvm/versions/node/v22/bin", "/Users/ana/.local/bin", "/Users/ana/.npm-global/bin",
		"/Users/ana/.bun/bin", "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"} {
		n := 0
		for _, d := range dirs {
			if d == quer {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s aparece %d vez(es) em %s; quer 1", quer, n, got)
		}
	}
	if dirs[0] != "/Users/ana/.nvm/versions/node/v22/bin" {
		t.Errorf("o PATH do shell deve vir primeiro: %s", got)
	}
}

func TestInstallGravaPathComLocalBin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin") // shell mínimo: ~/.local/bin só entra pelo instalador
	t.Setenv("PODIUM_DATA_DIR", filepath.Join(home, "dados"))
	var out, errb bytes.Buffer
	if code := runInstall([]string{"--print"}, &out, &errb); code != 0 {
		t.Fatalf("código %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), filepath.Join(home, ".local", "bin")) {
		t.Errorf("plist sem ~/.local/bin no PATH:\n%s", out.String())
	}
}
