// Lista de mensagens do chat (plano 67B). Rola sozinha para o fim só se o dono já estava no fim; se ele subiu para ler, aparece
// "↓ novas" e nada se mexe. Cada item usa content-visibility:auto (o navegador não pinta o que está fora da tela: é a
// virtualização que aguenta sessão longa sem medir altura de markdown à mão); o app ainda limita as entradas em memória.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { formatTokens } from "@/lib/format";
import { rotuloPensou } from "@/lib/chat/ferramentas";
import { agrupar, ferramentasCorrigidas, pensandoAgora, type Entrada, type EstadoChat } from "@/lib/chat/estado";
import { rotuloCustoDoTurno, rotuloUsoDoTurno } from "@/lib/chat/fim";
import { Markdown } from "./Markdown";
import { GrupoDeFerramentas } from "./LinhaFerramenta";
import { CartaoDoPedido, CartaoResolvido, type AcoesAsk } from "./CartaoDecisao";
import { AcoesResposta, type EnviarPara } from "./AcoesResposta";
import { AgentIcon } from "@/components/AgentIcon";
import { MiniaturaAmpliavel, type ImagemAmpliavel } from "./VisualizadorImagem";
import type { Agent, QueueItem } from "@contrato/types";

export type { AcoesAsk };
import { BlocoArtifact } from "@/components/artifacts/BlocoArtifact";

const MIDIAS_OK = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
const FOCO_PUSH_MS = 5000; // quanto tempo o cartão do push fica centralizado enquanto o conteúdo ainda cresce e o dono não mexe
const PERTO_DO_FIM = 80; // além disso, o dono claramente saiu do fim
const NO_FIM_DE_VERDADE = 4; // só voltar a acompanhar quando ele chega de fato ao fim (não na faixa de 80 px)

function hora(ts: string): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", hour: "2-digit", minute: "2-digit" }).format(t);
}

function duracao(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  return `${Math.floor(s / 60)} min ${s % 60} s`;
}

/** Plano 172: "[Podium] …" é texto de sistema, não fala do dono: vira uma linha discreta (ícone + primeira frase) que expande para o texto completo. */
export function resumoDoAviso(texto: string): string {
  const sem = texto.replace(/^\s*\[Podium\]\s*/i, "").trim();
  const primeira = sem.split(/\n/)[0] ?? "";
  const frase = /^.*?[.!?](?=\s|$)/.exec(primeira)?.[0] ?? primeira;
  return frase.length > 90 ? `${frase.slice(0, 89).trimEnd()}…` : frase;
}

/** Aviso que pede uma ação do dono (aprovação, decisão, erro): abre sozinho, nunca fica escondido. */
export function avisoPedeAcao(texto: string): boolean {
  return /precisa d[eo] (você|dono)|aguardando (o )?(dono|você|aprovação|decisão)|espera(ndo)? (você|o dono)|pede(m)? (a sua |sua )?(aprovação|decisão)|aprovação|\b(erro|falhou|falha)\b/i.test(texto);
}

function AvisoDoPodium({ e }: { e: Extract<Entrada, { tipo: "usuario" }> }) {
  const [aberto, setAberto] = useState(() => avisoPedeAcao(e.texto));
  const id = `aviso-${e.key}`;
  return (
    <div data-testid="aviso-podium" className="flex flex-col">
      <button
        type="button"
        aria-expanded={aberto}
        aria-controls={id}
        onClick={() => setAberto((v) => !v)}
        className="-ml-2 flex min-h-[44px] w-fit max-w-full items-center gap-1.5 rounded-full py-0.5 pl-2 pr-2 text-left text-[12.5px] text-muted-foreground hover:bg-superficie-3/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:min-h-[28px]"
      >
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-3.5 w-3.5 flex-none opacity-70">
          <circle cx="12" cy="12" r="9" />
          <path d="M12 8v5M12 16h.01" />
        </svg>
        <span className="min-w-0 truncate">{resumoDoAviso(e.texto) || "Aviso do Podium"}</span>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={cn("h-3.5 w-3.5 flex-none opacity-55 transition-transform motion-reduce:transition-none", aberto && "rotate-90")}>
          <path d="m9 6 6 6-6 6" />
        </svg>
      </button>
      {aberto && (
        <p id={id} className="mb-1 ml-0.5 whitespace-pre-wrap break-words rounded-xl bg-superficie-2 px-3 py-2 text-[12.5px] leading-[1.55] text-muted-foreground">
          {e.texto}
        </p>
      )}
    </div>
  );
}

