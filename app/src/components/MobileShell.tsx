import { useEsforcos } from "@/hooks/useEsforcos";
import { useFuncionarios } from "@/hooks/useFuncionarios";
import { FuncionariosView } from "@/components/FuncionariosView";
import { EsforcosView } from "@/components/EsforcosView";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Esforco, QueueItem, Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { CostStore } from "@/lib/costStore";
import { cn } from "@/lib/cn";
import { esquecerConfig } from "@/lib/config";
import { formatUsd } from "@/lib/format";
import { ordenaParaCelular, pertoDoFim } from "@/lib/mobile";
import { ativarPush, desativarPush, estadoPush, TEXTO_PUSH, type EstadoPush } from "@/lib/push";
import { decidivel, decideLote, ehVirar, ordena, RISCO, textoResumo, type ResultadoItem } from "@/lib/queue";
import { CartaoVirarOrquestradora } from "./CartaoVirarOrquestradora";
import { CartaoTrocaSessao } from "./CartaoTrocaSessao";
import { apagarRascunho, envioEmCurso, gravarRascunho, lerRascunho } from "@/lib/rascunho";
import { destinoDaRotacao, ehTroca, erroDaTroca, moverRascunho, registrarContinuacao, type Continuacao } from "@/lib/troca";
import { acompanhando, esperandoSegundoPlano, ROTULO_SEGUNDO_PLANO, rotuloAcompanhando, STATUS_TEXT, STATUS_TOKEN } from "@/lib/sessions";
import { registrarServiceWorker } from "@/lib/pwa";
import { useQueue } from "@/hooks/useQueue";
import { useSessions } from "@/hooks/useSessions";
import { useToday } from "@/hooks/useCost";
import { RiscoBadge, horaSP } from "./QueueView";
import { ChatView, type ChatViewProps } from "./chat/ChatView";
import { PedidoDeCredencial } from "./chat/CartaoCredencial";
import { ehCredencial } from "@/lib/credencial";
import { ArtifactsProvider, useArtifacts } from "./artifacts/ArtifactsProvider";
import { PainelArtifact } from "./artifacts/PainelArtifact";
import { Badge, Button } from "./ui";
import { Tour } from "./Tour";
import { FaixasSaude } from "./FaixasSaude";
import { FaixaVersaoNova } from "./FaixaVersaoNova";
import { useSaudeDaemon } from "@/hooks/useSaudeDaemon";
import { useTour } from "@/hooks/useTour";
import { PASSOS_CELULAR } from "@/lib/tour";

const COR_PONTO = { run: "bg-run", wait: "bg-wait", idle: "bg-muted-foreground", done: "bg-muted-foreground/50" } as const;
const CHAT_POLL_MS = 4000;
const ALVO = "min-h-[44px]"; // alvo de toque mínimo (DESIGN.md)

