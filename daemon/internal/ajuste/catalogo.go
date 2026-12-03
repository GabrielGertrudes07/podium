// Package ajuste é o armazenamento e o contrato das Configurações v2 (plano 210; desenho das Configurações). Três partes:
// o catálogo (cada ajuste declarado UMA vez, em Go, com texto e validação), as tabelas ajuste/ajuste_evento (valor por escopo,
// histórico e desfazer; só o daemon escreve) e as rotas /v1/config*. Nesta versão a gravação é DUPLA: o que é ajuste antigo
// também é escrito na tabela meta (legado.go), de modo que o código que ainda lê a meta e um binário anterior (depois de um
// rollback) enxergam o valor atual.
package ajuste

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Item é um ajuste do catálogo (o mesmo tipo do contrato: o app desenha a tela a partir dele).
type Item = api.ConfigItem

// Opcao é uma opção de escolha ou lista.
type Opcao = api.ConfigOpcao

// Limites de texto do catálogo (desenho das Configurações).
const (
	MaxRotulo = 40
	MaxTexto  = 160
)

// Secoes são as seções da tela que o catálogo desta versão preenche (as demais entram com os planos seguintes).
func Secoes() []api.ConfigSecao {
	return []api.ConfigSecao{
		{ID: "automacao", Rotulo: "Ações automáticas", Explicacao: "O que o Podium pode fazer sozinho, sem esperar você, e o que ele deve perguntar antes."},
		{ID: "sessoes", Rotulo: "Sessões", Explicacao: "Como as sessões dos agentes são conduzidas: orquestração, contexto e orçamento."},
		{ID: "notificacoes", Rotulo: "Notificações", Explicacao: "Quando e com que pressa o Podium avisa você."},
		{ID: "custo", Rotulo: "Custo", Explicacao: "Tetos de gasto das rotinas que o Podium roda por conta própria."},
		{ID: "sistema", Rotulo: "Sistema", Explicacao: "O Podium e o Mac em que ele roda: repouso, versão e conexão."},
		{ID: "projeto", Rotulo: "Projeto", Explicacao: "Ajustes que mudam de um repositório para outro."},
	}
}

func f(v float64) *float64 { return &v }

var opcoesAutomacao = []Opcao{
	{ID: api.AutoPerguntar, Rotulo: "Perguntar", Explicacao: "O Podium coloca um aviso na fila e espera o seu sim ou não."},
	{ID: api.AutoSempre, Rotulo: "Sempre", Explicacao: "O Podium faz sozinho e registra o motivo no histórico."},
	{ID: api.AutoNunca, Rotulo: "Nunca", Explicacao: "O Podium não faz e também não pergunta."},
}

// papeisBusca são os papéis que aceitam a busca de ferramentas sob demanda (esquemas carregados só quando precisam).
var papeisBusca = []Opcao{
	{ID: "revisora", Rotulo: "Revisora", Explicacao: "Lê o diff do PR e aponta problemas."},
	{ID: "integradora", Rotulo: "Integradora", Explicacao: "Junta os PRs de um lote e confere se tudo passa."},
	{ID: "executora", Rotulo: "Executora", Explicacao: "Faz o trabalho de um plano."},
	{ID: "orquestradora", Rotulo: "Orquestradora", Explicacao: "Conversa com você, divide o trabalho e delega."},
	{ID: "planejadora", Rotulo: "Planejadora", Explicacao: "Escreve os planos de um esforço."},
	{ID: "decisora", Rotulo: "Decisora", Explicacao: "Resolve impasses do ciclo sem incomodar você."},
	{ID: "comum", Rotulo: "Sessão comum", Explicacao: "Sessão aberta por você, sem papel no ciclo."},
}

type textosAuto struct{ rotulo, explicacao, efeito, custo string }