function Usuario({ e }: { e: Extract<Entrada, { tipo: "usuario" }> }) {
  const ampliaveis = useMemo<ImagemAmpliavel[]>(
    () => e.imagens.filter((i) => MIDIAS_OK.has(i.mediaType)).map((i, n) => ({ src: `data:${i.mediaType};base64,${i.data}`, alt: `Anexo ${n + 1}` })),
    [e.imagens],
  );
  if (e.imagens.length === 0 && /^\s*\[Podium\]/i.test(e.texto)) return <AvisoDoPodium e={e} />;
  return (
    <div data-testid="msg-usuario" className="group/usuario flex flex-col items-end gap-1.5">
      {ampliaveis.length > 0 && (
        <div className="flex flex-wrap justify-end gap-1.5">
          {ampliaveis.map((_, n) => (
            <MiniaturaAmpliavel key={n} imagens={ampliaveis} indice={n} imgClassName="h-[82px] max-w-[132px] rounded-[14px] border border-border object-cover" />
          ))}
        </div>
      )}
      {e.texto && <div className="max-w-[82%] whitespace-pre-wrap break-words rounded-[20px] bg-superficie-3 px-[16px] py-2.5 text-[16px] leading-[1.6]">{e.texto}</div>}
      <span className="text-[11px] text-muted-foreground opacity-0 transition-opacity focus-within:opacity-100 group-hover/usuario:opacity-100">{hora(e.ts)}</span>
    </div>
  );
}

/** Plano 88 (H): "Pensando…" com brilho deslizando no texto e o ícone do agente; some sozinho quando chega texto ou o turno acaba. */
function Pensando({ agent }: { agent: Agent }) {
  return (
    <div data-testid="pensando" role="status" className="flex items-center gap-2.5 text-[15px] text-muted-foreground">
      <span className="flex-none"><AgentIcon agent={agent} className="h-4 w-4" /></span>
      <span className="cx-pensando">Pensando…</span>
    </div>
  );
}

function Fim({ e }: { e: Extract<Entrada, { tipo: "fim" }> }) {
  const f = e.fim;
  // Plano 87: o rodapé é só deste turno (novo/cache/saída); plano 86: o US$ vai à parte, em cinza como o resto da linha (plano 287).
  const partes = [f.interrupted ? "Interrompido" : f.ok ? "" : "Terminou com erro", f.duration_ms ? duracao(f.duration_ms) : "", ...rotuloUsoDoTurno({ ...f, cost_usd: 0 })].filter(Boolean);
  const custo = rotuloCustoDoTurno(f.cost_usd);
  if (partes.length === 0 && !custo) return null;
  return (
    <p data-testid="fim-do-turno" className={cn("text-[11.5px]", !f.ok && !f.interrupted ? "text-err" : "text-muted-foreground")} title="Só este turno (prompt + resposta), prévia equivalente API. O total da sessão fica na aba Custo.">
      {partes.join(" · ")}
      {custo && (
        <>
          {partes.length > 0 && " · "}
          <span data-testid="fim-custo">{custo}</span>
        </>
      )}
    </p>
  );
}

function Ask({ e, acoes }: { e: Extract<Entrada, { tipo: "ask" }>; acoes: AcoesAsk }) {
  if (e.resolvido) return <CartaoResolvido ask={e.ask} resolvido={e.resolvido} ts={e.ts} />;
  return <CartaoDoPedido ask={e.ask} acoes={acoes} />;
}

