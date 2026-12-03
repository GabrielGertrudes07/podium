package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Pergunta lateral (plano 153): fork EFÊMERO da conversa (`claude -p --resume <origem> --fork-session`), modelo menor, permissão
// `plan` (só leitura) e --max-budget-usd. Não passa pelo store (não é sessão, não aparece na lista), não toca no arquivo da origem
// (o --fork-session grava num arquivo novo; --no-session-persistence evita até esse, e o que sobrar é apagado) e não interrompe o
// turno em andamento. O custo vai para o evento `pergunta_lateral` da origem, separado do custo da conversa.

const (
	LateralMaxUSDPadrao   = 0.50 // teto --max-budget-usd quando o pedido não diz
	LateralTetoEstimativa = 1.00 // acima disso a estimativa de cache frio recusa (422)
	LateralTimeoutPadrao  = 2 * time.Minute
)

// LateralError é a recusa por custo estimado acima do teto (422).
type LateralError struct{ Msg string }

func (e *LateralError) Error() string { return e.Msg }

// modelosLaterais: apelido → id do modelo (preços e --model).
var modelosLaterais = map[string]string{"haiku": "claude-haiku-5-5", "sonnet": "claude-sonnet-5-5"}

// LateralBin resolve o binário e o ambiente do claude para a conta da sessão (fiado no main; nil = recurso desligado).
type LateralBin func(x store.Session) (path string, env []string, err error)

