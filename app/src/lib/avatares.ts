// Galeria de "bonequinhos" dos agentes (plano 132): SVG local, sem dependência. Cada figura é uma lista de traços num quadro 32×32,
// desenhada em linha (currentColor) sobre um fundo tingido pela cor da paleta. `avatar` e `cor` (contrato do plano 131) são opcionais:
// vazio ou desconhecido, o app escolhe de forma determinística pelo id, então o mesmo agente tem sempre a mesma cara.
import type { Funcionario, FuncionarioEntrada } from "@contrato/types";

/** Campos do contrato 131. Se o espelho gerado ainda não os tiver, o app os declara aqui; a interseção é compatível quando chegarem. */
export type ComAparencia = { avatar?: string; cor?: string };
export type FuncionarioComAvatar = Funcionario & ComAparencia;
export type EntradaComAvatar = FuncionarioEntrada & ComAparencia;

export interface Traco {
  d: string;
  /** Pintado (olhos, nariz) em vez de só contorno. */
  cheio?: boolean;
}
export interface AvatarDef {
  id: string;
  nome: string;
  tracos: Traco[];
}

const olhos = (y: number, x1 = 12, x2 = 20): Traco[] => [
  { d: `M${x1} ${y}h.01`, cheio: true },
  { d: `M${x2} ${y}h.01`, cheio: true },
];

/** Mínimo 12 figuras. O id vai para o daemon ([a-z0-9-], até 32): não renomeie, só acrescente. */
export const AVATARES: readonly AvatarDef[] = [
  { id: "robo", nome: "Robô", tracos: [{ d: "M8 11h16a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2Z" }, { d: "M16 11V6" }, { d: "M16 5h.01", cheio: true }, ...olhos(16), { d: "M12 20.5h8" }] },
  { id: "gato", nome: "Gato", tracos: [{ d: "M8 10 9.5 5 14 8.5h4L22.5 5 24 10v8a8 7 0 0 1-16 0Z" }, ...olhos(16), { d: "M15 19.5h2l-1 1.2Z", cheio: true }, { d: "M5 18l4 1M27 18l-4 1" }] },
  { id: "cao", nome: "Cão", tracos: [{ d: "M11 9a7 7 0 0 1 10 0v10a5 5 0 0 1-10 0Z" }, { d: "M11 9C6 9 5 17 7.5 20c1.5 1 3.5-1 3.5-4M21 9c5 0 6 8 3.5 11-1.5 1-3.5-1-3.5-4" }, ...olhos(15), { d: "M15 19h2l-1 1.4Z", cheio: true }, { d: "M16 20.4v1.6" }] },
  { id: "coruja", nome: "Coruja", tracos: [{ d: "M8 7l3 3.5h10L24 7v12a8 8 0 0 1-16 0Z" }, { d: "M14.5 15.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0ZM22.5 15.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0Z" }, { d: "M12 15.5h.01M20 15.5h.01", cheio: true }, { d: "M16 18.5l-1.5 2.5h3Z", cheio: true }] },
  { id: "raposa", nome: "Raposa", tracos: [{ d: "M5 6l7 5h8l7-5-2 12-9 9-9-9Z" }, ...olhos(16, 12, 20), { d: "M16 23.5h.01", cheio: true }] },
  { id: "urso", nome: "Urso", tracos: [{ d: "M24.5 16.5a8.5 8.5 0 1 1-17 0 8.5 8.5 0 0 1 17 0Z" }, { d: "M10 9.5a3 3 0 1 0-3-3M22 9.5a3 3 0 1 1 3-3" }, ...olhos(15), { d: "M13.5 20a2.5 2 0 0 1 5 0" }, { d: "M16 18.5h.01", cheio: true }] },
  { id: "astronauta", nome: "Astronauta", tracos: [{ d: "M26 16a10 10 0 1 1-20 0 10 10 0 0 1 20 0Z" }, { d: "M11 12h10a3 3 0 0 1 3 3v1a3 3 0 0 1-3 3H11a3 3 0 0 1-3-3v-1a3 3 0 0 1 3-3Z" }, { d: "M12 14.5l2-.5" }] },
  { id: "nerd", nome: "Óculos", tracos: [{ d: "M25 16a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z" }, { d: "M15 14.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0ZM23 14.5a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z" }, { d: "M15 14.5h2" }, { d: "M12 21c2.5 2 5.5 2 8 0" }] },
  { id: "detetive", nome: "Detetive", tracos: [{ d: "M6 13h20M10 13l1-6h10l1 6" }, { d: "M10 13v4a6 6 0 0 0 12 0v-4" }, ...olhos(17), { d: "M13.5 22c1.5 1 3.5 1 5 0" }] },
  { id: "coroa", nome: "Coroa", tracos: [{ d: "M7 13 6 6l5 3.5L16 5l5 4.5L26 6l-1 7Z" }, { d: "M22 21a6 6 0 1 1-12 0 6 6 0 0 1 12 0Z" }, ...olhos(20.5, 13.5, 18.5), { d: "M14 24c1.2.8 2.8.8 4 0" }] },
  { id: "fantasma", nome: "Fantasma", tracos: [{ d: "M8 27V15a8 8 0 0 1 16 0v12l-2.7-2-2.6 2-2.7-2-2.7 2-2.6-2Z" }, ...olhos(15, 13, 19), { d: "M14.5 19.5a1.5 1.5 0 0 0 3 0" }] },
  { id: "foguete", nome: "Foguete", tracos: [{ d: "M16 4c5 4 5.500 11 3 18h-6C10.500 15 11 8 16 4Z" }, { d: "M18 12.500a2 2 0 1 1-4 0 2 2 0 0 1 4 0Z" }, { d: "M13 18l-4 5 4-1M19 18l4 5-4-1" }, { d: "M16 24v4" }] },
  { id: "sol", nome: "Sol", tracos: [{ d: "M21 16a5 5 0 1 1-10 0 5 5 0 0 1 10 0Z" }, { d: "M16 5v3M16 24v3M5 16h3M24 16h3M8.200 8.200l2.100 2.100M21.700 21.700l2.100 2.100M8.200 23.800l2.100-2.100M21.700 10.300l2.100-2.100" }] },
  { id: "planta", nome: "Planta", tracos: [{ d: "M10 20h12l-1.500 8h-9Z" }, { d: "M16 20V12" }, { d: "M16 14c-5 .5-8-2-8-6 4 0 8 1.500 8 6ZM16 12c0-4 3-7 8-7 0 4-3 7-8 7Z" }] },
  { id: "bruxo", nome: "Bruxo", tracos: [{ d: "M8 15h16M11 15l5-11 5 11" }, { d: "M11 15v3a5 5 0 0 0 10 0v-3" }, ...olhos(18.500, 13.500, 18.500), { d: "M12 22.500c1 4 8 4 8 0" }] },
];

