import { tituloOuPadrao } from "@/lib/titulo";
import { useEffect, useMemo, useRef, useState } from "react";
import type { SearchHit } from "@contrato/types";
import type { Api } from "@/lib/api";
import { filtraAcoes, trechos, type Acao } from "@/lib/historico";
import { useDialog } from "@/hooks/useDialog";
import { cn } from "@/lib/cn";

interface Props {
  api: Pick<Api, "search">;
  acoes: Acao[];
  onAcao: (id: string) => void;
  /** Sessão viva: o pai seleciona. Encerrada: o pai abre o Histórico com `q` preenchida. */
  onSessao: (hit: SearchHit, q: string) => void;
  onClose: () => void;
  /** Atraso da busca ao digitar; os testes passam 0. */
  debounceMs?: number;
}

type Opcao = { tipo: "acao"; acao: Acao } | { tipo: "sessao"; hit: SearchHit };

const MIN_BUSCA = 2;

/** Paleta ⌘K: ações do app + busca global. Combobox ARIA: o foco fica no campo, a opção ativa vai em aria-activedescendant. */
export function CommandPalette({ api, acoes, onAcao, onSessao, onClose, debounceMs = 200 }: Props) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [buscando, setBuscando] = useState(false);
  const [erro, setErro] = useState("");
  const [ativa, setAtiva] = useState(0);
  const caixa = useRef<HTMLDivElement>(null);
  const campo = useRef<HTMLInputElement>(null);
  const geracao = useRef(0);
  const apiRef = useRef(api);
  apiRef.current = api;

  useDialog(caixa, onClose, false, campo);

  const termo = q.trim();
  useEffect(() => {
    const g = ++geracao.current;
    if ([...termo].length < MIN_BUSCA) {
      setHits([]);
      setBuscando(false);
      setErro("");
      return;
    }
    setBuscando(true);
    const t = setTimeout(
      () => {
        apiRef.current
          .search(termo)
          .then((r) => {
            if (g !== geracao.current) return;
            setHits(r);
            setErro("");
          })
          .catch((e: Error) => {
            if (g !== geracao.current) return;
            setHits([]);
            setErro(e.message || "A busca falhou.");
          })
          .finally(() => {
            if (g === geracao.current) setBuscando(false);
          });
      },
      Math.max(0, debounceMs),
    );
    return () => clearTimeout(t);
  }, [termo, debounceMs]);

  const opcoes = useMemo<Opcao[]>(() => [...filtraAcoes(acoes, q).map((acao) => ({ tipo: "acao", acao }) as Opcao), ...hits.map((hit) => ({ tipo: "sessao", hit }) as Opcao)], [acoes, q, hits]);
  useEffect(() => setAtiva((a) => Math.min(a, Math.max(0, opcoes.length - 1))), [opcoes.length]);
  useEffect(() => setAtiva(0), [q]);

  const idOpcao = (i: number) => `cp-op-${i}`;

  function escolher(o: Opcao | undefined) {
    if (!o) return;
    if (o.tipo === "acao") onAcao(o.acao.id);
    else onSessao(o.hit, termo);
  }

  function tecla(e: React.KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setAtiva((a) => (opcoes.length ? (a + 1) % opcoes.length : 0));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setAtiva((a) => (opcoes.length ? (a - 1 + opcoes.length) % opcoes.length : 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      escolher(opcoes[ativa]);
    }
  }

  const nAcoes = opcoes.filter((o) => o.tipo === "acao").length;

  return (
    <div className="fixed inset-0 z-50 grid place-items-start justify-items-center bg-black/50 p-4 pt-[12vh]" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={caixa} role="dialog" aria-modal="true" aria-label="Paleta de comandos" className="flex max-h-[80vh] w-full flex-col overflow-hidden rounded-[28px] border border-border bg-card shadow-lg sm:max-w-[480px]">
        <input
          ref={campo}
          role="combobox"
          aria-expanded={opcoes.length > 0}
          aria-controls="cp-lista"
          aria-autocomplete="list"
          aria-activedescendant={opcoes.length > 0 ? idOpcao(ativa) : undefined}
          aria-label="Buscar ações e sessões"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={tecla}
          maxLength={200}
          placeholder="Digite uma ação ou busque no histórico"
          className="h-12 w-full border-b border-border bg-transparent px-5 text-foreground placeholder:text-muted-foreground"
        />
        <ul id="cp-lista" role="listbox" aria-label="Resultados" className="scroll min-h-0 flex-1 overflow-y-auto p-2">
          {opcoes.map((o, i) => (
            <li
              key={o.tipo === "acao" ? `a-${o.acao.id}` : `s-${o.hit.session_id}`}
              id={idOpcao(i)}
              role="option"
              aria-selected={i === ativa}
              onMouseMove={() => setAtiva(i)}
              onClick={() => escolher(o)}
              className={cn("flex min-h-[44px] cursor-pointer flex-col justify-center rounded-2xl px-3 py-1.5", i === ativa && "bg-muted")}
            >
              {o.tipo === "acao" ? (
                <span className="flex items-center gap-2">
                  <span className="min-w-0 flex-1">{o.acao.rotulo}</span>
                  {o.acao.atalho && <kbd className="text-[11px] text-muted-foreground">{o.acao.atalho}</kbd>}
                </span>
              ) : (
                <>
                  <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-medium">{tituloOuPadrao(o.hit.title)}</span>
                    <span className="flex-none text-[11px] text-muted-foreground">{o.hit.status === "encerrada" ? "encerrada · abre no Histórico" : o.hit.status}</span>
                  </span>
                  <Trecho snippet={o.hit.snippet} />
                </>
              )}
            </li>
          ))}
        </ul>
        <div role="status" aria-live="polite" className="border-t border-border px-5 py-2 text-[12px] text-muted-foreground">
          {buscando
            ? "Buscando…"
            : erro
              ? <span className="text-err">{erro}</span>
              : opcoes.length === 0
                ? termo
                  ? `Nada para “${termo}”.`
                  : "Nada encontrado."
                : `${nAcoes} ${nAcoes === 1 ? "ação" : "ações"}, ${opcoes.length - nAcoes} ${opcoes.length - nAcoes === 1 ? "sessão" : "sessões"}. ↑↓ para escolher, Enter para abrir, Esc para fechar.`}
        </div>
      </div>
    </div>
  );
}

/** Trecho da busca: o conteúdo é dado de sessão, então vira texto puro; só o achado ganha destaque. */
function Trecho({ snippet }: { snippet: string }) {
  const partes = trechos(snippet);
  if (partes.length === 0) return null;
  return (
    <span className="truncate text-[12px] text-muted-foreground">
      {partes.map((p, i) => (p.achado ? <mark key={i} className="rounded bg-primary/25 px-0.5 text-foreground">{p.texto}</mark> : <span key={i}>{p.texto}</span>))}
    </span>
  );
}
