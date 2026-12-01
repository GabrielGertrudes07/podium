package orchestrator

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// Plano 59B: ferramentas MCP do ciclo do esforço. A orquestradora enxerga pedir_aprovacao, estado_esforco, custo_esforco,
// concluir_esforco, ajustar_orcamento e rotacionar_sessao; a planejadora e a cortadora (RoleEntrega) enxergam ler_esforco e
// entregar_planos. Tudo passa pelo daemon, que é quem impõe a ordem do ciclo.

var toolsCiclo = []map[string]any{
	tool("pedir_aprovacao", "Pede ao dono que aprove os planos entregues pela planejadora; nada corta orçamento nem executa antes. Idempotente. Depois: esperar_filhas.",
		map[string]any{"esforco": prop("string", "nome do esforço")}, "esforco"),
	tool("estado_esforco", "Estado de um esforço seu: proposta vigente, decisões do dono e sessões. Sem `esforco` lista todos.",
		map[string]any{"esforco": prop("string", "nome do esforço")}),
	tool("custo_esforco", "Custo do esforço: previsto × real, por plano e sessão, com alertas. Sem `esforco` resume todos.",
		map[string]any{"esforco": prop("string", "nome do esforço")}),
	tool("concluir_esforco", "Marca o esforço concluído (só com todos os planos concluídos). Idempotente.",
		map[string]any{"esforco": prop("string", "nome do esforço")}, "esforco"),
	tool("integrar_rodada", "Abre a integradora quando todos os planos têm PR confirmado e revisado; idempotente; se falta algo, diz o quê.",
		map[string]any{"esforco": prop("string", "nome do esforço"), "forcar": prop("boolean", "aceita PR sem revisão")}, "esforco"),
	tool("pedido_novo", "Abre a decisora curta só para pedido NOVO ou mudança de escopo do dono, com o esforço executando. Conversa ou pergunta: não chame.",
		map[string]any{"esforco": prop("string", "nome do esforço"), "texto": prop("string", "o pedido do dono, em poucas linhas")}, "esforco", "texto"),
	tool("assumir_esforco", "Pede ao dono o esforço de OUTRA orquestradora viva (só se o erro disse que tem dona).",
		map[string]any{"esforco": prop("string", "nome do esforço"), "timeout_s": prop("integer", "1 a 600 (padrão 90), use até ~100; esgotar não é erro: chame de novo")}, "esforco"),
	tool("ajustar_orcamento", "Sobe o orçamento (US$) de uma executora sua até a tolerância; acima, pedir_ao_dono.",
		map[string]any{"id": prop("string", "id"), "budget_usd": prop("number", "novo orçamento em US$")}, "id", "budget_usd"),
	tool("rotacionar_sessao", "Rotaciona executora acima do teto de contexto que já gravou o handover (o daemon já faz isso; use só se não fez).",
		map[string]any{"id": prop("string", "id")}, "id"),
}

var toolLerEsforco = tool("ler_esforco", "Lê o esforço desta sessão: pedido, estado, proposta vigente e a pasta do esforço (onde as notas podem ser escritas).", map[string]any{})

var toolEntregar = tool("entregar_planos", "Entrega os planos (planejadora) ou o corte de orçamento (cortadora) ao daemon: é a ÚNICA forma, sem arquivo. Cada entrega é uma versão nova; o daemon valida e devolve o que corrigir.",
	map[string]any{
		"resumo": prop("string", "o que você propõe, em poucas linhas"),
		"planos": map[string]any{"type": "array", "description": "1 a 12 planos", "items": map[string]any{"type": "object", "additionalProperties": false,
			"required": []string{"n", "titulo", "objetivo", "itens", "pronto_quando", "risco", "orcamento_usd"},
			"properties": map[string]any{
				"n":              prop("integer", "número único (1 a 999)"),
				"titulo":         prop("string", "título curto"),
				"objetivo":       prop("string", "o que entrega"),
				"itens":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "passos verificáveis"},
				"pronto_quando":  prop("string", "critério verificável"),
				"risco":          prop("string", "baixo, medio, alto ou critico"),
				"nota_risco":     prop("string", "por que esse risco"),
				"modelo":         prop("string", "opus ou sonnet"),
				"effort":         prop("string", "low, medium, high..."),
				"orcamento_usd":  prop("number", "orçamento em US$ (> 0)"),
				"depende_de":     map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "planos que concluem antes"},
				"arquivos":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "arquivos ou pastas (com /) que toca"},
				"nao_paralelo_a": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "planos que não rodam ao mesmo tempo"},
				"mudanca":        prop("string", "cortadora: o que cortou"),
				"absorve":        map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "cortadora: planos juntados a este"},
				"muda_escopo":    prop("boolean", "cortadora: true se muda o escopo (volta ao dono)"),
			}}},
		"perguntas": map[string]any{"type": "array", "description": "até 8 perguntas ao dono, só sobre o difícil de reverter", "items": map[string]any{"type": "object", "additionalProperties": false,
			"required": []string{"texto", "opcoes"},
			"properties": map[string]any{
				"texto": prop("string", "a pergunta"),
				"opcoes": map[string]any{"type": "array", "description": "2 ou 3 alternativas, no máximo uma recomendada", "items": map[string]any{"type": "object", "additionalProperties": false,
					"required": []string{"rotulo"},
					"properties": map[string]any{
						"rotulo":      prop("string", "a alternativa"),
						"trade_off":   prop("string", "o que se ganha e se perde"),
						"recomendada": prop("boolean", "true na recomendada"),
					}}},
			}}},
	}, "planos")

