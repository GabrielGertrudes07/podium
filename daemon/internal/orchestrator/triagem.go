package orchestrator

import "github.com/GabrielGertrudes07/podium/daemon/internal/api"

// RoleAuto é o papel (Config.Role) do MCP de uma sessão de primeiro nível que ainda NÃO é orquestradora (plano 58): ela carrega o MCP do
// Podium desde a abertura, e as ferramentas de orquestrar só valem depois de tornar_orquestradora (o MCP confere a marca no daemon a
// cada chamada, então desmarcar pelo app volta a bloquear sem reiniciar nada).
const RoleAuto = "auto"

// InstrucoesTriagem entram no prompt de sistema de TODA sessão de primeiro nível (ligada ou perguntar), plano 58 e 91.10 (auditoria 96
// §4.5 D: texto único, ~314 B). Relidas em todo turno, então mínimas; os exemplos SIM/NÃO vão só no resultado de tornar_orquestradora.
const InstrucoesTriagem = "Podium: se o pedido tem 2+ frentes independentes, é multi-sistema ou grande demais para um contexto, chame tornar_orquestradora " +
	"(motivo em uma frase); o dono decide num cartão. Pedido simples, pergunta, ajuste ou uma frente só: faça direto. " +
	"Recusa ou sem resposta: faça sozinha e não peça de novo na tarefa."

// ExemplosTriagem vão só no resultado de tornar_orquestradora (não no prompt de toda sessão).
const ExemplosTriagem = "Orquestre quando: 2+ trabalhos independentes (\"corrige o login e também refaz o relatório mensal\"), ou multi-sistema (\"audita os 4 serviços e propõe um plano\"). " +
	"Faça direto: \"renomeia essa função\", \"por que esse teste falha?\", \"implementa o endpoint X\"."

// InstrucoesDaTriagem devolve o texto da instrução de triagem do modo; "" quando a orquestração automática está desligada.
func InstrucoesDaTriagem(modo string) string {
	switch modo {
	case api.OrchAutoLigada, api.OrchAutoPerguntar:
		return InstrucoesTriagem
	}
	return ""
}

// MetodoOrquestracao é o método embutido, mínimo e genérico (nada do ambiente do dono): vai no prompt da orquestradora e é devolvido
// por tornar_orquestradora. É texto do daemon, não skill: o produto nunca escreve no ~/.claude nem no CLAUDE.md do usuário. Quando o
// usuário já tem uma skill de orquestração (SkillDeOrquestracao), o método próprio é omitido e fica só a mecânica.
const MetodoOrquestracao = "Método: (1) uma rodada de perguntas ao dono (pedir_ao_dono) só sobre o irreversível e o ambíguo; o resto, decida e registre. " +
	"(2) Um plano por frente (criar_plano) com arquivos e recursos (sem eles roda em série). (3) Uma executora por plano (criar_sessao plano=...; worktree=true só se outra sessão mexe no mesmo repositório). " +
	"(4) Confira por leitura (ler) e pelo reportar_status delas; não faça o trabalho delas. (5) registrar decisões e entregas. (6) No fim diga ao dono o que foi feito, validado e o que falta."
