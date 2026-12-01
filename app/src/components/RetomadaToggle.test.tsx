import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useRetomadaAuto } from "@/hooks/useRetomadaAuto";
import { RetomadaToggle } from "./RetomadaToggle";
import { json } from "@/test/costFixtures";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

function daemon(ligado: boolean, status = 200) {
  const st = { ligado };
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (status !== 200) return json({ error: { code: "not_found", message: "?" } }, status);
    if (!String(url).endsWith("/v1/auto-resume")) return json({ error: { code: "not_found", message: "?" } }, 404);
    if (init?.method === "PUT") st.ligado = JSON.parse(String(init.body)).ligado;
    return json(st);
  });
  vi.stubGlobal("fetch", f);
  return { f, st };
}

function Cabecalho() {
  const r = useRetomadaAuto(cfg);
  return <RetomadaToggle vista={r} onAlternar={(l) => void r.alternar(l)} />;
}

afterEach(() => vi.unstubAllGlobals());

describe("RetomadaToggle", () => {
  it("mostra ligada (padrão) e desliga com um clique, gravando no daemon", async () => {
    const { f, st } = daemon(true);
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Retomada automática: ligada" });
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "true"));
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "false"));
    expect(st.ligado).toBe(false);
    expect(f.mock.calls.filter((c) => c[1]?.method === "PUT")).toHaveLength(1);
  });

  it("daemon antigo (404): chave indisponível e desabilitada, sem erro para o dono", async () => {
    daemon(true, 404);
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Retomada automática: indisponível" });
    expect(chave).toBeDisabled();
  });
});
