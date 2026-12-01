import { describe, expect, it } from "vitest";
import type { ChatArtifactEvent } from "@contrato/types";
import { ESTADO_INICIAL, formaNaConversa, reduzir, versaoMostrada, type Acao, type EstadoArtifacts } from "./registro";

const S = "s1";
const ev = (id: string, version: number, size_class: "inline" | "panel" = "inline", type: ChatArtifactEvent["type"] = "html"): ChatArtifactEvent => ({ id, path: `/p/${id}.html`, title: `${id}.html`, type, version, size_class, bytes: 100 });
const evento = (e: ChatArtifactEvent, vivo = true, abrirSozinho = true): Acao => ({ tipo: "evento", sessao: S, ev: e, vivo, abrirSozinho });
const roda = (...acoes: Acao[]): EstadoArtifacts => acoes.reduce(reduzir, ESTADO_INICIAL);
const painel = (e: EstadoArtifacts) => e.paineis[S];

describe("painel de artifacts: quando abre", () => {
  it("abre sozinho só na primeira vez que aparece um artifact grande ao vivo", () => {
    let e = roda(evento(ev("a", 1, "panel")));
    expect(painel(e)).toMatchObject({ aberto: true, ativa: "a", abas: ["a"], abriuSozinho: true });
    e = reduzir(e, { tipo: "fechar", sessao: S });
    e = reduzir(e, evento(ev("b", 1, "panel")));
    expect(painel(e).aberto).toBe(false); // fechou: fica fechado até clicar num chip
    e = reduzir(e, evento(ev("a", 2, "panel")));
    expect(painel(e).aberto).toBe(false);
  });

  it("plano 27: com o painel aberto, um artifact NOVO ao vivo vira aba e fica ativo; versão nova do mesmo não troca de aba", () => {
    let e = roda(evento(ev("a", 1, "panel")), evento(ev("b", 1, "panel")));
    expect(painel(e)).toMatchObject({ aberto: true, abas: ["a", "b"], ativa: "b" });
    e = reduzir(e, { tipo: "ativar", sessao: S, id: "a" });
    e = reduzir(e, evento(ev("b", 2, "panel")));
    expect(painel(e).ativa).toBe("a");
  });

  it("plano 27: com o painel aberto, artifact novo no histórico (não ao vivo) não vira aba", () => {
    const e = roda(evento(ev("a", 1, "panel")), evento(ev("b", 1, "panel"), false));
    expect(painel(e)).toMatchObject({ abas: ["a"], ativa: "a" });
  });

  it("plano 27: com a preferência desligada, o painel aberto não ganha aba sozinho", () => {
    const e = roda(evento(ev("a", 1, "panel")), evento(ev("b", 1, "panel"), true, false));
    expect(painel(e)).toMatchObject({ abas: ["a"], ativa: "a" });
  });

  it("artifact pequeno nunca abre o painel", () => {
    expect(painel(roda(evento(ev("a", 1, "inline"))))?.aberto ?? false).toBe(false);
  });

  it("histórico (não ao vivo) não abre o painel, nem gasta o 'primeira vez'", () => {
    let e = roda(evento(ev("a", 1, "panel"), false));
    expect(painel(e)?.aberto ?? false).toBe(false);
    e = reduzir(e, evento(ev("b", 1, "panel"), true));
    expect(painel(e)).toMatchObject({ aberto: true, ativa: "b" });
  });

  it("com a preferência desligada não abre sozinho, e abrir por clique funciona", () => {
    let e = roda(evento(ev("a", 1, "panel"), true, false));
    expect(painel(e)?.aberto ?? false).toBe(false);
    e = reduzir(e, { tipo: "abrir", sessao: S, id: "a" });
    expect(painel(e)).toMatchObject({ aberto: true, ativa: "a" });
  });

  it("abrir um artifact que o registro não conhece não faz nada", () => {
    expect(reduzir(ESTADO_INICIAL, { tipo: "abrir", sessao: S, id: "x" })).toBe(ESTADO_INICIAL);
  });
});

