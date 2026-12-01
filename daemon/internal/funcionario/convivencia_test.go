package funcionario

import (
	"context"
	"strings"
	"testing"

	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
)

// Plano 66, item 2: execução rodando segura o Mac (e o reinício); depois de terminar, não segura mais.
func TestOcupantesExecucaoRodandoSeguraEDepoisSolta(t *testing.T) {
	a := novoAmbiente(t)
	f := a.ativar(t, a.novoScript(t, "Lento", "sleep 1", "").ID) // sem agenda: só a execução manual conta
	if n, err := a.s.Ocupantes(context.Background()); err != nil || n != 0 {
		t.Fatalf("sem execução: ocupantes=%d err=%v, quer 0", n, err)
	}
	if n, _ := a.s.OcupantesReinicio(context.Background()); n != 0 {
		t.Fatalf("sem execução: ocupantes do reinício=%d, quer 0", n)
	}
	if _, err := a.s.Executar(context.Background(), f.ID, false, "k1"); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.s.Ocupantes(context.Background()); n != 1 {
		t.Errorf("rodando: ocupantes (sono)=%d, quer 1", n)
	}
	if n, desc := a.s.OcupantesReinicio(context.Background()); n != 1 || desc == "" {
		t.Errorf("rodando: ocupantes do reinício=%d %q, quer 1 com descrição", n, desc)
	}
	if a.s.Saude(context.Background()).Rodando != 1 {
		t.Error("saúde devia mostrar 1 rodando")
	}
	a.s.Aguardar()
	if n, _ := a.s.Ocupantes(context.Background()); n != 0 {
		t.Errorf("depois de terminar: ocupantes=%d, quer 0", n)
	}
}

// Próxima execução em até 2 min segura o Mac; mais longe, não.
func TestOcupantesProximaEmDoisMinutos(t *testing.T) {
	a := novoAmbiente(t)
	a.ativar(t, a.novoScript(t, "Diario", "true", "0 8 * * *").ID) // 11:00Z
	a.rel.ir("2026-12-07T10:50:00Z")
	if n, _ := a.s.Ocupantes(context.Background()); n != 0 {
		t.Errorf("a 10 min: ocupantes=%d, quer 0", n)
	}
	a.rel.ir("2026-12-07T10:58:30Z")
	if n, _ := a.s.Ocupantes(context.Background()); n != 1 {
		t.Errorf("a 1,5 min: ocupantes=%d, quer 1", n)
	}
}

func TestSaudeFuncionariosMostraOsNumeros(t *testing.T) {
	a := novoAmbiente(t)
	a.ativar(t, a.novoScript(t, "A", "true", "0 8 * * *").ID)
	a.ativar(t, a.novoScript(t, "B", "true", "0 9 * * *").ID)
	rascunho := a.novoScript(t, "C", "true", "")
	_ = rascunho
	a.rel.ir("2026-12-07T11:30:00Z") // A venceu há 30 min (além da tolerância); B ainda não
	s := a.s.Saude(context.Background())
	if s.Ativos != 2 || s.Rodando != 0 || s.Atrasados != 1 || s.PausaGlobal {
		t.Fatalf("saúde = %+v, quer ativos=2 rodando=0 atrasados=1 pausa_global=false", s)
	}
	if _, err := a.st.DB().Exec(`INSERT INTO meta(key, value) VALUES (?,?)`, metaPausaGlobal, a.s.inicioMes().Format("2006-01")); err != nil {
		t.Fatal(err)
	}
	if !a.s.Saude(context.Background()).PausaGlobal {
		t.Error("pausa global do mês corrente devia aparecer")
	}
}

// Item 1: o aviso vira só Kind + chave; nome, texto e erro nunca chegam ao push. sem_novidade não gera push.
func TestAvisarPushSoEntregaKindFixoSemTextoLivre(t *testing.T) {
	var kinds []push.Kind
	var chaves []string
	av := AvisarPush(func(k push.Kind, c string) { kinds, chaves = append(kinds, k), append(chaves, c) })
	segredo := "Relatório do Cliente Secreto: erro token=abc"
	for _, tp := range []string{AvisoEntregue, AvisoAlerta, AvisoFalhou, AvisoPausado, AvisoNaoRodou, AvisoSemNovidade} {
		if err := av(context.Background(), Aviso{FuncionarioID: "f1", Nome: segredo, ExecucaoID: "e1", Tipo: tp, Texto: segredo}); err != nil {
			t.Fatal(err)
		}
	}
	want := []push.Kind{push.FuncionarioEntregou, push.FuncionarioAlerta, push.FuncionarioFalhou, push.FuncionarioPausado, push.FuncionarioNaoRodou}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v, quer %v (sem_novidade não avisa)", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("kind[%d] = %d, quer %d", i, kinds[i], want[i])
		}
		if strings.Contains(chaves[i], "Secreto") || strings.Contains(chaves[i], "token") {
			t.Errorf("chave de dedupe vazou texto livre: %q", chaves[i])
		}
	}
}
