import { afterEach, describe, expect, it } from "vitest";
import { ehAcessoRemoto, ehElectron } from "./ambiente";

afterEach(() => {
  delete (window as { podium?: unknown }).podium;
});

describe("ambiente", () => {
  it("Electron = window.podium do preload", () => {
    expect(ehElectron()).toBe(false);
    (window as { podium?: unknown }).podium = {};
    expect(ehElectron()).toBe(true);
  });

  it("acesso remoto = host que não é loopback", () => {
    expect(ehAcessoRemoto("127.0.0.1")).toBe(false);
    expect(ehAcessoRemoto("localhost")).toBe(false);
    expect(ehAcessoRemoto("[::1]")).toBe(false);
    expect(ehAcessoRemoto("mac.tail1234.ts.net")).toBe(true);
    expect(ehAcessoRemoto("")).toBe(false);
  });
});
