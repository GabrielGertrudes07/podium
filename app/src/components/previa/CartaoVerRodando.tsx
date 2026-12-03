// Plano 180: cartão de fim de trabalho: a sessão parou ou concluiu e o repositório declara [run]; um clique roda (ou reabre) o app.
// O erro de subida mostra o fim do log do processo (o que explica a queda).
import { useArtifacts } from "@/components/artifacts/ArtifactsProvider";
import type { UsoPreviaApp } from "@/hooks/usePreviaApp";

export function CartaoVerRodando({ sessionId, uso }: { sessionId: string; uso: UsoPreviaApp }) {
  const arts = useArtifacts();
  if (!uso.disponivel || !uso.previa) return null;
  const { previa, pendente, rodando } = uso;
  const abrir = (url: string | null) => url && arts.abrirPreviaApp(sessionId, url);
  return (
    <div data-testid="cartao-ver-rodando" className="mx-5 mb-2 mt-2 flex flex-wrap items-center gap-3 rounded-[20px] border border-border bg-card px-4 py-2.5 text-[13px]">
      <span className="min-w-0 flex-1">
        {rodando ? "O app deste worktree está rodando." : "Quer ver o resultado? Rodo o app deste worktree aqui dentro."}
      </span>
      <button
        type="button"
        disabled={pendente !== null}
        onClick={() => (rodando ? abrir(previa.url) : void uso.rodar().then(abrir))}
        className="inline-flex min-h-[44px] items-center rounded-full bg-primary px-4 text-[13px] font-medium text-primary-foreground disabled:opacity-60 md:min-h-[32px]"
      >
        {rodando ? "Ver rodando" : pendente === "subindo" ? "Subindo…" : "Rodar"}
      </button>
      {uso.erro && (
        <pre role="alert" data-testid="cartao-rodar-erro" className="max-h-40 w-full overflow-auto whitespace-pre-wrap rounded-[10px] bg-muted p-2 text-[12px] text-err">
          {uso.erro}
        </pre>
      )}
    </div>
  );
}
