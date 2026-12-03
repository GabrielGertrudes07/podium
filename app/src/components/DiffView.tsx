import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { DiffArquivo, DiffLinha, DiffSessao, Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { cn } from "@/lib/cn";
import { avisoDoArquivo, chaveDaLinha, LIMITE_MENSAGEM, localDaLinha, montarPedidoDeComentarios, type ComentarioLinha } from "@/lib/chat/diff";
import { Modal } from "./Modal";
import { Button } from "./ui";

const STATUS: Record<string, string> = { modificado: "alterado", novo: "novo", removido: "removido", renomeado: "renomeado" };

/**
 * Diff da sessão com comentário por linha (plano 146). Lê o resumo por arquivo e carrega as linhas de UM arquivo por vez
 * (o celular não paga o diff inteiro). Os comentários ficam locais, de todos os arquivos, e saem juntos numa mensagem só
 * por POST /input (no modo chat, entra na fila se o turno estiver em andamento). Só o bloco do diff rola na horizontal.
 */
export function DiffView({ cfg, session, onClose, onEnviado }: { cfg: DaemonConfig; session: Session; onClose: () => void; onEnviado?: () => void }) {
  const [lista, setLista] = useState<DiffSessao | null>(null);
  const [erroLista, setErroLista] = useState("");
  const [indice, setIndice] = useState(0);
  const [linhasPorArquivo, setLinhas] = useState<Record<string, DiffArquivo | "carregando" | { erro: string }>>({});
  const [comentarios, setComentarios] = useState<Record<string, ComentarioLinha>>({});
  const [editando, setEditando] = useState<string | null>(null);
  const [rascunho, setRascunho] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erroEnvio, setErroEnvio] = useState("");
  const vivo = useRef(true);
  const id = session.id;

  useEffect(() => {
    vivo.current = true;
    return () => {
      vivo.current = false;
    };
  }, []);

  const lerLista = useCallback(async () => {
    setErroLista("");
    try {
      const d = await new Api(cfg).getGitDiff(id);
      if (vivo.current) setLista(d);
    } catch (e) {
      if (vivo.current) setErroLista((e as Error).message);
    }
  }, [cfg, id]);
  useEffect(() => void lerLista(), [lerLista]);

  const atual = lista?.arquivos[indice] ?? null;
  const caminhoAtual = atual?.caminho ?? null;
  const semConteudo = atual ? avisoDoArquivo({ ...atual, adicoes: 1 }) : null; // binário/omitido já vêm da lista: nem pede as linhas
  useEffect(() => {
    if (!caminhoAtual || semConteudo || linhasPorArquivo[caminhoAtual]) return;
    setLinhas((m) => ({ ...m, [caminhoAtual]: "carregando" }));
    new Api(cfg)
      .getGitDiff(id, caminhoAtual)
      .then((d) => vivo.current && setLinhas((m) => ({ ...m, [caminhoAtual]: d.arquivos[0] ?? { erro: "O arquivo não aparece mais no diff." } })))
      .catch((e: Error) => vivo.current && setLinhas((m) => ({ ...m, [caminhoAtual]: { erro: e.message } })));
  }, [cfg, id, caminhoAtual, semConteudo, linhasPorArquivo]);

  const lista_ = Object.values(comentarios);
  const pedido = montarPedidoDeComentarios(lista_);
  const total = lista_.filter((c) => c.comentario.trim() !== "").length;
  const grande = pedido.length > LIMITE_MENSAGEM;

  function abrirComentario(caminho: string, l: DiffLinha) {
    const k = `${caminho}\u0000${chaveDaLinha(l)}`;
    setRascunho(comentarios[k]?.comentario ?? "");
    setEditando(k);
  }
  function salvar(caminho: string, l: DiffLinha) {
    const k = `${caminho}\u0000${chaveDaLinha(l)}`;
    const texto = rascunho.trim();
    setComentarios((m) => {
      const { [k]: _, ...resto } = m;
      return texto ? { ...resto, [k]: { caminho, linha: l, comentario: texto } } : resto;
    });
    setEditando(null);
  }
  function remover(k: string) {
    setComentarios((m) => {
      const { [k]: _, ...resto } = m;
      return resto;
    });
    setEditando(null);
  }

  async function enviar() {
    if (total === 0 || grande || enviando) return;
    setEnviando(true);
    setErroEnvio("");
    try {
      await new Api(cfg).sendInput(id, pedido);
      onEnviado?.();
      onClose();
    } catch (e) {
      setErroEnvio((e as Error).message || "Não consegui enviar à sessão. Os comentários continuam aqui.");
      setEnviando(false);
    }
  }

  function aoTeclar(e: KeyboardEvent) {
    if (!((e.metaKey || e.ctrlKey) && e.key === "Enter")) return;
    e.preventDefault();
    if (editando === null) void enviar(); // fora da caixa de comentário, Cmd+Enter envia tudo; dentro, só guarda o comentário (botão Salvar)
  }

  const carregado = atual ? linhasPorArquivo[atual.caminho] : undefined;
  const arquivoComLinhas = carregado && carregado !== "carregando" && !("erro" in carregado) ? carregado : null;

  return (
    <Modal
      tamanho="lg"
      nome="Diff da sessão"
      titulo="Diff da sessão"
      descricao={lista ? `Contra ${lista.base} · ${lista.total} ${lista.total === 1 ? "arquivo" : "arquivos"}` : undefined}
      bloqueado={enviando}
      onClose={onClose}
      aviso={
        erroEnvio ? (
          <span role="alert" className="text-err">{erroEnvio}</span>
        ) : grande ? (
          <span role="alert" className="text-err">Os comentários passam do limite de uma mensagem: envie parte deles e depois o resto.</span>
        ) : lista && lista.nao_rastreados > 0 ? (
          `${lista.nao_rastreados} ${lista.nao_rastreados === 1 ? "arquivo novo ainda fora do git não aparece" : "arquivos novos ainda fora do git não aparecem"} aqui.`
        ) : undefined
      }
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onClose}>
          Fechar
        </Button>
      }
      direita={
        <Button variant="primary" disabled={total === 0 || grande} carregando={enviando} onClick={() => void enviar()} data-testid="diff-enviar">
          {total === 0 ? "Enviar comentários" : `Enviar ${total} ${total === 1 ? "comentário" : "comentários"}`}
        </Button>
      }
    >
      <div data-testid="diff-view" onKeyDown={aoTeclar}>
        {erroLista && (
          <p role="alert" className="rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
            Não consegui ler o diff ({erroLista}).{" "}
            <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => void lerLista()}>Tentar de novo</Button>
          </p>
        )}
        {!lista && !erroLista && <p role="status" className="py-4 text-muted-foreground">Lendo o diff…</p>}
        {lista && lista.arquivos.length === 0 && <p data-testid="diff-vazio" className="py-4 text-muted-foreground">Sem mudanças contra {lista.base}.</p>}
        {lista && lista.arquivos.length > 0 && (
          <>
            {lista.truncado && (
              <p role="status" data-testid="diff-truncado" className="mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
                O diff tem {lista.total} arquivos; mostro só os primeiros {lista.arquivos.length}.
              </p>
            )}
            <nav aria-label="Arquivos do diff" className="mb-2 flex items-center gap-2">
              <Button variant="ghost" aria-label="Arquivo anterior" disabled={indice === 0} onClick={() => setIndice((i) => i - 1)}>‹</Button>
              <label className="min-w-0 flex-1">
                <span className="sr-only">Arquivo</span>
                <select
                  data-testid="diff-arquivos"
                  value={indice}
                  onChange={(e) => { setIndice(Number(e.target.value)); setEditando(null); }}
                  className="min-h-[36px] w-full truncate rounded-full border border-border bg-background px-3 text-[12px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                >
                  {lista.arquivos.map((a, i) => {
                    const n = Object.values(comentarios).filter((c) => c.caminho === a.caminho).length;
                    return (
                      <option key={a.caminho} value={i}>
                        {a.caminho} (+{a.adicoes} −{a.remocoes}){n > 0 ? ` · ${n} ${n === 1 ? "comentário" : "comentários"}` : ""}
                      </option>
                    );
                  })}
                </select>
              </label>
              <Button variant="ghost" aria-label="Próximo arquivo" disabled={indice >= lista.arquivos.length - 1} onClick={() => setIndice((i) => i + 1)}>›</Button>
            </nav>
            {atual && (
              <section aria-label={atual.caminho}>
                <p className="mb-1 flex flex-wrap items-center gap-x-2 text-[12px]">
                  <span className="break-all font-medium">{atual.caminho}</span>
                  <span className="text-muted-foreground">
                    {STATUS[atual.status] ?? atual.status}
                    {atual.antigo ? ` (de ${atual.antigo})` : ""} · arquivo {indice + 1} de {lista.arquivos.length}
                  </span>
                </p>
                {semConteudo && <p data-testid="diff-aviso" role="status" className="rounded-2xl bg-muted px-3 py-2 text-[12px]">{avisoDoArquivo(atual)}</p>}
                {!semConteudo && carregado === "carregando" && <p role="status" className="py-3 text-muted-foreground">Lendo o arquivo…</p>}
                {!semConteudo && carregado && typeof carregado === "object" && "erro" in carregado && (
                  <p role="alert" className="text-err">Não consegui ler este arquivo ({carregado.erro}).</p>
                )}
                {arquivoComLinhas && (
                  <div data-testid="diff-bloco" className="scroll overflow-x-auto rounded-[14px] border border-border bg-background font-mono text-[12px]">
                    <div className="min-w-max">
                      {(arquivoComLinhas.linhas ?? []).map((l, i) => {
                        if (l.t === "@") {
                          return <div key={i} className="whitespace-pre bg-muted px-3 py-0.5 text-muted-foreground">{l.texto}</div>;
                        }
                        const k = `${arquivoComLinhas.caminho}\u0000${chaveDaLinha(l)}`;
                        const c = comentarios[k];
                        const n = l.t === "-" ? l.a : l.b;
                        return (
                          <div key={i} data-diff={l.t === "+" ? "add" : l.t === "-" ? "del" : "ctx"}>
                            <div className={cn("flex", l.t === "+" && "bg-run/15", l.t === "-" && "bg-err/15")}>
                              <button
                                type="button"
                                aria-label={`Comentar ${localDaLinha(arquivoComLinhas.caminho, l)}`}
                                onClick={() => abrirComentario(arquivoComLinhas.caminho, l)}
                                className="sticky left-0 z-[1] min-h-[28px] w-12 flex-none bg-background/90 px-2 text-right text-muted-foreground hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary max-sm:min-h-[36px]"
                              >
                                {n}
                              </button>
                              <span className="whitespace-pre pl-2 pr-3">{l.t === " " ? " " : l.t}{l.texto}</span>
                            </div>
                            {c && editando !== k && (
                              <div className="sticky left-0 w-[min(34rem,calc(100vw-5.5rem))] border-l-2 border-primary bg-card px-3 py-1.5 font-sans">
                                <p data-testid="diff-comentario" className="whitespace-pre-wrap break-words">{c.comentario}</p>
                                <p className="mt-1 flex gap-2">
                                  <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => abrirComentario(arquivoComLinhas.caminho, l)}>Editar</Button>
                                  <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => remover(k)}>Remover</Button>
                                </p>
                              </div>
                            )}
                            {editando === k && (
                              <div className="sticky left-0 w-[min(34rem,calc(100vw-5.5rem))] border-l-2 border-primary bg-card px-3 py-2 font-sans">
                                <textarea
                                  autoFocus
                                  aria-label={`Comentário em ${localDaLinha(arquivoComLinhas.caminho, l)}`}
                                  value={rascunho}
                                  onChange={(e) => setRascunho(e.target.value)}
                                  onKeyDown={(e) => {
                                    if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                                      e.preventDefault();
                                      e.stopPropagation();
                                      salvar(arquivoComLinhas.caminho, l);
                                    }
                                  }}
                                  rows={3}
                                  className="w-full resize-y rounded-xl border border-border bg-background p-2 text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                                />
                                <p className="mt-1 flex gap-2">
                                  <Button variant="primary" className="!px-3 !py-0.5" onClick={() => salvar(arquivoComLinhas.caminho, l)}>Salvar</Button>
                                  <Button variant="ghost" className="!px-2 !py-0.5" onClick={() => setEditando(null)}>Cancelar</Button>
                                </p>
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
              </section>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}
