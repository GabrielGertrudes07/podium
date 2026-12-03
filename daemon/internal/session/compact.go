package session

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 133: ao passar do teto de contexto a rotação segue o PADRÃO (sessão nova com o ESTADO: ~US$0,41 nos 10 turnos seguintes e ~40 mil
// tokens, contra US$0,64 e ~70 mil do /compact no Opus). /compact é EXCEÇÃO: a sessão não tem ESTADO utilizável ou está em depuração longa.

const (
	CaminhoRotacao = "rotacao"
	CaminhoCompact = "compact"

	MotivoPadrao        = "padrao"
	MotivoEstadoAusente = "estado_ausente"
	MotivoEstadoVelho   = "estado_velho"
	MotivoDepuracao     = "depuracao"
	MotivoCompactFalhou = "compact_falhou" // o /compact não reduziu o contexto no prazo: caiu na rotação

	// IdadeMaxEstado: ESTADO mais velho que isto não serve de retomada (a sessão andou desde então).
	IdadeMaxEstado = 30 * time.Minute
	// PrazoCompactPadrao: tempo para o /compact reduzir o contexto antes de cair na rotação (o compact leva ~60 s).
	PrazoCompactPadrao = 5 * time.Minute

	flagRotCompact       = "rot_compact"        // /compact enviado (RFC3339|tokens antes); "rot_" some quando o contexto cai
	flagRotCompactFalhou = "rot_compact_falhou" // não tenta /compact de novo neste cruzamento do teto
	flagDepuracaoCompact = "depuracao_compact"  // sinal da própria sessão: reportar_status preferir_compact=true (não é limpo pelo "rot_")
)

// EntradaTroca são os fatos da decisão (função pura, testável).
type EntradaTroca struct {
	Agente       string
	EstadoExiste bool
	EstadoBytes  int64
	EstadoIdade  time.Duration
	Depuracao    bool
}

// DecidirTroca escolhe rotacao|compact e o motivo. Agente sem /compact (Codex): sempre rotação.
func DecidirTroca(in EntradaTroca) (caminho, motivo string) {
	switch {
	case in.Agente != api.AgentClaude:
		return CaminhoRotacao, MotivoPadrao
	case !in.EstadoExiste || in.EstadoBytes == 0:
		return CaminhoCompact, MotivoEstadoAusente
	case in.EstadoIdade > IdadeMaxEstado:
		return CaminhoCompact, MotivoEstadoVelho
	case in.Depuracao:
		return CaminhoCompact, MotivoDepuracao
	}
	return CaminhoRotacao, MotivoPadrao
}

func (m *Manager) prazoCompact() time.Duration {
	if m.opt.PrazoCompact > 0 {
		return m.opt.PrazoCompact
	}
	return PrazoCompactPadrao
}

func (m *Manager) registrarCaminho(ctx context.Context, id, caminho, motivo string) {
	_ = m.st.AddEvent(ctx, id, "troca_caminho", mustJSON(map[string]string{"caminho": caminho, "motivo": motivo}), store.Now())
	log.Printf("podiumd: sessão %s passou do teto de contexto: caminho=%s motivo=%s", id, caminho, motivo)
}

// entradaTroca monta os fatos a partir do ESTADO em disco e do sinal de depuração.
func entradaTroca(x store.Session, rot api.RotationInfo, flags map[string]string) EntradaTroca {
	in := EntradaTroca{Agente: x.Agent, EstadoExiste: rot.HandoverExists, EstadoBytes: rot.HandoverBytes, Depuracao: flags[flagDepuracaoCompact] != ""}
	if t, err := time.Parse(time.RFC3339, rot.HandoverUpdatedAt); err == nil {
		in.EstadoIdade = time.Since(t)
	}
	return in
}

// tentarCompact roda no ponto em que a rotação seguiria: true = tratei (mandei /compact ou espero ele); false = siga a rotação.
// Só digita pelo m.Input, que respeita a trava de hooks vivos e o diálogo de permissão (aviso retido), e só com a sessão parada
// (quem chama já conferiu). Falha ou contexto que não caiu no prazo: registra o motivo e devolve false (rotação).
func (m *Manager) tentarCompact(ctx context.Context, x store.Session, rot api.RotationInfo, flags map[string]string) bool {
	m.compactMu.Lock() // a parada e a varredura chegam juntas: um só /compact por cruzamento
	defer m.compactMu.Unlock()
	if fl, err := m.st.Flags(ctx, x.ID); err == nil {
		flags = fl
	}
	if flags[flagRotCompactFalhou] != "" {
		return false
	}
	if enviado := flags[flagRotCompact]; enviado != "" {
		par := strings.SplitN(enviado, "|", 2)
		at, err := time.Parse(time.RFC3339, par[0])
		if err == nil && time.Since(at) < m.prazoCompact() {
			return true // ainda dando tempo ao compact (a sessão parou antes de o contexto cair: a vigia re-arma quando cair)
		}
		m.falhouCompact(ctx, x.ID, "o contexto não caiu em "+m.prazoCompact().String())
		return false
	}
	caminho, motivo := DecidirTroca(entradaTroca(x, rot, flags))
	if caminho != CaminhoCompact {
		return false
	}
	if err := m.Input(ctx, x.ID, "/compact"); err != nil {
		m.falhouCompact(ctx, x.ID, "não consegui enviar /compact: "+err.Error())
		return false
	}
	_ = m.st.SetFlag(ctx, x.ID, flagRotCompact, store.Now()+"|"+strconv.FormatInt(rot.ContextTokens, 10))
	m.registrarCaminho(ctx, x.ID, CaminhoCompact, motivo)
	time.AfterFunc(m.prazoCompact()+time.Second, func() {
		if m.fechando() {
			return
		}
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		m.rotacaoAoParar(c, x.ID) // se o contexto não caiu, cai na rotação
	})
	return true
}

func (m *Manager) falhouCompact(ctx context.Context, id, porque string) {
	_ = m.st.SetFlag(ctx, id, flagRotCompactFalhou, store.Now())
	_ = m.st.AddEvent(ctx, id, "troca_caminho", mustJSON(map[string]string{"caminho": CaminhoRotacao, "motivo": MotivoCompactFalhou, "detalhe": porque}), store.Now())
	log.Printf("podiumd: sessão %s: /compact falhou (%s): caio na rotação", id, porque)
}

// registrarSinalDepuracao guarda (ou limpa) o sinal de depuração longa que a sessão manda no reportar_status.
func (m *Manager) registrarSinalDepuracao(ctx context.Context, id string, ligado bool) {
	if ligado {
		_ = m.st.SetFlag(ctx, id, flagDepuracaoCompact, store.Now())
		return
	}
	_ = m.st.ClearFlags(ctx, id, flagDepuracaoCompact)
}

// registrarRotacaoPadrao registra a rotação como caminho; quando veio de um /compact que falhou, o evento dele já foi gravado.
func (m *Manager) registrarRotacaoPadrao(ctx context.Context, id string, flags map[string]string) {
	if flags[flagRotCompactFalhou] == "" {
		m.registrarCaminho(ctx, id, CaminhoRotacao, MotivoPadrao)
	}
}