// PerguntaLateral responde (ou só estima, com req.Estimar) sem entrar no contexto da sessão id.
func (m *Manager) PerguntaLateral(ctx context.Context, id string, req api.PerguntaLateralRequest) (api.PerguntaLateralResponse, error) {
	var out api.PerguntaLateralResponse
	x, err := m.st.GetSession(ctx, id)
	if err != nil {
		return out, err
	}
	if x.Agent != api.AgentClaude {
		return out, &InvalidError{"pergunta lateral só existe para sessões do Claude: o Codex não tem como duplicar a conversa"}
	}
	pergunta := strings.TrimSpace(req.Pergunta)
	if pergunta == "" && !req.Estimar {
		return out, &InvalidError{"a pergunta está vazia"}
	}
	apelido := strings.ToLower(strings.TrimSpace(req.Model))
	if apelido == "" {
		apelido = "haiku"
	}
	modelo, ok := modelosLaterais[apelido]
	if !ok {
		return out, &InvalidError{`model deve ser "haiku" ou "sonnet"`}
	}
	teto := m.opt.LateralMaxUSD
	if teto <= 0 {
		teto = LateralMaxUSDPadrao
	}
	if req.MaxUSD < 0 {
		return out, &InvalidError{"max_usd não pode ser negativo"}
	}
	if req.MaxUSD > 0 && req.MaxUSD < teto {
		teto = req.MaxUSD
	}
	src := m.forkSource(ctx, id)
	if src == "" {
		return out, &InvalidError{"a sessão ainda não tem conversa gravada para consultar: envie ao menos uma mensagem nela antes"}
	}
	// estimativa: o fork carrega o contexto inteiro e o cache da origem não vale para outro modelo, então vale o cache frio
	precos, err := cost.DefaultPrices()
	if err != nil {
		return out, err
	}
	_, frio, _ := precos.NextTurn(modelo, x.ContextTokens, 3600)
	out = api.PerguntaLateralResponse{Model: apelido, EstimativaUSD: frio, TetoUSD: teto}
	limite := m.opt.LateralTetoEstimativaUSD
	if limite <= 0 {
		limite = LateralTetoEstimativa
	}
	if req.Estimar {
		return out, nil
	}
	if frio > limite {
		return out, &LateralError{fmt.Sprintf("a pergunta lateral custaria cerca de US$ %.2f só para reler o contexto (teto US$ %.2f): resuma a conversa ou use o Haiku", frio, limite)}
	}
	if m.opt.LateralBin == nil {
		return out, &InvalidError{"pergunta lateral indisponível neste daemon"}
	}
	bin, env, err := m.opt.LateralBin(x)
	if err != nil {
		return out, err
	}
	tmo := m.opt.LateralTimeout
	if tmo <= 0 {
		tmo = LateralTimeoutPadrao
	}
	cctx, cancel := context.WithTimeout(ctx, tmo)
	defer cancel()

	forkID := novoUUID()
	// o fork grava (se gravar) ao lado da origem; o defer apaga mesmo em erro/timeout, sem nunca tocar no arquivo da origem
	defer os.Remove(filepath.Join(filepath.Dir(src), forkID+".jsonl"))

	args := []string{"-p", "--resume", src, "--fork-session", "--session-id", forkID, "--no-session-persistence",
		"--model", modelo, "--permission-mode", "plan", "--max-budget-usd", fmt.Sprintf("%.4f", teto),
		"--output-format", "json", "--strict-mcp-config", "--disable-slash-commands"}
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = x.Folder
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = time.Second // neto que segura o pipe não pode prender a rota depois do timeout
	cmd.Stdin = strings.NewReader(pergunta)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	if cerr := cctx.Err(); cerr != nil {
		// plano 159: o processo pode ter gastado antes de morrer; o evento sai mesmo assim (custo do que o claude chegou a
		// imprimir, ou marcado desconhecido) e o cancelamento do cliente não vira "tempo limite"
		var parcial struct {
			Custo *float64 `json:"total_cost_usd"`
		}
		_ = json.Unmarshal(bytes.TrimSpace(so.Bytes()), &parcial)
		motivo, msg := "tempo_limite", "a pergunta lateral estourou o tempo limite e foi encerrada"
		if errors.Is(cerr, context.Canceled) {
			motivo, msg = "cancelada", "a pergunta lateral foi cancelada antes de terminar"
		}
		if parcial.Custo != nil {
			out.CustoUSD = *parcial.Custo
		}
		m.registraLateralMotivo(context.WithoutCancel(ctx), id, apelido, parcial.Custo, motivo)
		return out, &InvalidError{msg}
	}
	var res struct {
		Result  string  `json:"result"`
		IsError bool    `json:"is_error"`
		Custo   float64 `json:"total_cost_usd"`
	}
	jerr := json.Unmarshal(bytes.TrimSpace(so.Bytes()), &res)
	if jerr == nil {
		out.CustoUSD = res.Custo
		m.registraLateral(ctx, id, apelido, res.Custo)
	}
	if runErr != nil || jerr != nil || res.IsError {
		msg := strings.TrimSpace(res.Result)
		if msg == "" {
			msg = clipRunes(strings.TrimSpace(se.String()), 300)
		}
		return out, &InvalidError{"a pergunta lateral falhou: " + msg}
	}
	out.Resposta = res.Result
	return out, nil
}

// registraLateral guarda o gasto como evento da origem: fora do custo da conversa (o collector só lê os jsonl das sessões).
func (m *Manager) registraLateral(ctx context.Context, id, modelo string, usd float64) {
	m.registraLateralMotivo(ctx, id, modelo, &usd, "")
}

// registraLateralMotivo: usd nil = custo desconhecido (timeout/cancelamento sem resposta do claude); motivo "" = terminou.
func (m *Manager) registraLateralMotivo(ctx context.Context, id, modelo string, usd *float64, motivo string) {
	dados := map[string]any{"model": modelo}
	if usd != nil {
		dados["custo_usd"] = *usd
	} else {
		dados["custo_usd"] = 0.0
		dados["custo_desconhecido"] = true
	}
	if motivo != "" {
		dados["motivo"] = motivo
	}
	d, _ := json.Marshal(dados)
	_ = m.st.AddEvent(ctx, id, "pergunta_lateral", string(d), store.Now())
}

func novoUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
