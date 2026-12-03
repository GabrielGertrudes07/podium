// Cartão do esforço no chat da orquestradora (plano 67C, fluxo do 59B): o plano/corte para aprovar aparece na conversa com o
// MESMO cartão da tela Esforços (a decisão é a mesma rota, com `version` e confirmação crítica). Decidido vira uma linha.
import type { Esforco } from "@contrato/types";
import { Aprovacao } from "@/components/AprovacaoEsforco";
import { precisaDoDono } from "@/lib/esforco";
import { Api, type DaemonConfig } from "@/lib/api";
import { useMemo } from "react";
import { CartaoDecisao } from "./CartaoDecisao";

function rotuloDecisao(d: string, by: string): string {
  const quem = by === "dono" ? "por você" : by === "daemon" ? "automaticamente" : "";
  const verbo = d === "aprovar" ? "Plano aprovado" : d === "ajustar" ? "Ajuste pedido ao plano" : "Plano recusado";
  return `${verbo}${quem ? ` ${quem}` : ""}`;
}

export function EsforcosNoChat({ cfg, esforcos, onAtualizado, onReload }: { cfg: DaemonConfig; esforcos: Esforco[]; onAtualizado: (e: Esforco) => void; onReload: () => void }) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const pendentes = esforcos.filter(precisaDoDono);
  // Só as 3 últimas linhas: o resto fica na aba Esforços (o bloco não pode crescer para sempre).
  const decididos = esforcos.filter((e) => !precisaDoDono(e) && e.approvals?.length > 0).slice(-3);
  if (pendentes.length === 0 && decididos.length === 0) return null;
  return (
    <div data-testid="esforcos-no-chat" className="flex flex-col gap-2">
      {decididos.map((e) => {
        const a = e.approvals[e.approvals.length - 1];
        return (
          <p key={e.id} data-testid="esforco-decidido" className="flex items-center gap-2 text-[13px] text-muted-foreground">
            <span aria-hidden="true" className={a.decision === "aprovar" ? "text-run" : "text-err"}>{a.decision === "aprovar" ? "✓" : "✗"}</span>
            {rotuloDecisao(a.decision, a.by)}: {e.title}
          </p>
        );
      })}
      {pendentes.map((e) => (
        <CartaoDecisao key={e.id} testid="esforco-pendente" titulo={e.title} rotulo="Esforço para aprovar">
          <Aprovacao e={e} api={api} onAtualizado={onAtualizado} onReload={onReload} toque rodapeFixo />
        </CartaoDecisao>
      ))}
    </div>
  );
}
