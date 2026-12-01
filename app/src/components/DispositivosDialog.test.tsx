import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Device, DevicePairing } from "@contrato/types";
import { DispositivosDialog } from "./DispositivosDialog";

const dev = (p: Partial<Device> = {}): Device => ({ id: "d1", name: "Pixel", created_at: "2026-11-29T15:00:00Z", paired_at: null, last_seen_at: null, revoked_at: null, ...p });
const pareamento = (url = "https://mac.tail1234.ts.net/pair#" + "a".repeat(32)): DevicePairing => ({ device: dev({ id: "novo", name: "Celular" }), pair_url: url, pair_code: "a".repeat(32), expires_at: "2026-11-29T15:05:00Z" });
const agora = () => Date.parse("2026-11-29T15:00:00Z");

function monta(over: Partial<Record<"listDevices" | "createDevice" | "revokeDevice", unknown>> = {}) {
  const api = {
    listDevices: vi.fn(async () => [] as Device[]),
    createDevice: vi.fn(async (_n: string) => pareamento()),
    revokeDevice: vi.fn(async (_id: string) => {}),
    ...over,
  };
  render(<DispositivosDialog api={api as never} onClose={vi.fn()} agora={agora} />);
  return api;
}

beforeEach(() => vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText: vi.fn(async () => {}) } })));
afterEach(() => vi.unstubAllGlobals());

describe("DispositivosDialog", () => {
  it("estado vazio e erro da lista com tentar de novo", async () => {
    const listDevices = vi.fn().mockRejectedValueOnce(new Error("daemon fora")).mockResolvedValueOnce([]);
    monta({ listDevices });
    expect(await screen.findByRole("alert")).toHaveTextContent("daemon fora");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByTestId("dispositivos-vazio")).toBeInTheDocument();
  });

  it("cria com o nome digitado e mostra QR, link e a contagem de 5:00", async () => {
    const api = monta();
    const nome = screen.getByLabelText("Nome do aparelho");
    await userEvent.clear(nome);
    await userEvent.type(nome, "Moto G");
    await userEvent.click(screen.getByRole("button", { name: "Gerar QR e link" }));
    expect(api.createDevice).toHaveBeenCalledWith("Moto G");
    const painel = await screen.findByTestId("pareamento");
    expect(within(painel).getByRole("img", { name: /QR de pareamento/ })).toBeInTheDocument();
    expect(within(painel).getByLabelText("Link de pareamento")).toHaveValue("https://mac.tail1234.ts.net/pair#" + "a".repeat(32));
    expect(within(painel).getByTestId("contagem")).toHaveTextContent("Vale mais 5:00");
    expect(screen.queryByText(/não abre no celular/)).toBeNull();
  });

  it("link de loopback avisa que não abre no celular", async () => {
    monta({ createDevice: vi.fn(async () => pareamento("http://127.0.0.1:7420/pair#" + "b".repeat(32))) });
    await userEvent.click(screen.getByRole("button", { name: "Gerar QR e link" }));
    expect(await screen.findByText(/não abre no celular/)).toBeInTheDocument();
  });

  it("não cria com nome em branco", async () => {
    const api = monta();
    await userEvent.clear(screen.getByLabelText("Nome do aparelho"));
    expect(screen.getByRole("button", { name: "Gerar QR e link" })).toBeDisabled();
    expect(api.createDevice).not.toHaveBeenCalled();
  });

  it("falha ao criar aparece como alerta e não deixa QR", async () => {
    monta({ createDevice: vi.fn(async () => { throw new Error("sem token mestre"); }) });
    await userEvent.click(screen.getByRole("button", { name: "Gerar QR e link" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("sem token mestre");
    expect(screen.queryByTestId("pareamento")).toBeNull();
  });

  it("código vencido some o QR e pede outro", async () => {
    const vencido = vi.fn(async () => ({ ...pareamento(), expires_at: "2026-11-29T14:59:00Z" }));
    monta({ createDevice: vencido });
    await userEvent.click(screen.getByRole("button", { name: "Gerar QR e link" }));
    expect(await screen.findByText(/código venceu/)).toBeInTheDocument();
    expect(screen.queryByRole("img", { name: /QR/ })).toBeNull();
  });

  it("mostra Pareado quando a lista (poll) traz o paired_at do dispositivo novo", async () => {
    const listDevices = vi.fn().mockResolvedValueOnce([]).mockResolvedValue([dev({ id: "novo", name: "Celular", paired_at: "2026-11-29T15:01:00Z", last_seen_at: "2026-11-29T15:01:00Z" })]);
    monta({ listDevices });
    await userEvent.click(screen.getByRole("button", { name: "Gerar QR e link" }));
    expect(await screen.findByRole("status", {}, { timeout: 2000 })).toHaveTextContent("“Celular” pareado");
  });

  it("revogar pede confirmação (2 passos), chama a API e a lista se atualiza", async () => {
    const listDevices = vi
      .fn()
      .mockResolvedValueOnce([dev({ paired_at: "2026-11-29T15:01:00Z" })])
      .mockResolvedValue([dev({ paired_at: "2026-11-29T15:01:00Z", revoked_at: "2026-11-29T16:00:00Z" })]);
    const api = monta({ listDevices });
    await userEvent.click(await screen.findByRole("button", { name: "Revogar Pixel" }));
    expect(api.revokeDevice).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(screen.getByRole("button", { name: "Revogar Pixel" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Revogar Pixel" }));
    await userEvent.click(screen.getByRole("button", { name: "Sim, revogar" }));
    expect(api.revokeDevice).toHaveBeenCalledWith("d1");
    const item = await screen.findByLabelText("Pixel: Revogado");
    expect(within(item).queryByRole("button", { name: /Revogar/ })).toBeNull();
  });

  it("falha ao revogar mantém o aparelho e mostra o erro", async () => {
    const api = monta({ listDevices: vi.fn(async () => [dev({ paired_at: "2026-11-29T15:01:00Z" })]), revokeDevice: vi.fn(async () => { throw new Error("falhou"); }) });
    await userEvent.click(await screen.findByRole("button", { name: "Revogar Pixel" }));
    await userEvent.click(screen.getByRole("button", { name: "Sim, revogar" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("falhou");
    expect(api.revokeDevice).toHaveBeenCalledTimes(1);
    expect(screen.getByLabelText("Pixel: Pareado")).toBeInTheDocument();
  });

  it("o nome do aparelho é texto: HTML digitado não vira elemento", async () => {
    monta({ listDevices: vi.fn(async () => [dev({ name: "<img src=x onerror=alert(1)>" })]) });
    expect(await screen.findByText("<img src=x onerror=alert(1)>")).toBeInTheDocument();
    expect(document.querySelector("img")).toBeNull();
  });
});
