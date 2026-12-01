// Caixa de pedidos do dono (plano 94, item D): o que o dono deixou para a orquestradora do esforço e se ela já recebeu.
// pendente = ainda vai entrar na próxima linha [Podium] (ela estava parada, ocupada ou trocando de sessão); entregue = ela recebeu.
import { useCallback, useEffect, useRef, useState } from "react";
import type { EsforcoPedido, EsforcoPedidoRequest } from "@contrato/types";
import { cn } from "@/lib/cn";
import { Badge, Button } from "./ui";

export interface PedidosApi {
  listarPedidos(id: string): Promise<EsforcoPedido[]>;
  deixarPedido(id: string, corpo: EsforcoPedidoRequest): Promise<EsforcoPedido>;
}

/** De quanto em quanto tempo a caixa relê enquanto houver pedido pendente (a entrega acontece no daemon, sem evento próprio). */
export const RELER_PEDIDOS_MS = 8000;

const hora = new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });

function quando(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : hora.format(d);
}

function novoClientId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `c${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function CaixaDePedidos({ esforcoId, api, encerrado, toque }: { esforcoId: string; api: PedidosApi; encerrado?: boolean; toque?: boolean }) {
  const [lista, setLista] = useState<EsforcoPedido[]>([]);
  const [texto, setTexto] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const vivo = useRef(true);
  // A API chega como objeto novo a cada render do pai: fica numa ref para não reler a caixa a cada render.
  const apiRef = useRef(api);
  apiRef.current = api;
  // O mesmo texto reenviado depois de uma falha de rede reaproveita o client_id: o daemon não duplica o pedido.
  const pendenteId = useRef<{ texto: string; id: string } | null>(null);

  const reler = useCallback(async () => {
    try {
      const ps = await apiRef.current.listarPedidos(esforcoId);
      if (vivo.current) setLista(ps);
    } catch {
      /* a caixa é aditiva: falha de leitura não derruba o cartão do esforço */
    }
  }, [esforcoId]);

  useEffect(() => {
    vivo.current = true;
    void reler();
    return () => {
      vivo.current = false;
    };
  }, [reler]);

  const temPendente = lista.some((p) => p.estado === "pendente");
  useEffect(() => {
    if (!temPendente) return;
    const t = setInterval(() => void reler(), RELER_PEDIDOS_MS);
    return () => clearInterval(t);
  }, [temPendente, reler]);

  async function enviar() {
    const t = texto.trim();
    if (!t || enviando) return;
    setErro("");
    setEnviando(true);
    if (pendenteId.current?.texto !== t) pendenteId.current = { texto: t, id: novoClientId() };
    try {
      const p = await apiRef.current.deixarPedido(esforcoId, { text: t, client_id: pendenteId.current.id });
      pendenteId.current = null;
      if (vivo.current) {
        setTexto("");
        setLista((l) => (l.some((x) => x.id === p.id) ? l : [...l, p]));
      }
    } catch (x) {
      if (vivo.current) setErro((x as Error).message || "Não consegui deixar o pedido.");
    } finally {
      if (vivo.current) setEnviando(false);
    }
  }

  return (
    <section aria-label="Pedidos à orquestradora" data-testid="caixa-pedidos" className="flex flex-col gap-2 rounded-xl bg-muted/50 p-3 text-[13px]">
      <h4 className="font-semibold">Pedidos à orquestradora</h4>
      {lista.length === 0 ? (
        <p className="text-muted-foreground">Nenhum pedido. O que você deixar aqui chega na próxima mensagem do Podium, mesmo com a orquestradora parada ou trocando de sessão.</p>
      ) : (
        <ul aria-label="Caixa de pedidos" className="flex flex-col gap-1">
          {lista.map((p) => (
            <li key={p.id} data-testid={`pedido-${p.id}`} className="flex flex-wrap items-start gap-2">
              <Badge data-testid={`pedido-estado-${p.id}`} className={cn(p.estado === "pendente" ? "border-wait text-wait-text" : "border-run/60 text-run")}>
                {p.estado === "pendente" ? "pendente" : "entregue"}
              </Badge>
              <span className="min-w-0 flex-1 whitespace-pre-wrap break-words">{p.texto}</span>
              <span className="text-[12px] text-muted-foreground" title={p.estado === "entregue" && p.entregue_em ? `Entregue em ${quando(p.entregue_em)}` : undefined}>
                {quando(p.criado_em)}
                {p.estado === "entregue" && p.entregue_em ? ` · entregue ${quando(p.entregue_em)}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
      {!encerrado && (
        <form
          className="flex flex-col gap-2"
          onSubmit={(ev) => {
            ev.preventDefault();
            void enviar();
          }}
        >
          <label className="flex flex-col gap-1">
            <span className="font-medium">Deixar um pedido</span>
            <textarea value={texto} onChange={(ev) => setTexto(ev.target.value)} rows={2} maxLength={4000} className="rounded-lg border border-border bg-card p-2" />
          </label>
          {erro && (
            <p role="alert" className="text-err">
              {erro}
            </p>
          )}
          <div>
            <Button type="submit" variant="primary" className={toque ? "min-h-[44px]" : ""} carregando={enviando} disabled={enviando || !texto.trim()}>
              Deixar pedido
            </Button>
          </div>
        </form>
      )}
    </section>
  );
}