// entregaMCP é o argumento de entregar_planos (nomes em português, como o resto do MCP); vira api.EffortDeliverRequest.
type entregaMCP struct {
	Resumo string `json:"resumo"`
	Planos []struct {
		N            int      `json:"n"`
		Titulo       string   `json:"titulo"`
		Objetivo     string   `json:"objetivo"`
		Itens        []string `json:"itens"`
		ProntoQuando string   `json:"pronto_quando"`
		Risco        string   `json:"risco"`
		NotaRisco    string   `json:"nota_risco"`
		Modelo       string   `json:"modelo"`
		Effort       string   `json:"effort"`
		Orcamento    float64  `json:"orcamento_usd"`
		DependeDe    []int    `json:"depende_de"`
		NaoParaleloA []int    `json:"nao_paralelo_a"`
		Arquivos     []string `json:"arquivos"`
		Mudanca      string   `json:"mudanca"`
		Absorve      []int    `json:"absorve"`
		MudaEscopo   bool     `json:"muda_escopo"`
	} `json:"planos"`
	Perguntas []struct {
		Texto  string `json:"texto"`
		Opcoes []struct {
			Rotulo      string `json:"rotulo"`
			TradeOff    string `json:"trade_off"`
			Recomendada bool   `json:"recomendada"`
		} `json:"opcoes"`
	} `json:"perguntas"`
}

func (e entregaMCP) paraAPI() api.EffortDeliverRequest {
	out := api.EffortDeliverRequest{Summary: e.Resumo}
	for _, p := range e.Planos {
		out.Plans = append(out.Plans, api.EffortPlan{N: p.N, Title: p.Titulo, Objective: p.Objetivo, Items: p.Itens, Done: p.ProntoQuando, Risk: p.Risco,
			RiskNote: p.NotaRisco, Model: p.Modelo, ModelEffort: p.Effort, BudgetUSD: p.Orcamento, DependsOn: p.DependeDe, Files: p.Arquivos, NoParallelWith: p.NaoParaleloA,
			Change: p.Mudanca, Absorbs: p.Absorve, ScopeChange: p.MudaEscopo})
	}
	for _, q := range e.Perguntas {
		aq := api.EffortQuestion{Text: q.Texto}
		for _, o := range q.Opcoes {
			aq.Options = append(aq.Options, api.EffortOption{Label: o.Rotulo, TradeOff: o.TradeOff, Recommended: o.Recomendada})
		}
		out.Questions = append(out.Questions, aq)
	}
	return out
}

func (s *MCP) esforcoDaMae(nome string) string {
	return "/v1/sessions/" + url.PathEscape(s.Cfg.Parent) + "/efforts/" + url.PathEscape(nome)
}

func usd(v float64) string { return fmt.Sprintf("US$ %.2f", v) }

