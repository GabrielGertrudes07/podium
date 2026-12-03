package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Plano 156: gatilho de agente por webhook (só tailnet) e encadeamento A→B.

// Códigos de erro do gatilho (FuncionarioErro.Codigo).
const (
	FuncErrGatilhoInvalido = "gatilho_invalido" // 401: token ausente, errado ou de outro funcionário (a mesma resposta para todos)
	FuncErrEventoNegado    = "evento_nao_aceito"
	FuncErrPayloadInvalido = "payload_invalido" // vazio ou malformado
	FuncErrPayloadGrande   = "payload_grande"   // 413
	FuncErrLimiteHora      = "limite_hora"      // 429
	FuncErrNaoAtivo        = "nao_ativo"        // 409: só funcionário ativo é disparado por fora
	FuncErrCiclo           = "ciclo"            // 409: o encadeamento fecharia um laço
)

// GatilhoConfig é o gatilho de um funcionário. Token só vem preenchido na resposta que cria ou rotaciona (uma vez; o banco guarda só o hash).
type GatilhoConfig struct {
	Ativo         bool     `json:"ativo"`
	Eventos       []string `json:"eventos"`
	LimiteHora    int      `json:"limite_hora"`
	CriadoEm      string   `json:"criado_em,omitempty"`
	RotacionadoEm string   `json:"rotacionado_em,omitempty"`
	Token         string   `json:"token,omitempty"`
	Caminho       string   `json:"caminho,omitempty"` // /v1/funcionarios/{id}/gatilho/{token}, só junto do token
}

// GatilhoPedido configura o gatilho (PUT /v1/funcionarios/{id}/gatilho). Rotacionar gera token novo (o anterior morre na hora); sem
// gatilho ainda, o primeiro PUT sempre gera o token.
type GatilhoPedido struct {
	Eventos    *[]string `json:"eventos,omitempty"`
	LimiteHora *int      `json:"limite_hora,omitempty"`
	Rotacionar bool      `json:"rotacionar,omitempty"`
}

// GatilhoDisparo é o corpo do POST /v1/funcionarios/{id}/gatilho/{token}.
type GatilhoDisparo struct {
	Evento  string          `json:"evento"`
	Payload json.RawMessage `json:"payload"`
}

// GatilhoResposta é o 202 do disparo. Repetida=true: a Idempotency-Key já tinha sido usada e nada novo rodou.
type GatilhoResposta struct {
	ExecucaoID string `json:"execucao_id"`
	Estado     string `json:"estado"`
	Repetida   bool   `json:"repetida"`
}

// Encadeamento: "quando Origem entregar, rodar Destino".
type Encadeamento struct {
	OrigemID  string `json:"origem_id"`
	DestinoID string `json:"destino_id"`
	CriadoEm  string `json:"criado_em"`
}

// EhRotaGatilho diz se a requisição é exatamente POST /v1/funcionarios/{id}/gatilho/{token}: a ÚNICA rota que dispensa o token do
// dispositivo (quem autentica é o token do gatilho, conferido no serviço). Qualquer outro método, caminho ou sufixo continua atrás do Guard.
func EhRotaGatilho(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	seg := strings.Split(r.URL.Path, "/")
	// "", "v1", "funcionarios", id, "gatilho", token
	return len(seg) == 6 && seg[0] == "" && seg[1] == "v1" && seg[2] == "funcionarios" && seg[3] != "" && seg[4] == "gatilho" && seg[5] != ""
}

// PublicoGatilho serve o webhook direto no mux e manda todo o resto para guarded (token do dispositivo, escopo etc.).
func PublicoGatilho(mux, guarded http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if EhRotaGatilho(r) {
			mux.ServeHTTP(w, r)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}
