package api

// Plano 65: funcionários (núcleo no plano 63). Contrato COMPLETO para as fatias 1 e 2 (campos de analista e leitor já presentes): os
// planos 68–72 não mexem de novo neste arquivo, em docs/types.ts nem na seção "Funcionários" do docs/API.md. Os erros destas rotas
// usam o corpo próprio FuncionarioErro (`{erro, codigo}`), não o ErrorEnvelope das demais.

// Tipos de funcionário.
const (
	FuncTipoScript   = "script"
	FuncTipoAnalista = "analista" // plano 70 (hoje: 422 tipo_indisponivel)
	FuncTipoLeitor   = "leitor"   // plano 72 (hoje: 422 tipo_indisponivel)
)

// Estados de um funcionário.
const (
	FuncEstadoRascunho   = "rascunho"
	FuncEstadoAtivo      = "ativo"
	FuncEstadoPausado    = "pausado"
	FuncEstadoAposentado = "aposentado"
)

// Estados de uma execução.
const (
	FuncExecAgendada       = "agendada"
	FuncExecRodando        = "rodando"
	FuncExecEntregue       = "entregue"
	FuncExecSemNovidade    = "sem_novidade"
	FuncExecFalhouTemp     = "falhou_temporaria"
	FuncExecFalhouDef      = "falhou_definitiva"
	FuncExecTetoEstourado  = "teto_estourado"
	FuncExecPrazoEstourado = "prazo_estourado"
	FuncExecPuladaSobrepos = "pulada_sobreposicao"
	FuncExecPuladaCota     = "pulada_cota"
	FuncExecAdiadaReinicio = "adiada_reinicio"
	FuncExecInterrompida   = "interrompida_reinicio"
	FuncExecPerdida        = "perdida"
	FuncExecCancelada      = "cancelada"
)

// Gatilhos de uma execução.
const (
	FuncGatAgenda      = "agenda"
	FuncGatManual      = "manual"
	FuncGatTeste       = "teste"
	FuncGatRecuperacao = "recuperacao"
)

// Códigos de FuncionarioErro.
const (
	FuncErrCorpoInvalido      = "corpo_invalido"      // 400: JSON malformado ou campo desconhecido
	FuncErrIdentidadeInvalida = "identidade_invalida" // 400: avatar ou cor com mais de 32 caracteres ou fora de [a-z0-9-]
	FuncErrInvalido           = "invalido"            // 422: valor que o núcleo recusa (a frase em `erro` diz qual)
	FuncErrInstrucoesGrandes  = "instrucoes_grandes"  // 422: instruções acima de 8 KB
	FuncErrTipoIndisponivel   = "tipo_indisponivel"   // 422: analista/leitor em POST/PATCH até os planos 70/72
	FuncErrNaoEncontrado      = "nao_encontrado"      // 404
	FuncErrRodando            = "rodando"             // 409: já há execução em andamento (com `desde`)
	FuncErrIndisponivel       = "indisponivel"        // 501: conversa com a entrega, até o plano 69
	FuncErrInterno            = "interno"             // 500
)

// FuncionarioErro é o corpo de erro das rotas /v1/funcionarios*. Desde só vem em `rodando` (RFC 3339 UTC).
type FuncionarioErro struct {
	Erro   string `json:"erro"`
	Codigo string `json:"codigo"`
	Desde  string `json:"desde,omitempty"`
}

