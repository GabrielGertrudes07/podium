import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import type { Account } from "@contrato/types";
import { conta, sess } from "@/test/fixtures";
import { limparContas } from "@/lib/accountsCache";
import { PREFIXO_LOGIN } from "@/lib/loginConta";
import { useLoginConcluido } from "./useLoginConcluido";

const cfg = { addr: "http://127.0.0.1:7420", token: "t" };

beforeEach(() => {
  limparContas();
  vi.useFakeTimers();
});
afterEach(() => vi.useRealTimers());

/** A lista de contas vai mudando conforme o teste: `estado.login` é o que o daemon diria agora. */
function montar(sessoes: ReturnType<typeof sess>[], loginInicial: Account["login"]) {
  const estado = { login: loginInicial };
  const encerrar = vi.fn(async () => undefined);
  const concluido = vi.fn();
  const fetcher = vi.fn(async () => [conta({ id: "nova", name: "Nova", login: estado.login })]);
  renderHook(() => useLoginConcluido({ cfg, sessoes, encerrar, aoConcluir: concluido, intervaloMs: 1000, fetcher }));
  return { estado, encerrar, concluido, fetcher };
}

const login = (p = {}) => sess({ title: `${PREFIXO_LOGIN}Nova`, account: "nova", status: "parada", ...p });

describe("login concluído encerra a sessão de login (plano 64)", () => {
  it("conta sem login que passa a ter login: encerra a sessão de login e avisa o dono", async () => {
    const s = login();
    const m = montar([s], "logged_out");
    await act(async () => void (await vi.advanceTimersByTimeAsync(1000))); // 1ª leitura: ainda sem login
    expect(m.encerrar).not.toHaveBeenCalled();
    m.estado.login = "logged_in";
    await act(async () => void (await vi.advanceTimersByTimeAsync(1000)));
    expect(m.encerrar).toHaveBeenCalledWith(s.id);
    expect(m.concluido).toHaveBeenCalledWith("Nova");
  });

  it("encerra uma vez só, mesmo com várias leituras depois", async () => {
    const m = montar([login()], "logged_out");
    await act(async () => void (await vi.advanceTimersByTimeAsync(1000)));
    m.estado.login = "logged_in";
    await act(async () => void (await vi.advanceTimersByTimeAsync(5000)));
    expect(m.encerrar).toHaveBeenCalledTimes(1);
  });

  it("conta que já tinha login quando a sessão apareceu (refazer login): não encerra por conta própria", async () => {
    const m = montar([login()], "logged_in");
    await act(async () => void (await vi.advanceTimersByTimeAsync(5000)));
    expect(m.encerrar).not.toHaveBeenCalled();
  });

  it("sem sessão de login viva: nem consulta as contas", async () => {
    const m = montar([sess({ title: "Refatorar", account: "nova" }), login({ status: "encerrada" })], "logged_out");
    await act(async () => void (await vi.advanceTimersByTimeAsync(5000)));
    expect(m.fetcher).not.toHaveBeenCalled();
  });
});