describe("painel de artifacts: não pular de lugar", () => {
  it("o que já foi ao painel continua no painel nas versões seguintes, mesmo que a v2 venha pequena", () => {
    const e = roda(evento(ev("a", 1, "panel")), evento(ev("a", 2, "inline")));
    expect(e.registros[S].a.noPainel).toBe(true);
    expect(formaNaConversa(e.registros[S].a, ev("a", 2, "inline"), false)).toBe("chip");
  });

  it("forma na conversa: cartão na 1ª vez (pequeno), atualização nas seguintes, chip se grande", () => {
    expect(formaNaConversa(undefined, ev("a", 1), true)).toBe("cartao");
    expect(formaNaConversa(undefined, ev("a", 2), false)).toBe("atualizacao");
    expect(formaNaConversa(undefined, ev("a", 1, "panel"), true)).toBe("chip");
  });

  it("uma nova versão não troca a aba ativa nem reabre o painel fechado", () => {
    let e = roda(evento(ev("a", 1, "panel")), evento(ev("b", 1, "panel")));
    e = reduzir(e, { tipo: "ativar", sessao: S, id: "a" });
    e = reduzir(e, evento(ev("b", 2, "panel")));
    expect(painel(e).ativa).toBe("a");
    expect(e.registros[S].b.versoes).toEqual([1, 2]);
  });
});

describe("painel de artifacts: abas e versões", () => {
  it("fechar a aba ativa passa para a vizinha; fechar a última fecha o painel", () => {
    let e = roda(evento(ev("a", 1, "panel")), evento(ev("b", 1, "panel")), { tipo: "abrir", sessao: S, id: "b" }, { tipo: "abrir", sessao: S, id: "a" });
    expect(painel(e).abas).toEqual(["a", "b"]);
    e = reduzir(e, { tipo: "fecharAba", sessao: S, id: "a" });
    expect(painel(e)).toMatchObject({ ativa: "b", abas: ["b"], aberto: true });
    e = reduzir(e, { tipo: "fecharAba", sessao: S, id: "b" });
    expect(painel(e)).toMatchObject({ aberto: false, abas: [], ativa: null });
  });

  it("versão fixada vale até o dono voltar para a última; a última acompanha as gravações", () => {
    let e = roda(evento(ev("a", 1, "panel")), evento(ev("a", 2, "panel")), evento(ev("a", 3, "panel")));
    const reg = () => e.registros[S].a;
    expect(versaoMostrada(reg(), painel(e))).toBe(3);
    e = reduzir(e, { tipo: "fixarVersao", sessao: S, id: "a", versao: 1 });
    e = reduzir(e, evento(ev("a", 4, "panel")));
    expect(versaoMostrada(reg(), painel(e))).toBe(1);
    e = reduzir(e, { tipo: "fixarVersao", sessao: S, id: "a", versao: null });
    expect(versaoMostrada(reg(), painel(e))).toBe(4);
  });

  it("abrir pelo chip de uma versão antiga fixa aquela versão", () => {
    let e = roda(evento(ev("a", 1, "panel")), evento(ev("a", 2, "panel")));
    e = reduzir(e, { tipo: "abrir", sessao: S, id: "a", versao: 1 });
    expect(versaoMostrada(e.registros[S].a, painel(e))).toBe(1);
  });

  it("cada sessão tem o seu painel", () => {
    const e = roda(evento(ev("a", 1, "panel")), { tipo: "evento", sessao: "s2", ev: ev("z", 1), vivo: true, abrirSozinho: true });
    expect(e.paineis["s2"]).toBeUndefined();
    expect(painel(e).aberto).toBe(true);
  });
});

describe("preferência 'abrir sozinho' (plano 67E: o celular começa desligado)", () => {
  it("sem escolha salva vale o padrão de quem pergunta; escolha salva vence o padrão", async () => {
    const { lerAbrirSozinho, gravarAbrirSozinho } = await import("./registro");
    localStorage.clear();
    expect(lerAbrirSozinho()).toBe(true);
    expect(lerAbrirSozinho(false)).toBe(false);
    gravarAbrirSozinho(true);
    expect(lerAbrirSozinho(false)).toBe(true);
    gravarAbrirSozinho(false);
    expect(lerAbrirSozinho(true)).toBe(false);
    localStorage.clear();
  });
});
