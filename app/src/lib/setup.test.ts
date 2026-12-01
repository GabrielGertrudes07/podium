import { describe, expect, it } from "vitest";
import type { SetupItem, SetupReport } from "@contrato/types";
import {
  OPCIONAIS,
  PREFS_VAZIAS,
  essenciaisPendentes,
  estadoDoOpcional,
  etapaDoErroDeLancamento,
  etapaDoItem,
  lerPrefs,
  mesclarRelatorio,
  opcionaisPendentes,
  salvarPrefs,
} from "./setup";

const it_ = (id: string, estado: SetupItem["estado"], essencial = false): SetupItem => ({ id, titulo: id, estado, essencial, mensagem: "m" });
const rel = (...items: SetupItem[]): SetupReport => ({ items, essencial_ok: items.every((i) => !i.essencial || i.estado === "ok") });
const op = (id: string) => OPCIONAIS.find((o) => o.id === id)!;
const ctx = { cap: null };
const mem = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
};

describe("essenciais pendentes (o que bloqueia o app)", () => {
  it("daemon, agente e conta: qualquer um fora do ok bloqueia", () => {
    const base = [it_("daemon", "ok", true), it_("agente", "ok", true), it_("conta", "ok", true)];
    expect(essenciaisPendentes(rel(...base))).toHaveLength(0);
    for (const id of ["daemon", "agente", "conta"]) {
      for (const estado of ["falta", "negado", "desconhecido"] as const) {
        const r = rel(...base.map((i) => (i.id === id ? { ...i, estado } : i)));
        expect(essenciaisPendentes(r).map((i) => i.id), `${id}=${estado}`).toEqual([id]);
      }
    }
  });
  it("opcional faltando nunca bloqueia", () => {
    expect(essenciaisPendentes(rel(it_("daemon", "ok", true), it_("gh", "falta"), it_("pasta", "negado")))).toHaveLength(0);
  });
});

describe("opcional ligado exige verificação", () => {
  it("desligado nunca pede nada, mesmo com o item faltando", () => {
    expect(estadoDoOpcional(op("prs"), false, rel(it_("git", "falta")), PREFS_VAZIAS, ctx)).toBe("desligado");
  });
  it("PRs só fica pronto com git, gh e gh_login em ok", () => {
    const base = [it_("git", "ok"), it_("gh", "ok"), it_("gh_login", "ok")];
    expect(estadoDoOpcional(op("prs"), true, rel(...base), PREFS_VAZIAS, ctx)).toBe("pronto");
    expect(estadoDoOpcional(op("prs"), true, rel(...base.map((i) => (i.id === "gh_login" ? it_("gh_login", "falta") : i))), PREFS_VAZIAS, ctx)).toBe("pendente");
  });
  it("cota: Keychain desconhecido (não testado) é pendente; negado é negado; todos ok é pronto; sem conta Claude é pendente", () => {
    expect(estadoDoOpcional(op("cota"), true, rel(it_("keychain:a", "desconhecido")), PREFS_VAZIAS, ctx)).toBe("pendente");
    expect(estadoDoOpcional(op("cota"), true, rel(it_("keychain:a", "ok"), it_("keychain:b", "negado")), PREFS_VAZIAS, ctx)).toBe("negado");
    expect(estadoDoOpcional(op("cota"), true, rel(it_("keychain:a", "ok"), it_("keychain:b", "ok")), PREFS_VAZIAS, ctx)).toBe("pronto");
    expect(estadoDoOpcional(op("cota"), true, rel(it_("daemon", "ok")), PREFS_VAZIAS, ctx)).toBe("pendente");
  });
  it("pastas: acesso negado pelo macOS aparece como negado", () => {
    expect(estadoDoOpcional(op("pastas"), true, rel(it_("pasta", "negado")), PREFS_VAZIAS, ctx)).toBe("negado");
    expect(estadoDoOpcional(op("pastas"), true, rel(it_("pasta", "desconhecido")), PREFS_VAZIAS, ctx)).toBe("pendente");
  });
  it("celular só fica pronto quando a pessoa confirma", () => {
    expect(estadoDoOpcional(op("celular"), true, null, PREFS_VAZIAS, ctx)).toBe("pendente");
    expect(estadoDoOpcional(op("celular"), true, null, { ...PREFS_VAZIAS, confirmados: { celular: true } }, ctx)).toBe("pronto");
  });
  it("teto ligado sem valor salvo é pendente; tela acesa ligada é pronta", () => {
    expect(estadoDoOpcional(op("teto"), true, null, PREFS_VAZIAS, { cap: null })).toBe("pendente");
    expect(estadoDoOpcional(op("teto"), true, null, PREFS_VAZIAS, { cap: 50 })).toBe("pronto");
    expect(estadoDoOpcional(op("tela"), true, null, PREFS_VAZIAS, ctx)).toBe("pronto");
  });
  it("sem relatório, opcional de diagnóstico é pendente", () => {
    expect(estadoDoOpcional(op("codex"), true, null, PREFS_VAZIAS, ctx)).toBe("pendente");
  });
  it("concluir fica travado enquanto houver opcional ligado e não pronto", () => {
    const r = rel(it_("git", "ok"), it_("gh", "ok"), it_("gh_login", "falta"));
    const ligados = (o: { id: string }) => o.id === "prs" || o.id === "tela";
    expect(opcionaisPendentes(ligados, r, PREFS_VAZIAS, ctx).map((o) => o.id)).toEqual(["prs"]);
    expect(opcionaisPendentes((o) => o.id === "tela", r, PREFS_VAZIAS, ctx)).toHaveLength(0);
  });
});

