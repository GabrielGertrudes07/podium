import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { DaemonStatus } from "@contrato/types";
import { pedido, sess } from "@/test/fixtures";
import { ApiError } from "@/lib/api";
import { itensParaVoce } from "@/lib/paraVoce";
import { daLista } from "@/lib/queue";
import { indexSessions } from "@/lib/sessions";
import { ParaVoce } from "./ParaVoce";

const status = (p: Partial<DaemonStatus> = {}): DaemonStatus => ({ version: "x", restart_pending: false, restart_blocked: false, idle_minutes: 10, ...p });

function monta(opts: { pedidos?: ReturnType<typeof pedido>[]; sessoes?: ReturnType<typeof sess>[]; status?: DaemonStatus | null; carga?: "ok" | "carregando" | "erro"; reiniciar?: () => Promise<unknown> } = {}) {
  const pedidos = opts.pedidos ?? [];
  const sessoes = opts.sessoes ?? [];
  const reiniciar = vi.fn(opts.reiniciar ?? (async () => ({ restarting: true })));
  const props = {
    itens: itensParaVoce(pedidos, sessoes, opts.status ?? null),
    fila: daLista(pedidos),
    carga: opts.carga ?? ("ok" as const),
    message: "",
    sessions: indexSessions(sessoes),
    api: { decideQueue: vi.fn(), reiniciarDaemon: reiniciar } as never,
    onDecided: vi.fn(),
    onReload: vi.fn(),
    onOpenSession: vi.fn(),
    onStatusReload: vi.fn(),
  };
  render(<ParaVoce {...props} />);
  return { ...props, reiniciar };
}

describe("ParaVoce", () => {
  it("vazio: mensagem única, sem seções", () => {
    monta();
    expect(screen.getByTestId("paravoce-vazio")).toBeInTheDocument();
    expect(screen.getByTestId("paravoce-contador")).toHaveTextContent("nada esperando");
    expect(screen.queryByTestId("paravoce-reinicio")).toBeNull();
    expect(screen.queryByTestId("paravoce-sessoes")).toBeNull();
    expect(screen.queryByTestId("fila-vazia")).toBeNull(); // a fila não repete o vazio
  });

  it("mostra um item de cada tipo: pedido da fila, cartão de automação, sessão precisa_voce e reinício pendente", () => {
    const dona = sess({ title: "Sessão do pedido", status: "precisa_voce" });
    const so = sess({ title: "Sessão só esperando", status: "precisa_voce" });
    monta({
      pedidos: [pedido({ session_id: dona.id, command: "git push origin main" }), pedido({ session_id: dona.id, kind: "automacao", command: "Reiniciar o daemon quando houver versão nova: motivo" })],
      sessoes: [dona, so],
      status: status({ restart_pending: true }),
    });
    expect(screen.getByTestId("paravoce-contador")).toHaveTextContent("4 itens esperam você"); // 2 pedidos + 1 sessão sem pedido + reinício
    expect(screen.getByText("git push origin main")).toBeInTheDocument();
    expect(screen.getByText(/Reiniciar o daemon quando houver versão nova/)).toBeInTheDocument();
    const lista = within(screen.getByTestId("paravoce-sessoes"));
    expect(lista.getByText("Sessão só esperando")).toBeInTheDocument();
    expect(lista.queryByText("Sessão do pedido")).toBeNull(); // já aparece como pedido
    expect(screen.getByTestId("paravoce-reinicio")).toHaveTextContent("Reinício pendente");
    expect(screen.queryByTestId("paravoce-vazio")).toBeNull();
  });

  it("[Abrir] chama onOpenSession com a sessão", async () => {
    const so = sess({ status: "precisa_voce" });
    const m = monta({ sessoes: [so] });
    await userEvent.click(screen.getByRole("button", { name: "Abrir" }));
    expect(m.onOpenSession).toHaveBeenCalledWith(so.id);
  });

  it("[Reiniciar agora] fica desabilitado com sessão ativa e não chama a API", async () => {
    const m = monta({ sessoes: [sess({ status: "ativa" })], status: status({ restart_pending: true }) });
    const b = screen.getByRole("button", { name: "Reiniciar agora" });
    expect(b).toBeDisabled();
    expect(screen.getByTestId("paravoce-reinicio")).toHaveTextContent("perderia o turno");
    await userEvent.click(b);
    expect(m.reiniciar).not.toHaveBeenCalled();
  });

  it("[Reiniciar agora] habilitado sem sessão ativa chama POST e relê o status", async () => {
    const m = monta({ sessoes: [sess({ status: "parada" })], status: status({ restart_pending: true }) });
    await userEvent.click(screen.getByRole("button", { name: "Reiniciar agora" }));
    expect(m.reiniciar).toHaveBeenCalledTimes(1);
    expect(m.onStatusReload).toHaveBeenCalled();
  });

  it("409 do daemon (turno começou no intervalo) mostra o erro e libera o botão", async () => {
    monta({
      sessoes: [sess({ status: "parada" })],
      status: status({ restart_pending: true }),
      reiniciar: async () => {
        throw new ApiError(409, "conflict", "há sessão em turno: reiniciar agora perderia o turno dela");
      },
    });
    await userEvent.click(screen.getByRole("button", { name: "Reiniciar agora" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("perderia o turno dela");
    expect(screen.getByRole("button", { name: "Reiniciar agora" })).toBeEnabled();
  });
});
