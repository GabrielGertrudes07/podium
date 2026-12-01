package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// Label do LaunchAgent. Fixo: uma só instância do daemon por usuário.
const launchLabel = "com.podium.podiumd"

// pathPadrao cobre onde o Homebrew costuma instalar claude e codex; o launchd começa com um PATH
// mínimo, e sem isso o daemon não acharia os agentes.
const pathPadrao = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// pathDoLaunchAgent monta o PATH do LaunchAgent: o PATH do shell de quem instala (node do nvm/fnm, etc.),
// os diretórios onde o instalador nativo do Claude Code (~/.local/bin), o npm global e o bun põem os agentes
// (plano 54, auditoria 3.1) e o padrão do sistema. Sem repetição, na ordem.
func pathDoLaunchAgent(home, shellPath string) string {
	extras := ""
	if home != "" {
		extras = filepath.Join(home, ".local", "bin") + ":" + filepath.Join(home, ".npm-global", "bin") + ":" + filepath.Join(home, ".bun", "bin")
	}
	partes := []string{shellPath, extras, pathPadrao}
	return dedupPath(strings.Join(partes, ":"))
}

var plistTmpl = template.Must(template.New("plist").Funcs(template.FuncMap{"x": xmlEscape}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{x .Label}}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{x .Exe}}</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>{{x .Path}}</string>
		<key>PODIUM_SOB_LAUNCHD</key>
		<string>1</string>
{{- if .Addr}}
		<key>PODIUM_ADDR</key>
		<string>{{x .Addr}}</string>
{{- end}}
{{- if .DataDir}}
		<key>PODIUM_DATA_DIR</key>
		<string>{{x .DataDir}}</string>
{{- end}}
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>WorkingDirectory</key>
	<string>{{x .Home}}</string>
	<key>StandardOutPath</key>
	<string>{{x .LogDir}}/podiumd.log</string>
	<key>StandardErrorPath</key>
	<string>{{x .LogDir}}/podiumd.log</string>
</dict>
</plist>
`))

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xmlEscapeTo(&b, s)
	return b.String()
}

func xmlEscapeTo(w io.Writer, s string) error {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	_, err := io.WriteString(w, r.Replace(s))
	return err
}

// PlistSpec reúne o que varia no plist.
type PlistSpec struct {
	Label, Exe, Path, Addr, DataDir, Home, LogDir string
}

// RenderPlist gera o plist do LaunchAgent. Função pura: não toca em disco nem no launchctl.
func RenderPlist(p PlistSpec) ([]byte, error) {
	if p.Label == "" {
		p.Label = launchLabel
	}
	if p.Exe == "" || !filepath.IsAbs(p.Exe) {
		return nil, fmt.Errorf("caminho do binário deve ser absoluto: %q", p.Exe)
	}
	if p.LogDir == "" || !filepath.IsAbs(p.LogDir) {
		return nil, fmt.Errorf("pasta de logs deve ser absoluta: %q", p.LogDir)
	}
	if p.Path == "" {
		p.Path = pathPadrao
	}
	var b bytes.Buffer
	if err := plistTmpl.Execute(&b, p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// runInstall trata "podiumd install [--out arquivo] [--print]". Só GERA o plist (e a pasta de
// logs); nunca chama launchctl nem escreve em ~/Library/LaunchAgents: carregar é decisão do dono.
func runInstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "arquivo do plist (padrão: <data-dir>/"+launchLabel+".plist)")
	imprimir := fs.Bool("print", false, "escreve o plist na saída padrão e não grava arquivo")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	logDir := filepath.Join(home, "Library", "Logs", "Podium")
	data, err := RenderPlist(PlistSpec{
		Exe: exe, Path: pathDoLaunchAgent(home, os.Getenv("PATH")), Addr: os.Getenv("PODIUM_ADDR"),
		DataDir: os.Getenv("PODIUM_DATA_DIR"), Home: home, LogDir: logDir,
	})
	if err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	if *imprimir {
		_, _ = stdout.Write(data)
		return 0
	}
	dest := *out
	if dest == "" {
		dest = filepath.Join(dataDir(), launchLabel+".plist")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		fmt.Fprintln(stderr, "podiumd install:", err)
		return 1
	}
	fmt.Fprintf(stdout, `Plist gerado em %[1]s (nada foi carregado no launchctl).
Logs: %[2]s/podiumd.log

Para ligar (você decide, na sua máquina):
  cp %[1]s ~/Library/LaunchAgents/%[3]s.plist
  launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/%[3]s.plist

Para desligar:
  launchctl bootout gui/$(id -u)/%[3]s
  rm ~/Library/LaunchAgents/%[3]s.plist
`, dest, logDir, launchLabel)
	return 0
}

func dedupPath(p string) string {
	seen := map[string]bool{}
	var out []string
	for _, d := range strings.Split(p, ":") {
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return strings.Join(out, ":")
}