/** Id estável da marca Gostei/Não gostei: a `key` das respostas de snapshot muda quando mensagens antigas entram na frente; seq + impressão do texto não. */
function impressao(t: string): string {
  let h = 5381;
  for (let i = 0; i < t.length; i++) h = ((h << 5) + h + t.charCodeAt(i)) | 0;
  return (h >>> 0).toString(36);
}

interface ContextoResposta {
  agent: Agent;
  sessaoId: string;
  /** key da última resposta do assistente (só ela mostra a barra sempre e o "Tentar de novo"). */
  ultimaKey?: string;
  onTentarDeNovo?: () => void;
  enviarPara?: EnviarPara;
  rodando: boolean;
}

function ItemDaLista({ e, acoes, primeiraDoArtifact, ctx }: { e: Entrada; acoes: AcoesAsk; primeiraDoArtifact?: boolean; ctx: ContextoResposta }) {
  switch (e.tipo) {
    case "usuario":
      return <Usuario e={e} />;
    case "texto":
      return (
        <div className="group/resposta flex gap-2.5">
          {/* Plano 86 (H): o ícone real do agente (Claude #d97757 / OpenAI), o mesmo do resto do app */}
          <span data-testid="icone-assistente" className="mt-[5px] flex-none">
            <AgentIcon agent={ctx.agent} className="h-4 w-4" />
          </span>
          <div className="min-w-0 flex-1">
            <div data-testid="msg-assistente" data-streaming={e.streaming ? "true" : "false"} className="text-[16.5px] leading-[1.7]">
              <Markdown texto={e.texto} streaming={e.streaming} />
              {e.streaming && <span aria-hidden="true" className="cx-cursor" />}
            </div>
            {!e.streaming && e.texto.trim() && (
              <AcoesResposta id={`${ctx.sessaoId}:${e.seq}:${impressao(e.texto)}`} texto={e.texto} ts={e.ts} ultima={e.key === ctx.ultimaKey} onTentarDeNovo={ctx.onTentarDeNovo} enviarPara={ctx.enviarPara} rodando={ctx.rodando} />
            )}
          </div>
        </div>
      );
    case "pensou":
      return <p data-testid="pensou" title={e.tokens ? `~${formatTokens(e.tokens)} tokens de raciocínio` : undefined} className="text-[14px] text-muted-foreground">{rotuloPensou(e.tokens)}</p>;
    case "ask":
      return <Ask e={e} acoes={acoes} />;
    case "compactou":
      return (
        <div data-testid="divisoria-compactacao" role="separator" className="flex items-center gap-3 text-[11.5px] text-muted-foreground">
          <span className="h-px flex-1 bg-border" />
          <span>Conversa compactada · {formatTokens(e.compact.pre_tokens)} → {formatTokens(e.compact.post_tokens)} tokens{e.compact.trigger === "auto" ? " (automática)" : ""}</span>
          <span className="h-px flex-1 bg-border" />
        </div>
      );
    case "fim":
      return <Fim e={e} />;
    case "artifact":
      return <BlocoArtifact ev={e.artifact} primeiraVez={primeiraDoArtifact ?? true} />;
    case "erro":
      return (
        <p data-testid="erro-chat" role="alert" className="rounded-[14px] border border-err/50 px-3 py-2 text-[13px] text-err">
          {e.erro.message}
        </p>
      );
    default:
      return null;
  }
}

interface Props {
  estado: EstadoChat;
  acoes: AcoesAsk;
  temMais: boolean;
  carregandoMais: boolean;
  onCarregarMais: () => void;
  vazio?: string;
  /** Plano 67E (push): rola até o primeiro cartão de decisão ainda pendente, uma vez, assim que ele estiver na lista. */
  irAoPendente?: boolean | number;
  /** Plano 86: de quem é o ícone das respostas (padrão Claude). */
  agent?: Agent;
  /** Plano 86 (I): id da sessão (a marca Gostei/Não gostei é guardada por sessão + mensagem). */
  sessaoId?: string;
  /** Plano 86 (I): reenvia a última mensagem do dono como turno novo (só na última resposta). */
  onTentarDeNovo?: (texto: string) => void;
  /** Plano 111: "Enviar para…" em cada resposta. */
  enviarPara?: EnviarPara;
  /** Plano 15: entra no fim do log, DENTRO da mesma região de rolagem (cartões de esforço); fora do aria-live. */
  rodape?: ReactNode;
  /** Plano 41: itens da fila desta sessão (pendentes e decididos conhecidos): a linha da ferramenta que fez o pedido mostra o estado dele. */
  pedidos?: QueueItem[];
  /** Plano 199: entra no começo do log, ANTES de tudo (o histórico das sessões anteriores, com o divisor "Trocou de sessão"). */
  topo?: ReactNode;
}

