import { useCallback, useEffect, useRef, useState } from "react";
import type { SetupReport } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { mesclarRelatorio } from "@/lib/setup";

/** Com a tela aberta, o diagnóstico é relido a cada 10 s (a pessoa instala, loga e o item vira ok sozinho). */
export const SETUP_POLL_MS = 10_000;

export type SetupFase = "carregando" | "ok" | "indisponivel" | "fora_do_ar";

/**
 * Diagnóstico do ambiente (GET /v1/setup, plano 56). Lê ao montar; com `ativo` relê por intervalo e ao voltar o foco para a janela
 * (a pessoa saiu para instalar algo). 404/501 = daemon anterior ao diagnóstico: "indisponivel", nunca bloqueia o app.
 * O teste do Keychain só roda quando pedido (`verificarKeychain`): o macOS pode abrir uma janela de permissão.
 */
export function useSetup(cfg: DaemonConfig, ativo: boolean) {
  const [relatorio, setRelatorio] = useState<SetupReport | null>(null);
  const [fase, setFase] = useState<SetupFase>("carregando");
  const [mensagem, setMensagem] = useState("");
  const [lendo, setLendo] = useState(false);
  const alive = useRef(true);
  const emVoo = useRef(false);
  const ultimo = useRef<SetupReport | null>(null);
  // Teste pedido por botão enquanto outra leitura está em voo: não se descarta, roda logo depois.
  const fila = useRef<{ keychain?: boolean; pasta?: string } | null>(null);

  const ler = useCallback(
    async (opts: { keychain?: boolean; pasta?: string } = {}) => {
      if (emVoo.current) {
        fila.current = { ...fila.current, ...opts }; // pedido durante uma leitura em voo (ex.: conta recém-adicionada) roda logo depois
        return;
      }
      emVoo.current = true;
      setLendo(true);
      try {
        const r = await new Api(cfg).getSetup(opts);
        if (!alive.current) return;
        // Resposta que não é um diagnóstico (proxy, daemon de outra versão): não bloqueia o app por causa dela.
        if (!r || typeof r.essencial_ok !== "boolean" || !Array.isArray(r.items)) {
          setFase("indisponivel");
          return;
        }
        const m = opts.keychain ? r : mesclarRelatorio(r, ultimo.current);
        ultimo.current = m;
        setRelatorio(m);
        setFase("ok");
        setMensagem("");
      } catch (e) {
        if (!alive.current) return;
        if (e instanceof ApiError && (e.status === 404 || e.status === 501)) {
          setFase("indisponivel");
          setMensagem("");
        } else if (e instanceof ApiError && e.status === 401) {
          setMensagem(e.message);
        } else {
          setFase((f) => (f === "ok" ? f : "fora_do_ar")); // com leitura anterior, uma falha de rede não apaga a tela
          setMensagem((e as Error).message || "Não consegui falar com o daemon.");
        }
      } finally {
        emVoo.current = false;
        if (alive.current) setLendo(false);
        const prox = fila.current;
        fila.current = null;
        if (prox && alive.current) void ler(prox);
      }
    },
    [cfg],
  );

  useEffect(() => {
    alive.current = true;
    void ler();
    return () => {
      alive.current = false;
    };
  }, [ler]);

  const bloqueado = relatorio !== null && !relatorio.essencial_ok; // sem o essencial a tela se reconfere sozinha
  useEffect(() => {
    if (!ativo && !bloqueado) return;
    const t = setInterval(() => void ler(), SETUP_POLL_MS);
    const foco = () => void ler();
    window.addEventListener("focus", foco);
    return () => {
      clearInterval(t);
      window.removeEventListener("focus", foco);
    };
  }, [ativo, bloqueado, ler]);

  return { relatorio, fase, mensagem, lendo, reler: ler };
}
