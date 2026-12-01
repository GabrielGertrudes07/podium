// Cartões de decisão do chat (plano 67C): permissão, pergunta e plano para aprovar. São o MESMO item da fila "Precisa de você":
// decidir aqui ou lá fecha nos dois (o daemon manda ask_resolved e o cartão vira uma linha). O texto do agente é sempre texto
// puro (o React escapa); o app nunca interpreta o `raw` das sugestões de "Permitir sempre".
import { useMemo, useState, type ReactNode } from "react";
import type { ChatAskEvent, ChatQuestion, ChatResolved, DecideRequest } from "@contrato/types";
import { cn } from "@/lib/cn";
import { alternarOpcao, alternarOutro, erroDaDecisao, escreverOutro, montarRespostas, permissoesEscolhidas, previaEmFoco, respondida, textoResolvido, todasRespondidas, type RespostasPergunta } from "@/lib/chat/decisao";
import { diffDeLinhas } from "@/lib/chat/diff";
import { arquivoDaFerramenta, diffDaFerramenta, fraseDaPermissao } from "@/lib/chat/ferramentas";
import { Markdown } from "./Markdown";
import { DiffBloco } from "./LinhaFerramenta";

export type ExtraDecisao = Omit<DecideRequest, "decision">;
export type ResultadoDecisao = { ok: boolean; erro?: string } | boolean | undefined | void;

export interface AcoesAsk {
  /** Decide o item da fila. Falha devolve o texto do erro para o próprio cartão (nada de erro global). */
  decidir: (queueId: string, decisao: "aprovar" | "negar", extra?: ExtraDecisao) => Promise<ResultadoDecisao> | ResultadoDecisao;
  abrirFila: () => void;
}

export function mensagemDeErro(e: unknown): string {
  const a = e as { code?: string; message?: string };
  return erroDaDecisao(a?.code, a?.message);
}

const BOTAO = "inline-flex min-h-[44px] items-center justify-center rounded-full px-4 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50 md:min-h-[34px]";
const PRIMARIO = cn(BOTAO, "bg-primary text-primary-foreground");
const SECUNDARIO = cn(BOTAO, "border border-border hover:bg-muted");

function hora(ts: string): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", hour: "2-digit", minute: "2-digit" }).format(t);
}

/** O casco comum: cor `wait`, "Precisa de você", título, corpo e erro. */
export function CartaoDecisao({ titulo, children, erro, testid = "ask-aberto", rotulo, dica }: { titulo: string; children: ReactNode; erro?: string; testid?: string; rotulo?: string; dica?: string }) {
  return (
    <section data-testid={testid} aria-label={rotulo ?? titulo} className="rounded-[22px] border border-wait/50 bg-popover px-4 py-3.5">
      <p className="text-[12px] font-medium text-wait-text">Precisa de você</p>
      <h3 title={dica} className="mb-1 mt-1.5 text-[15px] font-semibold leading-snug">
        {titulo}
      </h3>
      {children}
      {erro && (
        <p role="alert" data-testid="ask-erro" className="mt-2 text-[12.5px] text-err">
          {erro}
        </p>
      )}
    </section>
  );
}

/** O cartão já decidido: uma linha ("✓ Permitido por você · 14:02"). */
export function CartaoResolvido({ ask, resolvido, ts }: { ask: ChatAskEvent; resolvido: ChatResolved; ts: string }) {
  const aprovou = resolvido.decision === "aprovar";
  return (
    <p data-testid="ask-resolvido" className="flex items-center gap-2 text-[13px] text-muted-foreground">
      <span aria-hidden="true" className={aprovou ? "text-run" : "text-err"}>{aprovou ? "✓" : "✗"}</span>
      {textoResolvido(ask, resolvido)} · {hora(ts)}
    </p>
  );
}

