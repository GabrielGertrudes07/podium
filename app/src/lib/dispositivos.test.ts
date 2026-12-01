import { describe, expect, it } from "vitest";
import type { Device } from "@contrato/types";
import { estadoDoDispositivo, formataContagem, linkSoLocal, ordenaDispositivos, quando, segundosRestantes } from "./dispositivos";

const d = (p: Partial<Device>): Device => ({ id: "a", name: "Celular", created_at: "2026-11-29T12:00:00Z", paired_at: null, last_seen_at: null, revoked_at: null, ...p });

describe("dispositivos: regras puras", () => {
  it("estado: revogado vence pareado; sem paired_at aguarda", () => {
    expect(estadoDoDispositivo(d({}))).toBe("aguardando");
    expect(estadoDoDispositivo(d({ paired_at: "2026-11-29T12:01:00Z" }))).toBe("pareado");
    expect(estadoDoDispositivo(d({ paired_at: "2026-11-29T12:01:00Z", revoked_at: "2026-11-29T13:00:00Z" }))).toBe("revogado");
  });

  it("contagem: 272 s vira 4:32; nunca negativa; data inválida vale 0", () => {
    expect(formataContagem(272)).toBe("4:32");
    expect(formataContagem(5)).toBe("0:05");
    expect(formataContagem(-3)).toBe("0:00");
    const agora = Date.parse("2026-11-29T12:00:00Z");
    expect(segundosRestantes("2026-11-29T12:04:32Z", agora)).toBe(272);
    expect(segundosRestantes("2026-11-29T11:00:00Z", agora)).toBe(0);
    expect(segundosRestantes("lixo", agora)).toBe(0);
  });

  it("horário em America/Sao_Paulo (UTC-3), traço quando não há", () => {
    expect(quando("2026-11-29T17:05:00Z")).toContain("14:05");
    expect(quando(null)).toBe("—");
    expect(quando("lixo")).toBe("—");
  });

  it("link de loopback avisa que não abre no celular; endereço do Tailscale não", () => {
    expect(linkSoLocal("http://127.0.0.1:7420/pair#abc")).toBe(true);
    expect(linkSoLocal("http://localhost:7420/pair#abc")).toBe(true);
    expect(linkSoLocal("https://mac.tail1234.ts.net/pair#abc")).toBe(false);
    expect(linkSoLocal("não é url")).toBe(true);
  });

  it("ordem: ativos antes dos revogados, mais novo primeiro", () => {
    const r = ordenaDispositivos([
      d({ id: "velho", created_at: "2026-11-01T00:00:00Z" }),
      d({ id: "rev", created_at: "2026-11-28T00:00:00Z", revoked_at: "2026-11-29T00:00:00Z" }),
      d({ id: "novo", created_at: "2026-11-20T00:00:00Z" }),
    ]);
    expect(r.map((x) => x.id)).toEqual(["novo", "velho", "rev"]);
  });
});
