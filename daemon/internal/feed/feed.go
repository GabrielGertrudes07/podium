// Package feed agrega o "o que aconteceu desde o seu último acesso" (plano 158): só leitura do que o daemon já guarda
// (sessões, relatos de filhas com PR, execuções de funcionários, fila) mais a marca de visto por dispositivo.
// Zero chamada de modelo e zero chamada ao GitHub: PR e testes vêm do que a executora relatou.
package feed

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// TetoItens é o máximo de itens devolvido (os mais recentes); Cortado avisa quando havia mais.
const TetoItens = 50

// JanelaPadrao é até onde o feed olha para trás quando o dispositivo nunca marcou visto.
const JanelaPadrao = 24 * time.Hour

// Item, GastoConta e Resposta são os tipos do contrato (api.Feed*).
type (
	Item       = api.FeedItem
	GastoConta = api.FeedGastoConta
	Resposta   = api.Feed
)

// Servico lê o banco (só SELECT, mais a marca em meta).
type Servico struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Servico) agora() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func fmtT(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// A marca de visto mora na tabela meta (chave feed_visto:<dispositivo>): sem migration; RFC 3339 UTC compara como texto.
func chave(disp string) string { return "feed_visto:" + disp }

// Visto devolve a marca do dispositivo ("" = nunca marcou).
func (s *Servico) Visto(ctx context.Context, disp string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, chave(disp)).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// MarcarVisto grava a marca do dispositivo em ate (nunca no futuro nem para trás da marca atual). ate vazio = agora.
func (s *Servico) MarcarVisto(ctx context.Context, disp, ate string) (string, error) {
	agora := s.agora()
	t := agora
	if ate != "" {
		p, err := time.Parse(time.RFC3339, ate)
		if err != nil {
			return "", fmt.Errorf("ate inválido: %w", err)
		}
		if p.Before(agora) {
			t = p
		}
	}
	v := fmtT(t)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value WHERE excluded.value > meta.value`, chave(disp), v)
	if err != nil {
		return "", err
	}
	return s.Visto(ctx, disp)
}

// Ler monta o feed do dispositivo. desde vazio = a marca do dispositivo (ou 24 h atrás se nunca marcou).
func (s *Servico) Ler(ctx context.Context, disp, desde string) (Resposta, error) {
	agora := s.agora()
	if desde == "" {
		v, err := s.Visto(ctx, disp)
		if err != nil {
			return Resposta{}, err
		}
		desde = v
	}
	if desde == "" {
		desde = fmtT(agora.Add(-JanelaPadrao))
	} else if _, err := time.Parse(time.RFC3339, desde); err != nil {
		return Resposta{}, fmt.Errorf("desde inválido: %w", err)
	}
	r := Resposta{Desde: desde, Agora: fmtT(agora), Itens: []Item{}, Gasto: []GastoConta{}}
	var todos []Item
	for _, f := range []func(context.Context, string) ([]Item, error){s.sessoes, s.prs, s.execucoes, s.fila} {
		its, err := f(ctx, desde)
		if err != nil {
			return Resposta{}, err
		}
		todos = append(todos, its...)
	}
	sort.SliceStable(todos, func(i, j int) bool { return todos[i].Em > todos[j].Em })
	if len(todos) > TetoItens {
		todos, r.Cortado = todos[:TetoItens], true
	}
	if todos != nil {
		r.Itens = todos
	}
	g, err := s.gasto(ctx, desde)
	if err != nil {
		return Resposta{}, err
	}
	r.Gasto = g
	return r, nil
}

func (s *Servico) sessoes(ctx context.Context, desde string) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, title, ended_at, end_reason FROM session
		WHERE ended_at IS NOT NULL AND ended_at > ? ORDER BY ended_at DESC LIMIT ?`, desde, TetoItens+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var id, titulo, em, motivo string
		if err := rows.Scan(&id, &titulo, &em, &motivo); err != nil {
			return nil, err
		}
		tipo, rotulo := "sessao_encerrada", "Sessão encerrada"
		switch {
		case strings.HasPrefix(motivo, "concluída"):
			tipo, rotulo = "sessao_concluida", "Sessão concluída"
		case strings.HasPrefix(motivo, "rotacionada"):
			tipo, rotulo = "sessao_rotacionada", "Sessão rotacionada"
		}
		out = append(out, Item{Tipo: tipo, ID: id, Titulo: rotulo + ": " + titulo, Detalhe: motivo, Em: em, Link: "sessao/" + id})
	}
	return out, rows.Err()
}