/** Uma decisão por clique: durante o envio os botões ficam parados; erro volta para o cartão; sucesso mantém parado até o ask_resolved. */
function useDecisao(acoes: AcoesAsk, queueId: string) {
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  async function decidir(decisao: "aprovar" | "negar", extra?: ExtraDecisao) {
    if (ocupado) return;
    setOcupado(true);
    setErro("");
    try {
      const r = await (extra ? acoes.decidir(queueId, decisao, extra) : acoes.decidir(queueId, decisao));
      if (r === false) {
        setErro("Não consegui registrar a decisão. Tente de novo.");
        setOcupado(false);
      } else if (r && typeof r === "object" && r.ok === false) {
        setErro(r.erro ?? "Não consegui registrar a decisão. Tente de novo.");
        setOcupado(false);
      }
      // sucesso: o ask_resolved troca o cartão pela linha; até lá os botões ficam parados (clique repetido não reenvia)
    } catch (e) {
      setErro(mensagemDeErro(e));
      setOcupado(false);
    }
  }
  return { ocupado, erro, decidir };
}

function Preview({ ask }: { ask: ChatAskEvent }) {
  const input = (ask.input ?? {}) as Record<string, unknown>;
  const comando = typeof input.command === "string" ? input.command : "";
  const diff = useMemo(() => (ask.tool ? diffDaFerramenta(ask.tool, ask.input, diffDeLinhas) : null), [ask.tool, ask.input]);
  const arquivo = arquivoDaFerramenta(ask.tool, ask.input);
  return (
    <>
      {!comando && arquivo && (
        <p className="mb-2 text-[12.5px] text-muted-foreground">
          Arquivo: <code data-testid="permissao-arquivo" className="break-all font-mono text-foreground">{arquivo}</code>
        </p>
      )}
      {ask.description && <p className="mb-2 text-[13px] text-muted-foreground">{ask.description}</p>}
      {comando && (
        <pre aria-label="Comando exato" className="mb-2 overflow-x-auto whitespace-pre-wrap break-all rounded-[14px] border border-border bg-background px-3 py-2 font-mono text-[12.5px]">
          {comando}
        </pre>
      )}
      {!comando && diff && (
        <div className="mb-2 max-h-[280px] overflow-y-auto rounded-[14px] border border-border bg-background">
          <DiffBloco d={diff} />
        </div>
      )}
      {ask.blocked_path && (
        <p className="mb-2 text-[12.5px] text-muted-foreground">
          Caminho bloqueado: <code className="font-mono">{ask.blocked_path}</code>
        </p>
      )}
    </>
  );
}

export function CartaoPermissao({ ask, acoes }: { ask: ChatAskEvent; acoes: AcoesAsk }) {
  const { ocupado, erro, decidir } = useDecisao(acoes, ask.queue_id);
  const sugestoes = ask.suggestions ?? [];
  const [destino, setDestino] = useState(0);
  const [motivoAberto, setMotivoAberto] = useState(false);
  const [motivo, setMotivo] = useState("");
  return (
    <CartaoDecisao titulo={fraseDaPermissao(ask.tool)} dica={ask.tool ? `Ferramenta: ${ask.tool}` : undefined} erro={erro} rotulo="Pedido de permissão">
      <Preview ask={ask} />
      {sugestoes.length > 1 && (
        <fieldset className="mb-2 rounded-[14px] border border-border px-3 py-2">
          <legend className="px-1 text-[12px] text-muted-foreground">“Permitir sempre” vale para…</legend>
          {sugestoes.map((s, i) => (
            <label key={i} className="flex min-h-[44px] cursor-pointer items-center gap-2 text-[13px] md:min-h-[30px]">
              <input type="radio" name={`dest-${ask.queue_id}`} checked={destino === i} onChange={() => setDestino(i)} className="h-4 w-4" />
              <span>{s.label}</span>
            </label>
          ))}
        </fieldset>
      )}
      {sugestoes.length === 1 && <p className="mb-2 text-[12.5px] text-muted-foreground">“Permitir sempre”: {sugestoes[0].label}</p>}
      <div className="flex flex-wrap gap-2">
        <button type="button" disabled={ocupado} onClick={() => void decidir("aprovar")} className={PRIMARIO}>
          Permitir
        </button>
        {sugestoes.length > 0 && (
          <button type="button" disabled={ocupado} onClick={() => void decidir("aprovar", { updated_permissions: permissoesEscolhidas(sugestoes, destino) })} className={SECUNDARIO}>
            Permitir sempre
          </button>
        )}
        <button type="button" disabled={ocupado} onClick={() => void decidir("negar")} className={SECUNDARIO}>
          Negar
        </button>
        <button type="button" disabled={ocupado} aria-expanded={motivoAberto} onClick={() => setMotivoAberto((v) => !v)} className={cn(SECUNDARIO, "border-transparent text-muted-foreground")}>
          Negar com motivo…
        </button>
      </div>
      {motivoAberto && (
        <div className="mt-2 flex flex-col gap-2">
          <label className="flex flex-col gap-1 text-[12.5px] text-muted-foreground">
            O que o agente deve fazer no lugar (ele lê este texto)
            <textarea value={motivo} onChange={(e) => setMotivo(e.target.value)} rows={2} maxLength={300} className="rounded-[14px] border border-border bg-background p-2 text-[13px] text-foreground" />
          </label>
          <button type="button" disabled={ocupado || motivo.trim() === ""} onClick={() => void decidir("negar", { note: motivo.trim() })} className={cn(SECUNDARIO, "self-start")}>
            Negar com este motivo
          </button>
        </div>
      )}
    </CartaoDecisao>
  );
}