// automacoes: um texto por tipo. A ordem é a da API antiga (api.AutoEncerrarConcluida…). O padrão é "perguntar", salvo revisar_pr e via_rapida.
var automacoes = []struct {
	tipo string
	t    textosAuto
}{
	{api.AutoEncerrarConcluida, textosAuto{"Encerrar sessão que terminou", "Quando o trabalho de uma sessão acaba, o Podium pode encerrá-la para liberar espaço.", "Com “Sempre”, sessões concluídas somem da lista de vivas sozinhas.", "Nenhum: a conversa fica salva no histórico."}},
	{api.AutoRotacionar, textosAuto{"Trocar sessão cheia por uma nova", "Quando o contexto da sessão enche, o Podium abre uma sessão nova que continua de onde ela parou.", "Com “Sempre”, o contexto cheio é resolvido sem você, no fim do turno.", "A sessão nova relê o resumo e gasta um pouco de cota para se situar."}},
	{api.AutoAbrirPlanos, textosAuto{"Abrir as executoras dos planos", "Depois que você aprova os planos de um esforço, o Podium abre uma executora para cada plano.", "Com “Sempre”, aprovar os planos já começa o trabalho.", "Várias sessões rodam ao mesmo tempo e gastam cota em paralelo."}},
	{api.AutoIntegradora, textosAuto{"Abrir a integradora ao final", "Quando todas as executoras terminam, o Podium abre a sessão que junta os PRs do lote.", "Com “Sempre”, a integração começa assim que o último plano acaba.", "Uma sessão a mais gasta cota para conferir o lote."}},
	{api.AutoTrocarOrquestradora, textosAuto{"Trocar a orquestradora cheia", "Quando o contexto da orquestradora enche, o Podium abre outra que assume o esforço.", "Com “Sempre”, a troca acontece sozinha, sem perder o fio do trabalho.", "A nova orquestradora relê o estado do esforço e gasta cota para se situar."}},
	{api.AutoContinuarSessao, textosAuto{"Mandar “continue” à sessão parada", "Se a sessão parar no meio do trabalho, o Podium escreve “continue” para ela.", "Com “Sempre”, sessões que travaram por erro passageiro seguem sozinhas.", "Pode gastar cota se a sessão parou por um motivo que não passa."}},
	{api.AutoTrocarConta, textosAuto{"Trocar de conta quando a cota acaba", "Se a cota da conta termina, o Podium continua a sessão em outra conta do mesmo provedor.", "Com “Sempre”, o trabalho não para por falta de cota.", "Gasta a cota de outra conta sua, sem pedir de novo."}},
	{api.AutoRevisarPR, textosAuto{"Revisar o PR da executora", "Quando a executora reporta um PR, o Podium pede a uma revisora que leia o diff.", "Com “Sempre”, todo PR chega com uma revisão pronta.", "Cada revisão gasta uma pequena quantia (limitada por um teto curto)."}},
	{api.AutoReiniciarOcioso, textosAuto{"Reiniciar o Podium com versão nova", "Quando há uma versão nova instalada, o Podium pode reiniciar sozinho para passar a usá-la.", "Com “Esperar os turnos”, ele segura os turnos novos e reinicia quando os atuais terminam.", "Reiniciar sem esperar interrompe turnos em andamento."}},
	{api.AutoMergearLote, textosAuto{"Mesclar o lote de PRs", "Depois da verificação completa, o Podium pode mesclar todos os PRs do lote de uma vez.", "Com “Sempre”, o lote verde entra na branch principal sem esperar você.", "Mesclar é difícil de desfazer: só vale se você confia na verificação."}},
	{api.AutoViaRapida, textosAuto{"Via rápida para mudança pequena de app", "PRs que mexem só na interface (pasta app/src) podem pular a integradora.", "Com “Sempre”, mudança pequena vai direto, sem o lote.", "Pula uma conferência extra; o merge ainda segue o ajuste de mesclar o lote."}},
}

// padraoAutomacao replica automacao.padraoDe: perguntar, salvo a revisão do PR e a via rápida (ligadas por padrão). Um teste prende as duas.
func padraoAutomacao(tipo string) string {
	if tipo == api.AutoRevisarPR || tipo == api.AutoViaRapida {
		return api.AutoSempre
	}
	return api.AutoPerguntar
}

