package ciclo

import (
	"context"
	"fmt"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func entradaT(titulo string) EntradaPlano {
	return EntradaPlano{Esforco: "x", Titulo: titulo, Contexto: "c", ProntoQuando: "p", Itens: []string{"i"}}
}

// Defeito nomeado: dois criar_plano simultâneos sem número recebem o mesmo número.
func TestGravarPlanoSimultaneoNumerosDistintos(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	paths := make([]string, 10)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, novo, err := GravarPlano(dir, entradaT(fmt.Sprintf("plano %d", i)))
			if err != nil || !novo {
				t.Errorf("plano %d: novo=%v err=%v", i, novo, err)
			}
			paths[i] = p
		}()
	}
	wg.Wait()
	vistos := map[string]bool{}
	for _, p := range paths {
		if vistos[p] {
			t.Fatalf("número repetido: %s", p)
		}
		vistos[p] = true
	}
	for n := 1; n <= 10; n++ {
		if !vistos[filepath.Join(dir, fmt.Sprintf("%02d-plano.md", n))] {
			t.Errorf("faltou o plano %02d: %v", n, paths)
		}
	}
}

// Defeito nomeado: número explícito já tomado sobrescreve ou duplica em vez de recusar.
func TestGravarPlanoNumeroRepetidoRecusa(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := GravarPlano(dir, entradaT("a")); err != nil {
		t.Fatal(err)
	}
	e := entradaT("b")
	e.Numero = 1
	if _, _, err := GravarPlano(dir, e); err == nil || !strings.Contains(err.Error(), "já existe") {
		t.Fatalf("esperava recusa do número 1, veio %v", err)
	}
	e.Numero = 5
	p, novo, err := GravarPlano(dir, e)
	if err != nil || !novo || filepath.Base(p) != "05-plano.md" {
		t.Fatalf("número livre explícito: %s %v %v", p, novo, err)
	}
}

// Defeito nomeado: plano escrito à mão (NN-nome.md) não ocupava o número e o próximo criar_plano colidia com ele.
func TestGravarPlanoRespeitaArquivoEscritoAMao(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "07-rastreabilidade.md"), []byte("# Plano 07 — x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _, err := GravarPlano(dir, entradaT("a"))
	if err != nil || filepath.Base(p) != "08-plano.md" {
		t.Fatalf("esperava 08-plano.md, veio %s (%v)", p, err)
	}
	e := entradaT("b")
	e.Numero = 7
	if _, _, err := GravarPlano(dir, e); err == nil {
		t.Fatal("o número 7 está tomado pelo arquivo à mão")
	}
}

func TestLinhaCoordenacaoFormato(t *testing.T) {
	ag := time.Date(2026, 12, 1, 9, 5, 59, 0, time.UTC)
	got := LinhaCoordenacao(ag, EvPRInformado, "plano 67", "https://x/pull/9 | com\nquebra")
	want := "2026-12-01 09:05Z | pr_informado | plano 67 | https://x/pull/9 / com quebra"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// Defeito nomeado: escritas concorrentes misturam ou perdem linhas.
func TestRegistrarCoordenacaoConcorrente(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := RegistrarCoordenacao(dir, EvExecutoraAberta, fmt.Sprintf("plano %02d", i), "sessão "+strings.Repeat("x", 300), time.Now()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	b, err := os.ReadFile(filepath.Join(dir, NomeCoordenacao))
	if err != nil {
		t.Fatal(err)
	}
	linhas := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(linhas) != 20 {
		t.Fatalf("%d linhas, esperava 20", len(linhas))
	}
	re := regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}Z \| executora_aberta \| plano \d{2} \| sessão x{300}$`)
	vistos := map[string]bool{}
	for _, l := range linhas {
		if !re.MatchString(l) {
			t.Fatalf("linha fora do formato: %q", l)
		}
		vistos[l[strings.Index(l, "plano "):][:8]] = true
	}
	if len(vistos) != 20 {
		t.Fatalf("planos distintos: %d", len(vistos))
	}
}

func TestRegistrarCoordenacaoRepetidaNaoDuplica(t *testing.T) {
	dir := t.TempDir()
	ag := time.Now()
	n1, _ := RegistrarCoordenacao(dir, EvPlanoConcluido, "plano 01", "ok", ag)
	n2, _ := RegistrarCoordenacao(dir, EvPlanoConcluido, "plano 01", "ok", ag.Add(time.Minute))
	n3, _ := RegistrarCoordenacao(dir, EvPlanoConcluido, "plano 02", "ok", ag)
	if !n1 || n2 || !n3 {
		t.Fatalf("novo: %v %v %v", n1, n2, n3)
	}
}

// Defeito nomeado: o ciclo da executora (aberta, PR informado, concluída) não deixava linha no COORDENACAO.
func TestCoordenacaoRecebeEventosDaExecutora(t *testing.T) {
	e := novoEnv(t)
	p1 := plano(1, "baixo", 3)
	e.aprovadoAteCorte(p1)
	e.ligaAuto(map[string]string{api.AutoAbrirPlanos: api.AutoSempre}, 8)
	ef, err := e.corte(p1)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Esperar()
	ex := e.planosAbertos()[1]
	e.svc.AoReportar(context.Background(), ex, false, "https://github.com/o/r/pull/9")
	e.conclui(ex)
	e.svc.AoReportar(context.Background(), ex, true, "")
	e.svc.Esperar()
	mae, _ := e.svc.st.GetSession(context.Background(), e.mae)
	dir, err := PastaDoEsforco(mae.Folder, e.svc.opt.DataDir, ef.Slug)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, NomeCoordenacao))
	if err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"| executora_aberta | plano 01 | sessão " + ex, "| pr_informado | plano 01 | https://github.com/o/r/pull/9", "| plano_concluido | plano 01 | sessão " + ex} {
		if !strings.Contains(string(b), quer) {
			t.Errorf("faltou %q em:\n%s", quer, b)
		}
	}
}