// Funcionario é um item de GET /v1/funcionarios. Campos opcionais vazios ficam de fora.
type Funcionario struct {
	ID                   string   `json:"id"`
	Nome                 string   `json:"nome"`
	Papel                string   `json:"papel,omitempty"`
	Instrucoes           string   `json:"instrucoes,omitempty"`
	Tipo                 string   `json:"tipo"`
	ComandoColeta        string   `json:"comando_coleta,omitempty"` // tipo script
	Modelo               string   `json:"modelo,omitempty"`         // analista
	Esforco              string   `json:"esforco,omitempty"`        // analista
	Conta                string   `json:"conta,omitempty"`          // analista
	Pasta                string   `json:"pasta,omitempty"`
	PerfilLeitura        string   `json:"perfil_leitura,omitempty"` // leitor
	PastasLeitura        []string `json:"pastas_leitura,omitempty"` // leitor
	AgendaCron           string   `json:"agenda_cron,omitempty"`
	Fuso                 string   `json:"fuso"`
	PoliticaPerdida      string   `json:"politica_perdida"` // recuperar_uma | pular
	JanelaRecuperacaoS   int      `json:"janela_recuperacao_s"`
	PrazoS               int      `json:"prazo_s"`
	TetoExecucaoUSD      float64  `json:"teto_execucao_usd"`
	TetoDiaUSD           float64  `json:"teto_dia_usd"`
	TetoMesUSD           float64  `json:"teto_mes_usd"`
	Avatar               string   `json:"avatar,omitempty"` // id da galeria do app (até 32, [a-z0-9-])
	Cor                  string   `json:"cor,omitempty"`    // token da paleta (até 32, [a-z0-9-])
	Aviso                string   `json:"aviso"`            // sempre | so_alerta | nunca
	ConversaInatividadeS int      `json:"conversa_inatividade_s"`
	Estado               string   `json:"estado"`
	MotivoPausa          string   `json:"motivo_pausa,omitempty"`
	Versao               int      `json:"versao"`
	FalhasSeguidas       int      `json:"falhas_seguidas"`
	ProximaExecucao      string   `json:"proxima_execucao,omitempty"`
	CriadoEm             string   `json:"criado_em"`
	AtualizadoEm         string   `json:"atualizado_em"`
}

// FuncionarioLista é a resposta de GET /v1/funcionarios.
type FuncionarioLista struct {
	Funcionarios []Funcionario `json:"funcionarios"`
}

// FuncionarioEntrada é o corpo de POST /v1/funcionarios (criar) e PATCH /v1/funcionarios/{id} (editar). Todo campo é ponteiro: no PATCH,
// ausente = não mexe; no POST, ausente = padrão. `tipo` só vale no POST (no PATCH tem de ser o atual). Cada edição soma 1 à versão e vale
// a partir da próxima execução.
type FuncionarioEntrada struct {
	Nome                 *string   `json:"nome,omitempty"`
	Papel                *string   `json:"papel,omitempty"`
	Instrucoes           *string   `json:"instrucoes,omitempty"` // até 8 KB
	Tipo                 *string   `json:"tipo,omitempty"`
	ComandoColeta        *string   `json:"comando_coleta,omitempty"`
	Modelo               *string   `json:"modelo,omitempty"`
	Esforco              *string   `json:"esforco,omitempty"`
	Conta                *string   `json:"conta,omitempty"`
	Pasta                *string   `json:"pasta,omitempty"`
	PerfilLeitura        *string   `json:"perfil_leitura,omitempty"`
	PastasLeitura        *[]string `json:"pastas_leitura,omitempty"`
	AgendaCron           *string   `json:"agenda_cron,omitempty"`
	Fuso                 *string   `json:"fuso,omitempty"`
	PoliticaPerdida      *string   `json:"politica_perdida,omitempty"`
	JanelaRecuperacaoS   *int      `json:"janela_recuperacao_s,omitempty"`
	PrazoS               *int      `json:"prazo_s,omitempty"`
	TetoExecucaoUSD      *float64  `json:"teto_execucao_usd,omitempty"`
	TetoDiaUSD           *float64  `json:"teto_dia_usd,omitempty"`
	TetoMesUSD           *float64  `json:"teto_mes_usd,omitempty"`
	Aviso                *string   `json:"aviso,omitempty"`
	ConversaInatividadeS *int      `json:"conversa_inatividade_s,omitempty"`
	Avatar               *string   `json:"avatar,omitempty"` // até 32, [a-z0-9-]; "" limpa
	Cor                  *string   `json:"cor,omitempty"`    // até 32, [a-z0-9-]; "" limpa
}

