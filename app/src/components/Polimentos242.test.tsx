import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { conta, pedido } from "@/test/fixtures";
import { daLista } from "@/lib/queue";
import { rotuloModelo } from "@/lib/modelos";
import { CotaDaConta } from "./CotaDaConta";
import { QueueView } from "./QueueView";
import { FuncionariosView } from "./FuncionariosView";

const agora = new Date("2026-11-28T14:00:00Z");

describe("plano 242: polimentos de uso", () => {
  it("rótulo do modelo vem do catálogo; fora dele, o id", () => {
    expect(rotuloModelo("claude-sonnet-5-5")).toBe("Sonnet 5.5");
    expect(rotuloModelo("modelo-desconhecido")).toBe("modelo-desconhecido");
    expect(rotuloModelo(undefined)).toBe("");
  });

  it("conta a 100% mostra 'esgotada, renova HH:MM' e não 'quase no limite'", () => {
    const a = conta({ window_5h: { used_pct: 100, resets_at: "2026-11-28T17:30:00Z" }, window_7d: { used_pct: 40, resets_at: "2026-12-01T12:00:00Z" } });
    render(<CotaDaConta agora={agora} resumo a={a} />);
    expect(screen.getByTestId("cota-esgotada")).toHaveTextContent("esgotada, renova 14:30");
    expect(screen.queryByTestId("cota-quase-limite")).not.toBeInTheDocument();
  });

  it("conta a 95% segue 'quase no limite'", () => {
    render(<CotaDaConta agora={agora} resumo a={conta({ window_5h: { used_pct: 95, resets_at: "2026-11-28T17:30:00Z" } })} />);
    expect(screen.getByTestId("cota-quase-limite")).toBeInTheDocument();
    expect(screen.queryByTestId("cota-esgotada")).not.toBeInTheDocument();
  });

  it("o motivo do cache aparece uma vez só no cartão", () => {
    render(<CotaDaConta agora={agora} resumo a={conta({ login: "logged_in", quota_status: "degradada", quota_reason: undefined, updated_at: "2026-11-28T13:00:00Z" })} />);
    expect(document.body.textContent!.match(/Dado em cache/g) ?? []).toHaveLength(1);
  });

  it("Fila: pergunta de sessão fora do mapa tem texto neutro", () => {
    const it = pedido({ session_id: "x", kind: "pergunta", command: "Posso seguir?" });
    render(<QueueView fila={daLista([it])} carga="ok" message="" sessions={{}} api={{ decideQueue: vi.fn() } as never} onDecided={vi.fn()} onReload={vi.fn()} onOpenSession={vi.fn()} />);
    expect(screen.queryByText(/terminal da sessão/)).not.toBeInTheDocument();
    expect(screen.getByText("Abra a sessão para responder.")).toBeInTheDocument();
  });

  it("Agentes vazio mostra só o convite, sem o gasto do mês", () => {
    render(<FuncionariosView lista={[]} resumo={{ gasto_mes_usd: 0, teto_global_mes_usd: 15, atrasados: 0, rodando: 0 }} carga="ok" message="" api={{} as never} onReload={vi.fn()} onAtualizado={vi.fn()} />);
    expect(screen.getByTestId("funcionarios-vazio")).toBeInTheDocument();
    expect(screen.queryByText(/Gasto do mês/)).not.toBeInTheDocument();
  });
});
