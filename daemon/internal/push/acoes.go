package push

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 105: Aprovar/Recusar direto na notificação. O service worker não tem a credencial do dispositivo, então o aviso leva
// um token de ação: aleatório, de uso único, preso a UM item, com validade curta, e só vale para item de risco baixo/médio.
// Fica só em memória: reiniciar o daemon invalida tudo (o botão falha e o app abre no item).

// ValidadeAcao é quanto o token de ação vale.
const ValidadeAcao = 10 * time.Minute

type acaoTok struct {
	item string
	ate  time.Time
}

type acoesPush struct {
	mu sync.Mutex
	m  map[string]acaoTok // chave: token
}

// comAcoes: só pedido de permissão (aprovacao) de risco baixo ou médio ganha botões; alto, pergunta e plano só abrem o app.
func comAcoes(d api.QueueItem) bool {
	return d.Kind == api.QueueAprovacao && (d.Risk == api.RiscoBaixo || d.Risk == api.RiscoMedio)
}

// NovaAcao gera o token de ação do item.
func (s *Service) NovaAcao(itemID string) string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])
	now := s.opt.Now()
	s.acoes.mu.Lock()
	defer s.acoes.mu.Unlock()
	if s.acoes.m == nil {
		s.acoes.m = map[string]acaoTok{}
	}
	for k, v := range s.acoes.m { // limpa os vencidos
		if now.After(v.ate) {
			delete(s.acoes.m, k)
		}
	}
	s.acoes.m[tok] = acaoTok{item: itemID, ate: now.Add(ValidadeAcao)}
	return tok
}

// ConsumirAcao gasta o token: true só se existe, é deste item, não expirou e não foi usado. Gasta sempre que existe (uso único),
// mesmo em item errado, para não permitir tentativa repetida.
func (s *Service) ConsumirAcao(itemID, token string) bool {
	s.acoes.mu.Lock()
	defer s.acoes.mu.Unlock()
	v, ok := s.acoes.m[token]
	if !ok {
		return false
	}
	delete(s.acoes.m, token)
	return subtle.ConstantTimeCompare([]byte(v.item), []byte(itemID)) == 1 && !s.opt.Now().After(v.ate)
}

// notifyItem envia o aviso do item com botões e token.
func (s *Service) notifyItem(d api.QueueItem) {
	m := Mensagens[PrecisaDeVoce]
	m.URL = urlDaSessao(d.SessionID)
	m.QueueID, m.Risco, m.Token = d.ID, d.Risk, s.NovaAcao(d.ID)
	m.Actions = []Acao{{Action: "aprovar", Title: "Aprovar"}, {Action: "recusar", Title: "Recusar"}}
	b, _ := json.Marshal(m)
	s.enqueue(job{kind: PrecisaDeVoce, key: "q:" + d.ID, plain: b})
}