// FuncionarioEstadoRequest é o corpo de POST /v1/funcionarios/{id}/estado (ativo, pausado ou aposentado; aposentar é definitivo).
type FuncionarioEstadoRequest struct {
	Estado string `json:"estado"`
}

// FuncionarioExecutarRequest é o corpo (opcional) de POST /v1/funcionarios/{id}/executar. Teste = execução de teste (vale em rascunho).
type FuncionarioExecutarRequest struct {
	Teste bool `json:"teste,omitempty"`
}

// FuncionarioExecucao é uma execução. Entrega (o texto entregue) só vem em GET /v1/funcionarios/execucoes/{eid}.
type FuncionarioExecucao struct {
	ID               string  `json:"id"`
	FuncionarioID    string  `json:"funcionario_id"`
	Versao           int     `json:"versao"` // versão do funcionário com que a execução começou
	Gatilho          string  `json:"gatilho"`
	AgendadaPara     string  `json:"agendada_para,omitempty"`
	IniciouEm        string  `json:"iniciou_em,omitempty"`
	TerminouEm       string  `json:"terminou_em,omitempty"`
	Estado           string  `json:"estado"`
	ClasseFalha      string  `json:"classe_falha,omitempty"`
	Motivo           string  `json:"motivo,omitempty"`
	CustoUSD         float64 `json:"custo_usd"`
	TokensIn         int     `json:"tokens_in"`
	TokensOut        int     `json:"tokens_out"`
	Conta            string  `json:"conta,omitempty"`
	Alertas          string  `json:"alertas,omitempty"`
	AvisoFalhou      bool    `json:"aviso_falhou"`
	SessaoConversaID string  `json:"sessao_conversa_id,omitempty"`
	Entrega          string  `json:"entrega,omitempty"`
}

// FuncionarioExecucoes é a resposta de GET /v1/funcionarios/{id}/execucoes (da mais nova para a mais antiga). ProximoAntes, quando
// presente, vai em `?antes=` para a página seguinte.
type FuncionarioExecucoes struct {
	Execucoes    []FuncionarioExecucao `json:"execucoes"`
	ProximoAntes string                `json:"proximo_antes,omitempty"`
}

// FuncionarioCadernoItem é uma linha do caderno de memória. Origem: execucao | conversa | dono.
type FuncionarioCadernoItem struct {
	ID         string `json:"id"`
	CriadoEm   string `json:"criado_em"`
	Origem     string `json:"origem"`
	ExecucaoID string `json:"execucao_id,omitempty"`
	Texto      string `json:"texto"`
}

// FuncionarioCaderno é a resposta de GET /v1/funcionarios/{id}/caderno: o caderno (do mais novo ao mais antigo), as notas do dono e o cursor.
type FuncionarioCaderno struct {
	Itens  []FuncionarioCadernoItem `json:"itens"`
	Notas  string                   `json:"notas"`
	Cursor string                   `json:"cursor"`
}

// FuncionarioNotasRequest é o corpo de PUT /v1/funcionarios/{id}/notas (até 2 KB; sobrescreve).
type FuncionarioNotasRequest struct {
	Notas string `json:"notas"`
}

// FuncionarioConversa é a resposta de POST /v1/funcionarios/execucoes/{eid}/conversa (plano 69: abre a sessão de conversa, ou devolve a que já existe).
type FuncionarioConversa struct {
	SessionID string `json:"session_id"`
}