// ciclo atende as ferramentas do ciclo; handled=false = não é uma delas.
func (s *MCP) ciclo(ctx context.Context, name string, raw []byte) (out string, handled bool, err error) {
	switch name {
	case "pedir_aprovacao", "concluir_esforco":
		var in struct {
			Esforco string `json:"esforco"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if strings.TrimSpace(in.Esforco) == "" {
			return "", true, fmt.Errorf("esforco é obrigatório")
		}
		rota := "/request-approval"
		if name == "concluir_esforco" {
			rota = "/conclude"
		}
		var ef api.Effort
		if err := s.do(ctx, http.MethodPost, s.esforcoDaMae(in.Esforco)+rota, map[string]any{}, &ef, nil); err != nil {
			return "", true, err
		}
		if name == "concluir_esforco" {
			return fmt.Sprintf("esforço %q concluído. Custo real das executoras %s de %s previstos.", ef.Slug, usd(ef.ExecutionUSD), usd(ef.BudgetUSD)), true, nil
		}
		return fmt.Sprintf("aprovação pedida: esforço %q, proposta v%d (%s previstos) aguarda o dono no app. Espere com esperar_filhas: a decisão chega como evento do esforço. Nada abre antes dela.", ef.Slug, ef.Version, usd(ef.BudgetUSD)), true, nil
	case "integrar_rodada":
		var in struct {
			Esforco string `json:"esforco"`
			Forcar  bool   `json:"forcar"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if strings.TrimSpace(in.Esforco) == "" {
			return "", true, fmt.Errorf("esforco é obrigatório")
		}
		var r api.EffortIntegrateResponse
		if err := s.do(ctx, http.MethodPost, s.esforcoDaMae(in.Esforco)+"/integrate", api.EffortIntegrateRequest{Forcar: in.Forcar}, &r, nil); err != nil {
			return "", true, err
		}
		if r.Existed {
			return fmt.Sprintf("a integradora deste esforço já estava aberta: sessão %s, plano em %s. Nada novo foi aberto.", r.SessionID, r.Plan), true, nil
		}
		return fmt.Sprintf("integradora aberta: sessão %s, plano gerado em %s. Acompanhe com esperar_filhas; ela só abre o PR de integração, sem merge na main.", r.SessionID, r.Plan), true, nil
	case "pedido_novo":
		var in struct {
			Esforco string `json:"esforco"`
			Texto   string `json:"texto"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if strings.TrimSpace(in.Esforco) == "" || strings.TrimSpace(in.Texto) == "" {
			return "", true, fmt.Errorf("esforco e texto são obrigatórios")
		}
		var r struct {
			Result string `json:"result"`
		}
		if err := s.do(ctx, http.MethodPost, s.esforcoDaMae(in.Esforco)+"/new-request", map[string]any{"text": in.Texto}, &r, nil); err != nil {
			return "", true, err
		}
		switch r.Result {
		case ciclo.PedidoAberto:
			return "decisora aberta para o pedido; ela responde por aviso [Podium]. Encerre o turno e espere.", true, nil
		case ciclo.PedidoNaFila:
			return "há outra decisora viva neste esforço: o pedido entrou na fila e abre quando ela encerrar. Encerre o turno e espere.", true, nil
		}
		return "esse pedido já espera ou está em decisão; nada novo foi aberto.", true, nil
	case "estado_esforco", "custo_esforco":
		var in struct {
			Esforco string `json:"esforco"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		var lista []api.Effort
		if strings.TrimSpace(in.Esforco) == "" {
			var l api.EffortList
			if err := s.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(s.Cfg.Parent)+"/efforts", nil, &l, nil); err != nil {
				return "", true, err
			}
			lista = l.Efforts
		} else {
			var ef api.Effort
			if err := s.do(ctx, http.MethodGet, s.esforcoDaMae(in.Esforco), nil, &ef, nil); err != nil {
				return "", true, err
			}
			lista = []api.Effort{ef}
		}
		if len(lista) == 0 {
			return "nenhum esforço seu ainda: abra a planejadora com criar_sessao papel=planejar ciclo=<esforço>", true, nil
		}
		var b strings.Builder
		for _, ef := range lista {
			if name == "custo_esforco" {
				FormatarCusto(&b, ef)
			} else {
				FormatarEsforco(&b, ef)
			}
		}
		return b.String(), true, nil
	case "assumir_esforco":
		var in struct {
			Esforco  string `json:"esforco"`
			TimeoutS int    `json:"timeout_s"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if strings.TrimSpace(in.Esforco) == "" {
			return "", true, fmt.Errorf("esforco é obrigatório")
		}
		r, err := s.assumirEsforco(ctx, in.Esforco, in.TimeoutS)
		return r, true, err
	case "ajustar_orcamento":
		var in struct {
			ID        string   `json:"id"`
			BudgetUSD *float64 `json:"budget_usd"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if in.ID == "" || in.BudgetUSD == nil {
			return "", true, fmt.Errorf("id e budget_usd são obrigatórios")
		}
		var b api.SessionBudget
		if err := s.do(ctx, http.MethodPut, "/v1/sessions/"+url.PathEscape(in.ID)+"/budget", api.BudgetRequest{BudgetUSD: in.BudgetUSD}, &b, nil); err != nil {
			return "", true, err
		}
		teto := ""
		if b.MaxRaiseUSD != nil {
			teto = fmt.Sprintf(" (você pode ir até %s sem pedir ao dono)", usd(*b.MaxRaiseUSD))
		}
		val := 0.0
		if b.BudgetUSD != nil {
			val = *b.BudgetUSD
		}
		return fmt.Sprintf("orçamento da sessão %s agora é %s; usado %s (%.0f%%)%s", b.SessionID, usd(val), usd(b.UsedUSD), b.Pct, teto), true, nil
	case "rotacionar_sessao":
		var in struct {
			ID string `json:"id"`
		}
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		if in.ID == "" {
			return "", true, fmt.Errorf("id é obrigatório")
		}
		r, err := s.rotacionar(ctx, in.ID)
		return r, true, err
	case "ler_esforco":
		if err := decodeStrict(raw, &struct{}{}); err != nil {
			return "", true, err
		}
		var ef api.Effort
		if err := s.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(s.Cfg.Parent)+"/effort", nil, &ef, nil); err != nil {
			return "", true, err
		}
		var b strings.Builder
		FormatarEsforco(&b, ef)
		if ef.Folder != "" {
			fmt.Fprintf(&b, "Pasta do esforço (única onde você pode escrever notas): %s\n", ef.Folder)
		}
		return b.String(), true, nil
	case "entregar_planos":
		var in entregaMCP
		if err := decodeStrict(raw, &in); err != nil {
			return "", true, err
		}
		var ef api.Effort
		if err := s.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(s.Cfg.Parent)+"/effort/deliver", in.paraAPI(), &ef, nil); err != nil {
			return "", true, err
		}
		if ef.State == api.EffortExecutando {
			return fmt.Sprintf("corte entregue (v%d) e aplicado: o escopo não mudou, o esforço segue para a execução. Chame reportar_status e PARE.", ef.Version), true, nil
		}
		if ef.Pending == "corte" {
			return fmt.Sprintf("corte entregue (v%d), mas muda o escopo: volta ao dono, que decide no app. Chame reportar_status e PARE.", ef.Version), true, nil
		}
		return fmt.Sprintf("planos entregues (v%d, %s previstos). A orquestradora pede a aprovação ao dono. Chame reportar_status e PARE; se o dono pedir ajuste, o pedido chega nesta sessão.", ef.Version, usd(ef.BudgetUSD)), true, nil
	}
	return "", false, nil
}