/**
 * Plano 199: a conversa de uma sessão anterior, só para ler. Mesmos cartões do chat, sem nenhuma ação: pedido de decisão ainda aberto
 * naquela época não aparece (não há o que decidir ali) e nada daqui volta ao agente.
 */
export function ListaSomenteLeitura({ entradas, agent = "claude", sessaoId }: { entradas: Entrada[]; agent?: Agent; sessaoId: string }) {
  const visiveis = useMemo(() => entradas.filter((e) => !(e.tipo === "ask" && !e.resolvido)), [entradas]);
  const blocos = useMemo(() => agrupar(visiveis), [visiveis]);
  const corrigidas = useMemo(() => ferramentasCorrigidas(visiveis), [visiveis]);
  const primeiraDe = useMemo(() => {
    const m = new Map<string, string>();
    for (const e of visiveis) if (e.tipo === "artifact" && !m.has(e.artifact.id)) m.set(e.artifact.id, e.key);
    return m;
  }, [visiveis]);
  const acoes = useMemo<AcoesAsk>(() => ({ decidir: () => Promise.reject(new Error("histórico somente leitura")) }), []);
  const ctx: ContextoResposta = { agent, sessaoId, rodando: false };
  return (
    <>
      {blocos.map((b) => (
        <div key={b.tipo === "entrada" ? b.entrada.key : b.key} className="cx-item">
          {b.tipo === "entrada" ? <ItemDaLista e={b.entrada} acoes={acoes} primeiraDoArtifact={b.entrada.tipo === "artifact" ? primeiraDe.get(b.entrada.artifact.id) === b.entrada.key : undefined} ctx={ctx} /> : b.tipo === "ferramentas" ? <GrupoDeFerramentas bloco={b} corrigidas={corrigidas} agent={agent} /> : null}
        </div>
      ))}
    </>
  );
}

