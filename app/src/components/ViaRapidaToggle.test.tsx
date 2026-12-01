import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useViaRapidaAuto } from "@/hooks/useViaRapidaAuto";
import { ViaRapidaToggle } from "./ViaRapidaToggle";
import { json } from "@/test/costFixtures";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

/** Daemon falso de /v1/automations; `inicial` = o valor de via_rapida que ele devolve (undefined = daemon antigo, sem o tipo). */
function daemon(inicial: string | undefined, falhaPut = false) {
  const st: Record<string, string> = { mergear_lote: "perguntar" };
  if (inicial !== undefined) st.via_rapida = inicial;
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (!String(url).endsWith("/v1/automations")) return json({ error: { code: "not_found", message: "?" } }, 404);
    if (init?.method === "PUT") {
      if (falhaPut) return json({ error: { code: "internal", message: "disco cheio" } }, 500);
      Object.assign(st, JSON.parse(String(init.body)).preferencias);
    }
    return json({ preferencias: st });
  });
  vi.stubGlobal("fetch", f);
  return { f, st };
}

function Cabecalho() {
  const r = useViaRapidaAuto(cfg);
  return <ViaRapidaToggle vista={r.vista} onAlternar={(l) => void r.alternar(l)} />;
}

afterEach(() => vi.unstubAllGlobals());

describe("ViaRapidaToggle (plano 78)", () => {
  it("padrão ligada: mostra Ligada e desliga com um clique gravando nunca no daemon", async () => {
    const { f, st } = daemon("sempre");
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Via rápida para mudança pequena de app: ligada" });
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "true"));
    expect(screen.getByTestId("pref-estado-via-rapida")).toHaveTextContent("Ligada");
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "false"));
    expect(st.via_rapida).toBe("nunca");
    expect(screen.getByTestId("pref-estado-via-rapida")).toHaveTextContent("Desligada");
    expect(f.mock.calls.filter((c) => c[1]?.method === "PUT")).toHaveLength(1);
    // ligar de novo grava sempre (nunca perguntar: a via rápida só liga ou desliga)
    await userEvent.click(chave);
    await waitFor(() => expect(chave).toHaveAttribute("aria-checked", "true"));
    expect(st.via_rapida).toBe("sempre");
  });

  it("valor perguntar (o motor sem registro antigo) conta como ligada: só nunca desliga", async () => {
    daemon("perguntar");
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Via rápida para mudança pequena de app: ligada" });
    expect(chave).toHaveAttribute("aria-checked", "true");
  });

  it("daemon sem o tipo: chave indisponível e desabilitada", async () => {
    daemon(undefined);
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: "Via rápida para mudança pequena de app: indisponível" });
    expect(chave).toBeDisabled();
    expect(screen.getByRole("alert")).toHaveTextContent("reinstale e reinicie o podiumd");
  });

  it("erro ao gravar: avisa com o motivo e mantém o estado anterior", async () => {
    daemon("sempre", true);
    render(<Cabecalho />);
    const chave = await screen.findByRole("switch", { name: /ligada/ });
    await userEvent.click(chave);
    expect(await screen.findByRole("alert")).toHaveTextContent("Não gravei");
    expect(screen.getByTestId("pref-estado-via-rapida")).toHaveTextContent("Ligada");
  });
});
