// Estado dos artifacts (plano 67d): registro por sessão + painel. Mora no Shell para o painel poder ocupar o lugar da coluna
// Executoras; o ChatView só alimenta (cada evento `artifact`) e os blocos da conversa só abrem. Sem provider (testes isolados), tudo é inerte.
import { createContext, useCallback, useContext, useMemo, useReducer, useState, type ReactNode } from "react";
import type { ChatArtifactEvent } from "@contrato/types";
import type { DaemonConfig } from "@/lib/api";
import { ESTADO_INICIAL, gravarAbrirSozinho, lerAbrirSozinho, PAINEL_VAZIO, reduzir, type EstadoArtifacts, type PainelSessao, type RegistroArtifact } from "@/lib/artifacts/registro";

export interface ValorArtifacts {
  estado: EstadoArtifacts;
  painelDe: (sessao: string) => PainelSessao;
  registroDe: (sessao: string, id: string) => RegistroArtifact | undefined;
  registrar: (sessao: string, ev: ChatArtifactEvent, vivo: boolean) => void;
  abrir: (sessao: string, id: string, versao?: number) => void;
  fechar: (sessao: string) => void;
  fecharAba: (sessao: string, id: string) => void;
  ativar: (sessao: string, id: string) => void;
  fixarVersao: (sessao: string, id: string, versao: number | null) => void;
  expandir: (sessao: string, valor?: boolean) => void;
  /** Plano 180: mostra (url) ou esconde (null) o app do worktree rodando no painel da sessão. */
  abrirPreviaApp: (sessao: string, url: string | null) => void;
  abrirSozinho: boolean;
  definirAbrirSozinho: (v: boolean) => void;
}

const nada = () => undefined;
const INERTE: ValorArtifacts = {
  estado: ESTADO_INICIAL,
  painelDe: () => PAINEL_VAZIO,
  registroDe: () => undefined,
  registrar: nada,
  abrir: nada,
  fechar: nada,
  fecharAba: nada,
  ativar: nada,
  fixarVersao: nada,
  expandir: nada,
  abrirPreviaApp: nada,
  abrirSozinho: true,
  definirAbrirSozinho: nada,
};

const Ctx = createContext<ValorArtifacts>(INERTE);

export function useArtifacts(): ValorArtifacts {
  return useContext(Ctx);
}

/** `abrirSozinhoPadrao`: valor enquanto o dono não escolheu (o celular começa desligado: uma folha em tela cheia não deve pular sozinha). */
export function ArtifactsProvider({ children, abrirSozinhoPadrao = true }: { children: ReactNode; abrirSozinhoPadrao?: boolean }) {
  const [estado, dispatch] = useReducer(reduzir, ESTADO_INICIAL);
  const [abrirSozinho, setAbrirSozinho] = useState(() => lerAbrirSozinho(abrirSozinhoPadrao));

  const registrar = useCallback((sessao: string, ev: ChatArtifactEvent, vivo: boolean) => dispatch({ tipo: "evento", sessao, ev, vivo, abrirSozinho }), [abrirSozinho]);
  const valor = useMemo<ValorArtifacts>(
    () => ({
      estado,
      painelDe: (s) => estado.paineis[s] ?? PAINEL_VAZIO,
      registroDe: (s, id) => estado.registros[s]?.[id],
      registrar,
      abrir: (sessao, id, versao) => dispatch({ tipo: "abrir", sessao, id, versao }),
      fechar: (sessao) => dispatch({ tipo: "fechar", sessao }),
      fecharAba: (sessao, id) => dispatch({ tipo: "fecharAba", sessao, id }),
      ativar: (sessao, id) => dispatch({ tipo: "ativar", sessao, id }),
      fixarVersao: (sessao, id, versao) => dispatch({ tipo: "fixarVersao", sessao, id, versao }),
      expandir: (sessao, v) => dispatch({ tipo: "expandir", sessao, valor: v }),
      abrirPreviaApp: (sessao, url) => dispatch({ tipo: "previaApp", sessao, url }),
      abrirSozinho,
      definirAbrirSozinho: (v) => {
        gravarAbrirSozinho(v);
        setAbrirSozinho(v);
      },
    }),
    [estado, registrar, abrirSozinho],
  );
  return <Ctx.Provider value={valor}>{children}</Ctx.Provider>;
}

/** Quem fala com o daemon nos blocos da conversa: o ChatView informa a conexão e a sessão. */
export interface SessaoDoChat {
  cfg: DaemonConfig;
  sessionId: string;
}
const CtxSessao = createContext<SessaoDoChat | null>(null);
export const SessaoDoChatProvider = CtxSessao.Provider;
export function useSessaoDoChat(): SessaoDoChat | null {
  return useContext(CtxSessao);
}
