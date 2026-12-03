package ajuste

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// metaVersao é a versão otimista da instalação inteira: sobe a cada lote gravado.
const metaVersao = "ajuste_versao"

// Options liga o serviço ao resto do daemon.
type Options struct {
	DB *sql.DB // o mesmo *sql.DB do store (conexão única: dentro de uma transação use só a transação)
	// Publish entrega o evento config_mudou ao stream (/v1/events). Pode ser nil.
	Publish func(typ string, data any)
	Now     func() time.Time
	// Env lê variáveis de ambiente (os.Getenv por padrão; testes trocam).
	Env func(string) string
	// Itens troca o catálogo (testes). nil = Catalogo().
	Itens []Item
	// Predefinicao devolve o id e os valores da predefinição ativa, que valem como padrão entre a instalação e o catálogo (plano C
	// liga). nil = nenhuma predefinição.
	Predefinicao func(ctx context.Context) (string, map[string]any)
	// VersaoPodium vai no export (campo "podium").
	VersaoPodium string
}

// Service é o dono da tabela ajuste. Toda escrita passa por aqui, numa transação, sob um mutex.
type Service struct {
	opt      Options
	itens    []Item
	porChave map[string]Item
	mu       sync.Mutex
}

// New valida o catálogo e cria o serviço. Catálogo inválido é erro de programação: o teste de catálogo o pega antes.
func New(opt Options) (*Service, error) {
	if opt.DB == nil {
		return nil, errors.New("ajuste: DB obrigatório")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Env == nil {
		opt.Env = os.Getenv
	}
	itens := opt.Itens
	if itens == nil {
		itens = Catalogo()
	}
	if erros := ValidarCatalogo(itens, Secoes()); len(erros) > 0 {
		return nil, fmt.Errorf("ajuste: catálogo inválido: %s", strings.Join(erros, "; "))
	}
	s := &Service{opt: opt, itens: itens, porChave: map[string]Item{}}
	for _, it := range itens {
		s.porChave[it.Chave] = it
	}
	return s, nil
}

// Itens devolve o catálogo em uso.
func (s *Service) Itens() []Item { return s.itens }

type querier interface {
	QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row
	ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error)
}

func (s *Service) agora() string { return s.opt.Now().UTC().Format(time.RFC3339) }

const escopoInstalacao = "instalacao"

// escopoDeProjeto devolve o valor da coluna escopo para uma raiz ("" = instalação).
func escopoDeProjeto(raiz string) (string, error) {
	if raiz == "" {
		return escopoInstalacao, nil
	}
	if !filepath.IsAbs(raiz) || strings.ContainsAny(raiz, "\n\r\x00") {
		return "", &ErroInvalido{Erros: map[string]string{"projeto": "informe a raiz do repositório como caminho absoluto"}}
	}
	return "projeto:" + filepath.Clean(raiz), nil
}

// ---- erros tipados (a rota traduz em HTTP) ----

// ErroInvalido: nada foi gravado; Erros diz o que corrigir, chave a chave (HTTP 400).
type ErroInvalido struct {
	Msg   string
	Erros map[string]string
}

func (e *ErroInvalido) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "valores inválidos"
}

// ErroVersao: a versão do cliente não é a atual (HTTP 409 versao_desatualizada).
type ErroVersao struct {
	Atual   int64
	Valores api.ConfigValores
}

func (e *ErroVersao) Error() string { return "a configuração mudou em outro lugar" }

// ErroTravado: a chave é definida por variável de ambiente (HTTP 409 travado_por_ambiente).
type ErroTravado struct{ Msg string }

func (e *ErroTravado) Error() string { return e.Msg }

// ErroConflito: o pedido bate com o estado atual (desfazer de um lote cuja chave mudou depois; HTTP 409 conflict).
type ErroConflito struct{ Msg string }

func (e *ErroConflito) Error() string { return e.Msg }

// ErroNaoEncontrado: lote inexistente (HTTP 404).
type ErroNaoEncontrado struct{ Msg string }

func (e *ErroNaoEncontrado) Error() string { return e.Msg }

// ---- leitura ----

func versaoDe(ctx context.Context, q querier) (int64, error) {
	var v string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaVersao).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return n, nil
}

