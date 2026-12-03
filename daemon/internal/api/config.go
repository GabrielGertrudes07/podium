package api

import "encoding/json"

// Configurações v2 (plano 210; desenho das Configurações). A fonte do texto e da validação de cada ajuste é o catálogo
// do daemon (pacote ajuste); o app desenha a tela a partir de GET /v1/config/catalogo e nunca repete texto nem limite.

// Evento WS (plano 210): um lote de ajustes foi gravado (PATCH, import, desfazer ou gravação pelas rotas antigas). Data = ConfigMudouData.
// Outro dispositivo aberto atualiza a tela; com edição em curso mostra "Mudou em outro dispositivo: recarregar".
const EventConfigMudou = "config_mudou"

// ConfigMudouData é o Data de EventConfigMudou.
type ConfigMudouData struct {
	Versao int64    `json:"versao"`
	Chaves []string `json:"chaves"`
}

// Códigos de erro das rotas de configuração.
const (
	// CodeVersaoDesatualizada: o PATCH/import levou uma versão que já mudou (dois dispositivos editando; HTTP 409; o corpo traz os valores atuais).
	CodeVersaoDesatualizada = "versao_desatualizada"
	// CodeTravadoPorAmbiente: a chave é definida por uma variável de ambiente do serviço do Podium (HTTP 409); a mensagem diz qual.
	CodeTravadoPorAmbiente = "travado_por_ambiente"
	// CodeFuncionalidadeBloqueada: reservado para o plano B (a funcionalidade depende de uma skill desligada; HTTP 409).
	CodeFuncionalidadeBloqueada = "funcionalidade_bloqueada"
)

// Tipos de ajuste do catálogo (ConfigItem.tipo).
const (
	ConfigTipoBool        = "bool"
	ConfigTipoInteiro     = "inteiro"
	ConfigTipoDecimal     = "decimal"
	ConfigTipoEscolha     = "escolha"
	ConfigTipoLista       = "lista"
	ConfigTipoTexto       = "texto"
	ConfigTipoTextoLongo  = "texto_longo"
	ConfigTipoDuracao     = "duracao"
	ConfigTipoPapel       = "papel"
	ConfigTipoPredefinido = "predefinicao"
)

// Quando um ajuste vale (ConfigItem.aplica; desenho das Configurações).
const (
	ConfigAplicaAgora         = "agora"
	ConfigAplicaNovasSessoes  = "novas_sessoes"
	ConfigAplicaProximaParada = "proxima_parada"
	// ConfigAplicaProximoInicio: o daemon só lê o valor ao subir (ex.: a janela do lote de avisos). Acrescentado ao desenho: dizer "agora"
	// para o que só vale depois de reiniciar seria mentir na tela.
	ConfigAplicaProximoInicio = "proximo_inicio"
)

// De onde veio o valor efetivo (ConfigValor.origem): projeto › instalação › padrão da predefinição ativa › padrão do catálogo.
const (
	ConfigOrigemProjeto    = "projeto"
	ConfigOrigemInstalacao = "instalacao"
	ConfigOrigemPredefinic = "predefinicao"
	ConfigOrigemPadrao     = "padrao"
	ConfigOrigemAmbiente   = "ambiente"
)

// Escopos de um ajuste (ConfigItem.escopos) e níveis de exibição (ConfigItem.nivel).
const (
	ConfigEscopoInstalacao = "instalacao"
	ConfigEscopoProjeto    = "projeto"
	ConfigNivelBasico      = "basico"
	ConfigNivelAvancado    = "avancado"
)

// Origem de um lote do histórico (ConfigLote.origem).
const (
	ConfigLoteTela       = "tela"
	ConfigLoteImport     = "import"
	ConfigLotePredefinic = "predefinicao"
	ConfigLoteMigracao   = "migracao"
	ConfigLoteDesfazer   = "desfazer"
)

// ConfigOpcao é uma opção de um ajuste do tipo escolha ou lista, com a explicação curta que a tela mostra.
type ConfigOpcao struct {
	ID         string `json:"id"`
	Rotulo     string `json:"rotulo"`
	Explicacao string `json:"explicacao"`
}

// ConfigItem é um ajuste do catálogo (desenho das Configurações). Os quatro textos são obrigatórios e escritos em linguagem comum.
type ConfigItem struct {
	Chave string `json:"chave"` // "sessoes.teto_contexto"
	Secao string `json:"secao"` // seção da tela
	Grupo string `json:"grupo"` // subtítulo dentro da seção
	Tipo  string `json:"tipo"`
	// Padrao é o valor do catálogo (o que vale sem nenhuma alteração).
	Padrao  any           `json:"padrao"`
	Min     *float64      `json:"min,omitempty"` // inteiro, decimal e duração
	Max     *float64      `json:"max,omitempty"`
	Opcoes  []ConfigOpcao `json:"opcoes,omitempty"` // escolha e lista
	Unidade string        `json:"unidade,omitempty"`
	Escopos []string      `json:"escopos"` // "instalacao" e/ou "projeto"
	Nivel   string        `json:"nivel"`   // "basico" | "avancado" (avançado some no modo simples)
	Aplica  string        `json:"aplica"`
	// Requer são ids de funcionalidade/skill de que o ajuste depende (vazio = sempre disponível).
	Requer []string `json:"requer"`
	// Caminho: o valor é um caminho desta máquina (só sai no export com "Incluir caminhos desta máquina").
	Caminho    bool   `json:"caminho,omitempty"`
	Rotulo     string `json:"rotulo"`
	Explicacao string `json:"explicacao"`
	Efeito     string `json:"efeito"`
	Custo      string `json:"custo"`
	// Ambiente é a variável de ambiente que, quando definida no serviço, trava o ajuste (origem "ambiente"). Vazio = sem variável.
	Ambiente string `json:"ambiente,omitempty"`
}

