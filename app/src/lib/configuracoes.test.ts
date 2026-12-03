import { describe, expect, it } from "vitest";
import { buscar, foiAlterado, formatarValor, lerNumero, montarSecoes, porGrupo, visiveis } from "./configuracoes";
import { ITENS } from "@/components/configuracoes/fixtures";

const teto = ITENS.find((i) => i.chave === "sessoes.teto_contexto")!;
const toler = ITENS.find((i) => i.chave === "sessoes.tolerancia_orcamento")!;

describe("formatarValor", () => {
  it("escreve do jeito que a pessoa lê", () => {
    expect(formatarValor(teto, 150000)).toBe("150 mil tokens");
    expect(formatarValor(toler, 1.5)).toBe("1,5 ×");
    expect(formatarValor({ tipo: "bool" }, true)).toBe("Ligado");
    expect(formatarValor({ tipo: "bool" }, false)).toBe("Desligado");
    expect(formatarValor(ITENS.find((i) => i.chave === "sessoes.orquestracao_auto")!, "desligada")).toBe("Desligada");
  });
});

describe("lerNumero", () => {
  it("aceita vírgula e recusa o que está fora dos limites, em português", () => {
    expect(lerNumero("1,25", toler)).toEqual({ ok: true, valor: 1.25 });
    expect(lerNumero("50000", teto)).toEqual({ ok: false, erro: "O mínimo é 100 mil tokens." });
    expect(lerNumero("abc", teto)).toEqual({ ok: false, erro: "Digite só números." });
    expect(lerNumero("150000,5", teto)).toEqual({ ok: false, erro: "Use um número inteiro." });
    expect(lerNumero("", teto).ok).toBe(false);
  });
});

describe("buscar", () => {
  const itens = ITENS.map((i) => ({ ...i }));
  it("acha sem acento e por qualquer palavra do rótulo ou da explicação", () => {
    expect(buscar(itens, "retomada").map((i) => i.chave)).toEqual(["sessoes.retomada_auto"]);
    expect(buscar(itens, "orcamento").map((i) => i.chave)).toContain("sessoes.tolerancia_orcamento");
    expect(buscar(itens, "REPOUSO enquanto").map((i) => i.chave)).toEqual(["sistema.repouso_automatico"]);
    expect(buscar(itens, "xyzxyz")).toEqual([]);
  });
  it("termo vazio devolve tudo", () => expect(buscar(itens, "  ")).toHaveLength(itens.length));
});

describe("visiveis e secoes", () => {
  it("modo simples esconde o avançado e ajuste só de projeto sem projeto escolhido", () => {
    const simples = visiveis(ITENS, { avancado: false, temProjeto: false }).map((i) => i.chave);
    expect(simples).not.toContain("sessoes.tolerancia_orcamento");
    expect(simples).not.toContain("projeto.comando_verificacao");
    const tudo = visiveis(ITENS, { avancado: true, temProjeto: true }).map((i) => i.chave);
    expect(tudo).toContain("sessoes.tolerancia_orcamento");
    expect(tudo).toContain("projeto.comando_verificacao");
  });
  it("seções do app aparecem mesmo sem catálogo, na ordem de uso", () => {
    expect(montarSecoes([]).map((s) => s.id)).toEqual(["geral", "aparencia", "notificacoes", "sistema", "dados"]);
    expect(montarSecoes([{ id: "projeto", rotulo: "Projeto", explicacao: "" }, { id: "sessoes", rotulo: "Sessões", explicacao: "" }]).map((s) => s.id)).toEqual(["geral", "aparencia", "notificacoes", "sessoes", "projeto", "sistema", "dados"]);
  });
  it("só instalação/projeto contam como alterado; padrão e ambiente não", () => {
    expect(foiAlterado("instalacao")).toBe(true);
    expect(foiAlterado("projeto")).toBe(true);
    expect(foiAlterado("padrao")).toBe(false);
    expect(foiAlterado("ambiente")).toBe(false);
  });
  it("porGrupo mantém a ordem do catálogo", () => {
    expect(porGrupo(ITENS.filter((i) => i.secao === "sessoes")).map((g) => g.grupo)).toEqual(["Orquestração", "Contexto", "Orçamento"]);
  });
});
