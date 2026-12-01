import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useOrquestracaoAuto } from "@/hooks/useOrquestracaoAuto";
import { OrquestracaoAutoMenu } from "./OrquestracaoAutoMenu";
import { json } from "@/test/costFixtures";

const cfg = { addr: "http://127.0.0.1:7420", token: "tok" };

function daemon(modo: string, status = 200) {
  const st = { modo };
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (status !== 200) return json({ error: { code: "not_found", message: "?" } }, status);
    if (!String(url).endsWith("/v1/auto-orchestration")) return json({ error: { code: "not_found", message: "?" } }, 404);
    if (init?.method === "PUT") st.modo = JSON.parse(String(init.body)).modo;
    return json(st);
  });
  vi.stubGlobal("fetch", f);
  return { f, st };
}

function Cabecalho() {
  const r = useOrquestracaoAuto(cfg);
  return <OrquestracaoAutoMenu vista={r.vista} onEscolher={(m) => void r.definir(m)} />;
}

afterEach(() => vi.unstubAllGlobals());

describe("OrquestracaoAutoMenu", () => {
  it("mostra o modo atual, abre os 3 modos com o aviso de sessões novas e grava a escolha", async () => {
    const { f, st } = daemon("ligada");
    render(<Cabecalho />);
    await waitFor(() => expect(screen.getByTestId("pref-estado-orquestracao")).toHaveTextContent("Ligada"));
    expect(screen.getByText(/daqui em diante/)).toBeInTheDocument();
    const radios = screen.getAllByRole("radio");
    expect(radios.map((r) => r.textContent?.split(/(?<=[a-z])(?=A)/)[0])).toHaveLength(3);
    expect(screen.getByRole("radio", { name: /Ligada/ })).toHaveAttribute("aria-checked", "true");
    await userEvent.click(screen.getByRole("radio", { name: /Perguntar antes/ }));
    await waitFor(() => expect(screen.getByRole("radio", { name: /Perguntar antes/ })).toHaveAttribute("aria-checked", "true"));
    expect(st.modo).toBe("perguntar");
    expect(f.mock.calls.filter((c) => c[1]?.method === "PUT")).toHaveLength(1);
    expect(screen.getByTestId("pref-estado-orquestracao")).toHaveTextContent("Perguntar antes");
  });

  it("daemon antigo (404): opções indisponíveis e desabilitadas, com a explicação em texto", async () => {
    daemon("ligada", 404);
    render(<Cabecalho />);
    await waitFor(() => expect(screen.getByTestId("pref-estado-orquestracao")).toHaveTextContent("Indisponível"));
    for (const r of screen.getAllByRole("radio")) expect(r).toBeDisabled();
    expect(screen.getByRole("alert")).toHaveTextContent(/reinicie o podiumd/);
  });

  it("falha ao gravar mostra o erro e mantém o modo anterior", async () => {
    const f = vi.fn(async (_u: string, init?: RequestInit) =>
      init?.method === "PUT" ? json({ error: { code: "internal", message: "disco cheio" } }, 500) : json({ modo: "ligada" }),
    );
    vi.stubGlobal("fetch", f);
    render(<Cabecalho />);
    await waitFor(() => expect(screen.getByTestId("pref-estado-orquestracao")).toHaveTextContent("Ligada"));
    await userEvent.click(screen.getByRole("radio", { name: /Desligada/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Não gravei/);
    expect(screen.getByRole("radio", { name: /Ligada/ })).toHaveAttribute("aria-checked", "true");
  });

  it("falha ao LER o ajuste diz que não conseguiu ler (não 'não gravei')", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ error: { code: "internal", message: "banco ocupado" } }, 500)));
    render(<Cabecalho />);
    const alerta = await screen.findByRole("alert");
    expect(alerta).toHaveTextContent(/Não consegui ler o ajuste/);
    expect(alerta).not.toHaveTextContent(/Não gravei/);
  });
});
