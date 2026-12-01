import type { Decision, QueueItem } from "@contrato/types";
import { cn } from "@/lib/cn";
import { Button } from "./ui";

/** O que é orquestradora, em uma frase, para quem nunca ouviu o termo (plano 71). */
export const EXPLICA_ORQUESTRADORA =
  "Orquestradora é a sessão que planeja o trabalho e o reparte entre executoras que rodam em paralelo; ela mesma não executa.";

interface Props {
  item: QueueItem;
  /** Nome da sessão que pede, para o cartão dizer de quem é o pedido. */
  sessao: string;
  ocupado: boolean;
  /** Hora (já no fuso da tela) em que o pedido vence; sem resposta a sessão continua sozinha. */
  venceAs?: string;
  onDecidir: (decision: Decision) => void;
  /** Alvo de toque maior (celular). */
  grande?: boolean;
}

/**
 * Pedido de uma sessão para virar orquestradora (kind virar_orquestradora). O motivo vem do agente e é só texto; o que é uma
 * orquestradora e o que cada botão faz são texto do app. Sem resposta, a sessão NÃO vira e segue sozinha.
 */
export function CartaoVirarOrquestradora({ item, sessao, ocupado, venceAs, onDecidir, grande }: Props) {
  const alvo = grande ? "min-h-[44px]" : "";
  return (
    <div data-testid="cartao-virar-orquestradora" role="group" aria-label={`Pedido para virar orquestradora: ${sessao}`} className="flex flex-col gap-2">
      <p className="text-[13px]">
        <span className="font-medium">{sessao}</span> quer virar orquestradora.
      </p>
      <p className="text-[13px]">
        <span className="text-muted-foreground">Motivo: </span>
        {/* texto puro: o React escapa, nada vira HTML nem comando */}
        <span data-testid="motivo-virar" className="whitespace-pre-wrap break-words">
          {item.command}
        </span>
      </p>
      <p className="text-[12px] text-muted-foreground">{EXPLICA_ORQUESTRADORA}</p>
      <div className={cn("flex flex-wrap items-center gap-2", grande && "grid grid-cols-2")}>
        <Button variant="primary" className={alvo} disabled={ocupado} onClick={() => onDecidir("aprovar")}>
          Virar orquestradora
        </Button>
        <Button className={alvo} disabled={ocupado} onClick={() => onDecidir("negar")}>
          Continuar aqui
        </Button>
      </div>
      <p className="text-[11px] text-muted-foreground">
        “Continuar aqui” mantém tudo como está: a sessão faz o trabalho sozinha e não pede de novo nesta tarefa.
        {venceAs ? ` Sem resposta até as ${venceAs}, ela também continua sozinha.` : ""}
      </p>
    </div>
  );
}
