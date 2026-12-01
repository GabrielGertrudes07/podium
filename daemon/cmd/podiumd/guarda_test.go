package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/versao"
)

// Plano 28: nada além do launchd sobe o podiumd na pasta real; teste e `go run` sem pasta explícita falham com erro claro.
func TestResolverPastaDeDados(t *testing.T) {
	home := func() (string, error) { return "/Users/x", nil }
	real := "/Users/x/Library/Application Support/Podium"
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	casos := []struct {
		nome   string
		env    map[string]string
		arg0   string
		daemon bool
		quer   string // "" = erro
		erro   string
	}{
		{"explícita vale", map[string]string{"PODIUM_DATA_DIR": "/tmp/p"}, "/x/podiumd", true, "/tmp/p", ""},
		{"explícita vale no teste", map[string]string{"PODIUM_DATA_DIR": "/tmp/p"}, "/tmp/go-build/podiumd.test", false, "/tmp/p", ""},
		{"plist do launchd sobe na real", map[string]string{"PODIUM_SOB_LAUNCHD": "1"}, "/Users/x/Library/Application Support/Podium/bin/podiumd", true, real, ""},
		{"go run sem pasta: recusa", map[string]string{"XPC_SERVICE_NAME": "0"}, "/tmp/go-build/b001/exe/podiumd", true, "", "só o LaunchAgent"},
		{"binário solto sem pasta: recusa", map[string]string{}, "./bin/podiumd", true, "", "só o LaunchAgent"},
		{"rótulo do launchd herdado por filha: recusa", map[string]string{"XPC_SERVICE_NAME": "com.podium.podiumd"}, "/x/podiumd", true, "", "só o LaunchAgent"},
		{"autorização explícita do dono", map[string]string{"PODIUM_PERMITIR_PASTA_REAL": "1"}, "/x/podiumd", true, real, ""},
		{"cliente (accounts, cost) lê a real", map[string]string{}, "/x/podiumd", false, real, ""},
		{"teste sem pasta: recusa", map[string]string{}, "/tmp/go-build/podiumd.test", false, "", "binário de teste"},
		{"teste sob launchd/permissão: ainda recusa", map[string]string{"PODIUM_SOB_LAUNCHD": "1", "PODIUM_PERMITIR_PASTA_REAL": "1"}, "/tmp/x.test", true, "", "binário de teste"},
	}
	for _, c := range casos {
		got, err := resolverPasta(env(c.env), home, c.arg0, c.daemon)
		if c.quer == "" {
			if err == nil || !strings.Contains(err.Error(), c.erro) {
				t.Errorf("%s: err=%v got=%q, quer erro com %q", c.nome, err, got, c.erro)
			}
			continue
		}
		if err != nil || got != c.quer {
			t.Errorf("%s: got=%q err=%v, quer %q", c.nome, got, err, c.quer)
		}
	}
}

// O próprio binário de teste desta suíte nunca resolve para a pasta real sem PODIUM_DATA_DIR.
func TestEsteBinarioDeTesteNaoResolveParaAPastaReal(t *testing.T) {
	t.Setenv("PODIUM_DATA_DIR", "")
	for _, daemon := range []bool{false, true} {
		d, err := resolverPasta(os.Getenv, os.UserHomeDir, os.Args[0], daemon)
		if err == nil {
			t.Fatalf("daemon=%v: resolveu %q sem PODIUM_DATA_DIR dentro de um go test", daemon, d)
		}
		if !strings.Contains(err.Error(), "PODIUM_DATA_DIR") {
			t.Errorf("o erro não diz o que fazer: %v", err)
		}
	}
}

