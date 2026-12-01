package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pacoteDe(t *testing.T, fonte string) *pacote {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "types.go"), []byte(fonte), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := lerPacote(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func gerarDe(t *testing.T, fonte, dicas string) string {
	t.Helper()
	d, err := parseDicas(dicas)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := gerarTS(pacoteDe(t, fonte), d, "export const MANUAL = 1;\n")
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// Cada linha esperada foi escrita à mão: é a forma que o app consome.
func TestFormaDosCampos(t *testing.T) {
	const fonte = `package api
import ("encoding/json"; "time")
// Coisa é um exemplo.
type Coisa struct {
	ID string ` + "`json:\"id\"`" + `
	Opc string ` + "`json:\"opc,omitempty\"`" + `
	Interno string ` + "`json:\"-\"`" + `
	SemTag string
	Ptr *string ` + "`json:\"ptr\"`" + `
	PtrOpc *Outra ` + "`json:\"ptr_opc,omitempty\"`" + `
	Lista []string ` + "`json:\"lista\"`" + `
	ListaDeStruct []Outra ` + "`json:\"lista_de_struct\"`" + `
	Mapa map[string]int64 ` + "`json:\"mapa\"`" + `
	Quando time.Time ` + "`json:\"quando\"`" + `
	Cru json.RawMessage ` + "`json:\"cru\"`" + `
	Qualquer any ` + "`json:\"qualquer\"`" + `
	N float64 ` + "`json:\"n\"`" + `
	Ok bool ` + "`json:\"ok\"`" + `
	// Com doc acima.
	Doc int ` + "`json:\"doc\"`" + `
	Fim int ` + "`json:\"fim\"`" + ` // comentário no fim
}
type Outra struct { X string ` + "`json:\"x\"`" + ` }
`
	ts := gerarDe(t, fonte, "")
	for _, esperado := range []string{
		"/** Coisa é um exemplo. */\nexport interface Coisa {",
		"  id: string;\n",
		"  opc?: string;\n",
		"  ptr: string | null;\n",
		"  ptr_opc?: Outra;\n", // omitempty + ponteiro: ausente, nunca null
		"  lista: string[];\n",
		"  lista_de_struct: Outra[];\n",
		"  mapa: Record<string, number>;\n",
		"  quando: string;\n",
		"  cru: unknown;\n",
		"  qualquer: unknown;\n",
		"  n: number;\n",
		"  ok: boolean;\n",
		"  /** Com doc acima. */\n  doc: number;\n",
		"  fim: number; // comentário no fim\n",
		"export interface Outra {\n  x: string;\n}",
	} {
		if !strings.Contains(ts, esperado) {
			t.Errorf("faltou %q no TS gerado:\n%s", esperado, ts)
		}
	}
	for _, proibido := range []string{"interno", "Interno", "SemTag", "sem_tag"} {
		if strings.Contains(ts, proibido) {
			t.Errorf("%q não devia aparecer (json:\"-\" e campo sem tag ficam de fora):\n%s", proibido, ts)
		}
	}
	if !strings.HasSuffix(ts, "export const MANUAL = 1;\n") {
		t.Errorf("o bloco manual deve ir no fim:\n%s", ts)
	}
}

func TestEnumDeConstantesEDicas(t *testing.T) {
	const fonte = `package api
const (
	StatusA = "a"
	StatusB = "b"
	OutroX = "x" // com comentário
	OutroY = "y"
)
type S struct {
	Status string ` + "`json:\"status\"`" + `
	Talvez string ` + "`json:\"talvez\"`" + `
	Sempre string ` + "`json:\"sempre,omitempty\"`" + `
	Cond *bool ` + "`json:\"cond\"`" + `
}
`
	ts := gerarDe(t, fonte, `
enum Status Status*
enum Outro OutroX..OutroY +z
campo S.status Status
opcional S.talvez
obrigatorio S.sempre
campo S.cond boolean | null
nome S Esse
`)
	for _, esperado := range []string{
		`export type Status = "a" | "b";`,
		"export type Outro =\n  | \"x\" // com comentário\n  | \"y\"\n  | \"z\";", // com comentário vira uma linha por valor
		"  status: Status;\n",
		"  talvez?: string;\n",
		"  sempre: string;\n",
		"export interface Esse {",
	} {
		if !strings.Contains(ts, esperado) {
			t.Errorf("faltou %q:\n%s", esperado, ts)
		}
	}
}

func TestDicaQuePerdeuOAlvoFalha(t *testing.T) {
	const fonte = "package api\ntype S struct { A string `json:\"a\"` }\n"
	for _, dica := range []string{"campo S.nao string", "opcional S.nao", "nome Fantasma X", "ignorar Fantasma", "enum E Nada*", "enum E A..B"} {
		d, err := parseDicas(dica)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gerarTS(pacoteDe(t, fonte), d, ""); err == nil {
			t.Errorf("a dica %q devia falhar (alvo não existe mais)", dica)
		}
	}
}

func TestEstruturaIgnoradaNaoPodeSerReferenciada(t *testing.T) {
	const fonte = "package api\ntype A struct { B B `json:\"b\"` }\ntype B struct { X string `json:\"x\"` }\n"
	d, _ := parseDicas("ignorar B")
	if _, err := gerarTS(pacoteDe(t, fonte), d, ""); err == nil {
		t.Error("A referencia B, que está em `ignorar`: devia falhar em vez de gerar TS quebrado")
	}
}

func TestRotaNovaApareceNaTabelaEPreservaTexto(t *testing.T) {
	api := "antes\n" + marcaIni + "\n| Método e rota | Sucesso | Erros | O que faz |\n|---|---|---|---|\n" +
		"| `GET /a` | 200 `A` | 401 | texto escrito à mão de A |\n" +
		"| `GET /b` | 200 `B` | 401 | texto de B |\n" +
		"| `GET /b` (aditivo) | 200 `B2` | | extra de B |\n" +
		"| `GET /removida` | 200 | | some |\n" + marcaFim + "\ndepois\n"
	md, err := gerarRotas(api, []string{"GET /b", "GET /nova", "GET /a"})
	if err != nil {
		t.Fatal(err)
	}
	esperado := "antes\n" + marcaIni + "\n| Método e rota | Sucesso | Erros | O que faz |\n|---|---|---|---|\n" +
		"| `GET /b` | 200 `B` | 401 | texto de B |\n" +
		"| `GET /b` (aditivo) | 200 `B2` | | extra de B |\n" +
		"| `GET /nova` | — | — | " + semTexto + " |\n" +
		"| `GET /a` | 200 `A` | 401 | texto escrito à mão de A |\n" + marcaFim + "\ndepois\n"
	if md != esperado {
		t.Errorf("tabela diferente.\nobtido:\n%s\nesperado:\n%s", md, esperado)
	}
	outra, err := gerarRotas(md, []string{"GET /b", "GET /nova", "GET /a"})
	if err != nil || outra != md {
		t.Errorf("gerar duas vezes tem que dar o mesmo resultado (err=%v)", err)
	}
}

func TestTabelaSemMarcadoresOuComRotaRepetidaFalha(t *testing.T) {
	if _, err := gerarRotas("sem marcadores", []string{"GET /a"}); err == nil {
		t.Error("sem marcadores devia falhar")
	}
	api := marcaIni + "\n" + marcaFim
	if _, err := gerarRotas(api, []string{"GET /a", "GET /a"}); err == nil {
		t.Error("rota repetida na lista devia falhar")
	}
}

// O docs/ do repositório tem que estar igual ao que o gerador produz hoje (é o que o preflight confere).
func TestDocsDoRepositorioEstaoGerados(t *testing.T) {
	saida := t.TempDir()
	if err := gerar("../../internal/api", "../../../docs", saida); err != nil {
		t.Fatal(err)
	}
	for _, nome := range []string{"types.ts", "API.md"} {
		novo, _ := os.ReadFile(filepath.Join(saida, nome))
		atual, err := os.ReadFile(filepath.Join("../../../docs", nome))
		if err != nil {
			t.Fatal(err)
		}
		if string(novo) != string(atual) {
			t.Errorf("docs/%s difere do gerado: rode `go generate ./internal/api` (na pasta daemon)", nome)
		}
	}
}

// Exceções permitidas, com motivo: o que o types.manual.ts já declara no lugar da struct Go.
var ignoradasPermitidas = map[string]string{
	"StreamControl": "o TS usa a união discriminada de types.manual.ts (resize | exit)",
}

// Plano 114: toda struct exposta pelo pacote api ganha espelho no TS; só ficam de fora as de ignoradasPermitidas.
func TestTodaStructDaApiTemTipoGerado(t *testing.T) {
	p, err := lerPacote("../../internal/api")
	if err != nil {
		t.Fatal(err)
	}
	d, err := parseDicas(dicasTxt)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := gerarTS(p, d, "")
	if err != nil {
		t.Fatal(err)
	}
	for k := range d.Ignorar {
		if _, ok := ignoradasPermitidas[k]; !ok {
			t.Errorf("ignorar %s sem motivo registrado: gere o tipo TS ou acrescente a exceção com motivo em ignoradasPermitidas", k)
		}
	}
	for _, e := range p.Estruturas {
		if d.Ignorar[e.Go] {
			continue
		}
		if !strings.Contains(ts, "export interface "+d.nomeTS(e.Go)+" {") {
			t.Errorf("struct %s da API sem tipo TS gerado", e.Go)
		}
	}
}
