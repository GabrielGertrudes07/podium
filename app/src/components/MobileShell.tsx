import { useEsforcos } from "@/hooks/useEsforcos";
import { useFuncionarios } from "@/hooks/useFuncionarios";
import { FuncionariosView } from "@/components/FuncionariosView";
import { InboxAgentes } from "@/components/agentes/InboxAgentes";
import { useInboxAgentes } from "@/hooks/useInboxAgentes";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Esforco, PodiumEvent, QueueItem, Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { CostStore } from "@/lib/costStore";
import { cn } from "@/lib/cn";
import { esquecerConfig } from "@/lib/config";
import { formatUsd } from "@/lib/format";
import { ordenaParaCelular, pertoDoFim } from "@/lib/mobile";
import { ativarPush, desativarPush, estadoPush, TEXTO_PUSH, type EstadoPush } from "@/lib/push";
import { ordena } from "@/lib/queue";
import { apagarRascunho, envioEmCurso, gravarRascunho, lerRascunho } from "@/lib/rascunho";
import { destinoDaRotacao, moverRascunho } from "@/lib/troca";
import { sessoesEsperando, acompanhando, esperandoSegundoPlano, ROTULO_SEGUNDO_PLANO, rotuloAcompanhando, STATUS_TEXT, STATUS_TOKEN } from "@/lib/sessions";
import { registrarServiceWorker } from "@/lib/pwa";
import { useQueue } from "@/hooks/useQueue";
import { useSessions } from "@/hooks/useSessions";
import { useToday } from "@/hooks/useCost";
import { FaixaPedidos } from "./FaixaPedidos";
import { pedidosDaFaixa } from "@/lib/pedidosDestino";
import { ChatView, type ChatViewProps } from "./chat/ChatView";
import { ArtifactsProvider, useArtifacts } from "./artifacts/ArtifactsProvider";
import { PainelArtifact } from "./artifacts/PainelArtifact";
import { Button } from "./ui";
import { Tour } from "./Tour";
import { FaixasSaude } from "./FaixasSaude";
import { FaixaVersaoNova } from "./FaixaVersaoNova";
import { useSaudeDaemon } from "@/hooks/useSaudeDaemon";
import { useTour } from "@/hooks/useTour";
import { PASSOS_CELULAR } from "@/lib/tour";

const COR_PONTO = { run: "bg-run", wait: "bg-wait", idle: "bg-muted-foreground", done: "bg-muted-foreground/50" } as const;
/** Plano 246: a conversa é relida quando chega evento da sessão aberta; este poll lento é só a rede de segurança se o evento se perder. */
export const CHAT_POLL_MS = 60_000;

/** Id da sessão a que o evento se refere, quando ele indica que a conversa pode ter mudado. */
export function sessaoDoEventoDeConversa(e: PodiumEvent): string | null {
  switch (e.type) {
    case "session.created":
    case "session.updated":
      return e.data.id;
    case "session.status":
    case "cost.updated":
      return e.data.session_id;
    default:
      return null;
  }
}
const ALVO = "min-h-[44px]"; // alvo de toque mínimo (DESIGN.md)

type Aba = "sessoes" | "funcionarios" | "conta";

/**
 * Layout do celular (PWA pareado): lista de sessões com "precisa de você" primeiro, fila com aprovação, chat
 * (conversa lida do arquivo de sessão + enviar prompt) e custo do dia. É outra casca, não o `Shell` do Mac:
 * o plano 46 mexe no cabeçalho de lá e as duas não podem se atrapalhar.
 */
export function MobileShell(props: { cfg: DaemonConfig; onEsquecer?: () => void }) {
  // Plano 67E: o estado dos artifacts (painel por sessão) mora aqui; no celular o painel vira uma folha em tela cheia e não abre sozinho.
  return (
    <ArtifactsProvider abrirSozinhoPadrao={false}>
      <MobileShellInterno {...props} />
    </ArtifactsProvider>
  );
}

