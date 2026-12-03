import { useCallback, useEffect, useRef, useState } from "react";
import type { AwakeDisplay } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { useIntervaloVisivel } from "./useIntervaloVisivel";

/** De quanto em quanto tempo o app relê o estado real (o daemon religa o caffeinate sozinho; o app só reflete). */
export const TELA_POLL_MS = 15_000;

export type TelaFase = "carregando" | "desligada" | "ligando" | "desligando" | "ligada" | "erro" | "indisponivel";

export interface TelaVista {
  fase: TelaFase;
  /** Mensagem para o dono quando fase = "erro" (e dica nos demais casos quando houver). */
  erro: string;
  /** O desejo do dono (a chave marcada): o que o daemon guardou, ou o que o dono acabou de pedir. Não é o estado do processo. */
  ligado: boolean;
}

/** Junta o que o daemon disse, o pedido em andamento e a falha da última chamada numa fase só (função pura, testável). */
export function faseDaTela(estado: AwakeDisplay | null, pendente: "ligando" | "desligando" | null, falha: string, indisponivel: boolean): TelaVista {
  // Plano 73: o desejo vem do daemon, nunca do "erro". Antes, um PUT que falhava ao LIGAR deixava a chave marcada e o clique
  // seguinte mandava DESLIGAR (um pedido que não fazia nada), então o dono nunca conseguia tentar de novo.
  const ligado = estado?.ligado ?? false;
  if (pendente) return { fase: pendente, erro: "", ligado: pendente === "ligando" };
  if (indisponivel) return { fase: "indisponivel", erro: "", ligado: false };
  if (falha) return { fase: "erro", erro: falha, ligado };
  if (!estado) return { fase: "carregando", erro: "", ligado: false };
  if (estado.ligado && !estado.rodando) return { fase: "erro", erro: estado.erro || "O caffeinate não está rodando.", ligado: true };
  return { fase: estado.ligado ? "ligada" : "desligada", erro: "", ligado: estado.ligado };
}

/** Chave "Tela acesa" (plano 32): lê o estado ao abrir e a cada 15 s; `alternar` grava o desejo no daemon. */
export function useTelaAcesa(cfg: DaemonConfig) {
  const [estado, setEstado] = useState<AwakeDisplay | null>(null);
  const [pendente, setPendente] = useState<"ligando" | "desligando" | null>(null);
  const [falha, setFalha] = useState("");
  const [indisponivel, setIndisponivel] = useState(false);
  const alive = useRef(true);
  const emVoo = useRef(false);

  const tratar = useCallback((e: unknown) => {
    // Daemon antigo (ainda não reiniciado): a rota não existe. Não é erro do dono: a chave só fica indisponível.
    if (e instanceof ApiError && (e.status === 404 || e.status === 501)) {
      setIndisponivel(true);
      return;
    }
    // Sem resposta (code "network": daemon fora do ar, ou daemon de antes do PR 47, que barra o PUT no CORS) a mensagem sozinha não diz
    // o que fazer. Erro da API com resposta já traz a mensagem do daemon.
    const msg = (e as Error).message || "Não consegui falar com o daemon.";
    setFalha(!(e instanceof ApiError) || e.code === "network" ? `${msg.replace(/\.$/, "")}. Se ele é de uma versão anterior à do app, reinicie o podiumd quando não houver sessão viva.` : msg);
  }, []);

  const ler = useCallback(async () => {
    if (emVoo.current) return; // não atropela um pedido do dono com a releitura periódica
    try {
      const e = await new Api(cfg).getTelaAcesa();
      if (!alive.current || emVoo.current) return;
      setEstado(e);
      setFalha("");
      setIndisponivel(false);
    } catch (e) {
      if (alive.current && !emVoo.current) tratar(e);
    }
  }, [cfg, tratar]);

  useEffect(() => {
    alive.current = true;
    void ler();
    return () => {
      alive.current = false;
    };
  }, [ler]);
  useIntervaloVisivel(() => void ler(), TELA_POLL_MS);

  const alternar = useCallback(
    async (ligar: boolean) => {
      if (emVoo.current) return;
      emVoo.current = true;
      setPendente(ligar ? "ligando" : "desligando");
      try {
        const e = await new Api(cfg).setTelaAcesa(ligar);
        if (!alive.current) return;
        setEstado(e);
        setFalha("");
        setIndisponivel(false);
      } catch (e) {
        if (alive.current) tratar(e);
      } finally {
        emVoo.current = false;
        if (alive.current) setPendente(null);
      }
    },
    [cfg, tratar],
  );

  return { ...faseDaTela(estado, pendente, falha, indisponivel), estado, alternar };
}
