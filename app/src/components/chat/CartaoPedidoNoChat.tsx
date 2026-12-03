// Pedido ao dono no chat da própria sessão (#128 para virar orquestradora; plano 41 para todos os tipos que a sessão gera): é o MESMO
// item da fila "Precisa de você"; decidir aqui ou lá fecha nos dois (POST /v1/queue/{id}/decide e o evento queue.decided).
// O texto do pedido vem do agente e é só texto (o React escapa); o que cada botão faz é texto do app.
import { useState } from "react";
import type { Decision, QueueItem } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { cn } from "@/lib/cn";
import { Button } from "@/components/ui";
import { CartaoVirarOrquestradora } from "@/components/CartaoVirarOrquestradora";
import { horaSP, RiscoBadge } from "@/components/QueueView";
import { CartaoDecisao, mensagemDeErro } from "./CartaoDecisao";

interface Textos {
  titulo: string;
  /** Rótulo do que está sendo pedido (o `command` do item vem logo depois). */
  oQue: string;
  /** O `command` é caminho ou comando (fonte mono)? */
  mono: boolean;
  aprovar: string;
  recusar: string;
  /** O que recusar ou deixar vencer faz. */
  seRecusar: string;
}

const TEXTOS: Record<string, Textos> = {
  pasta_externa: {
    titulo: "Abrir executoras em outro repositório",
    oQue: "Repositório",
    mono: true,
    aprovar: "Aprovar",
    recusar: "Recusar",
    seRecusar: "Recusar não abre nada: a sessão recebe a recusa e não pergunta de novo nesta tarefa.",
  },
  pedido_orquestradora: {
    titulo: "Pedido da sessão",
    oQue: "Pedido",
    mono: false,
    aprovar: "Aprovar",
    recusar: "Recusar",
    seRecusar: "Aprovar não executa nada sozinho: só responde à sessão.",
  },
  aprovacao: {
    titulo: "Aprovar uso de ferramenta",
    oQue: "Comando",
    mono: true,
    aprovar: "Aprovar",
    recusar: "Recusar",
    seRecusar: "Recusar devolve a negativa à sessão.",
  },
  automacao: {
    titulo: "Ação automática",
    oQue: "Ação",
    mono: false,
    aprovar: "Aprovar",
    recusar: "Recusar",
    seRecusar: "A resposta vale para as próximas vezes deste tipo de ação.",
  },
};

const PADRAO: Textos = { titulo: "Pedido da sessão", oQue: "Pedido", mono: false, aprovar: "Aprovar", recusar: "Recusar", seRecusar: "" };

/** Cartão de um pedido que não tem cartão próprio: o que se pede, a explicação do daemon e Aprovar/Recusar. */
export function CartaoPedidoGenerico({ item, ocupado, venceAs, onDecidir, grande }: { item: QueueItem; ocupado: boolean; venceAs?: string; onDecidir: (d: Decision) => void; grande?: boolean }) {
  const t = TEXTOS[item.kind] ?? PADRAO;
  const alvo = grande ? "min-h-[44px]" : "";
  // plano 175: risco alto pede a 2ª confirmação aqui mesmo (a aba Fila saiu): o 1º clique só arma, o 2º aprova
  const alto = item.risk === "alto";
  const [armado, setArmado] = useState(false);
  return (
    <div data-testid="cartao-pedido" data-kind={item.kind} role="group" aria-label={`${t.titulo}: ${item.command}`} className="flex flex-col gap-2">
      <p className="flex flex-wrap items-baseline gap-x-1.5 text-[13px]">
        <span className="text-muted-foreground">{t.oQue}:</span>
        <span data-testid="pedido-o-que" className={cn("min-w-0 whitespace-pre-wrap break-words", t.mono && "break-all font-mono text-[12.5px]")}>
          {item.command}
        </span>
      </p>
      {item.preview && <p className="text-[12px] text-muted-foreground">{item.preview}</p>}
      {item.risk !== "baixo" && (
        <div>
          <RiscoBadge risk={item.risk} />
        </div>
      )}
      <div className={cn("flex flex-wrap items-center gap-2", grande && "grid grid-cols-2")}>
        {alto && !armado ? (
          <Button variant="primary" className={alvo} disabled={ocupado} onClick={() => setArmado(true)}>
            {t.aprovar}
          </Button>
        ) : (
          <Button variant="primary" className={alvo} disabled={ocupado} onClick={() => onDecidir("aprovar")}>
            {alto ? "Entendo o risco alto: confirmar" : t.aprovar}
          </Button>
        )}
        <Button className={alvo} disabled={ocupado} onClick={() => onDecidir("negar")}>
          {t.recusar}
        </Button>
      </div>
      {(t.seRecusar || venceAs) && (
        <p className="text-[11px] text-muted-foreground">
          {t.seRecusar}
          {venceAs ? `${t.seRecusar ? " " : ""}Sem resposta até as ${venceAs}, vale como recusado.` : ""}
        </p>
      )}
    </div>
  );
}

export function PedidosNoChat({ cfg, itens, sessao, onDecidido, celular }: { cfg: DaemonConfig; itens: QueueItem[]; sessao: string; onDecidido: (item: QueueItem) => void; celular?: boolean }) {
  const [ocupado, setOcupado] = useState<Set<string>>(new Set());
  const [erro, setErro] = useState<Record<string, string>>({});
  if (itens.length === 0) return null;
  async function decidir(it: QueueItem, d: Decision) {
    if (ocupado.has(it.id)) return; // clique repetido não reenvia
    setErro((e) => ({ ...e, [it.id]: "" }));
    setOcupado((o) => new Set(o).add(it.id));
    try {
      onDecidido(await new Api(cfg).decideQueue(it.id, d));
    } catch (e) {
      setErro((x) => ({ ...x, [it.id]: mensagemDeErro(e) }));
    } finally {
      setOcupado((o) => {
        const n = new Set(o);
        n.delete(it.id);
        return n;
      });
    }
  }
  return (
    <div data-testid="pedidos-no-chat" className="flex flex-col gap-2">
      {itens.map((it) => {
        const venceAs = it.expires_at ? horaSP(it.expires_at) : undefined;
        const virar = it.kind === "virar_orquestradora";
        return (
          // data-pendente: o push "Precisa de você" (irAoPendente) rola até aqui, como faz com os cartões do ask
          <div key={it.id} data-pendente="true">
            <CartaoDecisao testid={virar ? "virar-pendente" : "pedido-pendente"} titulo={virar ? "Pedido para virar orquestradora" : (TEXTOS[it.kind] ?? PADRAO).titulo} erro={erro[it.id]}>
              {virar ? (
                <CartaoVirarOrquestradora item={it} sessao={sessao} ocupado={ocupado.has(it.id)} venceAs={venceAs} onDecidir={(d) => void decidir(it, d)} grande={celular} />
              ) : (
                <CartaoPedidoGenerico item={it} ocupado={ocupado.has(it.id)} venceAs={venceAs} onDecidir={(d) => void decidir(it, d)} grande={celular} />
              )}
            </CartaoDecisao>
          </div>
        );
      })}
    </div>
  );
}
