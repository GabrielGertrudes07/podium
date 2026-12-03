import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { GitState, Session } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { GitBadges } from "./GitBadges";
import { GitPanel } from "./GitPanel";
import { WorktreeRemoveDialog } from "./WorktreeRemoveDialog";
import { WorktreesEncerrados } from "./WorktreesEncerrados";
import { expectLimitesDoModal } from "@/test/modal";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };
const base: GitState = { branch: "podium/x", ahead: 0, behind: 0, dirty: 0, worktree: null, pr: null, degradado: null };
const wt = (removable: boolean, blockers: string[] = []) => ({ path: "/r/.claude/worktrees/x", branch: "podium/x", removable, blockers });

let chamadas: { method: string; url: string; body: string | null }[];
let respostas: ((url: string, method: string) => Response)[];

beforeEach(() => {
  chamadas = [];
  respostas = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      // plano 181: o cartão de deploy também consulta o daemon; repo sem [deploy] = 404, fora da fila combinada
      if (String(url).endsWith("/deploy")) return new Response(JSON.stringify({ error: { code: "nao_encontrado", message: "sem [deploy]" } }), { status: 404 });
      chamadas.push({ method, url: String(url), body: init?.body ? String(init.body) : null });
      const r = respostas.shift();
      if (!r) throw new TypeError("sem resposta combinada");
      return r(String(url), method);
    }),
  );
});
afterEach(() => vi.unstubAllGlobals());

const json = (corpo: unknown, status = 200) => () => new Response(JSON.stringify(corpo), { status });
const erro409 = (msg: string) => json({ error: { code: "worktree_not_removable", message: msg } }, 409);

describe("GitBadges", () => {
  it("sem git não renderiza nada", () => {
    const { container } = render(<GitBadges git={null} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("mostra branch, sujo e PR com texto, e a dica completa no title", () => {
    render(<GitBadges git={{ ...base, dirty: 3, pr: { number: 812, state: "aberto", url: "u", checks: { state: "falhando", total: 5, failing: 2, pending: 0 } } }} />);
    const selos = screen.getByTestId("git-selos");
    expect(within(selos).getByText("podium/x")).toBeInTheDocument();
    expect(within(selos).getByText("3 sem commit")).toBeInTheDocument();
    expect(within(selos).getByText("PR #812 · 2 checks falhando")).toHaveAttribute("title", "PR #812 aberto: 2 de 5 checks falhando.");
  });
});

describe("WorktreeRemoveDialog", () => {
  const sessao = (w: ReturnType<typeof wt>): Session => sess({ title: "Faxina", git: { ...base, worktree: w } });

  it("mostra a pasta que será apagada e o foco inicial é o Cancelar", () => {
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(true))} onClose={() => {}} onRemoved={() => {}} />);
    expect(screen.getByTestId("wt-pasta")).toHaveTextContent("/r/.claude/worktrees/x");
    expect(screen.getByRole("button", { name: "Cancelar" })).toHaveFocus();
    expect(screen.getByRole("button", { name: "Remover worktree" })).toBeEnabled();
  });

  it("plano 26: modal pequeno (380 px), de perigo; o clique no fundo não fecha; a pasta longa quebra linha", async () => {
    const fechar = vi.fn();
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(true))} onClose={fechar} onRemoved={() => {}} />);
    expectLimitesDoModal(screen.getByRole("dialog"), "sm");
    expect(screen.getByRole("button", { name: "Remover worktree" }).className).toContain("bg-err");
    await userEvent.click(screen.getByTestId("modal-fundo"));
    expect(fechar).not.toHaveBeenCalled();
    expect(screen.getByTestId("wt-pasta").className).toContain("break-all");
    await userEvent.keyboard("{Escape}");
    expect(fechar).toHaveBeenCalledTimes(1);
  });

  it("não removível: botão desabilitado e os bloqueios aparecem (nada é enviado)", async () => {
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(false, ["3 arquivos sem commit", "branch não mergeada"]))} onClose={() => {}} onRemoved={() => {}} />);
    expect(screen.getByRole("button", { name: "Remover worktree" })).toBeDisabled();
    const b = screen.getByTestId("wt-bloqueios");
    expect(b).toHaveTextContent("3 arquivos sem commit");
    expect(b).toHaveTextContent("branch não mergeada");
    expect(chamadas).toHaveLength(0);
  });

  it("confirmar envia POST com confirm:true e avisa o pai", async () => {
    respostas.push(json({ removed: true, already: false, path: "/r/.claude/worktrees/x", branch: "podium/x", branch_deleted: true }));
    const onRemoved = vi.fn();
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(true))} onClose={() => {}} onRemoved={onRemoved} />);
    await userEvent.click(screen.getByRole("button", { name: "Remover worktree" }));
    await waitFor(() => expect(onRemoved).toHaveBeenCalled());
    expect(chamadas[0].method).toBe("POST");
    expect(chamadas[0].url).toContain("/worktree/remove");
    expect(JSON.parse(chamadas[0].body ?? "{}")).toEqual({ confirm: true });
  });

  it("409 do daemon (ficou sujo depois de aberto) mostra o motivo e mantém o diálogo", async () => {
    respostas.push(erro409("Há alterações sem commit: nada foi apagado."));
    const onRemoved = vi.fn();
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(true))} onClose={() => {}} onRemoved={onRemoved} />);
    await userEvent.click(screen.getByRole("button", { name: "Remover worktree" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Há alterações sem commit");
    expect(onRemoved).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Remover worktree" })).toBeEnabled();
  });

  it("Esc fecha sem enviar nada", async () => {
    const onClose = vi.fn();
    render(<WorktreeRemoveDialog cfg={cfg} session={sessao(wt(true))} onClose={onClose} onRemoved={() => {}} />);
    await userEvent.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalled();
    expect(chamadas).toHaveLength(0);
  });
});

