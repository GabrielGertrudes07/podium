package funcionario

import "testing"

// Plano I5: o ambiente da conta (accSvc.EnvClaude parte do os.Environ do daemon) só pode entregar CLAUDE_CONFIG_DIR ao claude do funcionário.
func TestConfigDaContaSoDeixaPassarOCaminhoDaConta(t *testing.T) {
	env := []string{"PATH=/usr/bin", "GH_TOKEN=x", "GITHUB_TOKEN=y", "AWS_SECRET_ACCESS_KEY=z", "ANTHROPIC_API_KEY=k", "PODIUM_TOKEN=p", "CLAUDE_CONFIG_DIR=/c/1", "CLAUDE_CODE_OAUTH_TOKEN=o"}
	got := configDaConta(env)
	if len(got) != 1 || got[0] != "CLAUDE_CONFIG_DIR=/c/1" {
		t.Fatalf("configDaConta = %v, quer só CLAUDE_CONFIG_DIR=/c/1", got)
	}
}
