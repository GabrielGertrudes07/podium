// Plano 180: botão "Rodar" do cabeçalho da sessão. Parada: sobe o app do worktree e o mostra no painel de prévia; rodando: "Ver rodando"
// reabre o painel e "Parar" derruba o processo. Sem [run] no .podium/worktree.toml (ou daemon antigo), não aparece.
import { useArtifacts } from "@/components/artifacts/ArtifactsProvider";
import { cn } from "@/lib/cn";
import type { UsoPreviaApp } from "@/hooks/usePreviaApp";

const BASE = "inline-flex h-11 flex-none items-center justify-center rounded-full border border-border px-3 text-[12px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:cursor-not-allowed disabled:opacity-60 md:h-8";

export function BotaoRodar({ sessionId, uso }: { sessionId: string; uso: UsoPreviaApp }) {
  const arts = useArtifacts();
  if (!uso.disponivel || !uso.previa) return null;
  const { previa, pendente, rodando } = uso;
  const abrir = (url: string | null) => url && arts.abrirPreviaApp(sessionId, url);
  return (
    <span data-testid="botao-rodar" className="inline-flex flex-none items-center gap-1.5">
      {rodando ? (
        <>
          <button type="button" onClick={() => abrir(previa.url)} title={`App rodando em ${previa.url}`} className={cn(BASE, "text-foreground")}>
            Ver rodando
          </button>
          <button type="button" onClick={() => void uso.parar().then(() => arts.abrirPreviaApp(sessionId, null))} disabled={pendente !== null} title="Derruba o app deste worktree" className={BASE}>
            {pendente === "parando" ? "Parando…" : "Parar"}
          </button>
        </>
      ) : (
        <button type="button" onClick={() => void uso.rodar().then(abrir)} disabled={pendente !== null} title={`Roda no worktree: ${previa.comando}`} className={BASE}>
          {pendente === "subindo" ? "Subindo…" : "Rodar"}
        </button>
      )}
      {uso.erro && (
        <span role="alert" data-testid="rodar-erro" title={uso.erro} className="max-w-[260px] truncate text-[12px] text-err">
          {uso.erro.split("\n")[0]}
        </span>
      )}
    </span>
  );
}
