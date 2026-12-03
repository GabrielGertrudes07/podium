// Plano 178: a linha dos pedidos no feed da manhã (plano 158): "N pedidos entregues no app, M travados".
// Componente pronto para o FeedAconteceu encaixar quando o plano 158 entrar na main; usa PedidosLista (GET /v1/pedidos?desde=).
import type { PedidosLista } from "@contrato/types";

export function textoLinhaPedidos(l: Pick<PedidosLista, "entregues_desde" | "parados">): string {
  const e = l.entregues_desde;
  const t = l.parados;
  return `${e} ${e === 1 ? "pedido entregue" : "pedidos entregues"} no app, ${t} ${t === 1 ? "travado" : "travados"}`;
}

export function LinhaPedidosFeed({ lista }: { lista: Pick<PedidosLista, "entregues_desde" | "parados"> | null }) {
  if (!lista) return null;
  return (
    <p data-testid="linha-pedidos-feed" className="text-[13px] text-foreground">
      {textoLinhaPedidos(lista)}
    </p>
  );
}
