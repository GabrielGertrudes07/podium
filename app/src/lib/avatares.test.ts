import { describe, expect, it } from "vitest";
import { aparencia, AVATARES, CORES } from "./avatares";

describe("galeria de avatares", () => {
  it("tem pelo menos 12 figuras, ids aceitos pelo daemon ([a-z0-9-], até 32) e sem repetição", () => {
    expect(AVATARES.length).toBeGreaterThanOrEqual(12);
    const ids = AVATARES.map((a) => a.id);
    expect(new Set(ids).size).toBe(ids.length);
    for (const id of ids) expect(id).toMatch(/^[a-z0-9-]{1,32}$/);
    for (const c of CORES) expect(c.id).toMatch(/^[a-z0-9-]{1,32}$/);
    for (const a of AVATARES) expect(a.tracos.length).toBeGreaterThan(0);
  });

  it("sem avatar nem cor, o fallback é estável: o mesmo id dá sempre a mesma cara (valor fixado à mão)", () => {
    expect(aparencia({ id: "f1" })).toEqual(aparencia({ id: "f1" }));
    expect(aparencia({ id: "01HZX3K9" }).avatar.id).toBe(aparencia({ id: "01HZX3K9", avatar: "" }).avatar.id);
    // FNV-1a de 32 bits de "f1" = 0x14226d78 (conferido em Python): 0x14226d78 % 15 figuras = planta; (0x14226d78 / 15) % 6 cores = done.
    // Fixar evita que uma troca de hash mude a cara de todo mundo sem querer.
    const a = aparencia({ id: "f1" });
    expect([a.avatar.id, a.cor.id]).toEqual(["planta", "done"]);
  });

  it("ids diferentes espalham pelas figuras e pelas cores", () => {
    const vistos = new Set<string>();
    const cores = new Set<string>();
    for (let i = 0; i < 60; i++) {
      const a = aparencia({ id: `func-${i}` });
      vistos.add(a.avatar.id);
      cores.add(a.cor.id);
    }
    expect(vistos.size).toBeGreaterThanOrEqual(8);
    expect(cores.size).toBeGreaterThanOrEqual(4);
  });

  it("o escolhido vale; avatar ou cor desconhecidos (daemon mais novo) caem no automático em vez de quebrar", () => {
    const a = aparencia({ id: "f1", avatar: "robo", cor: "err" });
    expect([a.avatar.id, a.cor.id]).toEqual(["robo", "err"]);
    const auto = aparencia({ id: "f1" });
    const x = aparencia({ id: "f1", avatar: "nao-existe", cor: "magenta" });
    expect([x.avatar.id, x.cor.id]).toEqual([auto.avatar.id, auto.cor.id]);
    expect(aparencia({ id: "f1", avatar: "robo" }).cor.id).toBe(auto.cor.id); // escolher só a figura não muda a cor automática
  });
});
