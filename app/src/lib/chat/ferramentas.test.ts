import { describe, expect, it } from "vitest";
import { arquivoDaFerramenta, cortarSaida, diffDaFerramenta, fraseDaPermissao, humanizarChave, resumoDasFerramentas, parametrosDaFerramenta, tituloDaPermissao, rotuloFerramenta, rotuloPensou, SAIDA_MAX_LINHAS } from "./ferramentas";
import { diffDeLinhas } from "./diff";
import { caminhoDaMencao, comandosPara, mencaoNoCursor } from "./compositor";

describe("rótulos das ferramentas", () => {
  it("usa verbo em português e o nome curto do arquivo", () => {
    expect(rotuloFerramenta("Read", { file_path: "/a/b/c.go" })).toEqual({ verbo: "Leu", alvo: "c.go" });
    expect(rotuloFerramenta("Edit", { file_path: "/a/b/c.go" })).toMatchObject({ verbo: "Editou", alvo: "c.go" });
    expect(rotuloFerramenta("Write", { file_path: "/x/novo.ts" })).toMatchObject({ verbo: "Criou", alvo: "novo.ts" });
    expect(rotuloFerramenta("Bash", { command: "go test ./...\necho ok" })).toMatchObject({ verbo: "Rodou", alvo: "go test ./..." });
  });
  it("traduz o MCP do Podium e não quebra com input estranho", () => {
    expect(rotuloFerramenta("mcp__podium__criar_sessao", { titulo: "PLANO 7" })).toMatchObject({ verbo: "Criou a sessão", alvo: "PLANO 7" });
    expect(rotuloFerramenta("mcp__podium__reportar_status", { etapa: "PR aberto" })).toMatchObject({ verbo: "Reportou o status", alvo: "PR aberto" });
    expect(rotuloFerramenta("mcp__podium__coisa_nova", null).verbo).toBe("Usou o Podium");
    expect(rotuloFerramenta("Read", "texto solto").alvo).toBe("");
    expect(rotuloFerramenta("Inexistente", 42).verbo).toBe("Usou Inexistente");
  });
});

describe("diff das edições", () => {
  it("Edit marca só o que mudou", () => {
    const d = diffDaFerramenta("Edit", { file_path: "/a.go", old_string: "um\ndois\ntres", new_string: "um\n2\ntres" }, diffDeLinhas);
    expect(d?.linhas.filter((l) => l.t !== " ")).toEqual([
      { t: "-", texto: "dois" },
      { t: "+", texto: "2" },
    ]);
  });
  it("Write é tudo adicionado e ferramenta que não edita devolve null", () => {
    const d = diffDaFerramenta("Write", { file_path: "/n.txt", content: "a\nb" }, diffDeLinhas);
    expect(d).toMatchObject({ novo: true, linhas: [{ t: "+", texto: "a" }, { t: "+", texto: "b" }] });
    expect(diffDaFerramenta("Bash", { command: "ls" }, diffDeLinhas)).toBeNull();
  });
});

describe("saída cortada", () => {
  it("corta acima do limite e diz o total", () => {
    const longo = Array.from({ length: SAIDA_MAX_LINHAS + 50 }, (_, i) => `l${i}`).join("\n");
    const r = cortarSaida(longo);
    expect(r.cortou).toBe(true);
    expect(r.total).toBe(SAIDA_MAX_LINHAS + 50);
    expect(r.texto.split("\n")).toHaveLength(SAIDA_MAX_LINHAS);
    expect(cortarSaida("a\nb").cortou).toBe(false);
  });
});

describe("compositor: / e @", () => {
  it("só sugere comando com a barra no começo e sem espaço", () => {
    expect(comandosPara("/co").map((c) => c.nome)).toContain("compact");
    expect(comandosPara("/compact agora")).toEqual([]);
    expect(comandosPara("oi /co")).toEqual([]);
  });
  it("acha a menção no cursor e monta o caminho a partir da pasta da sessão", () => {
    expect(mencaoNoCursor("veja @src/co", 12)).toEqual({ inicio: 5, caminho: "src/co" });
    expect(mencaoNoCursor("email a@b.com", 13)).toBeNull();
    expect(caminhoDaMencao("/p/proj/", "src/co")).toBe("/p/proj/src/co");
    expect(caminhoDaMencao("/p/proj", "~/x")).toBe("~/x");
  });
});