function PerguntaBloco({ q, i, resp, onChange, nome }: { q: ChatQuestion; i: number; resp: RespostasPergunta; onChange: (r: RespostasPergunta) => void; nome: string }) {
  const [foco, setFoco] = useState<string | null>(null);
  const r = resp[i];
  const tipo = q.multi_select ? "checkbox" : "radio";
  const previa = previaEmFoco(q, r, foco);
  const grupo = `${nome}-${i}`;
  return (
    <fieldset className="mb-3 min-w-0">
      <legend className="mb-1.5 text-[14px] font-medium">
        {q.header && <span className="mr-2 rounded-full border border-border px-2 py-0.5 text-[11px] font-normal text-muted-foreground">{q.header}</span>}
        {q.question}
      </legend>
      <div className={cn("grid gap-2", previa && "md:grid-cols-2")}>
        <div className="flex min-w-0 flex-col gap-1.5">
          {q.options.map((o) => {
            const marcado = !!r?.escolhidas.includes(o.label);
            return (
              <label key={o.label} onMouseEnter={() => setFoco(o.label)} onFocus={() => setFoco(o.label)} className={cn("flex min-h-[44px] cursor-pointer items-start gap-2 rounded-[14px] border px-3 py-2 text-[13.5px] md:min-h-[36px]", marcado ? "border-primary bg-primary/5" : "border-border hover:bg-muted/50")}>
                <input type={tipo} name={grupo} checked={marcado} onChange={() => onChange({ ...resp, [i]: alternarOpcao(r, q, o.label) })} className="mt-1 h-4 w-4 flex-none" />
                <span className="min-w-0">
                  <span className="font-medium">{o.label}</span>
                  {o.description && <span className="block text-[12.5px] text-muted-foreground">{o.description}</span>}
                </span>
              </label>
            );
          })}
          <div className={cn("flex min-h-[44px] items-start gap-2 rounded-[14px] border px-3 py-2 text-[13.5px] md:min-h-[36px]", r?.usaOutro ? "border-primary bg-primary/5" : "border-border")}>
            <input type={tipo} name={grupo} aria-label="Outro" checked={!!r?.usaOutro} onChange={(e) => onChange({ ...resp, [i]: alternarOutro(r, q, e.target.checked) })} className="mt-1 h-4 w-4 flex-none" />
            <span className="min-w-0 flex-1">
              <span className="font-medium">Outro</span>
              <input
                type="text"
                aria-label={`Outra resposta para: ${q.question}`}
                value={r?.outro ?? ""}
                onChange={(e) => onChange({ ...resp, [i]: escreverOutro(r, q, e.target.value) })}
                placeholder="Escreva a sua resposta"
                maxLength={500}
                className="mt-1 block min-h-[36px] w-full rounded-[10px] border border-border bg-background px-2 text-[13px]"
              />
            </span>
          </div>
        </div>
        {previa && (
          <pre data-testid="pergunta-previa" aria-label="Prévia da opção" className="max-h-[260px] min-w-0 overflow-auto whitespace-pre rounded-[14px] border border-border bg-background px-3 py-2 font-mono text-[12px]">
            {previa}
          </pre>
        )}
      </div>
    </fieldset>
  );
}

