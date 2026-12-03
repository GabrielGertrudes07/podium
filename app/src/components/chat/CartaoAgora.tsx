// Plano 177: cartão "Agora" no chat. Responde "iai?" sem gastar turno: por executora, etapa, itens x/y, PR e CI, tempo parada e a
// estimativa (só com histórico). Nunca bloqueia: "Perguntar à orquestradora" envia o texto de verdade e Enter de novo também.
import type { Agora, AgoraFilha } from "@contrato/types";
import { Button } from "@/components/ui";
import { cn } from "@/lib/cn";
import { duracaoCurta, linhaEstimativa, rotuloCI } from "@/lib/chat/agora";

function Filha({ f }: { f: AgoraFilha }) {
  const ci = rotuloCI(f.ci);
  const estimativa = linhaEstimativa(f);
  const situacao = f.concluida ? "concluída" : f.encerrada ? "encerrada" : f.parada_ha_s && f.parada_ha_s > 0 ? `parada há ${duracaoCurta(f.parada_ha_s)}` : "trabalhando";
  const total = f.itens_total ?? 0;
  return (
    <li data-testid="agora-filha" data-filha={f.id} className="rounded-[14px] bg-muted/60 px-3 py-2 text-[13px]">
      <div className="flex items-baseline gap-2">
        <span className="min-w-0 flex-1 truncate font-medium">{f.title}</span>
        <span className="flex-none text-[12px] text-muted-foreground">{situacao}</span>
      </div>
      {f.etapa && <p className="mt-0.5 text-[12.5px] text-muted-foreground">Etapa: {f.etapa}</p>}
      <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px] text-muted-foreground">
        {total > 0 && <span data-testid="agora-itens">{f.itens_feitos ?? 0}/{total} itens</span>}
        {f.pr && <span>PR {f.pr}</span>}
        {ci && <span data-ci={ci.tom} className={cn(ci.tom === "ok" && "text-done", ci.tom === "falhou" && "text-err")}>{ci.texto}</span>}
        <span>rodando há {duracaoCurta(f.rodando_s)}</span>
      </p>
      {estimativa && <p data-testid="agora-estimativa" className="mt-0.5 text-[12px] text-muted-foreground">{estimativa}</p>}
    </li>
  );
}

export function CartaoAgora({ agora, onPerguntar, onFechar, className }: { agora: Agora; onPerguntar: () => void; onFechar: () => void; className?: string }) {
  return (
    <section data-testid="cartao-agora" aria-label="Como está agora" className={cn("rounded-[20px] border border-border bg-card px-4 py-3", className)}>
      <div className="flex items-center gap-2">
        <h3 className="min-w-0 flex-1 text-[13px] font-medium">Agora</h3>
        <button type="button" aria-label="Fechar o cartão Agora" onClick={onFechar} className="grid h-11 w-11 flex-none place-items-center rounded-full text-muted-foreground hover:bg-muted md:h-8 md:w-8">×</button>
      </div>
      <ul className="mt-1 flex flex-col gap-1.5">
        {agora.filhas.map((f) => <Filha key={f.id} f={f} />)}
      </ul>
      <div className="mt-2.5 flex flex-wrap items-center gap-2">
        <Button variant="primary" onClick={onPerguntar} className="min-h-[44px] md:min-h-[34px]">Perguntar à orquestradora</Button>
        <span className="text-[12px] text-muted-foreground">ou Enter de novo para enviar mesmo assim</span>
      </div>
    </section>
  );
}
