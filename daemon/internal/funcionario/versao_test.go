package funcionario

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func sp(s string) *string { return &s }

func TestVersoesEdicaoCriaVersaoEIgualNao(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Coletor", "echo oi", "")
	if _, err := a.s.Editar(ctx, f.ID, Edicao{Papel: sp("novo papel")}); err != nil {
		t.Fatal(err)
	}
	vs, err := a.s.Versoes(ctx, f.ID)
	if err != nil || len(vs) != 2 {
		t.Fatalf("versões = %d (%v), quer 2 (base + edição)", len(vs), err)
	}
	if vs[0].Numero != 2 || vs[0].Resumo != "papel" || vs[1].Numero != 1 || vs[1].Origem != OrigemBase {
		t.Errorf("versões = %+v", vs)
	}
	// edição sem mudança de configuração: nenhuma versão nova
	if _, err := a.s.Editar(ctx, f.ID, Edicao{Papel: sp("novo papel")}); err != nil {
		t.Fatal(err)
	}
	if vs, _ = a.s.Versoes(ctx, f.ID); len(vs) != 2 {
		t.Errorf("edição sem mudança criou versão: %d", len(vs))
	}
}

func TestRestaurarCriaVersaoNovaEPreservaHistoria(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Coletor", "echo oi", "")
	_, _ = a.s.Editar(ctx, f.ID, Edicao{Papel: sp("B")})
	_, _ = a.s.Editar(ctx, f.ID, Edicao{Papel: sp("C")})
	got, err := a.s.Restaurar(ctx, f.ID, 2)
	if err != nil || got.Papel != "B" {
		t.Fatalf("restaurar: papel=%q err=%v", got.Papel, err)
	}
	vs, _ := a.s.Versoes(ctx, f.ID)
	if len(vs) != 4 || vs[0].Numero != 4 || vs[0].Origem != "restaurar:2" || vs[0].Config.Papel != "B" {
		t.Fatalf("histórico = %+v", vs)
	}
	for i, quer := range []string{"", "B", "C", "B"} { // do mais antigo (base: papel vazio) ao mais novo
		if v := vs[len(vs)-1-i]; v.Config.Papel != quer {
			t.Errorf("versão %d papel=%q quer %q (história alterada)", v.Numero, v.Config.Papel, quer)
		}
	}
	// restaurar a versão já vigente não cria nada
	if _, err := a.s.Restaurar(ctx, f.ID, 4); err != nil {
		t.Fatal(err)
	}
	if vs, _ = a.s.Versoes(ctx, f.ID); len(vs) != 4 {
		t.Errorf("restaurar o vigente criou versão: %d", len(vs))
	}
}

func TestVersaoInexistenteEhNaoEncontrado(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Coletor", "echo oi", "")
	if _, err := a.s.VersaoN(ctx, f.ID, 9); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("VersaoN(9) = %v", err)
	}
	if _, err := a.s.Restaurar(ctx, f.ID, 9); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("Restaurar(9) = %v", err)
	}
	if _, err := a.s.Versoes(ctx, "nao-existe"); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("Versoes(id ruim) = %v", err)
	}
}

func TestSnapshotNaoGuardaSegredo(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Coletor", "echo oi", "")
	seg := "sk-abcdefghijklmnop1234"
	if _, err := a.s.Editar(ctx, f.ID, Edicao{Instrucoes: sp("use a chave " + seg + " para entrar")}); err != nil {
		t.Fatal(err)
	}
	var snap string
	if err := a.st.DB().QueryRow(`SELECT group_concat(snapshot) FROM funcionario_versao WHERE funcionario_id=?`, f.ID).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snap, seg) || !strings.Contains(snap, "[segredo]") {
		t.Errorf("snapshot sem máscara: %s", snap)
	}
	if _, err := a.s.Restaurar(ctx, f.ID, 2); err == nil {
		t.Error("restaurar versão mascarada devia ser recusado")
	}
}

func TestEdicoesConcorrentesNumeradasSemBuracoNemDuplicata(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Coletor", "echo oi", "")
	const n = 12
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.s.Editar(ctx, f.ID, Edicao{Papel: sp("p" + string(rune('a'+i)))}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	vs, err := a.s.Versoes(ctx, f.ID)
	if err != nil || len(vs) != n+1 {
		t.Fatalf("versões = %d (%v), quer %d", len(vs), err, n+1)
	}
	for i, v := range vs {
		if v.Numero != n+1-i {
			t.Fatalf("numeração com buraco/duplicata: %d na posição %d", v.Numero, i)
		}
	}
}

func TestRestaurarNaoMudaExecucaoEmAndamento(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	f := a.novoScript(t, "Lento", "sleep 1; echo oi", "")
	f = a.ativar(t, f.ID)
	_, _ = a.s.Editar(ctx, f.ID, Edicao{Papel: sp("novo")}) // versão 2
	e, err := a.s.Executar(ctx, f.ID, false, "k1")
	if err != nil {
		t.Fatal(err)
	}
	verAntes := e.Versao
	if _, err := a.s.Restaurar(ctx, f.ID, 1); err != nil { // restaura enquanto roda
		t.Fatal(err)
	}
	a.s.Aguardar()
	got, _, err := a.s.Execucao(ctx, e.ID)
	if err != nil || got.Versao != verAntes || got.Estado != ExecEntregue {
		t.Errorf("execução em andamento mudou: versao=%d (quer %d) estado=%s err=%v", got.Versao, verAntes, got.Estado, err)
	}
	e2, err := a.s.Executar(ctx, f.ID, false, "k2")
	if err != nil {
		t.Fatal(err)
	}
	a.s.Aguardar()
	if e2.Versao <= verAntes {
		t.Errorf("a próxima execução devia usar a versão nova: %d <= %d", e2.Versao, verAntes)
	}
}
