package session

import (
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// Versões dos artifacts do chat (plano 67d): cada gravação do agente sobe a versão no evento `artifact`; aqui fica a cópia do
// conteúdo daquela versão (em memória, com teto), para o painel abrir as anteriores depois que o arquivo mudou.

func (m *Manager) versoesDeArtifact() *artifact.Versoes {
	if v := m.artVersoes.Load(); v != nil {
		return v
	}
	m.artVersoes.CompareAndSwap(nil, artifact.NovasVersoes(0, 0))
	return m.artVersoes.Load()
}

// guardarVersaoArtifact copia o conteúdo recém-gravado (já validado pelo mesmo caminho da rota). Falha = versão não guardada
// (o painel mostra "versão antiga indisponível"); nunca derruba o chat.
func (m *Manager) guardarVersaoArtifact(sessao, dir string, a *api.ChatArtifactEvent) {
	f, err := artifact.Abrir(dir, a.Path)
	if err != nil {
		return
	}
	m.versoesDeArtifact().Guardar(sessao, a.ID, a.Version, a.Path, f.Dados)
}

// ArtifactVersao devolve o caminho e os bytes da versão n guardada de um artifact da sessão.
func (m *Manager) ArtifactVersao(sessao, art string, n int) (string, []byte, bool) {
	return m.versoesDeArtifact().Obter(sessao, art, n)
}
