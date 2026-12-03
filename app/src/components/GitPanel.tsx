import { useCallback, useEffect, useRef, useState } from "react";
import type { Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { GitBadges } from "./GitBadges";
import { selosDeGit } from "@/lib/git";
import { WorktreeRemoveDialog } from "./WorktreeRemoveDialog";
import { Button } from "./ui";
import { DeployCartao } from "./DeployCartao";
import { useIntervaloVisivel } from "@/hooks/useIntervaloVisivel";

const REFRESH_MS = 30_000; // o daemon guarda o git por até 30 s; perguntar mais seguido não traz nada novo

type Estado = "carregando" | "ok" | "erro";

/** Resumo de git/PR da sessão aberta: lê o detalhe (com PR) do daemon, mostra carregando, erro e degradado. */
export function GitPanel({ cfg, session, onChanged, onAbrirPR }: { cfg: DaemonConfig; session: Session; onChanged: () => void; onAbrirPR?: (url: string) => void }) {
  const [detalhe, setDetalhe] = useState<Session | null>(null);
  const [estado, setEstado] = useState<Estado>("carregando");
  const [erro, setErro] = useState("");
  const [removendo, setRemovendo] = useState(false);
  const vivo = useRef(true);
  const id = session.id;
  const status = session.status;

  const ler = useCallback(async () => {
    try {
      const s = await new Api(cfg).getSession(id);
      if (!vivo.current) return;
      setDetalhe(s);
      setEstado("ok");
    } catch (e) {
      if (!vivo.current) return;
      setErro((e as Error).message);
      setEstado("erro");
    }
  }, [cfg, id]);

  useEffect(() => {
    vivo.current = true;
    setDetalhe(null);
    setEstado("carregando");
    void ler();
    return () => {
      vivo.current = false;
    };
  }, [ler, status]);
  useIntervaloVisivel(() => void ler(), REFRESH_MS);

  // Enquanto o detalhe não chega (ou falha), vale o git que veio na lista: nunca some o que já se sabia.
  const git = detalhe?.git ?? session.git ?? null;
  // Plano 181: o cartão de deploy vive junto do git (o botão depende do PR mergeado) e aparece mesmo quando a faixa de git some.
  const cartao = <DeployCartao cfg={cfg} sessionId={id} git={git} encerrada={status === "encerrada"} />;
  const resolvido = estado === "ok" && detalhe !== null;
  if (resolvido && !git) return cartao; // pasta fora de repositório git: nada a mostrar
  if (!resolvido && !git && estado === "carregando") {
    return (
      <>
        <p role="status" data-testid="git-carregando" className="border-b border-border px-5 py-1.5 text-[12px] text-muted-foreground">Lendo git…</p>
        {cartao}
      </>
    );
  }
  // Plano 65: branch e "sem commit" saíram da vista (ficam no hover do título e nos Detalhes do ⋯). Sem o que mostrar (PR, ↑↓, worktree,
  // git parcial, erro ou botão de remover), a faixa some e o olho fica no título.
  const OMITIR = ["branch", "sujo", "ahead"] as const;
  if (selosDeGit(git, false, OMITIR).length === 0 && estado !== "erro" && !git?.worktree) return cartao; // plano 269: sem "Ver diff" e sem ↑N, a faixa só existe para PR, worktree, erro ou git parcial (o diff está no ⋯)
  return (
    <>
    <div data-testid="git-painel" className="flex flex-wrap items-center gap-2 border-b border-border px-5 py-1.5 text-[12px]">
      <GitBadges git={git} omitir={OMITIR} onAbrirPR={onAbrirPR && git?.pr ? () => onAbrirPR(git.pr!.url) : undefined} />
      {estado === "erro" && (
        <span role="alert" className="text-err">
          Não consegui ler o git agora ({erro}).{" "}
          <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => void ler()}>Tentar de novo</Button>
        </span>
      )}
      {git?.degradado && <span data-testid="git-degradado" className="text-aviso-texto">{git.degradado}</span>}
      <span className="flex-1" />
      {git?.worktree && (
        <Button className="min-h-[32px]" onClick={() => setRemovendo(true)}>Remover worktree</Button>
      )}
      {removendo && (detalhe ?? session) && (
        <WorktreeRemoveDialog
          cfg={cfg}
          session={{ ...(detalhe ?? session), git }}
          onClose={() => setRemovendo(false)}
          onRemoved={() => {
            setRemovendo(false);
            onChanged();
          }}
        />
      )}
    </div>
    {cartao}
    </>
  );
}
