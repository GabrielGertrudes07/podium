// Perfis por conta (foto, nome de exibição, cor, bio): só visual, guardados neste dispositivo (localStorage).
// Nada vai para o daemon. A chave é o id da conta; o "perfil ativo" é o que aparece na barra lateral.
import { useEffect, useState } from "react";

export interface Perfil {
  /** Nome de exibição; vazio = usa o nome da conta. */
  nome: string;
  /** Foto como data URL (JPEG reduzido); vazio = iniciais na cor. */
  foto: string;
  /** Índice em CORES_PERFIL. */
  cor: number;
  bio: string;
}

export interface Perfis {
  ativo: string;
  porConta: Record<string, Perfil>;
}

export const CORES_PERFIL = [
  "248 85% 68%", // violeta
  "199 89% 55%", // azul
  "152 55% 45%", // verde
  "38 92% 55%", // âmbar
  "346 80% 62%", // rosa
  "20 85% 58%", // laranja
] as const;

const CHAVE = "podium.perfis.v1";
const EVENTO = "podium:perfis";
const VAZIO: Perfis = { ativo: "", porConta: {} };

/** Cor padrão estável por conta (o mesmo id sempre cai na mesma cor). */
export function corPadrao(id: string): number {
  let h = 0;
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return h % CORES_PERFIL.length;
}

export function perfilDe(p: Perfis, id: string): Perfil {
  return p.porConta[id] ?? { nome: "", foto: "", cor: corPadrao(id), bio: "" };
}

/** Até duas iniciais: "Conta principal" → "CP"; "codex" → "C". */
export function iniciais(nome: string): string {
  const partes = nome.trim().split(/[\s._-]+/).filter(Boolean);
  if (partes.length === 0) return "?";
  return (partes[0][0] + (partes.length > 1 ? partes[partes.length - 1][0] : "")).toUpperCase();
}

function valido(o: unknown): o is Perfis {
  return typeof o === "object" && o !== null && typeof (o as Perfis).ativo === "string" && typeof (o as Perfis).porConta === "object" && (o as Perfis).porConta !== null;
}

export function lerPerfis(storage?: Storage): Perfis {
  try {
    const bruto = (storage ?? localStorage).getItem(CHAVE);
    if (!bruto) return { ...VAZIO, porConta: {} };
    const o = JSON.parse(bruto);
    return valido(o) ? o : { ...VAZIO, porConta: {} };
  } catch {
    return { ...VAZIO, porConta: {} };
  }
}

/** Grava e avisa quem está ouvindo. Devolve false se o armazenamento recusou (ex.: foto grande demais). */
export function salvarPerfis(p: Perfis, storage?: Storage): boolean {
  try {
    (storage ?? localStorage).setItem(CHAVE, JSON.stringify(p));
  } catch {
    return false;
  }
  if (typeof window !== "undefined") window.dispatchEvent(new Event(EVENTO));
  return true;
}

export function atualizarPerfil(p: Perfis, id: string, mudanca: Partial<Perfil>): Perfis {
  return { ...p, porConta: { ...p.porConta, [id]: { ...perfilDe(p, id), ...mudanca } } };
}

/** Perfis atuais, atualizados quando outra parte do app grava. */
export function usePerfis(): Perfis {
  const [p, setP] = useState<Perfis>(() => lerPerfis());
  useEffect(() => {
    const ouvir = () => setP(lerPerfis());
    window.addEventListener(EVENTO, ouvir);
    window.addEventListener("storage", ouvir);
    return () => {
      window.removeEventListener(EVENTO, ouvir);
      window.removeEventListener("storage", ouvir);
    };
  }, []);
  return p;
}
