import { afterEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { useSetup } from "./useSetup";

const cfg = { addr: "http://127.0.0.1:7420", token: "t" };
const resp = (estado: string) => new Response(JSON.stringify({ items: [{ id: "pasta", titulo: "p", estado, essencial: false, mensagem: "m" }], essencial_ok: true }), { status: 200 });
afterEach(() => vi.unstubAllGlobals());

describe("useSetup", () => {
  it("teste pedido por botão durante uma leitura em voo não se perde: roda logo depois", async () => {
    let solta: (r: Response) => void = () => undefined;
    const urls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string) => {
        urls.push(String(url));
        return urls.length === 1 ? new Promise<Response>((ok) => (solta = ok)) : Promise.resolve(resp("negado"));
      }),
    );
    const { result } = renderHook(() => useSetup(cfg, false));
    await waitFor(() => expect(urls).toHaveLength(1)); // a leitura automática está em voo
    await act(async () => {
      void result.current.reler({ pasta: "~/Documents" });
    });
    expect(urls).toHaveLength(1); // ainda não foi: enfileirada
    await act(async () => solta(resp("desconhecido")));
    await waitFor(() => expect(urls).toHaveLength(2));
    expect(urls[1]).toContain("pasta=");
    await waitFor(() => expect(result.current.relatorio?.items[0].estado).toBe("negado"));
  });
});
