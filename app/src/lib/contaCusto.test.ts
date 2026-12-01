import { beforeEach, describe, expect, it } from "vitest";
import { row } from "@/test/costFixtures";
import { corDaConta, nomeDaConta, opcoesDeConta, ordemDeContas, readConta, saveConta, SEM_CONTA } from "./contaCusto";

const contas = [
  { id: "principal", name: "Principal" },
  { id: "trabalho", name: "Trabalho" },
];

describe("contaCusto", () => {
  beforeEach(() => localStorage.clear());

  it("nome: cadastrado, 'Sem conta' e id de conta removida", () => {
    expect(nomeDaConta("trabalho", contas)).toBe("Trabalho");
    expect(nomeDaConta(SEM_CONTA, contas)).toBe("Sem conta");
    expect(nomeDaConta("", contas)).toBe("Sem conta");
    expect(nomeDaConta(null, contas)).toBe("Sem conta");
    expect(nomeDaConta("antiga", contas)).toBe("antiga");
  });

  it("cores: cada conta a sua, sem conta cinza, e repete mais suave depois de 5", () => {
    const ordem = ["a", SEM_CONTA, "b", "c", "d", "e", "f"];
    expect(corDaConta("a", ordem)).toBe("hsl(var(--primary) / 1)");
    expect(corDaConta("b", ordem)).toBe("hsl(var(--run) / 1)"); // "sem conta" não ocupa lugar na ordem das cores
    expect(corDaConta(SEM_CONTA, ordem)).toBe("hsl(var(--idle))");
    expect(corDaConta("f", ordem)).toBe("hsl(var(--primary) / 0.55)");
  });

  it("opções: Todas, cadastradas e o que só aparece no uso (sem conta, conta removida), sem repetir", () => {
    const uso = [row({ key: "principal" }), row({ key: SEM_CONTA }), row({ key: "antiga" })];
    expect(opcoesDeConta(contas, uso)).toEqual([
      { id: "", nome: "Todas" },
      { id: "principal", nome: "Principal" },
      { id: "trabalho", nome: "Trabalho" },
      { id: SEM_CONTA, nome: "Sem conta" },
      { id: "antiga", nome: "antiga" },
    ]);
    expect(opcoesDeConta([], undefined)).toEqual([{ id: "", nome: "Todas" }]);
  });

  it("ordem das cores é a ordem da API", () => {
    expect(ordemDeContas({ by_account: [row({ key: "b" }), row({ key: "a" })] })).toEqual(["b", "a"]);
    expect(ordemDeContas(undefined)).toEqual([]);
  });

  it("lembra a conta escolhida; sem armazenamento não quebra", () => {
    expect(readConta()).toBe("");
    saveConta("trabalho");
    expect(readConta()).toBe("trabalho");
    const quebrado = {
      getItem() {
        throw new Error("sem storage");
      },
      setItem() {
        throw new Error("sem storage");
      },
    };
    expect(readConta(quebrado)).toBe("");
    expect(() => saveConta("x", quebrado)).not.toThrow();
  });
});