export function CartaoPergunta({ ask, acoes }: { ask: ChatAskEvent; acoes: AcoesAsk }) {
  const { ocupado, erro, decidir } = useDecisao(acoes, ask.queue_id);
  const perguntas = ask.questions ?? [];
  const [resp, setResp] = useState<RespostasPergunta>({});
  const completo = todasRespondidas(perguntas, resp);
  const faltam = perguntas.filter((_, i) => !respondida(resp[i])).length;
  return (
    <CartaoDecisao titulo={perguntas.length > 1 ? "Tem perguntas para você" : "Tem uma pergunta para você"} erro={erro} rotulo="Pergunta do agente">
      {perguntas.map((q, i) => (
        <PerguntaBloco key={i} q={q} i={i} resp={resp} onChange={setResp} nome={ask.queue_id} />
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" disabled={ocupado || !completo} onClick={() => void decidir("aprovar", { answers: montarRespostas(perguntas, resp) })} className={PRIMARIO}>
          Enviar respostas
        </button>
        <button type="button" disabled={ocupado} onClick={() => void decidir("negar", { note: "O dono preferiu não responder agora." })} className={SECUNDARIO}>
          Não responder
        </button>
        {!completo && perguntas.length > 0 && <span className="text-[12px] text-muted-foreground">{faltam === 1 ? "Falta 1 pergunta" : `Faltam ${faltam} perguntas`}</span>}
      </div>
    </CartaoDecisao>
  );
}

export function CartaoPlano({ ask, acoes }: { ask: ChatAskEvent; acoes: AcoesAsk }) {
  const { ocupado, erro, decidir } = useDecisao(acoes, ask.queue_id);
  const [ajustando, setAjustando] = useState(false);
  const [texto, setTexto] = useState("");
  return (
    <CartaoDecisao titulo="Propõe um plano para você aprovar" erro={erro} rotulo="Plano para aprovar">
      <div data-testid="plano-texto" className="mb-3 max-h-[420px] overflow-y-auto rounded-[14px] border border-border bg-background px-3 py-2 text-[14px]">
        {ask.plan ? <Markdown texto={ask.plan} /> : <p className="text-muted-foreground">O agente não mandou o texto do plano.</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" disabled={ocupado} onClick={() => void decidir("aprovar")} className={PRIMARIO}>
          Aprovar
        </button>
        <button type="button" disabled={ocupado} aria-expanded={ajustando} onClick={() => setAjustando((v) => !v)} className={SECUNDARIO}>
          Ajustar
        </button>
      </div>
      {ajustando && (
        <div className="mt-2 flex flex-col gap-2">
          <label className="flex flex-col gap-1 text-[12.5px] text-muted-foreground">
            O que deve mudar no plano (o agente replaneja com isto)
            <textarea value={texto} onChange={(e) => setTexto(e.target.value)} rows={3} maxLength={1000} className="rounded-[14px] border border-border bg-background p-2 text-[13px] text-foreground" />
          </label>
          <button type="button" disabled={ocupado || texto.trim() === ""} onClick={() => void decidir("negar", { note: texto.trim() })} className={cn(SECUNDARIO, "self-start")}>
            Enviar ajuste
          </button>
        </div>
      )}
    </CartaoDecisao>
  );
}

/** O cartão certo para o tipo do pedido. */
export function CartaoDoPedido({ ask, acoes }: { ask: ChatAskEvent; acoes: AcoesAsk }) {
  if (ask.kind === "question") return <CartaoPergunta ask={ask} acoes={acoes} />;
  if (ask.kind === "plan") return <CartaoPlano ask={ask} acoes={acoes} />;
  return <CartaoPermissao ask={ask} acoes={acoes} />;
}