describe("preferências", () => {
  it("salva e lê; JSON quebrado ou ausente volta ao vazio", () => {
    const s = mem();
    expect(lerPrefs(s)).toEqual(PREFS_VAZIAS);
    salvarPrefs({ ligados: { prs: true }, confirmados: { celular: true }, pasta: "/x" }, s);
    expect(lerPrefs(s)).toEqual({ ligados: { prs: true }, confirmados: { celular: true }, pasta: "/x" });
    s.setItem("podium.primeiros_passos", "{quebrado");
    expect(lerPrefs(s)).toEqual(PREFS_VAZIAS);
  });
  it("armazenamento que lança não derruba o app", () => {
    const quebrado = { getItem: () => { throw new Error("negado"); }, setItem: () => { throw new Error("negado"); } };
    expect(lerPrefs(quebrado)).toEqual(PREFS_VAZIAS);
    expect(() => salvarPrefs(PREFS_VAZIAS, quebrado)).not.toThrow();
  });
});

describe("erro de lançamento → etapa", () => {
  it("424 agent_not_found aponta para a etapa do agente; outros erros não", () => {
    expect(etapaDoErroDeLancamento({ status: 424, code: "agent_not_found" })).toBe("agente");
    expect(etapaDoErroDeLancamento({ status: 500, code: "internal" })).toBeNull();
    expect(etapaDoErroDeLancamento({ status: 429, code: "rate_limited" })).toBeNull();
  });
  it("cada item do diagnóstico cai numa etapa", () => {
    expect(etapaDoItem("claude")).toBe("agente");
    expect(etapaDoItem("conta")).toBe("contas");
    expect(etapaDoItem("keychain:x")).toBe("opcionais");
  });
});

describe("mesclar leituras", () => {
  it("releitura automática não apaga o resultado do teste do Keychain", () => {
    const testado = rel(it_("keychain:a", "negado"), it_("git", "ok"));
    const automatica = rel(it_("keychain:a", "desconhecido"), it_("git", "falta"));
    const m = mesclarRelatorio(automatica, testado);
    expect(m.items.find((i) => i.id === "keychain:a")?.estado).toBe("negado");
    expect(m.items.find((i) => i.id === "git")?.estado).toBe("falta"); // o resto vem sempre da leitura nova
  });
  it("a releitura automática também não apaga o teste da pasta", () => {
    const m = mesclarRelatorio(rel(it_("pasta", "desconhecido")), rel(it_("pasta", "negado")));
    expect(m.items[0].estado).toBe("negado");
  });
  it("teste novo vence o antigo", () => {
    const m = mesclarRelatorio(rel(it_("keychain:a", "ok")), rel(it_("keychain:a", "negado")));
    expect(m.items[0].estado).toBe("ok");
  });
});
