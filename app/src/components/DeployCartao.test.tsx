import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { GitState } from "@contrato/types";
import { DeployCartao, DeployCartaoView, type DeployCartaoViewProps } from "./DeployCartao";
import type { DeployVisao } from "@/lib/deploy";

afterEach(cleanup);

const AGORA = Date.parse("2026-12-02T12:00:00Z");
const checks = (state: "ok" | "falhando" | "pendente" | "nenhum") => ({ state, total: 1, failing: 0, pending: 0 });
const git = (pr: "aberto" | "mergeado" | "fechado" | null, c: "ok" | "falhando" | "pendente" | "nenhum" = "ok"): GitState =>
  ({ branch: "x", dirty: 0, ahead: 0, behind: 0, worktree: null, degradado: null, pr: pr ? { number: 7, state: pr, url: "https://github.com/o/r/pull/7", checks: checks(c) } : null }) as GitState;
const visao = (o: Partial<DeployVisao> = {}): DeployVisao => ({ configurado: true, alvo: "vps", ...o });

function view(over: Partial<DeployCartaoViewProps> = {}) {
  const props: DeployCartaoViewProps = { visao: visao(), git: git("mergeado"), encerrada: false, agora: AGORA, onExecutar: vi.fn(), onAutorizar: vi.fn(), ...over };
  render(<DeployCartaoView {...props} />);
  return props;
}
const botao = () => screen.getByTestId("deploy-botao") as HTMLButtonElement;

