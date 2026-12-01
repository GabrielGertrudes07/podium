// Ferramentas do chat (plano 67B, decisão do dono): UMA linha recolhida por ferramenta (ícone, verbo, alvo, estado) que
// expande ao clicar. Edit/Write mostram o diff; Bash, o comando e a saída cortada em 200 linhas; leituras seguidas viram
// "Leu N arquivos" com a lista. O conteúdo vem do agente: sempre texto puro.
import { useMemo, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { alvoDaLeitura, cortarSaida, diffDaFerramenta, rotuloFerramenta, SAIDA_MAX_LINHAS, type DiffArquivo } from "@/lib/chat/ferramentas";
import { diffDeLinhas } from "@/lib/chat/diff";
import type { Bloco, Entrada } from "@/lib/chat/estado";
import type { QueueItem } from "@contrato/types";
import { pedidoDaFerramenta, textoDoPedido } from "@/lib/chat/pedidoFerramenta";

type Ferramenta = Extract<Entrada, { tipo: "tool" }>;

function Icone({ nome }: { nome: string }) {
  const base = { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round" as const, strokeLinejoin: "round" as const, "aria-hidden": true, className: "h-3.5 w-3.5 flex-none" };
  if (nome === "Bash") return (<svg {...base}><polyline points="4 17 10 11 4 5" /><line x1="12" y1="19" x2="20" y2="19" /></svg>);
  if (nome === "Edit" || nome === "MultiEdit" || nome === "Write" || nome === "NotebookEdit") return (<svg {...base}><path d="M12 20h9" /><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" /></svg>);
  if (nome === "Agent" || nome === "Task") return (<svg {...base}><circle cx="12" cy="8" r="3" /><path d="M5 20a7 7 0 0 1 14 0" /></svg>);
  if (nome === "Grep" || nome === "Glob" || nome === "WebSearch") return (<svg {...base}><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg>);
  return (<svg {...base}><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z" /><path d="M14 2v4a2 2 0 0 0 2 2h4" /></svg>);
}

/** Plano 41: a ferramenta fez um pedido ao dono. Pendente diz "aguardando você" (não ✓); decidido, o resultado. */
function EstadoDoPedido({ item }: { item: QueueItem }) {
  const { texto, tom } = textoDoPedido(item);
  return (
    <span data-testid="pedido-da-ferramenta" data-tom={tom} className={cn("flex-none text-[11.5px]", tom === "espera" ? "text-wait-text" : tom === "ok" ? "text-run" : "text-muted-foreground")}>
      {texto}
    </span>
  );
}

/** Plano 79 (F): estado em texto, não só ícone. Rodando e falhou dizem a palavra; o ✓ de concluído fica quieto (é o estado normal). */
function Estado({ status, corrigida = false }: { status: Ferramenta["status"]; corrigida?: boolean }) {
  if (status === "running")
    return (
      <span role="status" aria-label="Em andamento" className="flex flex-none items-center gap-1.5 text-[11.5px]">
        <span aria-hidden="true" className="anim-spin inline-block h-3 w-3 rounded-full border-2 border-muted-foreground border-t-transparent" />
        <span aria-hidden="true">rodando</span>
      </span>
    );
  if (status === "waiting") return <span className="flex-none text-[11.5px] text-wait-text">espera você</span>;
  if (status === "error" && corrigida)
    return (
      <span data-testid="erro-corrigido" aria-label="Erro, o agente tentou de novo" title="A chamada falhou e o agente corrigiu no passo seguinte" className="flex-none text-[11.5px] text-wait-text">
        <span aria-hidden="true">erro, o agente tentou de novo</span>
      </span>
    );
  if (status === "error")
    return (
      <span aria-label="Falhou" title="Falhou" className="flex-none text-[11.5px] text-err">
        <span aria-hidden="true">✗ falhou</span>
      </span>
    );
  return <span aria-label="Concluído" title="Concluído" className="flex-none text-run">✓</span>;
}

function Linha({ aberto, onClick, children, id }: { aberto: boolean; onClick: () => void; children: ReactNode; id: string }) {
  return (
    <button
      type="button"
      aria-expanded={aberto}
      aria-controls={id}
      onClick={onClick}
      className="-ml-2 flex min-h-[44px] w-full items-center gap-2 rounded-full py-0.5 pl-2 pr-2.5 text-left text-[13px] text-muted-foreground hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[30px]"
    >
      {children}
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={cn("ml-auto h-3.5 w-3.5 flex-none opacity-55 transition-transform motion-reduce:transition-none", aberto && "rotate-90")}>
        <path d="m9 6 6 6-6 6" />
      </svg>
    </button>
  );
}

function Pre({ children, className }: { children: ReactNode; className?: string }) {
  return <pre className={cn("m-0 overflow-x-auto whitespace-pre px-3 py-2 font-mono text-[12px] leading-[1.6]", className)}>{children}</pre>;
}

export function DiffBloco({ d }: { d: DiffArquivo }) {
  return (
    <div data-testid="diff" className="overflow-hidden">
      <div className="border-b border-border px-3 py-1 text-[11.5px] text-muted-foreground">
        {d.arquivo || "arquivo"}
        {d.novo ? " · arquivo novo" : ""}
      </div>
      <pre className="m-0 overflow-x-auto py-2 font-mono text-[12px] leading-[1.6]">
        {d.linhas.map((l, i) => (
          <span key={i} data-diff={l.t === "+" ? "add" : l.t === "-" ? "del" : "ctx"} className={cn("block whitespace-pre px-3", l.t === "+" && "bg-run/15", l.t === "-" && "bg-err/15")}>
            <span aria-hidden="true" className="inline-block w-3.5 select-none text-muted-foreground">{l.t === " " ? "" : l.t}</span>
            {l.texto}
          </span>
        ))}
      </pre>
    </div>
  );
}

function Saida({ texto }: { texto: string }) {
  const [tudo, setTudo] = useState(false);
  const c = useMemo(() => cortarSaida(texto), [texto]);
  if (!texto) return <p className="px-3 py-2 text-[12px] text-muted-foreground">Sem saída.</p>;
  return (
    <>
      <Pre>{tudo ? texto : c.texto}</Pre>
      {c.cortou && !tudo && (
        <button type="button" onClick={() => setTudo(true)} className="m-2 min-h-[44px] rounded-full md:min-h-[32px] px-3 text-[12px] text-primary hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary">
          Mostrar tudo ({c.total} linhas; aparecem as primeiras {SAIDA_MAX_LINHAS})
        </button>
      )}
    </>
  );
}

function Detalhe({ f }: { f: Ferramenta }) {
  const diff = useMemo(() => diffDaFerramenta(f.name, f.input, diffDeLinhas), [f.name, f.input]);
  const entrada = (f.input ?? {}) as Record<string, unknown>;
  if (diff) {
    return (
      <>
        <DiffBloco d={diff} />
        {f.status === "error" && f.output && <Pre className="border-t border-border text-err">{f.output}</Pre>}
      </>
    );
  }
  if (f.name === "Bash") {
    return (
      <>
        <Pre className="border-b border-border">
          <span aria-hidden="true" className="select-none text-muted-foreground">$ </span>
          {typeof entrada.command === "string" ? entrada.command : ""}
        </Pre>
        <Saida texto={f.output} />
      </>
    );
  }
  if (f.name === "Agent" || f.name === "Task") {
    return (
      <>
        {typeof entrada.prompt === "string" && <Pre className="whitespace-pre-wrap border-b border-border">{entrada.prompt}</Pre>}
        <Saida texto={f.output} />
      </>
    );
  }
  const json = JSON.stringify(f.input ?? {}, null, 2);
  return (
    <>
      <Pre>{json === "{}" ? "" : json}</Pre>
      {f.output && <Pre className="whitespace-pre-wrap border-t border-border">{f.output}</Pre>}
    </>
  );
}

const CAIXA = "mb-2.5 ml-3.5 mt-1 overflow-hidden rounded-[14px] border border-border bg-background font-mono text-[12px]";

export function LinhaDeFerramenta({ f, corrigida = false, pedido }: { f: Ferramenta; corrigida?: boolean; pedido?: QueueItem }) {
  const [aberto, setAberto] = useState(false);
  const r = rotuloFerramenta(f.name, f.input);
  const id = `ferr-${f.id}`;
  return (
    <div data-testid="linha-ferramenta" data-tool={f.name} data-status={f.status}>
      <Linha aberto={aberto} onClick={() => setAberto((v) => !v)} id={id}>
        <Icone nome={f.name} />
        <span className="whitespace-nowrap">{r.verbo}</span>
        {r.alvo && <span className={cn("min-w-0 truncate text-foreground/80", r.texto ? "text-[13px]" : "font-mono text-[12px]")}>{r.alvo}</span>}
        {pedido && !(f.status === "running" && pedido.status !== "pendente") ? <EstadoDoPedido item={pedido} /> : <Estado status={f.status} corrigida={corrigida} />}
      </Linha>
      {aberto && (
        <div id={id} className={CAIXA}>
          <Detalhe f={f} />
        </div>
      )}
    </div>
  );
}

export function LinhaLeu({ ferramentas, corrigidas }: { ferramentas: Ferramenta[]; corrigidas?: Set<string> }) {
  const [aberto, setAberto] = useState(false);
  const n = ferramentas.length;
  const algumaRodando = ferramentas.some((f) => f.status === "running");
  const falhou = ferramentas.some((f) => f.status === "error" && !corrigidas?.has(f.id));
  const id = `leu-${ferramentas[0]?.id}`;
  const rotulo = n === 1 ? rotuloFerramenta(ferramentas[0].name, ferramentas[0].input) : null;
  return (
    <div data-testid="linha-leu" data-n={n}>
      <Linha aberto={aberto} onClick={() => setAberto((v) => !v)} id={id}>
        <Icone nome="Read" />
        {rotulo ? (
          <>
            <span className="whitespace-nowrap">{rotulo.verbo}</span>
            {rotulo.alvo && <span className="min-w-0 truncate font-mono text-[12px] text-foreground/80">{rotulo.alvo}</span>}
          </>
        ) : (
          <span className="whitespace-nowrap">{algumaRodando ? `Lendo ${n} arquivos` : `Leu ${n} arquivos`}</span>
        )}
        {algumaRodando ? <Estado status="running" /> : <Estado status={falhou ? "error" : "ok"} />}
      </Linha>
      {aberto && (
        <div id={id} className={cn(CAIXA, "px-3 py-1.5")}>
          {ferramentas.map((f) => (
            <div key={f.id} className="py-0.5 text-foreground/85">
              {alvoDaLeitura(f.name, f.input) || f.name}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** `pedidos`: os itens da fila desta sessão (pendentes e decididos conhecidos), para ligar a linha ao pedido que ela fez (plano 41). */
export function GrupoDeFerramentas({ bloco, corrigidas, pedidos }: { bloco: Extract<Bloco, { tipo: "ferramentas" }>; corrigidas?: Set<string>; pedidos?: QueueItem[] }) {
  return (
    <div data-testid="grupo-ferramentas" className="my-0.5 flex flex-col">
      {bloco.itens.map((i) => (i.tipo === "leu" ? <LinhaLeu key={i.key} ferramentas={i.ferramentas} corrigidas={corrigidas} /> : <LinhaDeFerramenta key={i.key} f={i} corrigida={corrigidas?.has(i.id)} pedido={pedidos?.length ? pedidoDaFerramenta(i, pedidos) : undefined} />))}
    </div>
  );
}