// Plano 84 (R2-2 e R2-4): jargão fora da tela.
describe("rotuloPensou", () => {
  it.each([
    [undefined, "Pensou"],
    [0, "Pensou"],
    [312, "Pensou um pouco"],
    [499, "Pensou um pouco"],
    [500, "Pensou"],
    [3999, "Pensou"],
    [4000, "Pensou bastante"],
    [20_000, "Pensou bastante"],
  ])("%s tokens → %s", (tokens, texto) => {
    expect(rotuloPensou(tokens)).toBe(texto);
  });
});

describe("fraseDaPermissao", () => {
  it.each([
    ["Bash", "Quer rodar um comando no seu computador"],
    ["Write", "Quer criar um arquivo"],
    ["Edit", "Quer alterar um arquivo"],
    ["MultiEdit", "Quer alterar um arquivo"],
    ["Read", "Quer ler arquivos do seu computador"],
    ["WebFetch", "Quer abrir uma página da internet"],
    ["WebSearch", "Quer pesquisar na internet"],
    ["mcp__loja__listar_pedidos", "Quer usar um serviço conectado"],
    ["FerramentaNova", "Quer usar uma ferramenta"],
    [undefined, "Quer usar uma ferramenta"],
  ])("%s → %s", (nome, frase) => {
    expect(fraseDaPermissao(nome)).toBe(frase);
  });

  it("o arquivo vem do input só nas ferramentas de arquivo", () => {
    expect(arquivoDaFerramenta("Write", { file_path: "/p/a/novo.ts" })).toBe("/p/a/novo.ts");
    expect(arquivoDaFerramenta("NotebookEdit", { notebook_path: "/p/n.ipynb" })).toBe("/p/n.ipynb");
    expect(arquivoDaFerramenta("Bash", { command: "ls" })).toBe("");
    expect(arquivoDaFerramenta("Write", null)).toBe("");
  });
});

describe("resumoDasFerramentas (plano 172)", () => {
  const casos: [string, string[], string][] = [
    ["vazio", [], ""],
    ["um comando", ["Bash"], "Rodou 1 comando"],
    ["comandos e edições, na ordem da primeira aparição", ["Bash", "Edit", "Bash", "MultiEdit", "Bash"], "Rodou 3 comandos, editou 2 arquivos"],
    ["leituras de tipos diferentes somam", ["Read", "Grep", "Glob", "LS"], "Leu 4 arquivos"],
    ["criou + leu", ["Write", "Read"], "Criou 1 arquivo, leu 1 arquivo"],
    ["subagente e web", ["Agent", "Task", "WebSearch"], "Chamou 2 subagentes, pesquisou na web 1 vez"],
    ["ferramentas do Podium", ["mcp__podium__esperar", "mcp__podium__ler"], "Usou o Podium 2 vezes"],
    ["desconhecida", ["Foo"], "Usou 1 ferramenta"],
    ["lista de tarefas", ["TodoWrite", "TodoWrite"], "Atualizou a lista de tarefas"],
  ];
  it.each(casos)("%s", (_n, nomes, esperado) => {
    expect(resumoDasFerramentas(nomes)).toBe(esperado);
  });
});

describe("título e parâmetros da permissão (plano 166)", () => {
  it.each([
    ["mcp__erp__listar_contas", "O agente quer usar Listar contas de ERP"],
    ["mcp__x__y", "O agente quer usar Y de X"],
    ["Bash", "Quer rodar um comando no seu computador"],
    ["Edit", "Quer alterar um arquivo"],
    [undefined, "Quer usar uma ferramenta"],
  ])("%s → %s", (nome, titulo) => {
    expect(tituloDaPermissao(nome)).toBe(titulo);
  });

  it.each([
    ["data_inicial", "Data inicial"],
    ["dataInicial", "Data inicial"],
    ["id", "Id"],
  ])("rótulo %s → %s", (k, r) => expect(humanizarChave(k)).toBe(r));

  it("parâmetros: valor longo é cortado com o texto completo guardado, objeto vira JSON compacto", () => {
    const longo = "a".repeat(300);
    const l = parametrosDaFerramenta({ dataInicial: "2026-01-01", filtro: { a: 1, b: [2] }, texto: longo, n: 5 });
    expect(l[0]).toEqual({ rotulo: "Data inicial", valor: "2026-01-01" });
    expect(l[1]).toEqual({ rotulo: "Filtro", valor: '{"a":1,"b":[2]}' });
    expect(l[2].valor).toHaveLength(121);
    expect(l[2].completo).toBe(longo);
    expect(l[3].valor).toBe("5");
  });
});