// Catalogo devolve os ajustes desta versão, na ordem em que a tela os mostra. Texto novo exige passar em ValidarCatalogo.
func Catalogo() []Item {
	var out []Item
	for _, a := range automacoes {
		it := Item{
			Chave: "automacao." + a.tipo, Secao: "automacao", Grupo: "Ações automáticas", Tipo: api.ConfigTipoEscolha, Padrao: padraoAutomacao(a.tipo),
			Opcoes: append([]Opcao(nil), opcoesAutomacao...), Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelBasico,
			Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo: a.t.rotulo, Explicacao: a.t.explicacao, Efeito: a.t.efeito, Custo: a.t.custo,
		}
		if a.tipo == api.AutoReiniciarOcioso {
			it.Opcoes = append(it.Opcoes, Opcao{ID: api.AutoDreno, Rotulo: "Esperar os turnos", Explicacao: "O Podium segura os turnos novos e reinicia quando os que estão rodando terminarem (espera até 15 minutos)."})
		}
		out = append(out, it)
	}
	out = append(out,
		Item{
			Chave: "sessoes.orquestracao_auto", Secao: "sessoes", Grupo: "Orquestração", Tipo: api.ConfigTipoEscolha, Padrao: api.OrchAutoLigada,
			Opcoes: []Opcao{
				{ID: api.OrchAutoLigada, Rotulo: "Ligada", Explicacao: "A sessão decide sozinha virar orquestradora e avisa você no chat."},
				{ID: api.OrchAutoPerguntar, Rotulo: "Perguntar", Explicacao: "A sessão pergunta a você antes de virar orquestradora."},
				{ID: api.OrchAutoDesligada, Rotulo: "Desligada", Explicacao: "Só vira orquestradora a sessão que você marcar."},
			},
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaNovasSessoes, Requer: []string{},
			Rotulo:     "Orquestração automática",
			Explicacao: "Uma sessão pode perceber que o trabalho é grande e passar a dividi-lo entre várias executoras.",
			Efeito:     "Vale para sessões abertas depois da mudança; as que já estão abertas só param de poder virar orquestradora.",
			Custo:      "Orquestrar usa várias sessões ao mesmo tempo e gasta mais cota.",
		},
		Item{
			Chave: "sessoes.retomada_auto", Secao: "sessoes", Grupo: "Orquestração", Tipo: api.ConfigTipoBool, Padrao: true,
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Retomar sessão após erro de API",
			Explicacao: "Se a API do agente falhar no meio do turno, o Podium manda a sessão continuar.",
			Efeito:     "Desligar cancela as retomadas já marcadas; a sessão passa a esperar você.",
			Custo:      "No máximo 3 retomadas por hora por sessão; cada uma gasta um pouco de cota.",
		},
		Item{
			Chave: "sessoes.tolerancia_orcamento", Secao: "sessoes", Grupo: "Orçamento", Tipo: api.ConfigTipoDecimal, Padrao: 1.0, Min: f(1), Max: f(1.5), Unidade: "×",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Tolerância do orçamento",
			Explicacao: "Quanto a orquestradora pode aumentar sozinha o orçamento de uma executora, em múltiplos do valor inicial.",
			Efeito:     "Com 1,2, uma executora com US$ 10 pode chegar a US$ 12 sem pedir a você. Só você passa disso.",
			Custo:      "Valores maiores deixam o gasto subir sem aviso até o novo limite.",
		},
		Item{
			Chave: "sessoes.teto_contexto", Secao: "sessoes", Grupo: "Contexto", Tipo: api.ConfigTipoInteiro, Padrao: int64(150000), Min: f(100000), Max: f(1000000), Unidade: "tokens",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Teto de contexto",
			Explicacao: "Quanto a conversa de uma sessão pode crescer antes de o Podium trocá-la por uma sessão nova.",
			Efeito:     "Passou do teto, a sessão grava o estado e para; ao parar, uma sessão nova continua o trabalho.",
			Custo:      "Teto alto gasta mais: cada turno relê a conversa inteira. Abaixo de 100 mil trocar não compensa.",
		},
		Item{
			Chave: "sessoes.teto_executora", Secao: "sessoes", Grupo: "Contexto", Tipo: api.ConfigTipoInteiro, Padrao: int64(150000), Min: f(100000), Max: f(1000000), Unidade: "tokens",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Teto de contexto das executoras",
			Explicacao: "O mesmo teto, só para as executoras de plano, que costumam fazer trabalho longo e repetitivo.",
			Efeito:     "Passou do teto, a executora grava o estado, para, e uma sessão nova segue o plano.",
			Custo:      "Teto alto gasta mais cota por turno; teto baixo troca mais vezes de sessão.",
		},
		Item{
			Chave: "sessoes.busca_ferramentas_papeis", Secao: "sessoes", Grupo: "Contexto", Tipo: api.ConfigTipoLista, Padrao: []string{"revisora", "integradora"}, Opcoes: papeisBusca,
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaNovasSessoes, Requer: []string{},
			Rotulo:     "Busca de ferramentas por papel",
			Explicacao: "Nos papéis marcados, o agente carrega a descrição de cada ferramenta só quando precisa dela.",
			Efeito:     "Vale para sessões novas desses papéis; elas começam com menos texto e gastam menos cota.",
			Custo:      "O agente faz uma busca extra na primeira vez que usa cada ferramenta.",
		},
		Item{
			Chave: "notificacoes.janela_aviso_s", Secao: "notificacoes", Grupo: "Avisos no celular", Tipo: api.ConfigTipoDuracao, Padrao: int64(90), Min: f(1), Max: f(3600), Unidade: "s",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaProximoInicio, Requer: []string{},
			Rotulo:     "Janela do lote de avisos",
			Explicacao: "O Podium junta os avisos que chegam dentro desta janela e manda um só, para não encher o seu celular.",
			Efeito:     "Vale na próxima vez que o Podium iniciar. Janela maior = menos notificações, mais atrasadas.",
			Custo:      "Nenhum em dinheiro; um aviso pode chegar com até esse tempo de atraso.",
		},
		Item{
			Chave: "notificacoes.aviso_urgente_s", Secao: "notificacoes", Grupo: "Avisos no celular", Tipo: api.ConfigTipoDuracao, Padrao: int64(1), Min: f(1), Max: f(3600), Unidade: "s",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelAvancado, Aplica: api.ConfigAplicaProximoInicio, Requer: []string{},
			Rotulo:     "Espera dos avisos urgentes",
			Explicacao: "Quanto o Podium espera antes de mandar um aviso urgente (quando uma sessão precisa de você agora).",
			Efeito:     "Vale na próxima vez que o Podium iniciar. Nunca passa da janela do lote de avisos.",
			Custo:      "Nenhum em dinheiro; esperar mais pode juntar vários urgentes num só aviso.",
		},
		Item{
			Chave: "custo.funcionarios_teto_global_mes_usd", Secao: "custo", Grupo: "Funcionários", Tipo: api.ConfigTipoDecimal, Padrao: 15.0, Min: f(0), Max: f(100000), Unidade: "US$",
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Teto mensal dos funcionários",
			Explicacao: "Quanto, no total, os funcionários (rotinas automáticas do Podium) podem gastar por mês.",
			Efeito:     "Ao chegar no teto, todos os funcionários pausam até o mês seguinte. Zero = sem teto.",
			Custo:      "É o próprio limite de gasto: sem teto, nada impede a conta de subir.",
		},
		Item{
			Chave: "sistema.repouso_automatico", Secao: "sistema", Grupo: "Repouso do Mac", Tipo: api.ConfigTipoBool, Padrao: true,
			Escopos: []string{api.ConfigEscopoInstalacao}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaAgora, Requer: []string{},
			Rotulo:     "Manter o Mac acordado no trabalho",
			Explicacao: "Enquanto houver uma sessão trabalhando, o Podium impede o Mac de entrar em repouso (usa o caffeinate do macOS).",
			Efeito:     "Desligar deixa o Mac dormir no tempo normal, mesmo com um agente no meio do turno; o turno pode parar.",
			Custo:      "Ligado gasta mais bateria no notebook. Não impede o Mac de dormir se você fechar a tampa.",
		},
		Item{
			Chave: "projeto.comando_teste_afetado", Secao: "projeto", Grupo: "Comandos", Tipo: api.ConfigTipoTexto, Padrao: "",
			Escopos: []string{api.ConfigEscopoProjeto}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaNovasSessoes, Requer: []string{},
			Rotulo:     "Comando de teste do que mudou",
			Explicacao: "O comando que roda só os testes do que a executora alterou neste repositório.",
			Efeito:     "Fica guardado para este repositório; as skills de teste do Podium passam o comando às executoras.",
			Custo:      "Nenhum: é só um texto.",
		},
		Item{
			Chave: "projeto.comando_verificacao", Secao: "projeto", Grupo: "Comandos", Tipo: api.ConfigTipoTexto, Padrao: "",
			Escopos: []string{api.ConfigEscopoProjeto}, Nivel: api.ConfigNivelBasico, Aplica: api.ConfigAplicaNovasSessoes, Requer: []string{},
			Rotulo:     "Comando de verificação completa",
			Explicacao: "O comando que confere o repositório inteiro antes de juntar os PRs de um lote.",
			Efeito:     "Fica guardado para este repositório; a integradora usa para decidir se o lote pode entrar.",
			Custo:      "Nenhum: é só um texto. Um comando lento deixa a integração mais lenta.",
		},
	)
	return out
}

