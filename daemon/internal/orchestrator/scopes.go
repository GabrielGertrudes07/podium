// Package orchestrator liga as sessões orquestradoras ao daemon: token de escopo por sessão, guarda
// das rotas que esse token alcança, injeção do servidor MCP no comando do agente e o próprio
// servidor MCP (`podiumd mcp`). O token mestre nunca sai do daemon.
package orchestrator

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// TokenPrefix marca o token de escopo (o mascaramento de segredos da saída o conhece).
const TokenPrefix = "pst_"

// DefaultTTL: validade do token de escopo sem uso. Cada uso o renova.
const DefaultTTL = 24 * time.Hour

type scopeEntry struct {
	session string
	expires time.Time
	limited bool // token de executora (plano 21): só alcança o relato da própria sessão
}

// Scopes guarda os tokens de escopo: um por sessão orquestradora, só o hash fica em memória.
// Um reinício do daemon invalida todos (as orquestradoras voltam com resume e ganham token novo).
type Scopes struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	byHash  map[[32]byte]scopeEntry
	bySess  map[string][32]byte
	onClear func(session string) // chamado ao revogar (apaga o arquivo de config do MCP)
}

// NewScopes cria o registro. ttl <= 0 usa DefaultTTL.
func NewScopes(ttl time.Duration) *Scopes {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Scopes{ttl: ttl, now: time.Now, byHash: map[[32]byte]scopeEntry{}, bySess: map[string][32]byte{}}
}

// Issue gera um token novo para a sessão orquestradora e revoga o anterior dela.
func (s *Scopes) Issue(session string) string { return s.issue(session, false) }

// IssueFilha gera o token de uma executora (plano 21): limitado ao relato da própria sessão
// (POST /v1/sessions/{ela}/report). Revoga o anterior dela.
func (s *Scopes) IssueFilha(session string) string { return s.issue(session, true) }

func (s *Scopes) issue(session string, limited bool) string {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("orchestrator: sem aleatoriedade do sistema: " + err.Error())
	}
	tok := TokenPrefix + hex.EncodeToString(raw[:])
	h := sha256.Sum256([]byte(tok))
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.bySess[session]; ok {
		delete(s.byHash, old)
	}
	s.byHash[h] = scopeEntry{session: session, expires: s.now().Add(s.ttl), limited: limited}
	s.bySess[session] = h
	return tok
}

// Revoke invalida o token da sessão (encerrada ou desmarcada).
func (s *Scopes) Revoke(session string) {
	s.mu.Lock()
	if h, ok := s.bySess[session]; ok {
		delete(s.byHash, h)
		delete(s.bySess, session)
	}
	cb := s.onClear
	s.mu.Unlock()
	if cb != nil {
		cb(session)
	}
}

// Lookup devolve a sessão dona do token e renova a validade. Token expirado ou desconhecido: false.
func (s *Scopes) Lookup(token string) (string, bool) {
	id, _, ok := s.LookupScope(token)
	return id, ok
}

// LookupScope é o Lookup que também diz se o token é limitado (de executora).
func (s *Scopes) LookupScope(token string) (session string, limited bool, ok bool) {
	if len(token) < len(TokenPrefix)+8 || token[:len(TokenPrefix)] != TokenPrefix {
		return "", false, false
	}
	h := sha256.Sum256([]byte(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.byHash[h]
	if !ok {
		return "", false, false
	}
	if !s.now().Before(e.expires) {
		delete(s.byHash, h)
		delete(s.bySess, e.session)
		return "", false, false
	}
	e.expires = s.now().Add(s.ttl)
	s.byHash[h] = e
	return e.session, e.limited, true
}