func linhasDe(ctx context.Context, q querier, escopo string) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT chave, valor FROM ajuste WHERE escopo = ?`, escopo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// lido decodifica e valida um valor guardado; ok=false quando a chave não é do catálogo ou o valor deixou de valer (ignorado, preservado).
func (s *Service) lido(chave, valor string) (any, bool) {
	it, ok := s.porChave[chave]
	if !ok {
		return nil, false
	}
	v, err := decodificar([]byte(valor))
	if err != nil {
		return nil, false
	}
	n, msg := validarValor(it, v)
	return n, msg == ""
}

// doAmbiente devolve o valor definido pela variável de ambiente do item (só quando existe e é válido, como o daemon faz).
func (s *Service) doAmbiente(it Item) (any, bool) {
	if it.Ambiente == "" {
		return nil, false
	}
	raw := strings.TrimSpace(s.opt.Env(it.Ambiente))
	if raw == "" {
		return nil, false
	}
	var v any = raw
	if d, err := decodificar([]byte(raw)); err == nil {
		if _, texto := d.(string); !texto {
			v = d
		}
	}
	n, msg := validarValor(it, v)
	return n, msg == ""
}

func contem(l []string, x string) bool { return slices.Contains(l, x) }

// efetivos monta o GET /v1/config: projeto › instalação › predefinição ativa › padrão; variável de ambiente válida vence tudo.
func (s *Service) efetivos(ctx context.Context, q querier, raiz string) (api.ConfigValores, error) {
	out := api.ConfigValores{Valores: map[string]api.ConfigValor{}, Ambiente: []string{}, Projeto: raiz}
	var err error
	if out.Versao, err = versaoDe(ctx, q); err != nil {
		return out, err
	}
	inst, err := linhasDe(ctx, q, escopoInstalacao)
	if err != nil {
		return out, err
	}
	var proj map[string]string
	if raiz != "" {
		esc, err := escopoDeProjeto(raiz)
		if err != nil {
			return out, err
		}
		if proj, err = linhasDe(ctx, q, esc); err != nil {
			return out, err
		}
	}
	var predef map[string]any
	if s.opt.Predefinicao != nil {
		_, predef = s.opt.Predefinicao(ctx)
	}
	for _, it := range s.itens {
		if raiz == "" && !contem(it.Escopos, api.ConfigEscopoInstalacao) {
			continue
		}
		if v, ok := s.doAmbiente(it); ok {
			out.Valores[it.Chave] = api.ConfigValor{Valor: v, Origem: api.ConfigOrigemAmbiente}
			out.Ambiente = append(out.Ambiente, it.Chave)
			continue
		}
		cv := api.ConfigValor{Valor: padraoNormalizado(it), Origem: api.ConfigOrigemPadrao}
		if pv, ok := predef[it.Chave]; ok {
			if n, msg := validarValor(it, pv); msg == "" {
				cv = api.ConfigValor{Valor: n, Origem: api.ConfigOrigemPredefinic}
			}
		}
		if raw, ok := inst[it.Chave]; ok && contem(it.Escopos, api.ConfigEscopoInstalacao) {
			if n, ok := s.lido(it.Chave, raw); ok {
				cv = api.ConfigValor{Valor: n, Origem: api.ConfigOrigemInstalacao}
			}
		}
		if raw, ok := proj[it.Chave]; ok && contem(it.Escopos, api.ConfigEscopoProjeto) {
			if n, ok := s.lido(it.Chave, raw); ok {
				cv = api.ConfigValor{Valor: n, Origem: api.ConfigOrigemProjeto}
			}
		}
		out.Valores[it.Chave] = cv
	}
	return out, nil
}

func padraoNormalizado(it Item) any {
	n, _ := validarValor(it, it.Padrao)
	return n
}

// Config devolve o valor efetivo de cada chave para a instalação (raiz "") ou para um projeto.
func (s *Service) Config(ctx context.Context, raiz string) (api.ConfigValores, error) {
	if _, err := escopoDeProjeto(raiz); err != nil {
		return api.ConfigValores{}, err
	}
	if err := s.Sincronizar(ctx); err != nil {
		return api.ConfigValores{}, err
	}
	return s.efetivos(ctx, s.opt.DB, raiz)
}

// Catalogo é a resposta de GET /v1/config/catalogo.
func (s *Service) Catalogo() api.ConfigCatalogo {
	return api.ConfigCatalogo{Secoes: Secoes(), Itens: s.itens, Funcionalidades: []api.Funcionalidade{}, Predefinicoes: []api.ConfigPredefinicao{}}
}

// ---- escrita ----

// mud é uma mudança já validada, pronta para gravar.
type mud struct {
	escopo, chave string
	antes, depois *string // JSON canônico; nil = padrão (sem linha)
	norm          any     // valor novo normalizado (nil quando depois é nil)
	rotuloErro    string
}

type pedido struct {
	escopo, chave, rotuloErro string
	raw                       json.RawMessage // null = voltar ao padrão
}

func (s *Service) rotulo(chave string) string {
	if it, ok := s.porChave[chave]; ok {
		return it.Rotulo
	}
	return chave
}

// bump sobe a versão da instalação e a devolve.
func bump(ctx context.Context, q querier) (int64, error) {
	if _, err := q.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?, '1') ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT)`, metaVersao); err != nil {
		return 0, err
	}
	return versaoDe(ctx, q)
}