// FuncionariosResumo é a resposta de GET /v1/funcionarios/resumo. TetoGlobalMesUSD 0 = sem teto.
type FuncionariosResumo struct {
	GastoMesUSD      float64 `json:"gasto_mes_usd"`
	TetoGlobalMesUSD float64 `json:"teto_global_mes_usd"`
	Atrasados        int     `json:"atrasados"` // ativos cuja próxima execução venceu há mais de 2 min sem rodar
	Rodando          int     `json:"rodando"`
}

// FuncionarioTetoGlobalRequest é o corpo de PUT /v1/funcionarios/teto-global (US$ por mês; 0 = sem teto).
type FuncionarioTetoGlobalRequest struct {
	TetoGlobalMesUSD float64 `json:"teto_global_mes_usd"`
}

// Eventos WS dos funcionários (data = FuncionarioEvento).
const (
	EventFuncionarioAlterado          = "funcionario.alterado" // criado, editado ou mudou de estado
	EventFuncionarioExecucaoIniciada  = "funcionario.execucao_iniciada"
	EventFuncionarioExecucaoTerminada = "funcionario.execucao_terminada"
	EventFuncionarioPausado           = "funcionario.pausado"   // pausa (do dono ou automática, por falhas seguidas)
	EventFuncionarioNaoRodou          = "funcionario.nao_rodou" // execução pulada, perdida ou adiada
)

// FuncionarioEvento é o `data` dos eventos funcionario.*. ExecucaoID só vem nos de execução; Estado é o do funcionário (alterado,
// pausado) ou o da execução (execucao_*, nao_rodou).
type FuncionarioEvento struct {
	FuncionarioID string `json:"funcionario_id"`
	ExecucaoID    string `json:"execucao_id,omitempty"`
	Estado        string `json:"estado"`
}

// FuncionarioVersaoItem é uma linha de GET /v1/funcionarios/{id}/versoes (plano 157). Resumo = campos que mudaram desde a versão anterior.
type FuncionarioVersaoItem struct {
	Numero   int    `json:"numero"`
	CriadoEm string `json:"criado_em"`
	Origem   string `json:"origem"` // base | edicao | restaurar:N
	Resumo   string `json:"resumo"`
}

// FuncionarioVersoes é a resposta de GET /v1/funcionarios/{id}/versoes (da mais nova à mais antiga).
type FuncionarioVersoes struct {
	Versoes []FuncionarioVersaoItem `json:"versoes"`
}

// FuncionarioVersao é a resposta de GET /v1/funcionarios/{id}/versoes/{n}: o snapshot da configuração (sem segredo; texto com segredo vem mascarado).
type FuncionarioVersao struct {
	Numero   int               `json:"numero"`
	CriadoEm string            `json:"criado_em"`
	Origem   string            `json:"origem"`
	Config   FuncionarioConfig `json:"config"`
}

// FuncionarioConfig é a configuração do funcionário guardada numa versão.
type FuncionarioConfig struct {
	Nome               string   `json:"nome"`
	Papel              string   `json:"papel"`
	Instrucoes         string   `json:"instrucoes"`
	ComandoColeta      string   `json:"comando_coleta"`
	Modelo             string   `json:"modelo"`
	Esforco            string   `json:"esforco"`
	Conta              string   `json:"conta"`
	Pasta              string   `json:"pasta"`
	PerfilLeitura      string   `json:"perfil_leitura"`
	PastasLeitura      []string `json:"pastas_leitura"`
	AgendaCron         string   `json:"agenda_cron"`
	Fuso               string   `json:"fuso"`
	PoliticaPerdida    string   `json:"politica_perdida"`
	JanelaRecuperacaoS int      `json:"janela_recuperacao_s"`
	PrazoS             int      `json:"prazo_s"`
	TetoExecucaoUSD    float64  `json:"teto_execucao_usd"`
	TetoDiaUSD         float64  `json:"teto_dia_usd"`
	TetoMesUSD         float64  `json:"teto_mes_usd"`
	Aviso              string   `json:"aviso"`
	Avatar             string   `json:"avatar"`
	Cor                string   `json:"cor"`
}
