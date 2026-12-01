package api

// Plano 25: conectores (MCP) por sessão e lista de skills. Contrato fixo com o app (plano 26); mudou, registre em
// .podium/esforcos/podium/COORDENACAO.md.

// Origens de um conector.
const (
	ConectorOrigemClaudeAI = "claude.ai" // conector da conta do usuário no claude.ai (nome "claude.ai X")
	ConectorOrigemUsuario  = "usuario"   // servidor do ~/.claude.json (escopo usuário ou local)
	ConectorOrigemProjeto  = "projeto"   // servidor do .mcp.json da pasta
	ConectorOrigemPlugin   = "plugin"    // servidor que um plugin instalado traz
)

// Estados de um conector.
const (
	ConectorOK           = "ok"
	ConectorErro         = "erro"
	ConectorPrecisaLogin = "precisa_login"
)

// Quando uma troca de conector vale.
const (
	AplicaAgora        = "agora"         // a sessão estava parada (ou encerrada): vale já, reabrindo com resume
	AplicaProximoTurno = "proximo_turno" // a sessão trabalha: vale quando o turno terminar; o turno em andamento nunca é cortado
)

// Conector é um item de GET /v1/sessions/{id}/connectors. Nunca leva URL, comando, env nem header do servidor.
type Conector struct {
	ID     string `json:"id"`
	Nome   string `json:"nome"`
	Origem string `json:"origem"`
	Ligado bool   `json:"ligado"`
	Estado string `json:"estado"`
	Aviso  string `json:"aviso,omitempty"`
}

// ConectorLigarRequest é o corpo de PUT /v1/sessions/{id}/connectors/{connId}.
type ConectorLigarRequest struct {
	Ligado bool `json:"ligado"`
}

// ConectorLigarResponse diz quando a troca vale (AplicaAgora ou AplicaProximoTurno).
type ConectorLigarResponse struct {
	AplicaEm string `json:"aplica_em"`
}

// ConectorAutenticarResponse é a resposta de POST /v1/sessions/{id}/connectors/{connId}/autenticar. URL (quando há) o app abre no
// navegador; Instrucao é o texto para o dono, sempre presente. Sem URL, a instrução diz o que fazer em vez do link.
type ConectorAutenticarResponse struct {
	URL       string `json:"url,omitempty"`
	Instrucao string `json:"instrucao"`
}

// Origens de uma skill.
const (
	SkillOrigemUsuario = "usuario"
	SkillOrigemProjeto = "projeto"
	SkillOrigemPlugin  = "plugin"
)

// Skill é um item de GET /v1/skills?session={id}. Nome é o que se digita depois da barra (/nome).
type Skill struct {
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Origem    string `json:"origem"`
}
