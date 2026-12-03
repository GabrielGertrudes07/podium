import type { SessionStatus } from "@contrato/types";
import { cn } from "@/lib/cn";
import { STATUS_TEXT, STATUS_TOKEN } from "@/lib/sessions";

const BG = { run: "bg-run", wait: "bg-wait", idle: "bg-idle", done: "bg-done" } as const;
const TX = { run: "text-run", wait: "text-wait-text", idle: "text-muted-foreground", done: "text-done" } as const;

/**
 * Ponto colorido + texto: o estado nunca é só cor (DESIGN.md). `rotulo` troca o texto padrão do status
 * (ex.: "ativa · 2 rodando" na orquestradora); o texto trunca em vez de quebrar a linha.
 */
export function StatusDot({
  status,
  withText = true,
  rotulo,
  motivo,
  semCorte = false,
  quebra = false,
  dica,
  semPonto = false,
}: {
  status: SessionStatus;
  withText?: boolean;
  rotulo?: string;
  /** Plano 18: por que está parada ("fim do turno", "daemon reiniciou"…); vai no tooltip e no leitor de tela. */
  motivo?: string;
  /** Cabeçalho e cartões (plano 23): o estado é dado importante, nunca vira "ati…"; o chamador reserva a largura. */
  semCorte?: boolean;
  /** Plano 86 (G): o texto longo quebra em mais linhas em vez de ficar numa só ou truncar (cartão da lista). */
  quebra?: boolean;
  /** Plano 62: tooltip livre (ex.: "esperando: preflight · há 12 min"); vence o do motivo. */
  dica?: string;
  /** Plano 172: estado sem importância (parada, encerrada) some da tela; o texto continua para o leitor de tela. */
  semPonto?: boolean;
}) {
  const tk = STATUS_TOKEN[status];
  const texto = rotulo ?? STATUS_TEXT[status];
  return (
    <span className={cn("inline-flex max-w-full gap-1.5", quebra ? "items-baseline" : "items-center", !semCorte && "min-w-0")} title={dica || (motivo ? `parou: ${motivo}` : undefined)}>
      {!semPonto && (
      <i
        aria-hidden="true"
        className={cn("h-2 w-2 flex-none rounded-full transition-colors [transition-duration:var(--dur-media)] motion-reduce:transition-none", BG[tk], status === "ativa" && "pulse", status === "precisa_voce" && "anim-destaque")}
      />
      )}
      {withText ? <span className={cn("text-[11px]", quebra ? "min-w-0 break-words" : semCorte ? "whitespace-nowrap" : "truncate", TX[tk])}>{texto}</span> : <span className="sr-only">{texto}</span>}
      {motivo && withText && <span className="sr-only">{`, parou: ${motivo}`}</span>}
    </span>
  );
}