export function Mensagens({ estado, acoes, temMais, carregandoMais, onCarregarMais, vazio, irAoPendente = false, agent = "claude", sessaoId = "", onTentarDeNovo, enviarPara, rodape, pedidos, topo }: Props) {
  const rolagem = useRef<HTMLDivElement>(null);
  const noFim = useRef(true);
  const [novas, setNovas] = useState(false);
  const blocos = useMemo(() => agrupar(estado.entradas), [estado.entradas]);
  const corrigidas = useMemo(() => ferramentasCorrigidas(estado.entradas), [estado.entradas]);
  // Primeira aparição de cada artifact na conversa: só ela vira cartão com prévia; as seguintes viram "atualizado" ou chip.
  const primeiraDe = useMemo(() => {
    const m = new Map<string, string>();
    for (const e of estado.entradas) if (e.tipo === "artifact" && !m.has(e.artifact.id)) m.set(e.artifact.id, e.key);
    return m;
  }, [estado.entradas]);

  // Plano 86 (I): última resposta do assistente e a última mensagem do dono (o que "Tentar de novo" reenvia).
  const { ultimaKey, ultimoPedido } = useMemo(() => {
    let k: string | undefined;
    let p: string | undefined;
    for (const e of estado.entradas) {
      if (e.tipo === "texto") k = e.key;
      else if (e.tipo === "usuario" && e.texto.trim()) p = e.texto;
    }
    return { ultimaKey: k, ultimoPedido: p };
  }, [estado.entradas]);
  const ctx: ContextoResposta = {
    agent,
    sessaoId,
    ultimaKey,
    enviarPara,
    rodando: estado.rodando,
    onTentarDeNovo: onTentarDeNovo && ultimoPedido ? () => onTentarDeNovo(ultimoPedido) : undefined,
  };

  const rolouAoPendente = useRef<boolean | number>(false); // o valor de irAoPendente que já rolou
  const alvoRolado = useRef<HTMLElement | null>(null); // o cartão para o qual a última rolagem do push foi
  // O conteúdo ainda cresce depois da rolagem (markdown, imagens, grupos de ferramentas): enquanto o dono não mexe na tela (e por no máximo
  // FOCO_PUSH_MS), cada mudança de altura recentraliza o cartão, senão ele escorrega para a borda e o botão fica fora da tela.
  const focoPush = useRef(false);
  const focoPushTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const soltarFoco = useCallback(() => {
    focoPush.current = false;
    clearTimeout(focoPushTimer.current);
  }, []);
  useEffect(() => () => clearTimeout(focoPushTimer.current), []);
  useLayoutEffect(() => {
    if (!irAoPendente) return;
    const el = rolagem.current;
    // Há cartões pendentes na lista (ask) e no rodapé (pedidos da fila, plano 41): o foco vai ao último, o mais embaixo.
    const pendentes = el?.querySelectorAll<HTMLElement>('[data-pendente="true"]');
    const alvo = pendentes && pendentes.length > 0 ? pendentes[pendentes.length - 1] : undefined;
    if (!el || !alvo) return;
    if (rolouAoPendente.current === irAoPendente) {
      // Já rolou nesta abertura. O pedido da fila carrega separado e pode chegar DEPOIS do ask: se surgiu um cartão novo mais embaixo e o
      // dono ainda está no cartão anterior (visível), leva-o ao novo; se ele já saiu dali, não puxa a tela de volta.
      const anterior = alvoRolado.current;
      if (!anterior || anterior === alvo || !anterior.isConnected) return;
      const c = el.getBoundingClientRect();
      const a = anterior.getBoundingClientRect();
      if (a.bottom < c.top || a.top > c.bottom) return;
    }
    rolouAoPendente.current = irAoPendente;
    alvoRolado.current = alvo;
    noFim.current = false; // o dono veio para decidir: o streaming não o puxa de volta ao fim
    alvo.scrollIntoView({ block: "center" });
    focoPush.current = true;
    clearTimeout(focoPushTimer.current);
    focoPushTimer.current = setTimeout(() => {
      focoPush.current = false;
    }, FOCO_PUSH_MS);
  }, [irAoPendente, estado.entradas, rodape]);

  const aoRolar = useCallback(() => {
    const el = rolagem.current;
    if (!el) return;
    // Histerese: subir só um pouco (dentro dos 80 px) com a roda já desliga o acompanhamento (aoRoda); ele só volta quando
    // o dono chega ao fim de verdade. Sem isso, qualquer texto novo o puxava de volta enquanto ele tentava subir.
    const falta = el.scrollHeight - el.scrollTop - el.clientHeight;
    if (falta <= NO_FIM_DE_VERDADE) noFim.current = true;
    else if (falta > PERTO_DO_FIM) noFim.current = false;
    if (noFim.current) setNovas(false);
  }, []);

  // A intenção de subir vale na hora, antes de a posição sair da faixa de 80 px.
  const aoRoda = useCallback((e: React.WheelEvent) => {
    soltarFoco();
    if (e.deltaY < 0) noFim.current = false;
  }, [soltarFoco]);
  const aoTeclar = useCallback((e: React.KeyboardEvent) => {
    soltarFoco();
    if (e.key === "PageUp" || e.key === "ArrowUp" || e.key === "Home") noFim.current = false;
  }, [soltarFoco]);

  const irAoFim = useCallback(() => {
    const el = rolagem.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
    noFim.current = true;
    setNovas(false);
  }, []);

  // Novo conteúdo: acompanha se o dono estava no fim; senão só avisa.
  const ult = estado.entradas[estado.entradas.length - 1];
  // Só o que muda no FIM da conversa conta como "novo" (carregar mensagens antigas mexe no começo e não avisa).
  const assinaturaFim = ult ? `${ult.key}:${ult.tipo === "texto" ? ult.texto.length : ult.tipo === "tool" ? ult.status : ""}` : "";
  const fimAntes = useRef(assinaturaFim);
  useLayoutEffect(() => {
    if (noFim.current) irAoFim();
    else if (fimAntes.current !== assinaturaFim) setNovas(true);
    fimAntes.current = assinaturaFim;
  }, [assinaturaFim, irAoFim]);

  // Mais antigas entram na frente: o dono não pode "pular" para o topo; mantém a posição pela altura que cresceu.
  const alturaAntes = useRef(0);
  const primeira = estado.entradas[0]?.key;
  const primeiraAntes = useRef<string | undefined>(undefined);
  useLayoutEffect(() => {
    const el = rolagem.current;
    if (el && primeiraAntes.current && primeira !== primeiraAntes.current && alturaAntes.current) {
      el.scrollTop += el.scrollHeight - alturaAntes.current;
    }
    primeiraAntes.current = primeira;
    alturaAntes.current = el?.scrollHeight ?? 0;
  }, [primeira, estado.entradas.length]);

  useEffect(() => {
    const el = rolagem.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      const alvo = alvoRolado.current;
      if (focoPush.current && alvo?.isConnected) alvo.scrollIntoView({ block: "center" });
      else if (noFim.current) el.scrollTop = el.scrollHeight;
    });
    if (el.firstElementChild) ro.observe(el.firstElementChild);
    return () => ro.disconnect();
  }, []);

  return (
    <div className="relative min-h-[120px] flex-1">
      <div ref={rolagem} onScroll={aoRolar} onWheel={aoRoda} onKeyDown={aoTeclar} onTouchStart={soltarFoco} onPointerDown={soltarFoco} data-testid="chat-rolagem" className="h-full overflow-y-auto" role="log" aria-live="polite" aria-label="Conversa">
        <div className="mx-auto flex max-w-[800px] flex-col gap-3 px-5 pb-3 pt-4 md:px-7">
          {topo}
          {temMais && (
            <button type="button" onClick={onCarregarMais} disabled={carregandoMais} className="mx-auto min-h-[44px] rounded-full border border-border px-4 text-[12.5px] text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">
              {carregandoMais ? "Carregando…" : "Carregar mensagens anteriores"}
            </button>
          )}
          {estado.entradas.length === 0 && vazio && <p className="py-10 text-center text-[13px] text-muted-foreground">{vazio}</p>}
          {blocos.map((b) => (
            <div key={b.tipo === "entrada" ? b.entrada.key : b.key} className="cx-item" data-pendente={b.tipo === "entrada" && b.entrada.tipo === "ask" && !b.entrada.resolvido ? "true" : undefined}>
              {b.tipo === "entrada" ? <ItemDaLista e={b.entrada} acoes={acoes} primeiraDoArtifact={b.entrada.tipo === "artifact" ? primeiraDe.get(b.entrada.artifact.id) === b.entrada.key : undefined} ctx={ctx} /> : b.tipo === "ferramentas" ? <GrupoDeFerramentas bloco={b} corrigidas={corrigidas} pedidos={pedidos} agent={agent} /> : null}
            </div>
          ))}
          {pensandoAgora(estado) && <Pensando agent={agent} />}
          {rodape && <div aria-live="off">{rodape}</div>}
        </div>
      </div>
      {novas && (
        <button
          type="button"
          data-testid="chat-novas"
          onClick={irAoFim}
          className="absolute bottom-3 left-1/2 min-h-[44px] -translate-x-1/2 rounded-full bg-superficie-3 px-3 text-[12px] text-foreground/80 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:min-h-[28px]"
        >
          ↓ novas
        </button>
      )}
    </div>
  );
}