function MobileShellInterno({ cfg, onEsquecer = () => location.reload() }: { cfg: DaemonConfig; onEsquecer?: () => void }) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const saudeDaemon = useSaudeDaemon(cfg); // plano 28
  const store = useMemo(() => new CostStore(api), [api]);
  useEffect(() => () => store.dispose(), [store]);
  useEffect(() => void store.loadSummary(7), [store]);
  const hoje = useToday(store);
  const queue = useQueue(cfg);
  const esforcos = useEsforcos(cfg);
  const funcionarios = useFuncionarios(cfg); // plano 68
  const inbox = useInboxAgentes(api); // plano 155
  const [subAgentes, setSubAgentes] = useState<"inbox" | "agentes">("inbox"); // a inbox é a entrada da aba de agentes
  const abertaRef = useRef<string | null>(null);
  const [sinalConversa, setSinalConversa] = useState(0);
  const { map, state, message, reload } = useSessions(cfg, undefined, {
    onEvent: (e) => {
      store.onEvent(e);
      if (sessaoDoEventoDeConversa(e) === abertaRef.current && abertaRef.current) setSinalConversa((n) => n + 1);
      queue.onEvent(e);
      esforcos.onEvent(e);
      funcionarios.onEvent(e);
      // Plano 22: troca automática no teto de contexto: leva o texto não enviado e segue para a nova (só quem estava com a antiga aberta)
      moverRascunho(e, lerRascunho, gravarRascunho, apagarRascunho, envioEmCurso);
      const destino = destinoDaRotacao(e, abertaRef.current);
      if (destino) void reload().then(() => { setAba("sessoes"); setAberta(destino); });
    },
    onReconnect: () => {
      setSinalConversa((n) => n + 1); // evento perdido durante a queda: relê a conversa aberta
      store.onReconnect();
      void queue.reload();
      void esforcos.reload();
      void funcionarios.reload();
    },
  });
  useEffect(() => {
    void registrarServiceWorker(); // só chega aqui pareado
  }, []);

  const [aba, setAba] = useState<Aba>("sessoes");
  const [aberta, setAberta] = useState<string | null>(null);
  const sessoes = useMemo(() => ordenaParaCelular(map), [map]);
  const esperandoDono = useMemo(() => sessoesEsperando(map, queue.fila.pendentes).length, [map, queue.fila.pendentes]); // plano 175: o número no item Sessões
  const faixaTopo = pedidosDaFaixa(queue.fila.pendentes, map, null);
  const filaDoChat = useMemo(() => ({ pendentes: queue.fila.pendentes, decididos: queue.fila.decididos, onDecidido: queue.decidido }), [queue.fila, queue.decidido]);
  abertaRef.current = aberta;
  const sessao = aberta ? map[aberta] : undefined;
  const faixaSessao = sessao ? pedidosDaFaixa(queue.fila.pendentes, map, sessao.id) : [];
  const emChat = aba === "sessoes" && sessao?.mode === "chat"; // plano 67E: sessão em chat usa os componentes do chat (a de terminal segue com o texto do transcript)
  const [focoPush, setFocoPush] = useState<{ id: string; n: number } | null>(null); // sessão aberta pelo aviso "Precisa de você": rola até o cartão pendente
  const [online, setOnline] = useState(() => (typeof navigator === "undefined" ? true : navigator.onLine));
  useEffect(() => {
    const on = () => setOnline(true);
    const off = () => setOnline(false);
    window.addEventListener("online", on);
    window.addEventListener("offline", off);
    return () => {
      window.removeEventListener("online", on);
      window.removeEventListener("offline", off);
    };
  }, []);
  const tour = useTour(state === "ok" && aba === "sessoes" && !sessao); // plano 74: uma vez por aparelho, com a lista de sessões à frente
  const semConexao = !online || state === "fora_do_ar";

  // Plano 175: o aviso do push abre `/#sessao=<id>` (a sessão que espera o dono). `#fila`/`#esforcos` (avisos antigos já entregues)
  // abrem a sessão do pedido mais recente; sem sessão, ficam na lista (onde as pendências sem sessão aparecem no topo).
  const [rotaPush, setRotaPush] = useState(() => lerRotaPush());
  useEffect(() => {
    const ouvir = () => {
      const r = lerRotaPush();
      if (!r) return;
      void queue.reload().then(() => setRotaPush(r)); // o aviso chegou agora: a foto da fila pode estar velha, então só decide depois de recarregar
    };
    window.addEventListener("hashchange", ouvir);
    return () => window.removeEventListener("hashchange", ouvir);
  }, [queue.reload]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!rotaPush) return;
    if (queue.carga === "carregando" || state === "carregando") return; // espera a fila e as sessões chegarem
    const alvo = alvoDoPush(rotaPush, queue.fila.pendentes, map);
    setAba("sessoes");
    setAberta(alvo);
    if (alvo) setFocoPush((f) => ({ id: alvo, n: (f?.n ?? 0) + 1 })); // n novo a cada aviso: o 2º push com a sessão já aberta rola de novo
    history.replaceState(history.state, "", location.pathname + location.search); // o hash serviu: reabrir o app não repete
    setRotaPush("");
  }, [rotaPush, queue.carga, queue.fila.pendentes, state, map]);
  const recusado = state === "nao_autorizado";

  return (
    <div className="mx-auto flex h-dvh w-full max-w-[640px] flex-col overflow-x-hidden bg-background" data-testid="mobile-shell">
      {!emChat && (
      <header className="flex items-center gap-2 px-4 pb-2 pt-3">
        <span className="grid h-8 w-8 flex-none place-items-center rounded-xl bg-primary text-primary-foreground" aria-hidden="true">
          P
        </span>
        <h1 className="flex-1 text-[17px] font-semibold">Podium</h1>
        {hoje !== null && (
          <span data-testid="custo-hoje" data-tour="m-custo" className="text-muted-foreground">
            Hoje {formatUsd(hoje)}
          </span>
        )}
      </header>
      )}

      <FaixasSaude faixas={saudeDaemon} className="mx-4 mb-2" />
      <FaixaVersaoNova className="mx-4 mb-2" />
      {semConexao && (
        <div role="status" data-testid="sem-conexao" className="mx-4 mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          Sem conexão com o Mac. O que aparece aqui pode estar desatualizado; ele atualiza sozinho quando voltar.
        </div>
      )}
      {recusado && (
        <div role="alert" className="mx-4 mb-2 rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
          Este aparelho perdeu o acesso (foi revogado?). Peça um novo pareamento no Mac.
          <div className="pt-2">
            <Button className={ALVO} onClick={() => { esquecerConfig(); onEsquecer(); }}>
              Esquecer este dispositivo
            </Button>
          </div>
        </div>
      )}
      {state === "carregando" && !semConexao && <p className="px-4 text-muted-foreground">Carregando…</p>}
      {state === "fora_do_ar" && !semConexao && message && <p className="px-4 text-muted-foreground">{message}</p>}

      <main data-tour="m-lista" className={cn("min-h-0 flex-1", emChat ? "flex flex-col overflow-hidden" : "overflow-y-auto px-4 pb-3")}>
        {aba === "sessoes" && !sessao && <FaixaPedidos topo cfg={cfg} itens={faixaTopo} sessao="" onDecidido={queue.decidido} celular />}
        {aba === "sessoes" && !sessao && <ListaSessoes sessoes={sessoes} onAbrir={setAberta} />}
        {emChat && sessao && (
          <ChatMovel
            key={sessao.id}
            cfg={cfg}
            sessao={sessao}
            fila={filaDoChat}
            irAoPendente={focoPush?.id === sessao.id ? focoPush.n : 0}
            esforcos={{ lista: esforcos.lista, onAtualizado: esforcos.atualizado, onReload: () => void esforcos.reload() }}
            onVoltar={() => { setAberta(null); setFocoPush(null); }}
          />
        )}
        {aba === "sessoes" && sessao && !emChat && <FaixaPedidos cfg={cfg} itens={faixaSessao} sessao={sessao.title} onDecidido={queue.decidido} celular />}
        {aba === "sessoes" && sessao && !emChat && <Chat key={sessao.id} api={api} sessao={sessao} sinal={sinalConversa} onVoltar={() => setAberta(null)} semConexao={semConexao} />}
        {aba === "funcionarios" && (
          <>
            <div role="tablist" aria-label="Agentes" className="grid grid-cols-2 gap-1 p-2">
              {(["inbox", "agentes"] as const).map((s) => (
                <button key={s} type="button" role="tab" aria-selected={subAgentes === s} onClick={() => setSubAgentes(s)} className={cn(ALVO, "rounded-md text-sm font-medium", subAgentes === s ? "bg-muted text-foreground" : "text-muted-foreground")}>
                  {s === "inbox" ? "Inbox" : "Agentes"}
                </button>
              ))}
            </div>
            {subAgentes === "inbox" ? (
              <InboxAgentes itens={inbox.itens} carga={inbox.carga} message={inbox.message} api={api} onReload={() => void inbox.reload()} celular />
            ) : (
          <FuncionariosView lista={funcionarios.lista} resumo={funcionarios.resumo} carga={funcionarios.carga} message={funcionarios.message} tick={funcionarios.tick} api={api} onAtualizado={funcionarios.atualizado} onReload={() => void funcionarios.reload()} celular />
            )}
          </>
        )}
        {aba === "conta" && <Conta api={api} onEsquecer={onEsquecer} onRefazerTour={() => { setAba("sessoes"); setAberta(null); tour.abrir(); }} />}
      </main>

      {!emChat && (
      <nav aria-label="Seções" data-tour="m-secoes" className="grid grid-cols-3 border-t border-border bg-card pb-[env(safe-area-inset-bottom)]">
        {(
          [
            ["sessoes", "Sessões"],
            ["funcionarios", "Agentes"],
            ["conta", "Aparelho"],
          ] as const
        ).map(([id, rotulo]) => (
          <button
            key={id}
            type="button"
            aria-current={aba === id ? "page" : undefined}
            data-tour={id === "conta" ? "m-aparelho" : undefined}
            onClick={() => { setAba(id); if (id !== "sessoes") setAberta(null); }}
            className={cn("relative min-h-[56px] px-0.5 text-[13px] font-medium", aba === id ? "text-foreground" : "text-muted-foreground")}
          >
            {rotulo}
            {id === "sessoes" && esperandoDono > 0 && (
              <span data-testid="contagem-sessoes" aria-label={`${esperandoDono} ${esperandoDono === 1 ? "sessão espera" : "sessões esperam"} você`} className="ml-1.5 inline-grid min-w-[20px] place-items-center rounded-full bg-muted px-1.5 text-[11px] font-semibold text-foreground">
                {esperandoDono > 99 ? "99+" : esperandoDono}
              </span>
            )}
            {id === "funcionarios" && inbox.pendentes > 0 && (
              <span data-testid="contagem-agentes" aria-label={`${inbox.pendentes} esperando`} className="ml-1.5 inline-grid min-w-[20px] place-items-center rounded-full bg-wait px-1.5 text-[11px] font-semibold text-primary-foreground">
                {inbox.pendentes > 99 ? "99+" : inbox.pendentes}
              </span>
            )}
          </button>
        ))}
      </nav>
      )}
      {tour.aberto && aba === "sessoes" && !sessao && <Tour passos={PASSOS_CELULAR} onFechar={tour.fechar} />}
    </div>
  );
}