// ConfigSecao é uma seção da tela de Configurações.
type ConfigSecao struct {
	ID         string `json:"id"`
	Rotulo     string `json:"rotulo"`
	Explicacao string `json:"explicacao"`
}

// ConfigPredefinicao é uma predefinição embutida (plano C): um conjunto de valores que a pessoa aplica de uma vez.
type ConfigPredefinicao struct {
	ID         string         `json:"id"`
	Nome       string         `json:"nome"`
	Explicacao string         `json:"explicacao"`
	Valores    map[string]any `json:"valores"`
}

// Funcionalidade (plano B) é algo que o Podium faz sozinho e que depende de skills e ajustes; ok=false traz o motivo e a ação que resolve.
type Funcionalidade struct {
	ID     string              `json:"id"`
	Rotulo string              `json:"rotulo"`
	OK     bool                `json:"ok"`
	Motivo string              `json:"motivo,omitempty"`
	Acao   *FuncionalidadeAcao `json:"acao,omitempty"`
}

// FuncionalidadeAcao é o botão que resolve o bloqueio de uma funcionalidade (ex.: tipo "ligar_skill").
type FuncionalidadeAcao struct {
	Tipo   string `json:"tipo"`
	Skill  string `json:"skill,omitempty"`
	Rotulo string `json:"rotulo"`
}

// SkillPodium (plano B) é uma skill embutida do Podium: pacote versionado, visível e ligável.
type SkillPodium struct {
	ID            string   `json:"id"`
	Nome          string   `json:"nome"`
	Descricao     string   `json:"descricao"`
	Versao        int      `json:"versao"`
	Ligada        bool     `json:"ligada"`
	Obrigatoria   bool     `json:"obrigatoria"`
	Personalizada bool     `json:"personalizada"`
	VersaoMudou   bool     `json:"versao_mudou"`
	Requer        []string `json:"requer"`
	Faltando      []string `json:"faltando"`
	Habilita      []string `json:"habilita"`
	Papeis        []string `json:"papeis"`
}

// ConfigCatalogo é a resposta de GET /v1/config/catalogo. Só muda com a versão do daemon (ETag).
type ConfigCatalogo struct {
	Secoes          []ConfigSecao        `json:"secoes"`
	Itens           []ConfigItem         `json:"itens"`
	Funcionalidades []Funcionalidade     `json:"funcionalidades"`
	Predefinicoes   []ConfigPredefinicao `json:"predefinicoes"`
}

// ConfigValor é o valor efetivo de uma chave e de onde ele veio.
type ConfigValor struct {
	Valor  any    `json:"valor"`
	Origem string `json:"origem"`
}

// ConfigValores é a resposta de GET /v1/config: a versão (otimista, de toda a instalação), o valor efetivo de cada chave do catálogo
// que vale no escopo pedido e as chaves travadas por variável de ambiente.
type ConfigValores struct {
	Versao   int64                  `json:"versao"`
	Valores  map[string]ConfigValor `json:"valores"`
	Ambiente []string               `json:"ambiente"`
	Projeto  string                 `json:"projeto,omitempty"`
}

// ConfigPatchRequest é o corpo de PATCH /v1/config e de POST /v1/config/simular. Valores: null volta a chave ao padrão. Projeto vazio =
// escopo da instalação.
type ConfigPatchRequest struct {
	Versao  int64                      `json:"versao"`
	Projeto string                     `json:"projeto,omitempty"`
	Valores map[string]json.RawMessage `json:"valores"`
}

// ConfigSessaoAfetada é uma sessão viva que o ajuste toca (preenchido pelo plano D; hoje a lista vem vazia).
type ConfigSessaoAfetada struct {
	ID        string `json:"id"`
	Titulo    string `json:"titulo"`
	Efeito    string `json:"efeito"`
	Aplicavel string `json:"aplicavel"`
}

// ConfigImpacto é o que a gravação muda para as sessões vivas e para as funcionalidades (comum a PATCH, simular, skills e import).
type ConfigImpacto struct {
	Sessoes         []ConfigSessaoAfetada `json:"sessoes"`
	Funcionalidades []Funcionalidade      `json:"funcionalidades"`
	Avisos          []string              `json:"avisos"`
}

