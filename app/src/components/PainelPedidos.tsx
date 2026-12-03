// Plano 178: lista "Meus pedidos" na gaveta lateral. São os pedidos do dono, nas palavras dele (não os planos): cada um com
// o estado calculado pelo daemon (anotado → em plano → PR aberto → mergeado → no seu app) e o selo "parado" (12 h sem mudar).
import { useState } from "react";
import type { PedidoItem, PedidosLista } from "@contrato/types";
import { cn } from "@/lib/cn";
import { Badge, Button } from "./ui";

/** Estado do daemon em português para a tela. */
export const ROTULO_ESTADO_PEDIDO: Record<string, string> = {
  anotado: "Anotado",
  em_plano: "Em plano",
  pr_aberto: "PR aberto",
  mergeado: "Mergeado",
  no_app: "No seu app",
};

const hora = new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });

function quando(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : hora.format(d);
}

function Linha({ p }: { p: PedidoItem }) {
  const entregue = p.estado === "no_app";
  return (
    <li data-testid={`pedido-${p.id}`} className="rounded-2xl border border-border bg-card px-3 py-2.5">
      <p className="text-[13px] text-foreground">{p.texto}</p>
      <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
        <Badge data-testid={`pedido-estado-${p.id}`} className={cn(entregue && "border-transparent bg-muted text-foreground")}>
          {ROTULO_ESTADO_PEDIDO[p.estado] ?? p.estado}
        </Badge>
        {p.parado && (
          <Badge data-testid={`pedido-parado-${p.id}`} className="border-wait-text/40 text-wait-text">
            parado
          </Badge>
        )}
        <span data-testid={`pedido-hora-${p.id}`}>pedido em {quando(p.criado_em)}</span>
        {p.estado_em !== p.criado_em && <span>· estado desde {quando(p.estado_em)}</span>}
      </div>
    </li>
  );
}

export function PainelPedidos({ lista, onFechar }: { lista: PedidosLista | null; onFechar: () => void }) {
  const [soParados, setSoParados] = useState(false);
  const todos = lista?.pedidos ?? [];
  const visiveis = soParados ? todos.filter((p) => p.parado) : todos;
  return (
    <aside role="complementary" aria-label="Meus pedidos" data-testid="painel-pedidos" className="fixed inset-y-0 right-0 z-40 flex w-full flex-col border-l border-border bg-background shadow-lg sm:w-[380px]">
      <header className="flex items-center gap-2 border-b border-border px-4 py-3">
        <h2 className="flex-1 text-[14px] font-semibold">Meus pedidos</h2>
        <Button onClick={onFechar} aria-label="Fechar meus pedidos" className="min-h-[32px]">
          Fechar
        </Button>
      </header>
      <div className="flex items-center gap-2 border-b border-border px-4 py-2 text-[12px] text-muted-foreground">
        <span data-testid="pedidos-resumo">
          {lista ? `${lista.abertos} abertos · ${lista.parados} parados` : "Carregando…"}
        </span>
        <Button
          aria-pressed={soParados}
          onClick={() => setSoParados((v) => !v)}
          className={cn("ml-auto min-h-[32px]", soParados && "bg-muted text-foreground")}
          title="Mostra só os pedidos abertos cujo estado não muda há mais de 12 h"
        >
          Parados há mais de 12 h
        </Button>
      </div>
      <ul className="flex-1 space-y-2 overflow-y-auto p-4">
        {visiveis.map((p) => (
          <Linha key={p.id} p={p} />
        ))}
        {lista && visiveis.length === 0 && (
          <li data-testid="pedidos-vazio" className="text-[12px] text-muted-foreground">
            {soParados ? "Nenhum pedido parado há mais de 12 h." : "Nenhum pedido registrado ainda."}
          </li>
        )}
      </ul>
    </aside>
  );
}