/** `#sessao=<id>` (aviso push, plano 175) ou `#fila`/`#esforcos` (avisos antigos); qualquer outra coisa não é do push. */
function lerRotaPush(): string {
  const h = typeof location === "undefined" ? "" : location.hash;
  return h === "#fila" || h === "#esforcos" || /^#sessao=[0-9a-f-]+$/.test(h) ? h : "";
}

/** A sessão que o aviso abre: a do id do link (se existe); no link antigo, a do pedido pendente mais recente; senão nenhuma (lista). */
export function alvoDoPush(rota: string, pendentes: QueueItem[], map: Record<string, Session>): string | null {
  const m = /^#sessao=([0-9a-f-]+)$/.exec(rota);
  if (m) return map[m[1]] ? m[1] : null;
  const alvo = [...ordena(pendentes)].reverse().find((it) => !!map[it.session_id]);
  return alvo ? alvo.session_id : null;
}

function PontoStatus({ s }: { s: Session }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden="true" className={cn("h-2.5 w-2.5 rounded-full", COR_PONTO[STATUS_TOKEN[esperandoSegundoPlano(s) || acompanhando(s) > 0 ? "ativa" : s.status]])} />
      <span>{esperandoSegundoPlano(s) ? ROTULO_SEGUNDO_PLANO : acompanhando(s) > 0 ? rotuloAcompanhando(acompanhando(s)) : STATUS_TEXT[s.status]}</span>
    </span>
  );
}