// ConfigPatchResponse é a resposta de PATCH /v1/config e de desfazer.
type ConfigPatchResponse struct {
	Versao  int64                  `json:"versao"`
	Valores map[string]ConfigValor `json:"valores"`
	Impacto ConfigImpacto          `json:"impacto"`
	Lote    string                 `json:"lote,omitempty"` // vazio quando nada mudou (nenhum lote gravado)
}

// ConfigErros é o corpo do 400 de PATCH/simular/import: nada foi gravado. Error segue o envelope de erro de sempre.
type ConfigErros struct {
	Error ErrorBody         `json:"error"`
	Erros map[string]string `json:"erros"`
}

// ConfigConflito é o corpo do 409 versao_desatualizada: os valores atuais para o app recarregar.
type ConfigConflito struct {
	Error   ErrorBody              `json:"error"`
	Versao  int64                  `json:"versao"`
	Valores map[string]ConfigValor `json:"valores"`
}

// ConfigDiferenca é uma mudança chave a chave, com o rótulo do catálogo (antes e depois nulos = padrão).
type ConfigDiferenca struct {
	Chave  string `json:"chave"`
	Rotulo string `json:"rotulo"`
	Escopo string `json:"escopo"`
	Antes  any    `json:"antes"`
	Depois any    `json:"depois"`
}

// ConfigSimulacao é a resposta de POST /v1/config/simular: o que mudaria, sem gravar.
type ConfigSimulacao struct {
	Diferencas []ConfigDiferenca `json:"diferencas"`
	Impacto    ConfigImpacto     `json:"impacto"`
	Erros      map[string]string `json:"erros"`
}

// ConfigMudanca é uma chave dentro de um lote do histórico.
type ConfigMudanca struct {
	Chave  string `json:"chave"`
	Rotulo string `json:"rotulo"`
	Escopo string `json:"escopo"`
	Antes  any    `json:"antes"`
	Depois any    `json:"depois"`
}

// ConfigLote é um lote do histórico (um PATCH, um import ou uma predefinição); desfazer age sobre o lote inteiro.
type ConfigLote struct {
	Lote       string          `json:"lote"`
	Em         string          `json:"em"`
	Origem     string          `json:"origem"`
	Mudancas   []ConfigMudanca `json:"mudancas"`
	Desfazivel bool            `json:"desfazivel"`
}

// ConfigHistorico é a resposta de GET /v1/config/historico (do mais novo ao mais velho).
type ConfigHistorico struct {
	Lotes []ConfigLote `json:"lotes"`
}

// ConfigPredefinicaoUsuario é uma predefinição da pessoa dentro do arquivo de export.
type ConfigPredefinicaoUsuario struct {
	ID      string         `json:"id"`
	Nome    string         `json:"nome"`
	Valores map[string]any `json:"valores"`
}

// ConfigArquivo é o formato do export/import (podium-config.json; desenho das Configurações). Nunca leva segredo, token, dispositivo,
// perfis/contas, histórico nem estado de sessão. Versao e Associacoes só valem no corpo do import.
type ConfigArquivo struct {
	Formato              string                                `json:"formato"` // "podium-config"
	VersaoFormato        int                                   `json:"versao_formato"`
	Podium               string                                `json:"podium"`
	ExportadoEm          string                                `json:"exportado_em"`
	PredefinicaoBase     string                                `json:"predefinicao_base"`
	Instalacao           map[string]json.RawMessage            `json:"instalacao"`
	Projetos             map[string]map[string]json.RawMessage `json:"projetos"`
	Skills               map[string]bool                       `json:"skills"`
	PredefinicoesUsuario []ConfigPredefinicaoUsuario           `json:"predefinicoes_usuario"`
	// Omitidos lista as chaves que NÃO saíram e por quê (ex.: o valor parecia conter uma senha).
	Omitidos []string `json:"omitidos,omitempty"`
	// Versao: só no import "aplicar": a versão atual da configuração (a mesma do PATCH).
	Versao *int64 `json:"versao,omitempty"`
	// Associacoes: só no import: nome do projeto no arquivo → raiz do repositório nesta máquina ("" descarta o projeto).
	Associacoes map[string]string `json:"associacoes,omitempty"`
}

// ConfigIgnorado é o que o import não aplicou (e por quê): chave desconhecida, projeto sem pasta, perfil que não existe.
type ConfigIgnorado struct {
	Chave  string `json:"chave"`
	Motivo string `json:"motivo"`
}

// ConfigImportResultado é a resposta de POST /v1/config/import (simular e aplicar). Invalidos não vazio bloqueia o import inteiro.
type ConfigImportResultado struct {
	Versao     int64             `json:"versao"`
	Aplicado   bool              `json:"aplicado"`
	Lote       string            `json:"lote,omitempty"`
	Diferencas []ConfigDiferenca `json:"diferencas"`
	Ignorados  []ConfigIgnorado  `json:"ignorados"`
	Invalidos  map[string]string `json:"invalidos"`
	Avisos     []string          `json:"avisos"`
	Impacto    ConfigImpacto     `json:"impacto"`
}