/** Paleta = tokens do DESIGN.md (sem cor nova). `var` é o nome do token CSS; o rótulo é o que a pessoa lê. */
export const CORES = [
  { id: "primary", nome: "Violeta", token: "--primary" },
  { id: "run", nome: "Verde", token: "--run" },
  { id: "wait", nome: "Âmbar", token: "--wait" },
  { id: "done", nome: "Azul", token: "--done" },
  { id: "err", nome: "Vermelho", token: "--err" },
  { id: "idle", nome: "Cinza", token: "--idle" },
] as const;
export type CorId = (typeof CORES)[number]["id"];

/** Hash FNV-1a: estável entre execuções e máquinas (nada de Math.random). */
function hash(s: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}

export function avatarDef(id: string | undefined): AvatarDef | undefined {
  return id ? AVATARES.find((a) => a.id === id) : undefined;
}

export function corDef(id: string | undefined): (typeof CORES)[number] | undefined {
  return id ? CORES.find((c) => c.id === id) : undefined;
}

/** O que a tela desenha: o escolhido, ou, se vazio/desconhecido, um determinístico pelo id do agente. Avatar e cor variam independentes. */
export function aparencia(f: { id: string; avatar?: string; cor?: string }): { avatar: AvatarDef; cor: (typeof CORES)[number] } {
  const h = hash(f.id);
  return {
    avatar: avatarDef(f.avatar) ?? AVATARES[h % AVATARES.length]!,
    cor: corDef(f.cor) ?? CORES[Math.floor(h / AVATARES.length) % CORES.length]!,
  };
}