func linhaDe(ctx context.Context, q querier, escopo, chave string) (*string, error) {
	var v string
	err := q.QueryRowContext(ctx, `SELECT valor FROM ajuste WHERE escopo = ? AND chave = ?`, escopo, chave).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// canonDeLinha normaliza um valor guardado para comparar (valor ilegível compara pelo texto cru).
func (s *Service) canonDeLinha(chave string, p *string) *string {
	if p == nil {
		return nil
	}
	if n, ok := s.lido(chave, *p); ok {
		c := canon(n)
		return &c
	}
	return p
}

// preparar valida os pedidos e calcula as mudanças reais (mesmo valor = nada a gravar).
func (s *Service) preparar(ctx context.Context, q querier, ps []pedido) ([]mud, map[string]string, []string, error) {
	erros := map[string]string{}
	var travadas []string
	var muds []mud
	vistos := map[string]int{}
	for _, p := range ps {
		rot := p.rotuloErro
		if rot == "" {
			rot = p.chave
		}
		it, ok := s.porChave[p.chave]
		if !ok {
			erros[rot] = "ajuste desconhecido"
			continue
		}
		proj := strings.HasPrefix(p.escopo, "projeto:")
		switch {
		case proj && !contem(it.Escopos, api.ConfigEscopoProjeto):
			erros[rot] = "este ajuste vale para toda a instalação, não por projeto"
			continue
		case !proj && !contem(it.Escopos, api.ConfigEscopoInstalacao):
			erros[rot] = "este ajuste só vale por projeto: informe o projeto"
			continue
		}
		if _, trava := s.doAmbiente(it); trava {
			travadas = append(travadas, p.chave)
			erros[rot] = fmt.Sprintf("Definido pela variável %s no serviço do Podium; remova-a para mudar aqui", it.Ambiente)
			continue
		}
		m := mud{escopo: p.escopo, chave: p.chave, rotuloErro: rot}
		if string(p.raw) != "null" {
			v, err := decodificar(p.raw)
			if err != nil {
				erros[rot] = "valor inválido"
				continue
			}
			n, msg := validarValor(it, v)
			if msg != "" {
				erros[rot] = msg
				continue
			}
			c := canon(n)
			m.depois, m.norm = &c, n
		}
		atual, err := linhaDe(ctx, q, p.escopo, p.chave)
		if err != nil {
			return nil, nil, nil, err
		}
		m.antes = s.canonDeLinha(p.chave, atual)
		if (m.antes == nil && m.depois == nil) || (m.antes != nil && m.depois != nil && *m.antes == *m.depois) {
			continue
		}
		if m.antes != nil && atual != nil { // guarda o texto exato que estava na tabela (o desfazer compara contra ele)
			m.antes = atual
		}
		k := p.escopo + "\x00" + p.chave
		if i, dup := vistos[k]; dup {
			muds[i] = m
			continue
		}
		vistos[k] = len(muds)
		muds = append(muds, m)
	}
	sort.Strings(travadas)
	return muds, erros, travadas, nil
}

// gravar aplica as mudanças dentro da transação: ajuste, evento e, para a instalação, a chave antiga da meta (gravação dupla).
func (s *Service) gravar(ctx context.Context, tx querier, muds []mud, origem, lote string) error {
	em := s.agora()
	for _, m := range muds {
		if m.depois == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM ajuste WHERE escopo = ? AND chave = ?`, m.escopo, m.chave); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `INSERT INTO ajuste(escopo, chave, valor, atualizado_em) VALUES (?,?,?,?)
			ON CONFLICT(escopo, chave) DO UPDATE SET valor = excluded.valor, atualizado_em = excluded.atualizado_em`, m.escopo, m.chave, *m.depois, em); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ajuste_evento(em, escopo, chave, antes, depois, origem, lote) VALUES (?,?,?,?,?,?,?)`,
			em, m.escopo, m.chave, m.antes, m.depois, origem, lote); err != nil {
			return err
		}
		if l, ok := legados[m.chave]; ok && m.escopo == escopoInstalacao {
			var err error
			if m.depois == nil {
				_, err = tx.ExecContext(ctx, `DELETE FROM meta WHERE key = ?`, l.Meta)
			} else {
				norm := m.norm
				if norm == nil {
					if v, e := decodificar([]byte(*m.depois)); e == nil {
						norm, _ = validarValor(s.porChave[m.chave], v)
					}
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, l.Meta, l.Para(norm))
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func chavesDe(muds []mud) []string {
	set := map[string]bool{}
	for _, m := range muds {
		set[m.chave] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Service) diferencas(muds []mud) []api.ConfigDiferenca {
	out := []api.ConfigDiferenca{}
	for _, m := range muds {
		out = append(out, api.ConfigDiferenca{Chave: m.chave, Rotulo: s.rotulo(m.chave), Escopo: m.escopo, Antes: valorJSON(m.antes), Depois: valorJSON(m.depois)})
	}
	return out
}

func valorJSON(p *string) any {
	if p == nil {
		return nil
	}
	v, err := decodificar([]byte(*p))
	if err != nil {
		return *p
	}
	return v
}

// Sincronizar traz para a tabela ajuste o que foi escrito direto na meta (rotas antigas, decisão "sempre/nunca" da primeira vez, um
// binário anterior depois de um rollback). Sem mudança não grava nada. Chamado ao subir, depois das rotas antigas e antes de ler/gravar.
func (s *Service) Sincronizar(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.opt.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	chaves, err := s.sincronizarTx(ctx, tx)
	if err != nil {
		return err
	}
	if len(chaves) == 0 {
		return nil
	}
	versao, err := bump(ctx, tx)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.avisar(versao, chaves)
	return nil
}

// sincronizarTx grava (sem subir a versão) as diferenças meta → ajuste e devolve as chaves mudadas.
func (s *Service) sincronizarTx(ctx context.Context, tx *sql.Tx) ([]string, error) {
	var muds []mud
	chaves := make([]string, 0, len(legados))
	for k := range legados {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	for _, k := range chaves {
		l, it := legados[k], s.porChave[k]
		if it.Chave == "" {
			continue
		}
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, l.Meta).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		v, ok := l.De(raw)
		if !ok {
			continue
		}
		n, msg := validarValor(it, v)
		if msg != "" {
			continue
		}
		atual, err := linhaDe(ctx, tx, escopoInstalacao, k)
		if err != nil {
			return nil, err
		}
		c := canon(n)
		if a := s.canonDeLinha(k, atual); a != nil && *a == c {
			continue
		}
		muds = append(muds, mud{escopo: escopoInstalacao, chave: k, antes: atual, depois: &c, norm: n})
	}
	if len(muds) == 0 {
		return nil, nil
	}
	// só a tabela ajuste e o evento: a meta já tem o valor
	em := s.agora()
	lote := api.NewUUIDv7()
	for _, m := range muds {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ajuste(escopo, chave, valor, atualizado_em) VALUES (?,?,?,?)
			ON CONFLICT(escopo, chave) DO UPDATE SET valor = excluded.valor, atualizado_em = excluded.atualizado_em`, m.escopo, m.chave, *m.depois, em); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ajuste_evento(em, escopo, chave, antes, depois, origem, lote) VALUES (?,?,?,?,?,?,?)`,
			em, m.escopo, m.chave, m.antes, m.depois, api.ConfigLoteTela, lote); err != nil {
			return nil, err
		}
	}
	return chavesDe(muds), nil
}

func (s *Service) avisar(versao int64, chaves []string) {
	if s.opt.Publish != nil && len(chaves) > 0 {
		s.opt.Publish(api.EventConfigMudou, api.ConfigMudouData{Versao: versao, Chaves: chaves})
	}
}

// Resultado é o que PATCH, simular, desfazer e import devolvem.
type Resultado struct {
	Versao     int64
	Lote       string
	Diferencas []api.ConfigDiferenca
	Valores    map[string]api.ConfigValor
	Impacto    api.ConfigImpacto
}

// Alterar é o PATCH /v1/config (gravar=true) e o POST /v1/config/simular (gravar=false: calcula e valida sem gravar nada).
func (s *Service) Alterar(ctx context.Context, req api.ConfigPatchRequest, gravar bool) (Resultado, error) {
	escopo, err := escopoDeProjeto(req.Projeto)
	if err != nil {
		return Resultado{}, err
	}
	if len(req.Valores) == 0 {
		return Resultado{}, &ErroInvalido{Msg: `corpo inválido: esperado {"versao": n, "valores": {"<chave>": valor | null}}`}
	}
	ps := make([]pedido, 0, len(req.Valores))
	for k, raw := range req.Valores {
		ps = append(ps, pedido{escopo: escopo, chave: k, raw: raw})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].chave < ps[j].chave })
	return s.executar(ctx, req.Projeto, &req.Versao, ps, api.ConfigLoteTela, gravar)
}

// executar é o miolo comum: sincroniza a meta, confere a versão, valida, e (se gravar) grava tudo numa transação como um lote.
func (s *Service) executar(ctx context.Context, raiz string, versao *int64, ps []pedido, origem string, gravar bool) (Resultado, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.opt.DB.BeginTx(ctx, nil)
	if err != nil {
		return Resultado{}, err
	}
	defer tx.Rollback()
	sinc, err := s.sincronizarTx(ctx, tx)
	if err != nil {
		return Resultado{}, err
	}
	atual, err := versaoDe(ctx, tx)
	if err != nil {
		return Resultado{}, err
	}
	if len(sinc) > 0 {
		atual++ // a sincronização sobe a versão (bump abaixo); quem editava com a versão antiga recebe 409
	}
	if versao != nil && *versao != atual {
		tx.Rollback()
		vals, e := s.efetivos(ctx, s.opt.DB, raiz)
		if e != nil {
			return Resultado{}, e
		}
		return Resultado{}, &ErroVersao{Atual: vals.Versao, Valores: vals}
	}
	muds, erros, travadas, err := s.preparar(ctx, tx, ps)
	if err != nil {
		return Resultado{}, err
	}
	if len(travadas) > 0 {
		return Resultado{}, &ErroTravado{Msg: erros[firstKey(erros, travadas)]}
	}
	if len(erros) > 0 {
		return Resultado{}, &ErroInvalido{Erros: erros}
	}
	res := Resultado{Diferencas: s.diferencas(muds), Impacto: ImpactoDe(muds2(muds))}
	if !gravar {
		res.Versao = atual
		return res, nil
	}
	chaves := chavesDe(muds)
	if len(muds) > 0 {
		res.Lote = api.NewUUIDv7()
		if err := s.gravar(ctx, tx, muds, origem, res.Lote); err != nil {
			return Resultado{}, err
		}
	}
	if len(muds) > 0 || len(sinc) > 0 {
		if res.Versao, err = bump(ctx, tx); err != nil {
			return Resultado{}, err
		}
		if err := tx.Commit(); err != nil {
			return Resultado{}, err
		}
		s.avisar(res.Versao, unir(sinc, chaves))
	} else {
		res.Versao = atual
	}
	vals, err := s.efetivos(ctx, s.opt.DB, raiz)
	if err != nil {
		return Resultado{}, err
	}
	res.Valores = vals.Valores
	return res, nil
}

func firstKey(erros map[string]string, travadas []string) string {
	for _, t := range travadas {
		if _, ok := erros[t]; ok {
			return t
		}
	}
	return travadas[0]
}

func unir(a, b []string) []string {
	set := map[string]bool{}
	for _, x := range append(slices.Clone(a), b...) {
		set[x] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Desfazer grava o inverso de um lote como lote novo (origem "desfazer"). 409 se uma chave do lote mudou depois.
func (s *Service) Desfazer(ctx context.Context, lote string) (Resultado, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.opt.DB.BeginTx(ctx, nil)
	if err != nil {
		return Resultado{}, err
	}
	defer tx.Rollback()
	sinc, err := s.sincronizarTx(ctx, tx)
	if err != nil {
		return Resultado{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT escopo, chave, antes, depois, origem FROM ajuste_evento WHERE lote = ? ORDER BY id`, lote)
	if err != nil {
		return Resultado{}, err
	}
	type ev struct {
		escopo, chave, origem string
		antes, depois         *string
	}
	var evs []ev
	for rows.Next() {
		var e ev
		if err := rows.Scan(&e.escopo, &e.chave, &e.antes, &e.depois, &e.origem); err != nil {
			rows.Close()
			return Resultado{}, err
		}
		evs = append(evs, e)
	}
	rows.Close()
	if len(evs) == 0 {
		return Resultado{}, &ErroNaoEncontrado{Msg: "lote não encontrado"}
	}
	var muds []mud
	for _, e := range evs {
		if e.origem == api.ConfigLoteMigracao {
			return Resultado{}, &ErroInvalido{Msg: "a cópia inicial da configuração não pode ser desfeita"}
		}
		atual, err := linhaDe(ctx, tx, e.escopo, e.chave)
		if err != nil {
			return Resultado{}, err
		}
		if !igualCanon(s.canonDeLinha(e.chave, atual), s.canonDeLinha(e.chave, e.depois)) {
			return Resultado{}, &ErroConflito{Msg: fmt.Sprintf("“%s” mudou depois deste lote; desfaça primeiro a mudança mais recente", s.rotulo(e.chave))}
		}
		m := mud{escopo: e.escopo, chave: e.chave, antes: atual, depois: e.antes}
		if m.depois != nil {
			if it, ok := s.porChave[e.chave]; ok {
				v, err := decodificar([]byte(*m.depois))
				if err != nil {
					return Resultado{}, &ErroConflito{Msg: fmt.Sprintf("o valor anterior de “%s” não é mais válido", s.rotulo(e.chave))}
				}
				n, msg := validarValor(it, v)
				if msg != "" {
					return Resultado{}, &ErroConflito{Msg: fmt.Sprintf("o valor anterior de “%s” não é mais válido (%s)", s.rotulo(e.chave), msg)}
				}
				c := canon(n)
				m.depois, m.norm = &c, n
			}
		}
		muds = append(muds, m)
	}
	res := Resultado{Diferencas: s.diferencas(muds), Impacto: ImpactoDe(muds2(muds))}
	res.Lote = api.NewUUIDv7()
	if err := s.gravar(ctx, tx, muds, api.ConfigLoteDesfazer, res.Lote); err != nil {
		return Resultado{}, err
	}
	if res.Versao, err = bump(ctx, tx); err != nil {
		return Resultado{}, err
	}
	if err := tx.Commit(); err != nil {
		return Resultado{}, err
	}
	s.avisar(res.Versao, unir(sinc, chavesDe(muds)))
	vals, err := s.efetivos(ctx, s.opt.DB, "")
	if err != nil {
		return Resultado{}, err
	}
	res.Valores = vals.Valores
	return res, nil
}

func igualCanon(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Historico devolve os últimos lotes (do mais novo ao mais velho).
func (s *Service) Historico(ctx context.Context, limite int) ([]api.ConfigLote, error) {
	if err := s.Sincronizar(ctx); err != nil {
		return nil, err
	}
	if limite <= 0 {
		limite = 50
	}
	limite = min(limite, 200)
	rows, err := s.opt.DB.QueryContext(ctx, `SELECT lote FROM ajuste_evento GROUP BY lote ORDER BY MAX(id) DESC LIMIT ?`, limite)
	if err != nil {
		return nil, err
	}
	var lotes []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			rows.Close()
			return nil, err
		}
		lotes = append(lotes, l)
	}
	rows.Close()
	out := []api.ConfigLote{}
	for _, l := range lotes {
		er, err := s.opt.DB.QueryContext(ctx, `SELECT em, escopo, chave, antes, depois, origem FROM ajuste_evento WHERE lote = ? ORDER BY id`, l)
		if err != nil {
			return nil, err
		}
		lt := api.ConfigLote{Lote: l, Mudancas: []api.ConfigMudanca{}}
		for er.Next() {
			var em, esc, ch, origem string
			var antes, depois *string
			if err := er.Scan(&em, &esc, &ch, &antes, &depois, &origem); err != nil {
				er.Close()
				return nil, err
			}
			lt.Em, lt.Origem = em, origem
			lt.Mudancas = append(lt.Mudancas, api.ConfigMudanca{Chave: ch, Rotulo: s.rotulo(ch), Escopo: esc, Antes: valorJSON(antes), Depois: valorJSON(depois)})
		}
		er.Close()
		lt.Desfazivel = lt.Origem != api.ConfigLoteMigracao
		out = append(out, lt)
	}
	return out, nil
}
