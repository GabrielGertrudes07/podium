// Plano 175: pedidos da fila que não têm chat para aparecer (sessão em terminal, filha encerrada que fala pela mãe) ou nem sessão
// (linha no topo de Sessões). Mesmos cartões do chat; decidir aqui fecha o item igual (POST /v1/queue/{id}/decide).
import type { QueueItem } from "@contrato/types";
import type { DaemonConfig } from "@/lib/api";
import { ehCredencial } from "@/lib/credencial";
import { CredencialNoChat } from "@/components/chat/CartaoCredencial";
import { PedidosNoChat } from "@/components/chat/CartaoPedidoNoChat";

export function FaixaPedidos({ cfg, itens, sessao, onDecidido, celular, topo }: { cfg: DaemonConfig; itens: QueueItem[]; sessao: string; onDecidido: (item: QueueItem) => void; celular?: boolean; topo?: boolean }) {
  if (itens.length === 0) return null;
  return (
    <div data-testid={topo ? "pedidos-sem-sessao" : "faixa-pedidos"} className="flex max-h-[45%] flex-none flex-col gap-2 overflow-y-auto border-b border-border bg-card px-3 py-2">
      {topo && <p className="text-[12px] text-muted-foreground">{itens.length === 1 ? "1 pedido de uma sessão que já saiu" : `${itens.length} pedidos de sessões que já saíram`}</p>}
      <CredencialNoChat cfg={cfg} itens={itens.filter(ehCredencial)} onDecidido={onDecidido} celular={celular} />
      <PedidosNoChat cfg={cfg} itens={itens.filter((i) => !ehCredencial(i))} sessao={sessao} onDecidido={onDecidido} celular={celular} />
    </div>
  );
}
