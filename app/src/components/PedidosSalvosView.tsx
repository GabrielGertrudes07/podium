// Plano 111: edição dos pedidos salvos (atalhos /pedido do compositor). Tela nova e independente das preferências (91.11):
// a ligação no menu de Ajustes vem depois do merge do 91.11.
import { useEffect, useMemo, useState } from "react";
import type { PedidoSalvo } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { Button } from "@/components/ui";

export function PedidosSalvosView({ cfg }: { cfg: DaemonConfig }) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const [lista, setLista] = useState<PedidoSalvo[] | null>(null);
  const [msg, setMsg] = useState("");

  useEffect(() => {
    api.getPedidosSalvos().then(setLista).catch(() => setMsg("Não consegui carregar os pedidos."));
  }, [api]);

  if (!lista) return <p className="p-4 text-[13px] text-muted-foreground">{msg || "Carregando…"}</p>;
  const muda = (i: number, p: Partial<PedidoSalvo>) => setLista(lista.map((x, j) => (j === i ? { ...x, ...p } : x)));

  async function salvar() {
    setMsg("");
    try {
      setLista(await api.putPedidosSalvos((lista ?? []).map(({ atalho, texto }) => ({ atalho: atalho.trim(), texto }))));
      setMsg("Salvo.");
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "Não consegui salvar.");
    }
  }

  return (
    <section aria-label="Pedidos salvos" className="flex flex-col gap-3 p-4">
      <p className="text-[12.5px] text-muted-foreground">Digite /atalho no compositor para inserir o texto. Variáveis: {"{pr}"}, {"{plano}"}, {"{estado}"}; sem valor na sessão, ficam escritas no texto.</p>
      {lista.map((p, i) => (
        <div key={i} className="flex flex-col gap-1.5 rounded-[14px] border border-border p-3">
          <input aria-label={`Atalho ${i + 1}`} value={p.atalho} onChange={(e) => muda(i, { atalho: e.target.value })} placeholder="atalho (sem espaço)" className="rounded-md border border-border bg-background px-2 py-1.5 font-mono text-[13px]" />
          <textarea aria-label={`Texto ${i + 1}`} value={p.texto} onChange={(e) => muda(i, { texto: e.target.value })} rows={3} className="rounded-md border border-border bg-background px-2 py-1.5 text-[13px]" />
          <Button type="button" variant="ghost" onClick={() => setLista(lista.filter((_, j) => j !== i))}>Remover</Button>
        </div>
      ))}
      <div className="flex items-center gap-2">
        <Button type="button" variant="ghost" onClick={() => setLista([...lista, { atalho: "", texto: "" }])}>Adicionar pedido</Button>
        <Button type="button" onClick={() => void salvar()}>Salvar</Button>
        {msg && <span role="status" className="text-[12.5px] text-muted-foreground">{msg}</span>}
      </div>
    </section>
  );
}
