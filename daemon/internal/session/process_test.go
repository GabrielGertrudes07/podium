package session

import (
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Defeito nomeado: Resize lia o descritor do PTY enquanto o fim do processo o fechava (data race
// achada no preflight). Com -race, este teste falha se o Resize voltar a correr com o Close.
func TestResizeConcorrenteComOFimDoProcessoNaoCorre(t *testing.T) {
	t.Parallel()
	for i := 0; i < 30; i++ {
		p, err := StartProcess(Command{Path: "/bin/sh", Args: []string{"-c", "exit 0"}}, 80, 24, 1024)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for j := 0; j < 4; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := 0; k < 50; k++ {
					_ = p.Resize(100, 30) // erro depois do fim é esperado; corrida não
				}
			}()
		}
		wg.Wait()
		<-p.Done()
		if err := p.Resize(90, 20); err == nil {
			t.Fatal("Resize depois do fim deveria devolver erro")
		}
	}
}

// Defeito nomeado: o daemon iniciado de dentro de uma sessão do Claude repassava CLAUDECODE,
// CLAUDE_CODE_SESSION_ID e CLAUDE_CONFIG_DIR ao agente filho, que se achava "sessão filha" e não
// gravava a conversa (o resume depois falhava com código 1). O ambiente do filho é montado pelo
// Podium: conta só pelo Launcher, nada herdado do processo que subiu o daemon.
func TestChildEnvNaoHerdaVariaveisDeOutroAgente(t *testing.T) {
	t.Parallel()
	base := []string{
		"PATH=/usr/bin", "HOME=/h", "LANG=pt_BR.UTF-8",
		"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=abc", "CLAUDE_CODE_CHILD_SESSION=1", "CLAUDE_CODE_ENTRYPOINT=cli",
		"CLAUDE_CODE_MESSAGING_TOKEN=segredo", "CLAUDE_PID=9", "CLAUDE_CONFIG_DIR=/outra/conta",
		"CODEX_HOME=/outra/conta", "CODEX_THREAD_ID=t", "CODEX_SANDBOX=seatbelt",
		"ANTHROPIC_API_KEY=sk-x", "ANTHROPIC_AUTH_TOKEN=tok",
	}
	got := childEnv(base, []string{"CLAUDE_CONFIG_DIR=/da/conta", "PODIUM_SESSION_ID=s1"})
	want := []string{"PATH=/usr/bin", "HOME=/h", "LANG=pt_BR.UTF-8", "TERM=xterm-256color", "CLAUDE_CONFIG_DIR=/da/conta", "PODIUM_SESSION_ID=s1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env do filho:\n got  %v\n want %v", got, want)
	}
}

// Plano 33 (revisão do #166): o launchd põe XPC_SERVICE_NAME=com.podium.podiumd no daemon e o plist passa PODIUM_SOB_LAUNCHD=1.
// Defeito nomeado: o ambiente vazava para toda sessão filha, e uma executora que rodava `go run ./cmd/podiumd` passava pela guarda
// da pasta real "como se fosse o launchd". Nenhum marcador do launchd pode chegar ao agente.
func TestChildEnvNaoHerdaMarcadoresDoLaunchd(t *testing.T) {
	t.Parallel()
	base := []string{"PATH=/usr/bin", "XPC_SERVICE_NAME=com.podium.podiumd", "XPC_FLAGS=0x0", "PODIUM_SOB_LAUNCHD=1", "HOME=/h"}
	got := childEnv(base, nil)
	for _, kv := range got {
		if strings.HasPrefix(kv, "XPC_") || strings.HasPrefix(kv, "PODIUM_SOB_LAUNCHD") {
			t.Errorf("marcador do launchd vazou para o filho: %q (env=%v)", kv, got)
		}
	}
}
