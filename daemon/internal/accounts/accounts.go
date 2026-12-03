// Package accounts é o dono das contas do Podium (plano 03): lista de contas, cota de 5 h e 7 d
// e validação da conta escolhida ao abrir ou retomar uma sessão.
//
// A lista vem de <data-dir>/accounts.json (o mesmo arquivo que o launcher lê para achar os logins).
// O segredo nunca fica no arquivo: o token de cota é lido do Keychain só na hora da consulta, usado
// numa requisição e descartado. Não há balanceamento: o daemon nunca escolhe nem sugere conta.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
)

// listTimeout limita o GET /v1/accounts inteiro: cota lenta não trava o painel.
const listTimeout = 12 * time.Second

// SemLeitura é o valor de updated_at quando nunca houve leitura de cota (updated_at não aceita null). O cliente trata datas
// anteriores a 2000 como "sem leitura". Plano 80: resets_at das janelas NÃO usa mais este valor: sem horário, é null.
const SemLeitura = "1970-01-01T00:00:00Z"

// Entry é uma conta no accounts.json. O mesmo arquivo é lido pelo launcher (campos claude_config_dir
// e codex_home); os demais são do plano 03.
type Entry struct {
	Name            string `json:"name,omitempty"`
	Provider        string `json:"provider,omitempty"` // anthropic (padrão) ou openai
	Order           int    `json:"order,omitempty"`
	ClaudeConfigDir string `json:"claude_config_dir,omitempty"`
	CodexHome       string `json:"codex_home,omitempty"`
	// NoAutomation (plano 108): "não usar em automação": o daemon nunca a escolhe sozinho para receber uma sessão sem cota.
	NoAutomation bool `json:"no_automation,omitempty"`
}

func (e Entry) provider() string {
	if e.Provider == "" {
		return api.ProviderAnthropic
	}
	return e.Provider
}

// Load lê o accounts.json. Arquivo ausente = nenhuma conta (e então nenhuma sessão abre).
func Load(path string) (map[string]Entry, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]Entry
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for id, e := range m {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("%s: conta com id vazio", path)
		}
		if p := e.provider(); p != api.ProviderAnthropic && p != api.ProviderOpenAI {
			return nil, fmt.Errorf("%s: conta %q com provider inválido %q", path, id, p)
		}
		m[id] = Normalize(e)
	}
	if m == nil {
		m = map[string]Entry{}
	}
	return m, nil
}

// Normalize trata a pasta padrão escrita por extenso (~/.claude, ~/.codex) como vazia: o Claude Code só acha o login
// do padrão com CLAUDE_CONFIG_DIR ausente (com a variável, procura o item do Keychain com sufixo de hash) — plano 53, achado 2.4.
func Normalize(e Entry) Entry {
	if samePath(e.ClaudeConfigDir, "~/.claude") {
		e.ClaudeConfigDir = ""
	}
	if samePath(e.CodexHome, "~/.codex") {
		e.CodexHome = ""
	}
	return e
}

func samePath(a, b string) bool {
	if strings.TrimSpace(a) == "" {
		return false
	}
	return filepath.Clean(ExpandHome(strings.TrimSpace(a))) == filepath.Clean(ExpandHome(b))
}

// Service lista as contas com a cota, valida a escolha e cadastra, renomeia e remove (plano 53).
type Service struct {
	Reg   *Registry
	Quota *cost.QuotaCache
	// DataDir é a pasta de dados do Podium: contas "com pasta própria" ficam em <DataDir>/contas/<id> (modo 700).
	DataDir string
	// Live devolve quantas sessões não encerradas há por conta (id → n). nil = nenhuma; erro = contagem desconhecida
	// (a lista mostra 0, mas remover recusa: não se apaga conta sem saber se há sessão nela).
	Live func(ctx context.Context) (map[string]int, error)
	Now  func() time.Time // relógio (testes); padrão time.Now
	// Renovador renova pelo claude o token de acesso vencido (plano 72). nil = só informa "login vencido".
	Renovador *Renovador
	// Logins faz o login das contas pelo daemon (plano 72). nil = as rotas de login respondem 501.
	Logins *LoginFlows
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Entries devolve a lista atual (cópia).
func (s *Service) Entries() map[string]Entry { return s.Reg.Snapshot() }

func (s *Service) ids(m map[string]Entry) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := m[ids[i]], m[ids[j]]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return ids[i] < ids[j]
	})
	return ids
}

// Resolver troca o nome de exibição da conta pelo id (plano 258: mover_conta com "Conta-A" dava "conta desconhecida"). O id exato sempre
// ganha; depois, id ou nome sem distinção de maiúsculas, só quando casa com UMA conta. Sem casamento único devolve a entrada (Check recusa).
func (s *Service) Resolver(conta string) string {
	if ids := s.casar(conta, s.Reg.Snapshot()); len(ids) == 1 {
		return ids[0]
	}
	return conta
}