describe("GitPanel", () => {
  it("carregando: mostra 'Lendo git…' e depois os selos do detalhe (com PR)", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, pr: { number: 9, state: "aberto", url: "u", checks: { state: "pendente", total: 2, failing: 0, pending: 1 } } } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    expect(screen.getByTestId("git-carregando")).toBeInTheDocument();
    expect(await screen.findByText("PR #9 · checks rodando")).toBeInTheDocument();
  });

  it("plano 65: branch e 'sem commit' não aparecem; sem PR, ↑↓, worktree nem alteração, a faixa some", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, dirty: 0 } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    await waitFor(() => expect(screen.queryByTestId("git-carregando")).not.toBeInTheDocument());
    expect(screen.queryByTestId("git-painel")).not.toBeInTheDocument();
  });

  it("plano 269: com alteração sem commit a faixa não aparece e não há botão Ver diff", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, dirty: 3 } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    await waitFor(() => expect(screen.queryByTestId("git-carregando")).not.toBeInTheDocument());
    expect(screen.queryByTestId("git-ver-diff")).not.toBeInTheDocument();
    expect(screen.queryByTestId("git-painel")).not.toBeInTheDocument();
  });

  it("plano 269: commits à frente (↑N) não abrem a faixa nem mostram Ver diff", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, dirty: 0, ahead: 2 } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    await waitFor(() => expect(screen.queryByTestId("git-carregando")).not.toBeInTheDocument());
    expect(screen.queryByText("↑2")).not.toBeInTheDocument();
    expect(screen.queryByTestId("git-ver-diff")).not.toBeInTheDocument();
  });

  it("pasta fora de repositório (git null) não mostra painel", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: null }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    await waitFor(() => expect(screen.queryByTestId("git-carregando")).not.toBeInTheDocument());
    expect(screen.queryByTestId("git-painel")).not.toBeInTheDocument();
  });

  it("erro do daemon: mostra aviso com 'Tentar de novo' e mantém o git que veio da lista", async () => {
    const s = sess({ git: { ...base, ahead: 2 } });
    respostas.push(json({ error: { code: "internal", message: "falhou" } }, 500));
    respostas.push(json({ ...s, git: { ...base, ahead: 2 } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Não consegui ler o git agora");
    expect(screen.queryByText("↑2")).not.toBeInTheDocument(); // plano 269
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  });

  it("degradado: mostra o texto do motivo", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, degradado: "gh sem resposta: usando o último estado" } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    expect(await screen.findByTestId("git-degradado")).toHaveTextContent("gh sem resposta");
  });

  it("com worktree: botão 'Remover worktree' abre a confirmação com a pasta", async () => {
    const s = sess();
    respostas.push(json({ ...s, git: { ...base, worktree: wt(true) } }));
    render(<GitPanel cfg={cfg} session={s} onChanged={() => {}} />);
    await userEvent.click(await screen.findByRole("button", { name: "Remover worktree" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByTestId("wt-pasta")).toHaveTextContent("/r/.claude/worktrees/x");
  });
});

describe("WorktreesEncerrados", () => {
  it("sem worktree de encerrada, não aparece", async () => {
    respostas.push(json({ items: [sess({ status: "encerrada" })] }));
    const { container } = render(<WorktreesEncerrados cfg={cfg} assinatura="a" onChanged={() => {}} />);
    await waitFor(() => expect(chamadas).toHaveLength(1));
    expect(chamadas[0].url).toContain("status=encerrada");
    expect(container).toBeEmptyDOMElement();
  });

  it("lista a encerrada com worktree, diz o que falta e abre a confirmação", async () => {
    const a = sess({ title: "Antiga", status: "encerrada", git: { ...base, worktree: wt(false, ["branch não mergeada"]) } });
    respostas.push(json({ items: [a] }));
    render(<WorktreesEncerrados cfg={cfg} assinatura="a" onChanged={() => {}} />);
    expect(await screen.findByText("Antiga")).toBeInTheDocument();
    expect(screen.getByText(/branch não mergeada/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Remover worktree…" }));
    expect(screen.getByTestId("wt-bloqueios")).toHaveTextContent("branch não mergeada");
  });

  it("depois de remover, relê a lista e avisa o pai", async () => {
    const a = sess({ title: "Antiga", status: "encerrada", git: { ...base, worktree: wt(true) } });
    respostas.push(json({ items: [a] }));
    respostas.push(json({ removed: true, already: false, path: "/p", branch: "podium/x", branch_deleted: true }));
    respostas.push(json({ items: [] }));
    const onChanged = vi.fn();
    render(<WorktreesEncerrados cfg={cfg} assinatura="a" onChanged={onChanged} />);
    await userEvent.click(await screen.findByRole("button", { name: "Remover worktree…" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remover worktree" }));
    await waitFor(() => expect(onChanged).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText("Antiga")).not.toBeInTheDocument());
  });
});