type Aba = "sessoes" | "fila" | "esforcos" | "funcionarios" | "conta";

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
  const abertaRef = useRef<string | null>(null);
  const [continuacoes, setContinuacoes] = useState<Record<string, Continuacao>>({}); // plano 22: sessão nova → de onde ela continua
  const { map, state, message, reload } = useSessions(cfg, undefined, {
    onEvent: (e) => {
      store.onEvent(e);
      queue.onEvent(e);
      esforcos.onEvent(e);
      funcionarios.onEvent(e);
      // Plano 22: troca automática no teto de contexto: guarda de onde a nova veio, leva o texto não enviado e segue para a nova (só quem estava com a antiga aberta)
      setContinuacoes((c) => registrarContinuacao(c, e));
      moverRascunho(e, lerRascunho, gravarRascunho, apagarRascunho, envioEmCurso);
      const destino = destinoDaRotacao(e, abertaRef.current);
      if (destino) void reload().then(() => { setAba("sessoes"); setAberta(destino); });
    },
    onReconnect: () => {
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
  const esperando = queue.fila.pendentes.length;
  const filaDoChat = useMemo(() => ({ pendentes: queue.fila.pendentes, decididos: queue.fila.decididos, onDecidido: queue.decidido }), [queue.fila, queue.decidido]);
  abertaRef.current = aberta;
  const sessao = aberta ? map[aberta] : undefined;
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

  // Plano 67E: o aviso do push abre `/#fila` (ou `/#esforcos`). Com a fila carregada, vai direto à sessão em chat do pedido mais recente
  // (o cartão de decisão está lá, e a conversa rola até ele); sem sessão em chat (ou sem pedido), cai na aba Fila.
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
    if (rotaPush === "#esforcos") {
      setAba("esforcos");
      setAberta(null);
    } else {
      if (queue.carga === "carregando" || state === "carregando") return; // espera a fila e as sessões chegarem
      const pendentes = ordena(queue.fila.pendentes);
      const alvo = [...pendentes].reverse().find((it) => map[it.session_id]?.mode === "chat" && decidivel(it) && !ehCredencial(it)); // credencial: o cartão fica na Fila
      if (alvo) {
        setAba("sessoes");
        setAberta(alvo.session_id);
        setFocoPush((f) => ({ id: alvo.session_id, n: (f?.n ?? 0) + 1 })); // n novo a cada aviso: o 2º push com a sessão já aberta rola de novo
      } else {
        setAba("fila");
        setAberta(null);
      }
    }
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
        <div role="status" data-testid="sem-conexao" className="mx-4 mb-2 rounded-2xl border border-wait/50 bg-wait/10 px-3 py-2 text-wait-text">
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
        {aba === "sessoes" && !sessao && <ListaSessoes sessoes={sessoes} onAbrir={setAberta} />}
        {emChat && sessao && (
          <ChatMovel
            key={sessao.id}
            cfg={cfg}
            sessao={sessao}
            esperando={esperando}
            fila={filaDoChat}
            irAoPendente={focoPush?.id === sessao.id ? focoPush.n : 0}
            esforcos={{ lista: esforcos.lista, onAtualizado: esforcos.atualizado, onReload: () => void esforcos.reload() }}
            continuou={continuacoes[sessao.id] ? { tituloAntiga: map[continuacoes[sessao.id]!.antigaId]?.title, onAbrirAntiga: map[continuacoes[sessao.id]!.antigaId] ? () => { setAba("sessoes"); setAberta(continuacoes[sessao.id]!.antigaId); } : undefined } : undefined}
            onVoltar={() => { setAberta(null); setFocoPush(null); }}
            onAbrirFila={() => { setAba("fila"); setAberta(null); setFocoPush(null); }}
          />
        )}
        {aba === "sessoes" && sessao && !emChat && <Chat key={sessao.id} api={api} sessao={sessao} onVoltar={() => setAberta(null)} semConexao={semConexao} />}
        {aba === "fila" && <Fila queue={queue} map={map} api={api} onAbrir={(id) => { setAberta(id); setAba("sessoes"); }} />}
        {aba === "esforcos" && (
          <EsforcosView lista={esforcos.lista} carga={esforcos.carga} message={esforcos.message} api={api} onAtualizado={esforcos.atualizado} onReload={() => void esforcos.reload()} toque />
        )}
        {aba === "funcionarios" && (
          <FuncionariosView lista={funcionarios.lista} resumo={funcionarios.resumo} carga={funcionarios.carga} message={funcionarios.message} tick={funcionarios.tick} api={api} onAtualizado={funcionarios.atualizado} onReload={() => void funcionarios.reload()} celular />
        )}
        {aba === "conta" && <Conta api={api} onEsquecer={onEsquecer} onRefazerTour={() => { setAba("sessoes"); setAberta(null); tour.abrir(); }} />}
      </main>

      {!emChat && (
      <nav aria-label="Seções" data-tour="m-secoes" className="grid grid-cols-5 border-t border-border bg-card pb-[env(safe-area-inset-bottom)]">
        {(
          [
            ["sessoes", "Sessões"],
            ["fila", "Fila"],
            ["esforcos", "Esforços"],
            ["funcionarios", "Funcionários"],
            ["conta", "Aparelho"],
          ] as const
        ).map(([id, rotulo]) => (
          <button
            key={id}
            type="button"
            aria-current={aba === id ? "page" : undefined}
            data-tour={id === "fila" ? "m-fila" : id === "conta" ? "m-aparelho" : undefined}
            onClick={() => { setAba(id); if (id !== "sessoes") setAberta(null); }}
            className={cn("relative min-h-[56px] px-0.5 text-[13px] font-medium", aba === id ? "text-foreground" : "text-muted-foreground")}
          >
            {rotulo}
            {id === "esforcos" && esforcos.esperando > 0 && (
              <span data-testid="contagem-esforcos" aria-label={`${esforcos.esperando} esperando`} className="ml-1.5 inline-grid min-w-[20px] place-items-center rounded-full bg-wait px-1.5 text-[11px] font-semibold text-primary-foreground">
                {esforcos.esperando}
              </span>
            )}
            {id === "fila" && esperando > 0 && (
              <span data-testid="contagem-fila" aria-label={`${esperando} esperando`} className="ml-1.5 inline-grid min-w-[20px] place-items-center rounded-full bg-wait px-1.5 text-[11px] font-semibold text-primary-foreground">
                {esperando > 99 ? "99+" : esperando}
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

/** `#fila` / `#esforcos` (as URLs fixas do aviso push); qualquer outra coisa não é do push. */
function lerRotaPush(): string {
  const h = typeof location === "undefined" ? "" : location.hash;
  return h === "#fila" || h === "#esforcos" ? h : "";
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
            className={cn("flex w-full min-h-[64px] flex-col gap-1 rounded-2xl border bg-card p-3 text-left", s.status === "precisa_voce" ? "border-wait/70" : "border-border")}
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
function ChatMovel({ cfg, sessao, esperando, fila, irAoPendente, esforcos, continuou, onVoltar, onAbrirFila }: {
  cfg: DaemonConfig;
  sessao: Session;
  esperando: number;
  /** Plano 41: a fila do app; o chat mostra os pedidos desta sessão como cartão (o mesmo item da aba Fila). */
  fila: ChatViewProps["fila"];
  irAoPendente: number;
  esforcos: { lista: Esforco[]; onAtualizado: (e: Esforco) => void; onReload: () => void };
  continuou?: { tituloAntiga?: string; onAbrirAntiga?: () => void };
  onVoltar: () => void;
  onAbrirFila: () => void;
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
        {esperando > 0 && (
          <Button className={ALVO} onClick={onAbrirFila} aria-label={`Abrir a fila: ${esperando} esperando`}>
            Fila {esperando > 99 ? "99+" : esperando}
          </Button>
        )}
      </div>
      <ChatView cfg={cfg} session={sessao} celular fila={fila} irAoPendente={irAoPendente} onAbrirFila={onAbrirFila} esforcos={esforcos} continuou={continuou} />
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

function Chat({ api, sessao, onVoltar, semConexao }: { api: Api; sessao: Session; onVoltar: () => void; semConexao: boolean }) {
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

  useEffect(() => {
    void ler();
    if (encerrada) return;
    const t = setInterval(() => {
      if (document.visibilityState !== "hidden") void ler();
    }, CHAT_POLL_MS);
    return () => clearInterval(t);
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

function motivoDaFalha(r: ResultadoItem[]): string {
  const f = r.find((x) => !x.ok);
  return f && !f.ok ? f.mensagem : "";
}

function Fila({ queue, map, api, onAbrir }: { queue: ReturnType<typeof useQueue>; map: Record<string, Session>; api: Pick<Api, "decideQueue" | "getRotacao">; onAbrir: (id: string) => void }) {
  const [ocupado, setOcupado] = useState<string | null>(null);
  const [confirmar, setConfirmar] = useState<string | null>(null); // risco alto: segundo toque
  const [aviso, setAviso] = useState("");
  const itens = ordena(queue.fila.pendentes);

  async function decidir(it: QueueItem, decision: "aprovar" | "negar") {
    if (ocupado) return;
    if (decision === "aprovar" && it.risk === "alto" && confirmar !== it.id) {
      setConfirmar(it.id);
      return;
    }
    setOcupado(it.id);
    setAviso("");
    const r = await decideLote(api, [it.id], decision);
    for (const x of r.resultados) if (x.ok) queue.decidido(x.item);
    setAviso(r.falhas && ehTroca(it) ? erroDaTroca(motivoDaFalha(r.resultados)) : r.falhas || r.jaDecididos ? textoResumo(r, decision) : "");
    setConfirmar(null);
    setOcupado(null);
    if (r.jaDecididos) void queue.reload();
  }

  if (queue.carga === "erro")
    return (
      <div role="alert" className="flex flex-col gap-2 rounded-2xl border border-err/50 bg-err/10 p-3 text-err">
        <span>{queue.message}</span>
        <Button className={ALVO} onClick={() => void queue.reload()}>
          Tentar de novo
        </Button>
      </div>
    );
  if (queue.carga === "carregando") return <p className="text-muted-foreground">Carregando a fila…</p>;
  if (itens.length === 0) return <p data-testid="fila-vazia" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">Nada esperando por você.</p>;
  return (
    <div className="flex flex-col gap-2">
      {aviso && <p role="status" className="rounded-2xl border border-border bg-muted px-3 py-2">{aviso}</p>}
      <ul aria-label="Pedidos esperando" className="flex flex-col gap-2">
        {itens.map((it) => {
          const s = map[it.session_id];
          const pode = decidivel(it);
          return (
            <li key={it.id} data-testid="item-fila" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
              <div className="flex flex-wrap items-center gap-2">
                {ehVirar(it) ? <Badge>Pedido para virar orquestradora</Badge> : ehTroca(it) ? <Badge>Troca de sessão</Badge> : ehCredencial(it) ? <Badge>Pedido de credencial</Badge> : <RiscoBadge risk={it.risk} />}
                <Badge>{horaSP(it.created_at)}</Badge>
                {s && (
                  <button type="button" onClick={() => onAbrir(s.id)} className="min-h-[44px] min-w-0 truncate text-left text-muted-foreground underline">
                    {s.title}
                  </button>
                )}
              </div>
              {ehVirar(it) ? (
                <CartaoVirarOrquestradora
                  grande
                  item={it}
                  sessao={s?.title ?? "Sessão desconhecida"}
                  ocupado={ocupado !== null}
                  venceAs={it.expires_at ? horaSP(it.expires_at) : undefined}
                  onDecidir={(d) => void decidir(it, d)}
                />
              ) : ehTroca(it) ? (
                <CartaoTrocaSessao
                  grande
                  item={it}
                  sessao={s?.title ?? "Sessão desconhecida"}
                  tokens={s?.context_tokens}
                  ocupado={ocupado !== null}
                  carregaResumo={(id) => api.getRotacao(id)}
                  onDecidir={(d) => void decidir(it, d)}
                />
              ) : ehCredencial(it) ? (
                // no celular só dá para recusar: o valor se digita no app do Mac (o token do celular não grava credencial)
                <PedidoDeCredencial item={it} grande recusar={(id) => api.decideQueue(id, "negar")} onDecidido={queue.decidido} />
              ) : (
                <>
                <p aria-label="Comando exato" className="whitespace-pre-wrap break-words rounded-xl bg-muted p-2 font-mono text-[13px]">{it.command}</p>
                {it.preview && <p aria-label="Prévia do efeito" className="whitespace-pre-wrap break-words text-[13px] text-muted-foreground">{it.preview}</p>}
                {!pode ? (
                  <p className="text-muted-foreground">Esta pergunta só se responde no terminal da sessão.</p>
                ) : confirmar === it.id ? (
                  <div role="group" aria-label="Confirmar risco alto" className="flex flex-col gap-2 rounded-2xl border border-err/60 bg-err/10 p-2">
                    <p className="text-err">{RISCO.alto.rotulo}: {RISCO.alto.explicacao} Aprovar mesmo assim?</p>
                    <div className="grid grid-cols-2 gap-2">
                      <Button className={ALVO} onClick={() => setConfirmar(null)}>Cancelar</Button>
                      <Button variant="danger" className={ALVO} carregando={ocupado === it.id} onClick={() => void decidir(it, "aprovar")}>Sim, aprovar</Button>
                    </div>
                  </div>
                ) : (
                  <div className="grid grid-cols-2 gap-2">
                    <Button className={ALVO} disabled={ocupado !== null} onClick={() => void decidir(it, "negar")}>Negar</Button>
                    <Button variant="primary" className={ALVO} disabled={ocupado !== null} carregando={ocupado === it.id} onClick={() => void decidir(it, "aprovar")}>Aprovar</Button>
                  </div>
                )}
                </>
              )}
            </li>
          );
        })}
      </ul>
    </div>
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
