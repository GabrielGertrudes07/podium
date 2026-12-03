// Painel lateral do chat (plano 168): "Progresso" (último TodoWrite). Não aparece sem tarefas.
// Desktop: coluna à direita, recolhível, estado lembrado por sessão. Celular: seção recolhível no topo (começa recolhida).
import { useMemo, useState } from "react";
import type { Entrada } from "@/lib/chat/estado";
import { derivarProgresso, type Progresso } from "@/lib/chat/progresso";

const chave = (id: string) => `podium.painel-progresso.${id}`;

export function lerAberto(id: string, padrao: boolean): boolean {
  try {
    const v = localStorage.getItem(chave(id));
    return v === null ? padrao : v === "1";
  } catch {
    return padrao;
  }
}

/** Deriva o progresso das entradas (memoizado pela referência da lista). */
export function useProgresso(entradas: Entrada[]): Progresso {
  return useMemo(() => derivarProgresso(entradas), [entradas]);
}

export function usePainelAberto(sessaoId: string, padrao: boolean): [boolean, (v: boolean) => void] {
  const [estado, setEstado] = useState(() => ({ id: sessaoId, aberto: lerAberto(sessaoId, padrao) }));
  const aberto = estado.id === sessaoId ? estado.aberto : lerAberto(sessaoId, padrao);
  function definir(v: boolean) {
    setEstado({ id: sessaoId, aberto: v });
    try {
      localStorage.setItem(chave(sessaoId), v ? "1" : "0");
    } catch {
      /* sem armazenamento: vale só nesta tela */
    }
  }
  return [aberto, definir];
}

export function BotaoPainel({ aberto, onAlternar }: { aberto: boolean; onAlternar: () => void }) {
  return (
    <button
      type="button"
      data-testid="painel-progresso-botao"
      aria-expanded={aberto}
      onClick={onAlternar}
      className="min-h-[28px] rounded-full px-3 text-[12px] text-muted-foreground hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
    >
      {aberto ? "Ocultar progresso" : "Progresso"}
    </button>
  );
}

const MARCA = { pendente: "○", andamento: "●", concluida: "✓" } as const;

export function ConteudoPainel({ progresso }: { progresso: Progresso }) {
  const { tarefas } = progresso;
  return (
    <div className="flex flex-col gap-4 text-[12.5px]">
      {tarefas.length > 0 && (
        <section aria-label="Progresso">
          <h3 className="mb-1.5 text-[12.5px] font-medium">Progresso</h3>
          <ul className="flex flex-col gap-1">
            {tarefas.map((t, i) => (
              <li key={i} data-testid="painel-tarefa" data-situacao={t.situacao} className={`flex gap-2 ${t.situacao === "concluida" ? "text-muted-foreground line-through" : t.situacao === "andamento" ? "font-medium" : "text-muted-foreground"}`}>
                <span aria-hidden="true" className={`flex-none ${t.situacao === "andamento" ? "text-run" : ""}`}>{MARCA[t.situacao]}</span>
                <span className="min-w-0 flex-1 break-words">{t.texto}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

/** Desktop: coluna lateral à direita do chat. Quem chama só a monta com conteúdo e aberta. */
export function ColunaPainel({ progresso }: { progresso: Progresso }) {
  return (
    <aside aria-label="Painel da sessão" data-testid="painel-progresso" className="w-[260px] flex-none overflow-y-auto border-l border-border p-4">
      <ConteudoPainel progresso={progresso} />
    </aside>
  );
}

/** Celular: seção recolhível no topo do chat (nasce recolhida para não empurrar a conversa). */
export function SecaoPainelCelular({ progresso, aberto, onAlternar }: { progresso: Progresso; aberto: boolean; onAlternar: () => void }) {
  return (
    <div data-testid="painel-progresso-celular" className="flex-none border-b border-border px-4 py-1">
      <button type="button" data-testid="painel-progresso-botao" aria-expanded={aberto} onClick={onAlternar} className="min-h-[44px] w-full text-left text-[13px] text-muted-foreground">
        Progresso{progresso.tarefas.length > 0 ? ` · ${progresso.tarefas.filter((t) => t.situacao === "concluida").length}/${progresso.tarefas.length}` : ""} {aberto ? "▴" : "▾"}
      </button>
      {aberto && <div className="max-h-[40vh] overflow-y-auto pb-2"><ConteudoPainel progresso={progresso} /></div>}
    </div>
  );
}
