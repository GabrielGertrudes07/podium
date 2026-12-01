import { describe, expect, it } from "vitest";
import { conta } from "@/test/fixtures";
import { haQuanto, minutosDesde, motivoDaCota, motivoIncompativel, resetEmSP, semData, semJanelaAtiva, semLeituraDeCota } from "./accounts";

const EPOCH = "1970-01-01T00:00:00Z";

describe("helpers de contas", () => {
  it("1970 significa sem dado; data real não", () => {
    expect(semData(EPOCH)).toBe(true);
    expect(semData("2026-11-28T14:00:00Z")).toBe(false);
  });
  it("plano 80: resets_at null é 'sem horário' (nunca 1970 nem 'Invalid Date'); 'sem janela ativa' só com leitura da conta", () => {
    expect(semData(null)).toBe(true);
    expect(resetEmSP(null)).toBe("");
    const comLeitura = conta({ window_5h: { used_pct: 0, resets_at: null } });
    expect(semJanelaAtiva(comLeitura, comLeitura.window_5h)).toBe(true);
    expect(semJanelaAtiva(comLeitura, comLeitura.window_7d)).toBe(false);
    const semLeitura = conta({ updated_at: EPOCH, window_5h: { used_pct: 0, resets_at: null }, window_7d: { used_pct: 0, resets_at: null } });
    expect(semJanelaAtiva(semLeitura, semLeitura.window_5h)).toBe(false);
    expect(semLeituraDeCota(semLeitura)).toBe(true);
  });
  it("motivo login_incomplete explica o login incompleto e pede login (não diz 'ainda não tem login')", () => {
    const m = motivoDaCota(conta({ login: "logged_in", quota_status: "degradada", quota_reason: "login_incomplete" }), new Date("2026-11-28T14:00:00Z"));
    expect(m?.pedeLogin).toBe(true);
    expect(m?.texto).toMatch(/incompleto.*Keychain.*sem a credencial de acesso/);
    expect(m?.texto).not.toMatch(/ainda não tem login/);
  });
  it("conta OpenAI sem leitura (tudo 1970) é 'sem dado de cota'; com leitura não é", () => {
    const sem = conta({ provider: "openai", window_5h: { used_pct: 0, resets_at: EPOCH }, window_7d: { used_pct: 0, resets_at: EPOCH }, updated_at: EPOCH, quota_status: "degradada" });
    expect(semLeituraDeCota(sem)).toBe(true);
    expect(semLeituraDeCota(conta())).toBe(false);
  });
  it("reset aparece na hora de São Paulo (UTC-3), não em UTC", () => {
    expect(resetEmSP("2026-11-28T18:00:00Z")).toContain("15:00");
    expect(resetEmSP(EPOCH)).toBe("");
  });
  it("minutos de cache e texto 'há N min'", () => {
    const agora = new Date("2026-11-28T14:07:00Z");
    expect(minutosDesde("2026-11-28T14:00:00Z", agora)).toBe(7);
    expect(haQuanto(7)).toBe("há 7 min");
    expect(haQuanto(0)).toBe("agora há pouco");
    expect(haQuanto(125)).toBe("há 2 h");
  });
  it("provedor incompatível com o agente tem motivo; compatível não", () => {
    expect(motivoIncompativel(conta(), "claude")).toBe("");
    expect(motivoIncompativel(conta(), "codex")).toMatch(/Codex usa conta OpenAI; esta é Anthropic/);
    expect(motivoIncompativel(conta({ provider: "openai" }), "claude")).toMatch(/Claude Code usa conta Anthropic/);
  });
});

// Plano 72 (C): a cota sem leitura nova diz por quê, em palavras de iniciante, e só pede login quando login resolve.
describe("motivoDaCota", () => {
  const agora = new Date("2026-11-28T14:07:00Z");
  const de = (over: Parameters<typeof conta>[0]) => motivoDaCota(conta({ quota_status: "degradada", updated_at: "2026-11-28T14:00:00Z", ...over }), agora);

  it.each([
    ["login_expired", true, "O login desta conta expirou e não deu para renovar sozinho. Use «Fazer login» para entrar de novo."],
    ["login_invalid", true, "O provedor recusou o login desta conta. Use «Fazer login» para entrar de novo."],
    ["no_login", true, "Esta conta ainda não tem login. Use «Fazer login» para entrar."],
    ["renewing_login", false, "O login venceu porque a conta ficou parada; o Podium está renovando sozinho. Leva alguns segundos."],
    ["rate_limited", false, "O provedor pediu um intervalo nas consultas de uso; tento de novo em alguns minutos. Mostrando o dado de há 7 min."],
    ["unavailable", false, "O provedor não respondeu agora; tento de novo em alguns minutos. Mostrando o dado de há 7 min."],
  ] as const)("%s: pedeLogin=%s", (motivo, pedeLogin, texto) => {
    expect(de({ quota_reason: motivo })).toEqual({ texto, pedeLogin });
  });

  it("Codex sem leitura explica que o uso aparece depois da primeira resposta", () => {
    expect(de({ provider: "openai", quota_reason: "no_reading" })?.texto).toBe(
      "O Codex ainda não registrou o uso desta conta. Ele aparece depois da primeira resposta numa sessão com ela.",
    );
  });

  // Auditoria do plano 72: Codex recém-adicionado (sem login) vinha com no_reading e a tela dizia "aparece depois da primeira resposta".
  it("Codex sem login pede login, não espera leitura", () => {
    expect(de({ provider: "openai", login: "logged_out", quota_reason: "no_reading" })).toEqual({
      texto: "Esta conta ainda não tem login. Use «Fazer login» para entrar.",
      pedeLogin: true,
    });
  });

  it("daemon antigo (sem motivo): cache degradado mantém o texto de antes; cota boa ou sem leitura nenhuma não traz motivo", () => {
    expect(de({})?.texto).toBe("Dado em cache de há 7 min: o provedor não respondeu agora.");
    expect(de({ updated_at: "" })).toBeNull();
    expect(motivoDaCota(conta({ quota_status: "ok" }), agora)).toBeNull();
  });
});
