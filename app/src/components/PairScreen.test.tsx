import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { CODIGO_FORMA, NaoPareado, PairScreen, codigoDoLink } from "./PairScreen";

const CODIGO = "0123456789abcdef0123456789abcdef";
const ORIGEM = "https://mac.tail1234.ts.net";

function abre(hash: string) {
  history.replaceState(null, "", "/pair" + hash);
}
const resp = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

beforeEach(() => vi.stubGlobal("fetch", vi.fn()));
afterEach(() => {
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

describe("codigoDoLink", () => {
  it("tira o # e normaliza", () => {
    expect(codigoDoLink("#ABCDEF ")).toBe("abcdef");
    expect(CODIGO_FORMA.test(CODIGO)).toBe(true);
    expect(CODIGO_FORMA.test(CODIGO + "0")).toBe(false);
  });
});

describe("PairScreen", () => {
  it("limpa o código da barra de endereço ao carregar e só gasta o código no toque", async () => {
    abre("#" + CODIGO);
    const f = vi.mocked(fetch);
    render(<PairScreen origem={ORIGEM} onPareado={vi.fn()} />);
    expect(location.hash).toBe("");
    expect(location.href).not.toContain(CODIGO);
    expect(f).not.toHaveBeenCalled(); // abrir/prévia do link não gasta o código
  });

  it("sucesso: manda o código no corpo, grava o token só no armazenamento e entrega a config", async () => {
    abre("#" + CODIGO);
    vi.mocked(fetch).mockResolvedValueOnce(resp(200, { token: "tok-novo", device: { id: "d" } }));
    const onPareado = vi.fn();
    render(<PairScreen origem={ORIGEM} onPareado={onPareado} />);
    await userEvent.click(screen.getByRole("button", { name: "Parear este dispositivo" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Dispositivo pareado");
    const [url, init] = vi.mocked(fetch).mock.calls[0];
    expect(String(url)).toBe(ORIGEM + "/v1/pair");
    expect(String(url)).not.toContain(CODIGO);
    expect(JSON.parse(String((init as RequestInit).body))).toEqual({ code: CODIGO });
    expect(JSON.parse(localStorage.getItem("podium.config")!)).toEqual({ addr: ORIGEM, token: "tok-novo" });
    expect(document.body.textContent).not.toContain("tok-novo");
    await userEvent.click(screen.getByRole("button", { name: "Abrir o Podium" }));
    expect(onPareado).toHaveBeenCalledWith({ addr: ORIGEM, token: "tok-novo" });
  });

  it.each([
    [410, "Este código já foi usado ou venceu"],
    [429, "Tentativas demais"],
    [421, "não está liberado"],
  ])("erro %i vira mensagem acionável e não grava config", async (status, texto) => {
    abre("#" + CODIGO);
    vi.mocked(fetch).mockResolvedValueOnce(resp(status, { error: { code: "x", message: "m" } }));
    render(<PairScreen origem={ORIGEM} onPareado={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Parear este dispositivo" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(texto);
    expect(localStorage.getItem("podium.config")).toBeNull();
    expect(screen.getByRole("button", { name: "Parear este dispositivo" })).toBeEnabled(); // pode tentar de novo
  });

  it("rede caída: manda conferir o Tailscale", async () => {
    abre("#" + CODIGO);
    vi.mocked(fetch).mockRejectedValueOnce(new TypeError("fail"));
    render(<PairScreen origem={ORIGEM} onPareado={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Parear este dispositivo" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Tailscale");
  });

  it("link sem código ou com código inválido: pede o código e mantém o botão desligado", async () => {
    abre("#curto");
    render(<PairScreen origem={ORIGEM} onPareado={vi.fn()} />);
    expect(screen.getByText(/link está incompleto/)).toBeInTheDocument();
    const botao = screen.getByRole("button", { name: "Parear este dispositivo" });
    expect(botao).toBeDisabled();
    await userEvent.type(screen.getByLabelText("Código de pareamento"), CODIGO.toUpperCase());
    await waitFor(() => expect(screen.getByRole("button", { name: "Parear este dispositivo" })).toBeEnabled());
  });
});

describe("NaoPareado", () => {
  it("diz o caminho certo, sem pedir token", () => {
    render(<NaoPareado />);
    expect(screen.getByText(/ainda não está pareado/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});
