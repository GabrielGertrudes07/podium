// Regras puras da tela Dispositivos (plano 09). Sem React, testáveis.
import type { Device } from "@contrato/types";

export type EstadoDispositivo = "revogado" | "pareado" | "aguardando";

export function estadoDoDispositivo(d: Device): EstadoDispositivo {
  if (d.revoked_at) return "revogado";
  return d.paired_at ? "pareado" : "aguardando";
}

export const ROTULO_ESTADO: Record<EstadoDispositivo, string> = {
  revogado: "Revogado",
  pareado: "Pareado",
  aguardando: "Aguardando pareamento",
};

/** Segundos que faltam até `expiresAt` (nunca negativo). */
export function segundosRestantes(expiresAt: string, agora: number = Date.now()): number {
  const t = Date.parse(expiresAt);
  if (!Number.isFinite(t)) return 0;
  return Math.max(0, Math.ceil((t - agora) / 1000));
}

/** 272 → "4:32". */
export function formataContagem(seg: number): string {
  const s = Math.max(0, Math.floor(seg));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** "29/11, 14:05" em America/Sao_Paulo (o banco guarda UTC). */
export function quando(iso: string | null | undefined): string {
  if (!iso) return "—";
  const t = new Date(iso);
  if (Number.isNaN(t.getTime())) return "—";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }).format(t);
}

/** O link de pareamento só abre no celular se o endereço for o do Tailscale (PODIUM_PUBLIC_URL): 127.0.0.1 é o próprio celular. */
export function linkSoLocal(url: string): boolean {
  try {
    const h = new URL(url).hostname;
    return h === "127.0.0.1" || h === "localhost" || h === "[::1]";
  } catch {
    return true;
  }
}

/** Mais novo primeiro; revogados por último. */
export function ordenaDispositivos(items: Device[]): Device[] {
  const peso = (d: Device) => (d.revoked_at ? 1 : 0);
  return [...items].sort((a, b) => peso(a) - peso(b) || (a.created_at < b.created_at ? 1 : a.created_at > b.created_at ? -1 : 0));
}
