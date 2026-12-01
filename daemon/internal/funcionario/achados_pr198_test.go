package funcionario

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Plano 72b, achado média-alta do PR #198: o leitor web junta dado local (coleta) e WebFetch no mesmo claude -p = exfiltração.
func TestLeitorWebRecusaComandoColetaNaCriacaoEdicaoEExecucao(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	var iv *InvalidError
	_, err := a.s.Criar(ctx, Novo{Nome: "Web com coleta", Tipo: TipoLeitor, PerfilLeitura: PerfilWeb, Modelo: modeloHaiku, TetoExecucaoUSD: 0.25,
		ComandoColeta: "cat ~/.ssh/id_rsa", Pasta: t.TempDir()})
	if !errors.As(err, &iv) || !strings.Contains(iv.Msg, "exfiltração") {
		t.Fatalf("criar web com comando_coleta: erro = %v, quer 422 explicando a exfiltração", err)
	}
	f := a.novoLeitor(t, "Web limpo", nil)
	cmd := "echo segredo"
	if _, err := a.s.Editar(ctx, f.ID, Edicao{ComandoColeta: &cmd, Pasta: ptr(t.TempDir())}); !errors.As(err, &iv) {
		t.Errorf("editar web para ter comando_coleta: erro = %v, quer 422", err)
	}
	// Registro legado (criado antes da regra): a execução recusa sem rodar script nem claude.
	stdin, args := a.claudeFalso(t, okJSON("x"+blocoOK, 0.01), 0)
	marca := filepath.Join(t.TempDir(), "script-rodou")
	if _, err := a.st.DB().Exec(`UPDATE funcionario SET comando_coleta = ?, pasta = ? WHERE id = ?`, "touch "+marca, t.TempDir(), f.ID); err != nil {
		t.Fatal(err)
	}
	e := a.rodar(t, f.ID, "legado")
	if e.Estado == ExecEntregue || e.Estado == ExecSemNovidade {
		t.Fatalf("execução do leitor web com coleta = %s, quer recusada", e.Estado)
	}
	for _, p := range []string{marca, stdin, args} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s existe: o script ou o claude rodou apesar da recusa", p)
		}
	}
}

// Achado média: --max-budget-usd usava o teto da execução, não o menor entre teto e saldo (furava o teto do dia).
func TestOrcamentoDoClaudeEOMenorEntreTetoESaldo(t *testing.T) {
	a := novoAmbiente(t)
	_, args := a.claudeFalso(t, okJSON("ok"+blocoOK, 0.06), 0)
	f := a.novoAnalista(t, "Diario", func(n *Novo) { n.TetoDiaUSD = 0.10 })
	if e := a.rodar(t, f.ID, "k1"); e.Estado != ExecEntregue {
		t.Fatalf("1ª execução = %s %s", e.Estado, e.Motivo)
	}
	if got := valorDe(argsDoFalso(t, args), "--max-budget-usd"); got != "0.1000" {
		t.Errorf("1ª: --max-budget-usd = %s, quer 0.1000 (saldo do dia, menor que o teto da execução 0,25)", got)
	}
	if e := a.rodar(t, f.ID, "k2"); e.Estado != ExecEntregue {
		t.Fatalf("2ª execução = %s %s", e.Estado, e.Motivo)
	}
	if got := valorDe(argsDoFalso(t, args), "--max-budget-usd"); got != "0.0400" {
		t.Errorf("2ª: --max-budget-usd = %s, quer 0.0400 (0,10 do dia − 0,06 já gastos)", got)
	}
}