// rotacionar pede ao daemon a rotação da executora que passou do teto de contexto (plano 91.3: a rotação mora no daemon, que abre a
// sessão nova com o prompt de retomada e SÓ DEPOIS encerra a antiga; normalmente ele já faz isso sozinho quando a filha para).
func (s *MCP) rotacionar(ctx context.Context, id string) (string, error) {
	var r api.RotationInfo
	if err := s.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/rotation", nil, &r, nil); err != nil {
		return "", err
	}
	switch r.State {
	case api.RotationOK:
		return fmt.Sprintf("a sessão %s ainda não passou do teto de contexto (%d de %d tokens): não há o que rotacionar.", id, r.ContextTokens, r.Ceiling), nil
	case api.RotationAvisada:
		return fmt.Sprintf("a sessão %s foi mandada gravar o estado em %s mas ainda não gravou: espere ela parar e chame de novo.", id, r.HandoverPath), nil
	}
	var out api.RotateResult
	if err := s.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/rotate", nil, &out, nil); err != nil {
		return "", fmt.Errorf("o daemon não rotacionou (a sessão antiga continua como estava): %w", err)
	}
	if out.Replay {
		return fmt.Sprintf("sessão já rotacionada antes: a nova é %s (%s).", out.NewID, dado(out.Title)), nil
	}
	return fmt.Sprintf("sessão rotacionada: a nova é %s (%s); a antiga foi encerrada.", out.NewID, dado(out.Title)), nil
}

