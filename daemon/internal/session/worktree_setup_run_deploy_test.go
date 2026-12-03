package session

import "testing"

// Integração lote 8b: as seções [run] (plano 180) e [deploy] (plano 181) convivem no mesmo worktree.toml, em qualquer ordem, sem uma
// engolir as chaves da outra.
func TestWorktreeTomlComRunEDeployJuntos(t *testing.T) {
	for nome, src := range map[string]string{
		"run antes":    "preparar = \"x\"\n[run]\ncomando = \"pnpm dev --port $PORT\"\nporta = 5173\n[deploy]\ncomando = \"scripts/deploy.sh\"\nalvo = \"vps\"\n",
		"deploy antes": "[deploy]\ncomando = \"scripts/deploy.sh\"\nalvo = \"vps\"\n[run]\ncomando = \"pnpm dev --port $PORT\"\nporta = 5173\n",
	} {
		c, err := parseWorktreeConfig(src)
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		if c.Run == nil || c.Run.Comando != "pnpm dev --port $PORT" || c.Run.Porta != 5173 || c.Run.Variavel != "PORT" {
			t.Errorf("%s: [run] = %+v", nome, c.Run)
		}
		if c.DeployErr != nil || c.Deploy == nil || c.Deploy.Comando != "scripts/deploy.sh" {
			t.Errorf("%s: [deploy] = %+v, erro %v", nome, c.Deploy, c.DeployErr)
		}
	}
}