func comprimento(s string) int { return utf8.RuneCountInString(s) }

// jargao são termos internos que não podem aparecer nos textos sem explicação; "rotacionar" só vale junto de "sessão nova".
var jargao = []string{"handover", "preflight", "worktree", "mcp", "hook", "token do", "payload"}

// ValidarCatalogo confere o catálogo: chave única e com seção, os quatro textos preenchidos e dentro dos limites, sem jargão solto,
// padrão dentro de Min/Max e das Opcoes. Devolve todos os problemas (vazio = catálogo bom).
func ValidarCatalogo(itens []Item, secoes []api.ConfigSecao) []string {
	var erros []string
	ruim := func(it Item, f string, a ...any) { erros = append(erros, it.Chave+": "+fmt.Sprintf(f, a...)) }
	temSecao := map[string]bool{}
	for _, s := range secoes {
		temSecao[s.ID] = true
	}
	visto := map[string]bool{}
	for _, it := range itens {
		if it.Chave == "" {
			erros = append(erros, "item sem chave")
			continue
		}
		if visto[it.Chave] {
			ruim(it, "chave repetida")
		}
		visto[it.Chave] = true
		if it.Secao == "" || !temSecao[it.Secao] {
			ruim(it, "seção %q não existe", it.Secao)
		}
		if !strings.HasPrefix(it.Chave, it.Secao+".") {
			ruim(it, "a chave deve começar com a seção (%q)", it.Secao+".")
		}
		if it.Grupo == "" {
			ruim(it, "grupo vazio")
		}
		for nome, t := range map[string]string{"rotulo": it.Rotulo, "explicacao": it.Explicacao, "efeito": it.Efeito, "custo": it.Custo} {
			if strings.TrimSpace(t) == "" {
				ruim(it, "texto %s vazio (escreva \"Nenhum\" quando não houver custo)", nome)
				continue
			}
			lim := MaxTexto
			if nome == "rotulo" {
				lim = MaxRotulo
			}
			if comprimento(t) > lim {
				ruim(it, "texto %s com %d caracteres (máximo %d)", nome, comprimento(t), lim)
			}
			baixo := strings.ToLower(t)
			for _, j := range jargao {
				if strings.Contains(baixo, j) {
					ruim(it, "texto %s usa o termo interno %q sem explicar", nome, j)
				}
			}
			if (strings.Contains(baixo, "rotaç") || strings.Contains(baixo, "rotacion")) && !strings.Contains(baixo, "sessão nova") {
				ruim(it, "texto %s fala em rotação sem dizer que é abrir uma “sessão nova”", nome)
			}
		}
		if len(it.Escopos) == 0 {
			ruim(it, "sem escopo")
		}
		for _, e := range it.Escopos {
			if e != api.ConfigEscopoInstalacao && e != api.ConfigEscopoProjeto {
				ruim(it, "escopo %q desconhecido", e)
			}
		}
		if it.Nivel != api.ConfigNivelBasico && it.Nivel != api.ConfigNivelAvancado {
			ruim(it, "nível %q desconhecido", it.Nivel)
		}
		switch it.Aplica {
		case api.ConfigAplicaAgora, api.ConfigAplicaNovasSessoes, api.ConfigAplicaProximaParada, api.ConfigAplicaProximoInicio:
		default:
			ruim(it, "aplica %q desconhecido", it.Aplica)
		}
		if it.Requer == nil {
			ruim(it, "requer deve ser lista (vazia quando não há dependência)")
		}
		if (it.Tipo == api.ConfigTipoEscolha || it.Tipo == api.ConfigTipoLista) && len(it.Opcoes) == 0 {
			ruim(it, "tipo %s sem opções", it.Tipo)
		}
		for _, o := range it.Opcoes {
			if o.ID == "" || o.Rotulo == "" || o.Explicacao == "" || comprimento(o.Explicacao) > MaxTexto {
				ruim(it, "opção %q incompleta ou longa demais", o.ID)
			}
		}
		if it.Min != nil && it.Max != nil && *it.Min > *it.Max {
			ruim(it, "min maior que max")
		}
		if _, msg := validarValor(it, it.Padrao); msg != "" {
			ruim(it, "o padrão é inválido: %s", msg)
		}
	}
	return erros
}