function ListaSessoes({ sessoes, onAbrir }: { sessoes: Session[]; onAbrir: (id: string) => void }) {
  if (sessoes.length === 0) return <p data-testid="sem-sessoes" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">Nenhuma sessão agora.</p>;
  return (
    <ul className="flex flex-col gap-2" aria-label="Sessões">
      {sessoes.map((s) => (
        <li key={s.id}>
          <button
            type="button"
            onClick={() => onAbrir(s.id)}
            className={cn("flex w-full min-h-[64px] flex-col gap-1 rounded-2xl bg-superficie-2 p-3 text-left", s.status === "precisa_voce" && "ring-1 ring-wait/70")}
          >
            <span className="break-words font-medium">{s.title}</span>
            <span className="flex flex-wrap items-center gap-x-3 text-[12px] text-muted-foreground">
              <PontoStatus s={s} />
              {s.subtitle && <span className="min-w-0 truncate">{s.subtitle}</span>}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/**
 * Sessão em modo chat no celular (plano 67E): os mesmos componentes do chat do Mac (mensagens, ferramentas recolhidas, cartões de
 * decisão, compositor), numa coluna só; o artifact grande abre numa folha em tela cheia. O terminal de reserva só existe no Mac.
 */
function ChatMovel({ cfg, sessao, fila, irAoPendente, esforcos, onVoltar }: {
  cfg: DaemonConfig;
  sessao: Session;
  /** Plano 41: a fila do app; o chat mostra os pedidos desta sessão como cartão (o mesmo item da aba Fila). */
  fila: ChatViewProps["fila"];
  irAoPendente: number;
  esforcos: { lista: Esforco[]; onAtualizado: (e: Esforco) => void; onReload: () => void };
  onVoltar: () => void;
}) {
  return (
    <section aria-label={`Conversa de ${sessao.title}`} data-testid="chat-movel" className="flex h-full min-h-0 flex-1 flex-col">
      <div className="flex flex-none items-center gap-2 border-b border-border px-3 pb-2 pt-[max(0.5rem,env(safe-area-inset-top))]">
        <Button className={ALVO} onClick={onVoltar} aria-label="Voltar para as sessões">
          ← Sessões
        </Button>
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{sessao.title}</p>
          <p className="text-[12px] text-muted-foreground"><PontoStatus s={sessao} /></p>
        </div>
      </div>
      <ChatView cfg={cfg} session={sessao} celular fila={fila} irAoPendente={irAoPendente} esforcos={esforcos} />
      <FolhaArtifact cfg={cfg} sessionId={sessao.id} />
    </section>
  );
}

/**
 * Prévia grande em tela cheia (a "folha"): o mesmo painel do Mac, sem a coluna ao lado. O botão voltar do aparelho fecha a folha
 * (e não o app): ela empilha uma entrada no histórico enquanto está aberta.
 */
function FolhaArtifact({ cfg, sessionId }: { cfg: DaemonConfig; sessionId: string }) {
  const arts = useArtifacts();
  const painel = arts.painelDe(sessionId);
  const aberta = painel.aberto && !!painel.ativa && !!arts.registroDe(sessionId, painel.ativa);
  const fechar = useRef(arts.fechar);
  fechar.current = arts.fechar;
  useEffect(() => {
    if (!aberta) return;
    history.pushState({ podiumFolha: true }, "");
    const aoVoltar = () => fechar.current(sessionId);
    window.addEventListener("popstate", aoVoltar);
    return () => {
      window.removeEventListener("popstate", aoVoltar);
      if ((history.state as { podiumFolha?: boolean } | null)?.podiumFolha) history.back(); // fechou pelo botão: tira a entrada que a folha empilhou
    };
  }, [aberta, sessionId]);
  if (!aberta) return null;
  return (
    <div role="dialog" aria-modal="true" aria-label="Prévia em tela cheia" data-testid="folha-artifact" className="fixed inset-0 z-40 mx-auto flex max-w-[640px] flex-col bg-background pb-[env(safe-area-inset-bottom)] pt-[env(safe-area-inset-top)]">
      <div className="flex flex-none items-center border-b border-border px-2 py-1">
        <Button className={ALVO} onClick={() => arts.fechar(sessionId)}>
          ← Conversa
        </Button>
      </div>
      <PainelArtifact cfg={cfg} sessionId={sessionId} celular />
    </div>
  );
}

/** Mensagem curta para o que o dono precisa saber (nunca só "erro"). */
function falha(e: unknown, padrao: string): string {
  return (e as Error)?.message || padrao;
}

function Chat({ api, sessao, sinal, onVoltar, semConexao }: { api: Api; sessao: Session; sinal: number; onVoltar: () => void; semConexao: boolean }) {
  const [texto, setTexto] = useState("");
  const [trunc, setTrunc] = useState(false);
  const [erro, setErro] = useState("");
  const [carregado, setCarregado] = useState(false);
  const [msg, setMsg] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [aviso, setAviso] = useState("");
  const caixa = useRef<HTMLDivElement>(null);
  const seguir = useRef(true);
  const encerrada = sessao.status === "encerrada";

  const ler = useCallback(async () => {
    try {
      const o = await api.getOutput(sessao.id, 32768, "transcript");
      setMsg(o.text);
      setTrunc(o.truncated);
      setErro("");
      setCarregado(true);
    } catch (e) {
      setErro(falha(e, "Não consegui ler a conversa."));
    }
  }, [api, sessao.id]);

  const primeiro = useRef(true);
  useEffect(() => {
    // monta e a cada evento da sessão (sinal): relê; parada com a página oculta, volta a ler ao reaparecer
    if (document.visibilityState !== "hidden" || primeiro.current) void ler();
    primeiro.current = false;
  }, [ler, sinal]);

  useEffect(() => {
    if (encerrada) return;
    const t = setInterval(() => {
      if (document.visibilityState !== "hidden") void ler();
    }, CHAT_POLL_MS);
    const volta = () => { if (document.visibilityState === "visible") void ler(); };
    document.addEventListener("visibilitychange", volta);
    return () => { clearInterval(t); document.removeEventListener("visibilitychange", volta); };
  }, [ler, encerrada]);

  useEffect(() => {
    const el = caixa.current;
    if (el && seguir.current) el.scrollTop = el.scrollHeight;
  }, [msg]);

  async function enviar() {
    const t = texto.trim();
    if (!t || enviando || semConexao) return;
    setEnviando(true);
    setAviso("");
    try {
      await api.sendInput(sessao.id, t);
      setTexto(""); // só limpa o que o daemon aceitou: falha não perde o que o dono digitou
      setAviso("Enviado.");
      void ler();
    } catch (e) {
      setAviso(falha(e, "Não consegui enviar. Tente de novo."));
    } finally {
      setEnviando(false);
    }
  }

  return (
    <section aria-label={`Conversa de ${sessao.title}`} className="flex h-full flex-col gap-2">
      <div className="flex items-center gap-2">
        <Button className={ALVO} onClick={onVoltar} aria-label="Voltar para as sessões">
          ← Sessões
        </Button>
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{sessao.title}</p>
          <p className="text-[12px] text-muted-foreground"><PontoStatus s={sessao} /></p>
        </div>
      </div>
      <div
        ref={caixa}
        data-testid="conversa"
        tabIndex={0}
        aria-label="Conversa"
        onScroll={(e) => { seguir.current = pertoDoFim(e.currentTarget); }}
        className="min-h-[200px] flex-1 overflow-y-auto whitespace-pre-wrap break-words rounded-2xl border border-border bg-card p-3 text-[14px]"
      >
        {!carregado && !erro && <span className="text-muted-foreground">Carregando a conversa…</span>}
        {carregado && !msg && <span className="text-muted-foreground">Ainda não há conversa gravada.</span>}
        {trunc && <p className="pb-2 text-[12px] text-muted-foreground">Mostrando só o trecho mais recente.</p>}
        {msg}
      </div>
      {erro && (
        <p role="alert" className="rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
          {erro}
        </p>
      )}
      {encerrada ? (
        <p className="text-muted-foreground">Sessão encerrada: não recebe mais mensagens.</p>
      ) : (
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void enviar();
          }}
        >
          <label className="sr-only" htmlFor="prompt-mobile">Mensagem para a sessão</label>
          <textarea
            id="prompt-mobile"
            value={texto}
            onChange={(e) => setTexto(e.target.value)}
            rows={3}
            maxLength={20000}
            placeholder="Escreva para a sessão"
            className="w-full resize-none rounded-2xl border border-border bg-muted p-3 text-[16px]"
          />
          <div className="flex items-center gap-2">
            <span role="status" className="min-w-0 flex-1 text-[12px] text-muted-foreground">{semConexao ? "Sem conexão: não dá para enviar agora." : aviso}</span>
            <Button variant="primary" type="submit" className={cn(ALVO, "px-5")} disabled={!texto.trim() || semConexao} carregando={enviando}>
              Enviar
            </Button>
          </div>
        </form>
      )}
    </section>
  );
}

function Conta({ api, onEsquecer, onRefazerTour }: { api: Api; onEsquecer: () => void; onRefazerTour: () => void }) {
  const [estado, setEstado] = useState<EstadoPush | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  const [esquecer, setEsquecer] = useState(false);
  useEffect(() => {
    let vivo = true;
    void estadoPush().then((e) => vivo && setEstado(e));
    return () => {
      vivo = false;
    };
  }, []);

  async function alternar() {
    if (ocupado || !estado) return;
    setOcupado(true);
    setErro("");
    try {
      setEstado(estado === "ligado" ? await desativarPush(api) : await ativarPush(api));
    } catch (e) {
      setErro(falha(e, "Não consegui mudar os avisos."));
    } finally {
      setOcupado(false);
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <section aria-label="Notificações" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
        <h2 className="font-semibold">Notificações</h2>
        <p data-testid="texto-push" className="text-muted-foreground">{estado ? TEXTO_PUSH[estado] : "Verificando…"}</p>
        {erro && <p role="alert" className="text-err">{erro}</p>}
        {(estado === "desligado" || estado === "ligado") && (
          <Button variant={estado === "ligado" ? "outline" : "primary"} className={ALVO} carregando={ocupado} onClick={() => void alternar()}>
            {estado === "ligado" ? "Desligar avisos" : "Ligar avisos"}
          </Button>
        )}
      </section>
      <section aria-label="Ajuda" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
        <h2 className="font-semibold">Ajuda</h2>
        <p className="text-muted-foreground">Um passeio rápido pelo que é cada parte do app.</p>
        <Button className={ALVO} onClick={onRefazerTour}>Ver o tour de novo</Button>
      </section>
      <section aria-label="Este aparelho" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
        <h2 className="font-semibold">Este aparelho</h2>
        <p className="text-muted-foreground">Quem revoga o acesso é você, no Podium do Mac (Dispositivos). Aqui você só apaga o acesso guardado neste celular.</p>
        {esquecer ? (
          <div role="group" aria-label="Confirmar" className="flex flex-col gap-2">
            <p>Apagar o acesso deste celular? Para voltar, precisa de um novo pareamento.</p>
            <div className="grid grid-cols-2 gap-2">
              <Button className={ALVO} onClick={() => setEsquecer(false)}>Cancelar</Button>
              <Button
                variant="danger"
                className={ALVO}
                onClick={() => {
                  void (async () => {
                    try { await desativarPush(api); } catch { /* sem rede: o daemon limpa quando o dono revogar */ }
                    esquecerConfig();
                    onEsquecer();
                  })();
                }}
              >
                Sim, esquecer
              </Button>
            </div>
          </div>
        ) : (
          <Button className={ALVO} onClick={() => setEsquecer(true)}>Esquecer este dispositivo</Button>
        )}
      </section>
    </div>
  );
}