func TestMontarSaude(t *testing.T) {
	p := filepath.Join(t.TempDir(), "podiumd")
	_ = os.WriteFile(p, []byte("v1"), 0o755)
	m := versao.NovoMonitorDe(p)
	ini := time.Now()
	s := montarSaude(hook.Saude{OK: true}, m, ini, nil, api.BackupSaude{Ok: true})
	if !s.HooksOK || s.UltimoHookEm != nil || s.VersaoDivergente || s.VersaoRodando == "" || s.VersaoRodando != s.VersaoInstalada {
		t.Fatalf("recém-iniciado: %+v", s)
	}
	_ = os.WriteFile(p, []byte("v2 diferente"), 0o755) // o instalador trocou o binário e o daemon não foi reiniciado
	agora := time.Now()
	s = montarSaude(hook.Saude{OK: false, UltimoHookEm: agora, Reparos: 2}, m, ini, nil, api.BackupSaude{})
	if s.HooksOK || s.UltimoHookEm == nil || s.SocketReparos != 2 || !s.VersaoDivergente || s.VersaoRodando == s.VersaoInstalada {
		t.Fatalf("daemon velho + hooks fora: %+v", s)
	}
}

// Plano 33: o rótulo do launchd (XPC_SERVICE_NAME) sozinho NÃO prova "sou o daemon do launchd": ele é herdado pelas sessões filhas.
// Só o marcador explícito do plist vale.
func TestRotuloHerdadoDoLaunchdNaoLiberaAPastaReal(t *testing.T) {
	home := func() (string, error) { return "/Users/x", nil }
	herdado := func(k string) string {
		if k == "XPC_SERVICE_NAME" {
			return "com.podium.podiumd"
		}
		return ""
	}
	if d, err := resolverPasta(herdado, home, "/tmp/go-build/b001/exe/podiumd", true); err == nil {
		t.Fatalf("filha herdando XPC_SERVICE_NAME resolveu a pasta real: %q", d)
	}
	plist := func(k string) string {
		if k == marcadorLaunchd {
			return "1"
		}
		return ""
	}
	if d, err := resolverPasta(plist, home, "/x/podiumd", true); err != nil || d != "/Users/x/Library/Application Support/Podium" {
		t.Fatalf("daemon do plist foi recusado: %q %v", d, err)
	}
}

// O daemon lê o marcador e o REMOVE do próprio ambiente: nenhum subprocesso (git, claude, login, renovação) o herda, mesmo os que
// usam os.Environ() direto.
func TestConsumirMarcadorLaunchdTiraDoAmbiente(t *testing.T) {
	t.Setenv(marcadorLaunchd, "1")
	t.Setenv("XPC_SERVICE_NAME", "com.podium.podiumd")
	if !consumirMarcadorLaunchd() {
		t.Fatal("marcador presente deveria valer na primeira leitura")
	}
	if os.Getenv(marcadorLaunchd) != "" || os.Getenv("XPC_SERVICE_NAME") != "" {
		t.Fatalf("marcadores continuam no ambiente: %q %q", os.Getenv(marcadorLaunchd), os.Getenv("XPC_SERVICE_NAME"))
	}
}

type avisosFalsos struct {
	r        []api.AvisoRetido
	silencio bool
}

func (a avisosFalsos) AvisosRetidos() []api.AvisoRetido    { return a.r }
func (a avisosFalsos) HooksSilenciosos(time.Duration) bool { return a.silencio }

func TestMontarSaudeTrazAvisosRetidosEHooksSilenciosos(t *testing.T) {
	m := versao.NovoMonitorDe(filepath.Join(t.TempDir(), "podiumd"))
	s := montarSaude(hook.Saude{OK: true}, m, time.Now(), avisosFalsos{r: []api.AvisoRetido{{MaeID: "m", Filhas: 2, Motivo: "hooks_fora"}}, silencio: true}, api.BackupSaude{})
	if !s.HooksSilenciosos || len(s.AvisosRetidos) != 1 || s.AvisosRetidos[0].Filhas != 2 {
		t.Fatalf("saúde sem os avisos retidos: %+v", s)
	}
	if s := montarSaude(hook.Saude{OK: true}, m, time.Now(), nil, api.BackupSaude{}); s.AvisosRetidos == nil || s.HooksSilenciosos {
		t.Fatalf("sem fonte: quer lista vazia (JSON []), não null, e sem silêncio: %+v", s)
	}
}
