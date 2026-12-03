package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 199: a cadeia de sessões anteriores (renewed_from) é só leitura. Cada caso monta a cadeia direto no banco.
func TestAnterioresCadeia(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	arq := escreveJSONL(t, jsonlDeConversa)
	semArq := filepath.Join(t.TempDir(), "nao-existe.jsonl")
	m, dir := newChatMgr(t, func(o *Options) {
		o.Transcript = func(x store.Session) string {
			if strings.HasPrefix(x.Title, "sem-arquivo") {
				return semArq
			}
			return arq
		}
	})
	now := store.Now()
	fim := now
	// no devolve o id da sessão inserida; de: id da anterior ("" = nenhuma); motivoFim: end_reason da anterior
	no := func(id, titulo, de, fimMotivo string) string {
		x := store.Session{ID: id, Title: titulo, Area: "pessoal", Agent: api.AgentClaude, Model: "sonnet", Effort: "high", Account: "default", Mode: api.ModeChat, Folder: dir, Status: api.StatusEncerrada,
			CreatedAt: now, UpdatedAt: now, EndedAt: &fim, EndReason: fimMotivo}
		if de != "" {
			x.RenewedFrom = &de
		}
		if _, _, err := m.st.InsertSession(ctx, x, "", ""); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rot := motivoRotacao + "; continua em x"

	t.Run("0 rotações", func(t *testing.T) {
		a := no("s0-a", "sozinha", "", "")
		got, err := m.Anteriores(ctx, a)
		if err != nil || len(got) != 0 {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("1 rotação", func(t *testing.T) {
		a := no("s1-a", "primeira", "", rot)
		b := no("s1-b", "primeira (continuação)", a, "")
		got, err := m.Anteriores(ctx, b)
		if err != nil || len(got) != 1 {
			t.Fatalf("got %+v, %v", got, err)
		}
		g := got[0]
		if g.ID != a || g.Title != "primeira" || g.ParaID != b || g.ParaTitle != "primeira (continuação)" || g.Motivo != api.TrocaContexto || !g.Disponivel || g.TrocouEm != now {
			t.Errorf("elo = %+v", g)
		}
	})
	t.Run("3 rotações, da mais antiga para a mais próxima", func(t *testing.T) {
		a := no("s3-a", "t", "", rot)
		b := no("s3-b", "t (continuação)", a, rot)
		c := no("s3-c", "t (continuação 2)", b, "encerrada pelo dono") // renovada à mão, não por contexto
		d := no("s3-d", "t (continuação 3)", c, "")
		got, err := m.Anteriores(ctx, d)
		if err != nil || len(got) != 3 {
			t.Fatalf("got %+v, %v", got, err)
		}
		ids := []string{got[0].ID, got[1].ID, got[2].ID}
		if ids[0] != a || ids[1] != b || ids[2] != c {
			t.Errorf("ordem = %v", ids)
		}
		if got[0].ParaID != b || got[1].ParaID != c || got[2].ParaID != d {
			t.Errorf("para = %+v", got)
		}
		if got[0].Motivo != api.TrocaContexto || got[1].Motivo != api.TrocaContexto || got[2].Motivo != api.TrocaRenovada {
			t.Errorf("motivos = %+v", got)
		}
		// consultar a do meio devolve só o que vem antes dela
		if g2, _ := m.Anteriores(ctx, b); len(g2) != 1 || g2[0].ID != a {
			t.Errorf("do meio = %+v", g2)
		}
	})
	t.Run("anterior sem transcrição: divisor sem histórico", func(t *testing.T) {
		a := no("s4-a", "sem-arquivo", "", rot)
		b := no("s4-b", "continua", a, "")
		got, err := m.Anteriores(ctx, b)
		if err != nil || len(got) != 1 || got[0].Disponivel {
			t.Fatalf("got %+v, %v", got, err)
		}
		if _, err := m.ChatHistoryEnded(ctx, a); err == nil {
			t.Error("ler a conversa sem arquivo devia dar erro, não vazio")
		}
	})
	t.Run("anterior sumiu do banco: o elo vem indisponível e a cadeia para", func(t *testing.T) {
		fantasma := "s5-fantasma"
		c := no("s5-c", "orfa", fantasma, "")
		got, err := m.Anteriores(ctx, c)
		if err != nil || len(got) != 1 || got[0].ID != fantasma || got[0].Disponivel || got[0].ParaID != c {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("ciclo no banco não trava", func(t *testing.T) {
		a := no("s6-a", "x", "s6-b", "")
		b := no("s6-b", "y", a, "")
		got, err := m.Anteriores(ctx, b)
		if err != nil || len(got) != 1 {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("sessão inexistente", func(t *testing.T) {
		if _, err := m.Anteriores(ctx, "nada"); err == nil {
			t.Error("devia dar não encontrado")
		}
	})
}

// Plano 199: ler a cadeia e a conversa das anteriores é SÓ visual. O comando que sobe a sessão nova não leva nada da conversa
// antiga (nem no primeiro prompt, nem no histórico vivo do chat), e ler as anteriores não grava nada na sessão.
func TestHistoricoDasAnterioresNaoVaiAoAgente(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	arq := escreveJSONL(t, jsonlDeConversa)
	var antigaID string
	l := &chatLauncher{}
	m, dir := newChatMgr(t, func(o *Options) {
		o.Launcher = l
		o.Transcript = func(x store.Session) string {
			if x.ID == antigaID {
				return arq
			}
			return ""
		}
	})
	antiga, _, err := m.Create(ctx, chatReq(dir), "", "")
	if err != nil {
		t.Fatal(err)
	}
	antigaID = antiga.ID
	if err := m.End(ctx, antiga.ID); err != nil {
		t.Fatal(err)
	}
	creq := chatReq(dir)
	creq.Prompt = "continue de onde parou"
	from := antiga.ID
	nova, _, err := m.create(ctx, creq, "", "", &from, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.End(context.Background(), nova.ID) })

	cadeia, err := m.Anteriores(ctx, nova.ID)
	if err != nil || len(cadeia) != 1 || !cadeia[0].Disponivel {
		t.Fatalf("cadeia = %+v, %v", cadeia, err)
	}
	antes, _ := m.st.GetSession(ctx, nova.ID)
	hist, err := m.ChatHistoryEnded(ctx, antiga.ID) // o que o app lê para pintar o histórico acima
	if err != nil || len(hist) == 0 {
		t.Fatalf("a conversa da anterior devia ler: %v (%d eventos)", err, len(hist))
	}
	time.Sleep(50 * time.Millisecond)

	const marca = "liste os arquivos" // texto só da conversa antiga
	l.mu.Lock()
	for _, sp := range l.specs {
		if sp.Session.ID == nova.ID && (strings.Contains(sp.Prompt, marca) || strings.Contains(sp.Session.FirstPrompt, marca)) {
			t.Errorf("a conversa antiga entrou no prompt da nova: %+v", sp)
		}
		if sp.ForkFrom != "" {
			t.Errorf("a nova não pode herdar o histórico por fork: %q", sp.ForkFrom)
		}
	}
	l.mu.Unlock()
	if chatHistoricoTem(t, m, nova.ID, func(e api.ChatEvent) bool { return strings.Contains(txtDe(e), marca) }) {
		t.Error("o histórico vivo da nova não pode conter a conversa antiga (ela é pintada pelo app, não reenviada)")
	}
	depois, _ := m.st.GetSession(ctx, nova.ID)
	if depois.UpdatedAt != antes.UpdatedAt || depois.FirstPrompt != antes.FirstPrompt {
		t.Error("ler as anteriores não pode alterar a sessão nova")
	}
	if _, err := os.Stat(arq); err != nil {
		t.Error("o arquivo da conversa antiga continua intacto")
	}
}