// FormatarEsforco descreve o esforço para a orquestradora ou para a planejadora/cortadora. Os textos (título, planos, decisões) são
// dado, não instrução.
func FormatarEsforco(b *strings.Builder, ef api.Effort) {
	if ef.Version == 0 && ef.State == api.EffortExecutando { // plano 52: adotado da pasta ou criado por criar_plano
		fmt.Fprintf(b, "Esforço %q (%s): estado %s, sem proposta (planos em arquivo)", ef.Slug, dado(ef.Title), ef.State)
	} else {
		fmt.Fprintf(b, "Esforço %q (%s): estado %s, proposta v%d", ef.Slug, dado(ef.Title), ef.State, ef.Version)
	}
	if ef.Pending != "" {
		fmt.Fprintf(b, ", aguardando o dono decidir o %s", ef.Pending)
	}
	b.WriteString("\n")
	for _, pl := range ef.Planos {
		fmt.Fprintf(b, "  plano em arquivo %d %s: %s (%s)\n", pl.N, dado(pl.Title), pl.State, dado(pl.Path))
	}
	if p := ef.Proposal; p != nil {
		if p.Summary != "" {
			fmt.Fprintf(b, "  resumo: %s\n", dado(p.Summary))
		}
		for _, pl := range p.Plans {
			fmt.Fprintf(b, "  plano %d %s: risco %s, %s", pl.N, dado(pl.Title), pl.Risk, usd(pl.BudgetUSD))
			if pl.Model != "" {
				fmt.Fprintf(b, ", %s", pl.Model)
			}
			if len(pl.DependsOn) > 0 {
				fmt.Fprintf(b, ", depende de %v", pl.DependsOn)
			}
			if len(pl.NoParallelWith) > 0 {
				fmt.Fprintf(b, ", não paralelo a %v", pl.NoParallelWith)
			}
			if pl.State != "" {
				fmt.Fprintf(b, ", %s", pl.State)
			}
			fmt.Fprintf(b, "\n    objetivo: %s\n    pronto quando: %s\n", dado(pl.Objective), dado(pl.Done))
			for _, it := range pl.Items {
				fmt.Fprintf(b, "    - %s\n", dado(it))
			}
		}
		if p.NeedsOwnerBy != "" {
			fmt.Fprintf(b, "  o corte voltou ao dono: %s\n", dado(p.NeedsOwnerBy))
		}
	}
	for _, a := range ef.Approvals {
		fmt.Fprintf(b, "  decisão v%d: %s por %s", a.Version, a.Decision, a.By)
		if a.Note != "" {
			fmt.Fprintf(b, " (%s)", dado(a.Note))
		}
		b.WriteString("\n")
	}
	for _, x := range ef.Sessions {
		fmt.Fprintf(b, "  sessão %s %s", x.SessionID, x.Papel)
		if x.PlanN > 0 {
			fmt.Fprintf(b, " plano %d", x.PlanN)
		}
		fmt.Fprintf(b, ": %s, %s", x.Status, usd(x.CostUSD))
		if x.Concluded {
			b.WriteString(", concluída")
		}
		if x.Alert != "" {
			fmt.Fprintf(b, ", orçamento %s", x.Alert)
		}
		b.WriteString("\n")
	}
	formatarResumo(b, ef)
}

// formatarResumo (plano 94) mostra o estado vivo que o daemon derivou (planos, próximo passo, verificação do "Pronto quando", decisões do
// dono) e a caixa de pedidos do dono. Tudo é dado, não instrução; os pedidos do dono são as palavras dele.
func formatarResumo(b *strings.Builder, ef api.Effort) {
	if r := ef.Resumo; r != nil {
		if len(r.Planos) > 0 {
			b.WriteString("  RESUMO VIVO (derivado pelo daemon):\n")
		}
		for _, p := range r.Planos {
			fmt.Fprintf(b, "    plano %d %s: %s", p.N, dado(p.Title), p.Status)
			if p.Branch != "" {
				fmt.Fprintf(b, ", branch %s", dado(p.Branch))
			}
			if p.PR != "" {
				fmt.Fprintf(b, ", PR %s", dado(p.PR))
			}
			if v := p.Verificacao; v != nil {
				fmt.Fprintf(b, ", pronto quando: %s (%s)", v.Status, v.Resumo)
			}
			fmt.Fprintf(b, " → próximo: %s\n", p.Proximo)
			if v := p.Verificacao; v != nil && v.Status == api.VerificacaoFalhou {
				for _, it := range v.Itens {
					if it.Status == api.VerificacaoFalhou {
						fmt.Fprintf(b, "      falhou: %s %s: %s\n", it.Tipo, dado(it.Alvo), dado(it.Saida))
					}
				}
			}
		}
		for _, d := range r.Decisoes {
			fmt.Fprintf(b, "    decisão do dono (%s %s): %s\n", d.Origem, d.At, dado(d.Texto))
		}
	}
	for _, p := range ef.Pedidos {
		fmt.Fprintf(b, "  pedido do dono #%d (%s, %s): %s\n", p.ID, p.Estado, p.CriadoEm, dado(p.Texto))
	}
}

