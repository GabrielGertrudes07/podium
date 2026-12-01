import { useCallback, useEffect, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { comWorktree } from "@/lib/git";
import { GitBadges } from "./GitBadges";
import { WorktreeRemoveDialog } from "./WorktreeRemoveDialog";
import { Button } from "./ui";

/**
 * Worktrees pendentes (plano 63, E): o daemon já remove sozinho o de sessão encerrada com PR mergeado e sem alteração real;
 * o que sobra (alteração não commitada, commit fora de PR, arquivo ignorado que não se recria) aparece só aqui, recolhido,
 * no fim do Histórico, nunca na lista de sessões. Fica escondido se não há nenhum.
 * `assinatura` muda quando alguma sessão muda de status, para reler a lista.
 */
export function WorktreesEncerrados({ cfg, assinatura, onChanged }: { cfg: DaemonConfig; assinatura: string; onChanged: () => void }) {
  const [itens, setItens] = useState<Session[]>([]);
  const [erro, setErro] = useState("");
  const [alvo, setAlvo] = useState<Session | null>(null);
  const vivo = useRef(true);

  const ler = useCallback(async () => {
    try {
      const todas = await new Api(cfg).listSessions({ status: "encerrada" });
      if (!vivo.current) return;
      setItens(comWorktree(todas));
      setErro("");
    } catch (e) {
      if (!vivo.current) return;
      setErro((e as Error).message);
    }
  }, [cfg]);

  useEffect(() => {
    vivo.current = true;
    void ler();
    return () => {
      vivo.current = false;
    };
  }, [ler, assinatura]);

  if (itens.length === 0 && !erro) return null;
  return (
    <details aria-label="Worktrees pendentes" className="mt-3 border-t border-border px-1 pb-3 pt-2">
      <summary className="cursor-pointer select-none pb-1 text-[11px] font-normal text-muted-foreground">Worktrees pendentes ({itens.length})</summary>
      {erro && (
        <p role="alert" className="text-[12px] text-err">
          Não consegui listar: {erro}{" "}
          <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => void ler()}>Tentar de novo</Button>
        </p>
      )}
      {itens.map((s) => (
        <div key={s.id} data-worktree-de={s.id} className="mb-1.5 rounded-2xl border border-border p-2.5">
          <p className="truncate font-medium">{s.title}</p>
          <GitBadges git={s.git} compacto className="mt-1" />
          <p className="mt-1 text-[11px] text-muted-foreground">
            {s.git?.worktree?.removable ? "Limpo e mergeado: pode remover." : `Ainda não: ${s.git?.worktree?.blockers.join("; ") || "sem leitura do git"}.`}
          </p>
          <Button className="mt-1.5 min-h-[36px]" onClick={() => setAlvo(s)}>Remover worktree…</Button>
        </div>
      ))}
      {alvo && (
        <WorktreeRemoveDialog
          cfg={cfg}
          session={alvo}
          onClose={() => setAlvo(null)}
          onRemoved={() => {
            setAlvo(null);
            void ler();
            onChanged();
          }}
        />
      )}
    </details>
  );
}