describe("DeployCartao (plano 181)", () => {
  it("sem [deploy] no repo não aparece; [deploy] inválido mostra o erro pequeno", () => {
    const { container, rerender } = render(<DeployCartaoView visao={{ configurado: false }} git={git("mergeado")} encerrada={false} agora={AGORA} onExecutar={vi.fn()} onAutorizar={vi.fn()} />);
    expect(container.innerHTML).toBe("");
    rerender(<DeployCartaoView visao={{ configurado: false, erro: "segredo no comando" }} git={git("mergeado")} encerrada={false} agora={AGORA} onExecutar={vi.fn()} onAutorizar={vi.fn()} />);
    expect(screen.getByTestId("deploy-erro-config").textContent).toContain("segredo no comando");
  });

  it("o botão só habilita com PR mergeado e checks ok ou nenhum", () => {
    for (const [pr, c, habilita] of [
      ["mergeado", "ok", true],
      ["mergeado", "nenhum", true],
      ["mergeado", "falhando", false],
      ["mergeado", "pendente", false],
      ["aberto", "ok", false],
      ["fechado", "ok", false],
      [null, "ok", false],
    ] as const) {
      const { unmount } = render(<DeployCartaoView visao={visao()} git={git(pr, c)} encerrada={false} agora={AGORA} onExecutar={vi.fn()} onAutorizar={vi.fn()} />);
      expect(botao().disabled, `${pr}/${c}`).toBe(!habilita);
      unmount();
    }
  });

  it("sessão encerrada, deploy rodando ou trava de outra sessão desabilitam o botão", () => {
    view({ encerrada: true });
    expect(botao().disabled).toBe(true);
    cleanup();
    view({ visao: visao({ ultima: { id: "r", sessao: "s", alvo: "vps", origem: "botao", estado: "rodando", inicio: "2026-12-02T11:59:00Z" } }) });
    expect(botao().disabled).toBe(true);
    expect(screen.getByTestId("deploy-estado").textContent).toContain("em andamento");
    cleanup();
    view({ visao: visao({ trava: { sessao: "outra", run: "r2", propria: false } }) });
    expect(botao().disabled).toBe(true);
    expect(screen.getByTestId("deploy-trava").textContent).toContain("outra");
  });

  it("o clique só abre a confirmação; o deploy roda depois de confirmar, e Cancelar não roda", () => {
    const p = view();
    fireEvent.click(botao());
    expect(p.onExecutar).not.toHaveBeenCalled();
    expect(screen.getByTestId("deploy-confirmar").textContent).toContain("Rodar deploy em vps?");
    fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(p.onExecutar).not.toHaveBeenCalled();
    expect(screen.queryByTestId("deploy-confirmar")).toBeNull();
    fireEvent.click(botao());
    fireEvent.click(screen.getByRole("button", { name: "Rodar deploy" }));
    expect(p.onExecutar).toHaveBeenCalledTimes(1);
  });

  it("a autorização é visível: toggle explícito, texto de expiração e aviso quando ativa", () => {
    const p = view();
    const t = screen.getByTestId("deploy-automatico") as HTMLInputElement;
    expect(t.checked).toBe(false);
    expect(screen.getByText(/expira quando a sessão encerrar/)).toBeTruthy();
    expect(screen.queryByTestId("deploy-autorizacao")).toBeNull();
    fireEvent.click(t);
    expect(p.onAutorizar).toHaveBeenCalledWith(true);
    cleanup();
    view({ visao: visao({ autorizacao: { alvo: "vps", automatico: true, desde: "2026-12-02T11:00:00Z" } }) });
    expect((screen.getByTestId("deploy-automatico") as HTMLInputElement).checked).toBe(true);
    expect(screen.getByTestId("deploy-autorizacao").textContent).toContain("sozinho");
  });

  it("mostra No ar com commit, há quanto tempo e saúde", () => {
    view({ visao: visao({ no_ar: { commit: "abc123", em: "2026-12-02T11:55:00Z", saude: "ok", sessao: "s" } }) });
    const e = screen.getByTestId("deploy-estado");
    expect(e.textContent).toBe("No ar: commit abc123 há 5 min, saúde ok");
    expect(e.getAttribute("data-tom")).toBe("ok");
  });

  it("saúde falhou, timeout, desconhecido e falhou viram alerta, nunca 'No ar' limpo", () => {
    const ex = (estado: "falhou" | "timeout" | "desconhecido", extra = {}) => ({ id: "r", sessao: "s", alvo: "vps", origem: "botao" as const, estado, inicio: "2026-12-02T11:55:00Z", ...extra });
    const noar = { commit: "abc123", em: "2026-12-02T11:55:00Z", saude: "falhou" as const, sessao: "s" };
    view({ visao: visao({ no_ar: noar }) });
    expect(screen.getByTestId("deploy-estado").textContent).toContain("checagem de saúde falhou");
    expect(screen.getByTestId("deploy-estado").getAttribute("data-tom")).toBe("alerta");
    cleanup();
    view({ visao: visao({ ultima: ex("timeout"), no_ar: { ...noar, saude: "ok" } }) });
    expect(screen.getByTestId("deploy-estado").textContent).toContain("Resultado incerto");
    cleanup();
    view({ visao: visao({ ultima: ex("desconhecido") }) });
    expect(screen.getByTestId("deploy-estado").textContent).toContain("Resultado incerto");
    cleanup();
    view({ visao: visao({ ultima: ex("falhou", { codigo: 2 }), no_ar: { ...noar, saude: "ok" } }) });
    expect(screen.getByTestId("deploy-estado").textContent).toContain("O último deploy falhou (código 2)");
    expect(screen.getByTestId("deploy-estado").getAttribute("data-tom")).toBe("alerta");
  });

  it("plano 184: sem checks o botão manual permite, mas a confirmação avisa; com checks ok não avisa", () => {
    view({ git: git("mergeado", "nenhum") });
    expect(botao().disabled).toBe(false);
    fireEvent.click(botao());
    const aviso = screen.getByTestId("deploy-aviso-sem-checks");
    expect(aviso.textContent).toContain("sem checks");
    expect(screen.getByRole("button", { name: "Rodar deploy" })).toBeTruthy();
    cleanup();
    view({ git: git("mergeado", "ok") });
    fireEvent.click(botao());
    expect(screen.queryByTestId("deploy-aviso-sem-checks")).toBeNull();
  });

  it("plano 184: autorização ligada com PR sem checks explica que o automático não dispara e manda usar o botão", () => {
    view({ visao: visao({ autorizacao: { alvo: "vps", automatico: true, desde: "2026-12-02T11:00:00Z" } }), git: git("mergeado", "nenhum") });
    expect(screen.getByTestId("deploy-sem-checks-automatico").textContent).toContain("use o botão");
    cleanup();
    view({ visao: visao({ autorizacao: { alvo: "vps", automatico: true, desde: "2026-12-02T11:00:00Z" } }), git: git("mergeado", "ok") });
    expect(screen.queryByTestId("deploy-sem-checks-automatico")).toBeNull();
    cleanup();
    view({ visao: visao(), git: git("mergeado", "nenhum") }); // sem autorização não há o que explicar
    expect(screen.queryByTestId("deploy-sem-checks-automatico")).toBeNull();
  });

  it("integrado: lê o daemon, manda confirmar:true só depois da confirmação e recusa do daemon aparece", async () => {
    const chamadas: Array<{ m: string; u: string; corpo?: string }> = [];
    const fetchFalso = vi.fn(async (u: string, init?: RequestInit) => {
      const m = init?.method ?? "GET";
      chamadas.push({ m, u, corpo: init?.body as string | undefined });
      if (m === "POST") return new Response(JSON.stringify({ error: "trava do alvo vps com a sessão outra" }), { status: 409, headers: { "content-type": "application/json" } });
      return new Response(JSON.stringify(visao()), { status: 200, headers: { "content-type": "application/json" } });
    });
    vi.stubGlobal("fetch", fetchFalso);
    render(<DeployCartao cfg={{ addr: "http://127.0.0.1:1", token: "t" }} sessionId="s1" git={git("mergeado")} encerrada={false} />);
    await waitFor(() => expect(screen.getByTestId("deploy-cartao")).toBeTruthy());
    expect(chamadas.some((c) => c.m === "POST")).toBe(false);
    fireEvent.click(botao());
    expect(chamadas.some((c) => c.m === "POST")).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Rodar deploy" }));
    await waitFor(() => expect(screen.getByTestId("deploy-erro")).toBeTruthy());
    const post = chamadas.find((c) => c.m === "POST")!;
    expect(post.u).toContain("/v1/sessions/s1/deploy");
    expect(JSON.parse(post.corpo!)).toEqual({ confirmar: true });
    vi.unstubAllGlobals();
  });
});