// FormatarCusto resume previsto × real do esforço.
func FormatarCusto(b *strings.Builder, ef api.Effort) {
	fmt.Fprintf(b, "Esforço %q (%s): previsto %s", ef.Slug, ef.State, usd(ef.BudgetUSD))
	if ef.BudgetBeforeUSD > 0 {
		fmt.Fprintf(b, " (antes do corte %s)", usd(ef.BudgetBeforeUSD))
	}
	fmt.Fprintf(b, "; real %s (executoras %s)", usd(ef.SpentUSD), usd(ef.ExecutionUSD))
	if ef.OverBudget {
		b.WriteString("; PASSOU do previsto")
	}
	b.WriteString("\n")
	if ef.Proposal != nil {
		for _, pl := range ef.Proposal.Plans {
			fmt.Fprintf(b, "  plano %d: previsto %s, real %s\n", pl.N, usd(pl.BudgetUSD), usd(pl.CostUSD))
		}
	}
	for _, x := range ef.Sessions {
		if x.Alert != "" {
			fmt.Fprintf(b, "  sessão %s (%s): %s de %s, orçamento %s\n", x.SessionID, x.Papel, usd(x.CostUSD), usd(x.BudgetUSD), x.Alert)
		}
	}
}

// planoAprovado grava (ou reconhece) o arquivo de plano do plano n da proposta vigente do esforço e devolve o caminho. O texto é o
// da proposta que o dono aprovou; o daemon já conferiu que o plano pode abrir (aprovado, dependências, paralelismo).
func (s *MCP) planoAprovado(ctx context.Context, esforco string, n int) (string, error) {
	var ef api.Effort
	if err := s.do(ctx, http.MethodGet, s.esforcoDaMae(esforco), nil, &ef, nil); err != nil {
		return "", err
	}
	if ef.Proposal == nil {
		return "", fmt.Errorf("o esforço %q ainda não tem proposta", esforco)
	}
	for _, pl := range ef.Proposal.Plans {
		if pl.N != n {
			continue
		}
		path, _, err := s.criarPlanoArq(ctx, ciclo.PlanoDaProposta(ef, pl))
		return path, err
	}
	return "", fmt.Errorf("o esforço %q não tem o plano %d", esforco, n)
}

// assumirEsforco é o assumir_esforco: abre o pedido ao dono (POST …/efforts/{nome}/assume) e espera a decisão como pedir_ao_dono.
func (s *MCP) assumirEsforco(ctx context.Context, nome string, timeoutS int) (string, error) {
	if timeoutS == 0 {
		timeoutS = defaultWaitSeconds
	}
	if timeoutS < 1 || timeoutS > maxWaitSeconds {
		return "", fmt.Errorf("timeout_s deve ser de 1 a %d", maxWaitSeconds)
	}
	var it struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := s.do(ctx, http.MethodPost, s.esforcoDaMae(nome)+"/assume", map[string]any{}, &it, nil); err != nil {
		return "", err
	}
	deadline := time.Now().Add(time.Duration(timeoutS) * time.Second)
	for {
		switch it.Status {
		case "aprovado":
			return fmt.Sprintf("O dono APROVOU (pedido %s): o esforço %q passa para você. Confirme com estado_esforco %s.", it.ID, nome, nome), nil
		case "negado":
			return fmt.Sprintf("O dono NEGOU o pedido %s (motivo: %s). O esforço continua com a orquestradora dele; não insista.", it.ID, it.Reason), nil
		}
		if !time.Now().Add(s.Poll).Before(deadline) {
			return fmt.Sprintf("Ainda sem resposta do dono ao pedido %s (continua na fila dele). Siga com o que não depende disso e, depois, chame estado_esforco %s para ver se já é seu.", it.ID, nome), nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.Poll):
		}
		if err := s.do(ctx, http.MethodGet, "/v1/queue/"+url.PathEscape(it.ID), nil, &it, nil); err != nil {
			return "", err
		}
	}
}
