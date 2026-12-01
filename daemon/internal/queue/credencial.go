package queue

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// PreviewCredencial é fixo: serviço e motivo vêm do agente; o que o cartão faz é texto do daemon.
const PreviewCredencial = "O agente pede uma credencial. Digite o valor no cartão: ele vai direto para o arquivo em ~/.config/credenciais e não aparece no chat, no histórico nem em log. Nunca cole a senha na conversa."

// MaxCredenciaisPendentes limita os pedidos de credencial abertos por sessão (um agente não inunda a fila).
const MaxCredenciaisPendentes = 3

// PedirCredencial cria o pedido de credencial (ferramenta pedir_credencial). Quem valida serviço e nomes é o pacote credencial;
// aqui o pedido vira JSON no command (só nomes e motivo). O mesmo serviço com as mesmas variáveis ainda pendente não duplica.
func (s *Service) PedirCredencial(ctx context.Context, sessionID string, p api.CredencialPedido) (api.QueueItem, bool, error) {
	nomes := append([]string(nil), p.Variaveis...)
	sort.Strings(nomes)
	key := "credencial:" + p.Servico + ":" + strings.Join(nomes, ",")
	cmd, err := json.Marshal(p)
	if err != nil {
		return api.QueueItem{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM queue_item WHERE session_id=? AND kind=? AND status='pendente' AND dedupe_key<>?`,
		sessionID, api.QueueCredencial, key).Scan(&n); err != nil {
		return api.QueueItem{}, false, err
	}
	if n >= MaxCredenciaisPendentes {
		return api.QueueItem{}, false, ErrTooMany
	}
	return s.enqueueLocked(ctx, sessionID, Request{Kind: api.QueueCredencial, Command: string(cmd),
		Risk: api.RiscoAlto, Preview: PreviewCredencial, Key: key})
}

// ConcluirCredencial aprova o pedido depois que o arquivo foi gravado (POST /v1/credenciais). A nota é o caminho do arquivo,
// que é o que o agente recebe; nunca o valor.
func (s *Service) ConcluirCredencial(ctx context.Context, id, caminho string) (api.QueueItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.decideLocked(ctx, id, api.QueueAprovado, ByDono, caminho, Extra{credencialSalva: true})
}

// LerPedidoCredencial devolve o pedido guardado no command de um item tipo credencial.
func LerPedidoCredencial(it api.QueueItem) (api.CredencialPedido, bool) {
	var p api.CredencialPedido
	if it.Kind != api.QueueCredencial || json.Unmarshal([]byte(it.Command), &p) != nil {
		return p, false
	}
	return p, true
}