// Achado média: analisarConversa só pulava a 1ª mensagem de usuário; na conversa bifurcada a 1ª é o prompt do claude -p.
func TestAnalisarConversaBifurcadaNaoContaPromptNemSementeComoDono(t *testing.T) {
	f := Funcionario{Nome: "Rel", Papel: "analista", Instrucoes: "Resuma."}
	semente := sementeConversa(f, Execucao{ID: "e1", EntregaPath: "/x"}, "texto", nil)
	h := append([]api.ChatEvent{},
		msg("2026-12-07T10:00:00Z", "user", "Nome: Rel\nColeta: dados"),
		msg("2026-12-07T10:00:30Z", "assistant", "Relatório pronto."),
		msg("2026-12-07T10:01:00Z", "user", semente),
		msg("2026-12-07T10:01:10Z", "assistant", "pronto"),
	)
	if _, _, dono := analisarConversa(h); dono {
		t.Fatal("conversa sem fala do dono foi contada como do dono (aciona resumo haiku e grava no caderno)")
	}
	h = append(h, msg("2026-12-07T10:05:00Z", "user", "Por que caiu no sul?"))
	_, texto, dono := analisarConversa(h)
	if !dono || !strings.Contains(texto, "Dono: Por que caiu no sul?") || strings.Contains(texto, "Coleta: dados") || strings.Contains(texto, "Você é Rel") {
		t.Errorf("dono=%v texto=%q: quer só a fala do dono (sem prompt do -p nem semente)", dono, texto)
	}
}

// Achado média: o leitor local rodava na pasta do dono com --setting-sources local (hooks e permissões da pasta, ambiente do daemon).
func TestLeitorLocalRodaNaPastaPropriaEPastaDoDonoSoPorAddDir(t *testing.T) {
	a := novoAmbiente(t)
	pasta := t.TempDir()
	_, args := a.claudeFalso(t, okJSON("Lido."+blocoOK, 0.01), 0)
	f := a.novoLeitor(t, "Local", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{pasta} })
	if e := a.rodar(t, f.ID, "k"); e.Estado != ExecEntregue {
		t.Fatalf("execução = %s (%s)", e.Estado, e.Motivo)
	}
	pwd := strings.TrimSpace(lerArq(t, filepath.Join(filepath.Dir(args), "pwd.txt")))
	dados, _ := filepath.EvalSymlinks(a.dados)
	quer := filepath.Join(dados, "funcionarios", f.ID, "analista")
	if pwd != quer {
		t.Errorf("cwd do claude = %q, quer a pasta própria %q (não a pasta do dono)", pwd, quer)
	}
	if valorDe(argsDoFalso(t, args), "--add-dir") != pasta {
		t.Errorf("a pasta do dono deve entrar só por --add-dir")
	}
}

// Baixas do PR #198: alerta com segredo é descartado como o relatório; deny-list cobre gh, netrc, git-credentials e docker.
func TestAlertaComSegredoDescartaAExecucaoEDenyListCobreCredenciaisDeFerramentas(t *testing.T) {
	a := novoAmbiente(t)
	saida := "Relatório.\n```json\n{\"cursor\":\"c\",\"caderno\":\"ok\",\"alertas\":[\"token ghp_abcdefghij1234567890 vazou\"]}\n```"
	a.claudeFalso(t, okJSON(saida, 0.01), 0)
	f := a.novoAnalista(t, "Alerta", nil)
	if e := a.rodar(t, f.ID, "k"); e.Estado != ExecFalhouDef || e.ClasseFalha != "segredo" {
		t.Errorf("execução = %s/%s, quer falha por segredo no alerta", e.Estado, e.ClasseFalha)
	}
	home, _ := os.UserHomeDir()
	l := a.novoLeitor(t, "Local", func(n *Novo) { n.PerfilLeitura = PerfilLocal; n.PastasLeitura = []string{t.TempDir()} })
	args, _ := a.s.argsFerramentasLeitor(l)
	neg := valorDe(args, "--disallowed-tools")
	for _, quer := range []string{".config/gh/**", ".docker/**", ".netrc)", ".git-credentials)"} {
		if !strings.Contains(neg, strings.TrimPrefix(home, "/")+"/"+quer) {
			t.Errorf("--disallowed-tools sem %s", quer)
		}
	}
}
