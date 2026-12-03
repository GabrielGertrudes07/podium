import { useCallback, useEffect, useState } from "react";
import type { Feed, FeedItem } from "@contrato/types";
import type { Api } from "@/lib/api";
import { dataHoraSP } from "@/lib/historico";
import { Button } from "./ui";

export type ApiFeed = Pick<Api, "feed" | "marcarFeedVisto">;

interface Props {
  api: ApiFeed;
  /** Abre o destino do item: "sessao/<id>", "fila" ou "funcionario/<id>". */
  onAbrir: (link: string) => void;
}

const ROTULO: Record<FeedItem["tipo"], string> = {
  sessao_concluida: "Concluída",
  sessao_encerrada: "Encerrada",
  sessao_rotacionada: "Rotacionada",
  pr: "PR",
  execucao: "Execução",
  fila: "Fila",
};

/**
 * "Aconteceu" (plano 158): o que mudou desde o último acesso deste dispositivo. Só lê o que o daemon já guarda (sem modelo);
 * "Marcar como visto" move a marca para o instante da leitura e a lista esvazia.
 */
export function FeedAconteceu({ api, onAbrir }: Props) {
  const [feed, setFeed] = useState<Feed | null>(null);
  const [erro, setErro] = useState("");
  const [marcando, setMarcando] = useState(false);

  const carregar = useCallback(async () => {
    try {
      setFeed(await api.feed());
      setErro("");
    } catch (e) {
      setErro((e as Error).message || "Não consegui ler o que aconteceu.");
    }
  }, [api]);

  useEffect(() => {
    void carregar();
  }, [carregar]);

  async function marcar() {
    if (!feed) return;
    setMarcando(true);
    try {
      await api.marcarFeedVisto(feed.agora);
      await carregar();
    } catch (e) {
      setErro((e as Error).message || "Não consegui marcar como visto.");
    } finally {
      setMarcando(false);
    }
  }

  const itens = feed?.itens ?? [];
  return (
    <div data-testid="feed-aconteceu" className="flex flex-col gap-2">
      <div className="flex items-center gap-2">
        <h3 className="text-[13px] font-semibold">Aconteceu</h3>
        {feed && <span className="text-[12px] text-muted-foreground">desde {dataHoraSP(feed.desde)}</span>}
        {itens.length > 0 && (
          <Button className="ml-auto min-h-[44px]" carregando={marcando} onClick={() => void marcar()}>
            Marcar como visto
          </Button>
        )}
      </div>
      {erro && (
        <p role="alert" className="text-[12px] text-err">
          {erro}
        </p>
      )}
      {feed && itens.length === 0 && (
        <p data-testid="feed-vazio" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">
          Nada novo desde a última vez.
        </p>
      )}
      {itens.length > 0 && (
        <ul aria-label="O que aconteceu" className="flex flex-col gap-2">
          {itens.map((i) => (
            <li key={`${i.tipo}-${i.id}`}>
              <button
                type="button"
                data-testid="feed-item"
                onClick={() => onAbrir(i.link)}
                className="flex min-h-[44px] w-full flex-col items-start gap-0.5 rounded-2xl border border-border bg-card px-4 py-2.5 text-left"
              >
                <span className="flex w-full items-center gap-2 text-[13px] font-medium">
                  <span className="rounded-full border border-border px-2 text-[11px] text-muted-foreground">{ROTULO[i.tipo]}</span>
                  <span className="min-w-0 flex-1 truncate">{i.titulo}</span>
                  <span className="text-[11px] text-muted-foreground">{dataHoraSP(i.em)}</span>
                </span>
                {i.detalhe && <span className="line-clamp-2 text-[12px] text-muted-foreground">{i.detalhe}</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
      {feed?.cortado && <p className="text-[12px] text-muted-foreground">Mostrando só os mais recentes.</p>}
      {feed && feed.gasto.length > 0 && (
        <p data-testid="feed-gasto" className="text-[12px] text-muted-foreground">
          Gasto no período: {feed.gasto.map((g) => `${g.conta} US$ ${g.usd.toFixed(2)}`).join(" · ")}
        </p>
      )}
    </div>
  );
}