// casar devolve as contas que a entrada indica: o id exato, ou (sem ele) as de id ou nome iguais sem distinção de maiúsculas.
func (s *Service) casar(conta string, m map[string]Entry) []string {
	if _, ok := m[conta]; ok {
		return []string{conta}
	}
	c := strings.TrimSpace(conta)
	if c == "" {
		return nil
	}
	var ids []string
	for _, id := range s.ids(m) {
		if strings.EqualFold(id, c) || strings.EqualFold(strings.TrimSpace(m[id].Name), c) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Check valida a conta escolhida (gancho session.Options.CheckAccount). Nunca escolhe conta.
func (s *Service) Check(account, agent string) error {
	m := s.Reg.Snapshot()
	e, ok := m[account]
	if !ok {
		if ids := s.casar(account, m); len(ids) > 1 {
			return &session.InvalidError{Msg: fmt.Sprintf("o nome %q é de mais de uma conta (%s): use o id", account, strings.Join(ids, ", "))}
		}
		return &session.InvalidError{Msg: fmt.Sprintf("conta desconhecida: %q; ids válidos: %s", account, strings.Join(s.ids(m), ", "))}
	}
	want := api.ProviderAnthropic
	if agent == api.AgentCodex {
		want = api.ProviderOpenAI
	}
	if e.provider() != want {
		return &session.InvalidError{Msg: fmt.Sprintf("a conta %q é do provedor %s e não serve para o agente %s", account, e.provider(), agent)}
	}
	return nil
}

// List devolve todas as contas. A falha de cota de uma conta a deixa "degradada" e não afeta as outras.
func (s *Service) List(ctx context.Context) []api.Account {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	m := s.Reg.Snapshot()
	ids := s.ids(m)
	live := s.live(ctx)
	out := make([]api.Account, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.one(ctx, id, m[id], live[id], true)
		}()
	}
	wg.Wait()
	return out
}

// Quick lista as contas sem consultar a cota (diagnóstico do plano 56: rápido, sem rede).
func (s *Service) Quick(ctx context.Context) []api.Account {
	m := s.Reg.Snapshot()
	ids := s.ids(m)
	out := make([]api.Account, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.one(ctx, id, m[id], 0, false)
		}()
	}
	wg.Wait()
	return out
}

func win(w cost.Janela) api.QuotaWindow {
	r := api.QuotaWindow{UsedPct: w.UsedPct}
	if w.ResetsAt != nil && !w.ResetsAt.IsZero() && w.ResetsAt.Unix() > 0 {
		t := w.ResetsAt.UTC().Format(time.RFC3339)
		r.ResetsAt = &t
	}
	return r
}

func (s *Service) live(ctx context.Context) map[string]int {
	m, _ := s.liveStrict(ctx)
	return m
}

func (s *Service) liveStrict(ctx context.Context) (map[string]int, error) {
	if s.Live == nil {
		return nil, nil
	}
	return s.Live(ctx)
}

// one monta a conta da API. comCota=false pula a consulta de cota (resposta rápida de cadastro e renomeio).
func (s *Service) one(ctx context.Context, id string, e Entry, live int, comCota bool) api.Account {
	name := e.Name
	if name == "" {
		name = id
	}
	acc := api.Account{ID: id, Name: name, Provider: e.provider(),
		Quota: api.QuotaDegradada, UpdatedAt: SemLeitura,
		Login: s.loginState(ctx, e), Folder: s.folderKind(e), LiveSessions: live, NoAutomation: e.NoAutomation}
	var best *cost.Reading
	if comCota && e.provider() == api.ProviderAnthropic && s.Quota != nil {
		if rd, err := s.Quota.Get(ctx, id); err == nil {
			acc.QuotaReason = rd.Reason
			if rd.Known {
				best = &rd
			} else if rd.Reason == "" {
				acc.QuotaReason = api.QuotaReasonNoReading
			}
		}
		// Plano 72: login vencido com a renovação automática rodando não é "faça login de novo" (ainda).
		if acc.QuotaReason == api.QuotaReasonLoginExpired && s.Renovador != nil && s.Renovador.EmCurso(id) {
			acc.QuotaReason = api.QuotaReasonRenewing
		}
	}
	if e.provider() == api.ProviderOpenAI {
		// Codex: sem API de cota; vem do rate_limits que o próprio Codex grava nos rollouts (local, sem rede).
		acc.QuotaReason = api.QuotaReasonNoReading
		if rd, ok := cost.ReadCodexQuota(ExpandHome(e.CodexHome), s.now()); ok {
			acc.Window5h, acc.Window7d = win(rd.Usage.FiveHour), win(rd.Usage.SevenDay)
			acc.UpdatedAt = rd.At.UTC().Format(time.RFC3339)
			acc.QuotaReason = api.QuotaReasonStale
			if !rd.Stale {
				acc.Quota, acc.QuotaReason = api.QuotaOK, ""
			}
		}
		return acc
	}
	// A cota vem só da fonte do Podium (cost_quota); sem leitura, a conta fica "degradada" com o uso zerado (plano 40: a reserva de uso por arquivo
	// externo foi removida).
	if best != nil {
		acc.Window5h, acc.Window7d = win(best.Usage.FiveHour), win(best.Usage.SevenDay)
		acc.UpdatedAt = best.FetchedAt.UTC().Format(time.RFC3339)
		if !best.Degraded {
			acc.Quota = api.QuotaOK
		}
	}
	return acc
}

// ErrSemConta existe para quem precisa distinguir "lista vazia" de erro.
var ErrSemConta = errors.New("nenhuma conta configurada")

// DefaultPath é o accounts.json dentro do diretório de dados.
func DefaultPath(dataDir string) string { return filepath.Join(dataDir, "accounts.json") }