// prs lê os relatos das filhas que trouxeram PR (o que ela informou, com os testes que relatou; sem consulta ao GitHub).
func (s *Servico) prs(ctx context.Context, desde string) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT e.id, e.child_id, COALESCE(s.title, e.child_id), e.at,
			COALESCE(json_extract(e.data, '$.report.pr'), ''), COALESCE(json_extract(e.data, '$.report.testes'), '')
		FROM child_event e LEFT JOIN session s ON s.id = e.child_id
		WHERE e.kind = 'child_report' AND e.at > ? AND COALESCE(json_extract(e.data, '$.report.pr'), '') <> ''
		ORDER BY e.id DESC LIMIT ?`, desde, TetoItens+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var eid int64
		var child, titulo, em, pr, testes string
		if err := rows.Scan(&eid, &child, &titulo, &em, &pr, &testes); err != nil {
			return nil, err
		}
		out = append(out, Item{Tipo: "pr", ID: fmt.Sprint(eid), Titulo: "PR " + pr + " (" + titulo + ")", Detalhe: testes, Em: em, Link: "sessao/" + child})
	}
	return out, rows.Err()
}

func (s *Servico) execucoes(ctx context.Context, desde string) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT x.id, x.funcionario_id, COALESCE(f.nome, x.funcionario_id), x.terminou_em, x.estado, x.motivo
		FROM funcionario_execucao x LEFT JOIN funcionario f ON f.id = x.funcionario_id
		WHERE x.terminou_em IS NOT NULL AND x.terminou_em > ? ORDER BY x.terminou_em DESC LIMIT ?`, desde, TetoItens+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var id, fid, nome, em, estado, motivo string
		if err := rows.Scan(&id, &fid, &nome, &em, &estado, &motivo); err != nil {
			return nil, err
		}
		d := strings.ReplaceAll(estado, "_", " ")
		if motivo != "" {
			d += ": " + motivo
		}
		out = append(out, Item{Tipo: "execucao", ID: id, Titulo: "Execução de " + nome, Detalhe: d, Em: em, Link: "funcionario/" + fid})
	}
	return out, rows.Err()
}

// fila traz os itens da fila decididos desde a marca (os pendentes já aparecem em Pendências).
func (s *Servico) fila(ctx context.Context, desde string) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind, status, preview, command, decided_at FROM queue_item
		WHERE decided_at IS NOT NULL AND decided_at > ? ORDER BY decided_at DESC LIMIT ?`, desde, TetoItens+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var id, kind, status, preview, cmd, em string
		if err := rows.Scan(&id, &kind, &status, &preview, &cmd, &em); err != nil {
			return nil, err
		}
		d := preview
		if d == "" {
			d = cmd
		}
		if len([]rune(d)) > 140 {
			d = string([]rune(d)[:140]) + "…"
		}
		out = append(out, Item{Tipo: "fila", ID: id, Titulo: "Pedido " + kind + " " + status, Detalhe: d, Em: em, Link: "fila"})
	}
	return out, rows.Err()
}

// gasto soma, por conta, o custo das sessões encerradas e das execuções terminadas desde a marca.
func (s *Servico) gasto(ctx context.Context, desde string) ([]GastoConta, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT conta, SUM(usd) FROM (
			SELECT account AS conta, cost_usd AS usd FROM session WHERE ended_at IS NOT NULL AND ended_at > ?1
			UNION ALL
			SELECT conta, custo_usd FROM funcionario_execucao WHERE terminou_em IS NOT NULL AND terminou_em > ?1
		) WHERE conta <> '' GROUP BY conta HAVING SUM(usd) > 0 ORDER BY SUM(usd) DESC`, desde)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GastoConta{}
	for rows.Next() {
		var g GastoConta
		if err := rows.Scan(&g.Conta, &g.USD); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
