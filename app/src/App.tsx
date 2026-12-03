import { tituloOuPadrao } from "@/lib/titulo";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { HistoryItem, SearchHit, Session, PedidosLista } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { budgetLevel, budgetPct, readCap, readDays, saveCap, type DayOption } from "@/lib/budget";
import { CostStore } from "@/lib/costStore";
import { cn } from "@/lib/cn";
import { loadConfig, saveConfig } from "@/lib/config";
import { applyTheme, nextTheme, readTheme, type ThemeChoice } from "@/lib/theme";
import { childrenOf, executorasVivas, sessoesEsperando } from "@/lib/sessions";
import { gravarLidas, lerLidas, marcador, marcarNaoLida, naoLida, proximaQuePrecisa, type Lidas } from "@/lib/proxima";
import { teclasDe } from "@/lib/atalhos";
import { AtalhosDialog } from "@/components/AtalhosDialog";
import { DispositivosDialog } from "@/components/DispositivosDialog";
import { MobileShell } from "@/components/MobileShell";
import { NaoPareado, PairScreen } from "@/components/PairScreen";
import { ehAcessoRemoto, ehElectron, useLayoutCelular } from "@/lib/ambiente";
import { registrarServiceWorker } from "@/lib/pwa";
import type { Account } from "@contrato/types";
import { acompanharMover, conferirMoverAposReconexao, lerEditor, modoDeMover, motivoDoDestino, motivoNaoForkar, motivoNaoMover, motivoSemPR, rotuloDoEditor, textoFalhaAoMover, urlDePR } from "@/lib/acoesSessao";
import { formatPct, formatUsd } from "@/lib/format";
import { useSessions } from "@/hooks/useSessions";
import { ConexaoContext } from "@/lib/conexao";
import { useLoginConcluido } from "@/hooks/useLoginConcluido";
import { useQueue } from "@/hooks/useQueue";
import { apagarRascunho, envioEmCurso, gravarRascunho, lerRascunho } from "@/lib/rascunho";
import { destinoDaRotacao, moverRascunho } from "@/lib/troca";
import { ehCredencial } from "@/lib/credencial";
import { useEsforcos } from "@/hooks/useEsforcos";
import { useFuncionarios } from "@/hooks/useFuncionarios";
import { FuncionariosView } from "@/components/FuncionariosView";
import { InboxAgentes } from "@/components/agentes/InboxAgentes";
import { useInboxAgentes } from "@/hooks/useInboxAgentes";
import { FaixaPedidos } from "@/components/FaixaPedidos";
import { pedidosDaFaixa } from "@/lib/pedidosDestino";
import { useTelaAcesa } from "@/hooks/useTelaAcesa";
import { useRetomadaAuto } from "@/hooks/useRetomadaAuto";
import { useOrquestracaoAuto } from "@/hooks/useOrquestracaoAuto";
import { useReinicioAuto, useTrocaContaAuto } from "@/hooks/useReinicioAuto";
import { useViaRapidaAuto } from "@/hooks/useViaRapidaAuto";
import { useSaudeDaemon } from "@/hooks/useSaudeDaemon";
import { FaixasSaude } from "@/components/FaixasSaude";
import { FaixaVersaoNova } from "@/components/FaixaVersaoNova";
import { FaixaDreno } from "@/components/FaixaDreno";
import { ConfiguracoesTela } from "@/components/configuracoes/ConfiguracoesTela";
import { aplicarRetomada, seloRetomada, type RetomadaMap } from "@/lib/retomada";
import { useCarregarModelos } from "@/lib/modelos";
import { ConsumoDialog } from "@/components/ConsumoDialog";
import { diaEmSP, enviarPeloSistema, Notificador } from "@/lib/notify";
import { useToday } from "@/hooks/useCost";
import { BarraTelaInteira } from "@/components/BarraTelaInteira";
import { CabecalhoSessao, type AbaSessao } from "@/components/CabecalhoSessao";
import { PainelPedidos } from "@/components/PainelPedidos";
import { ChatView, TerminalDeReserva } from "@/components/chat/ChatView";
import { estadoVoltarAoChat, lembrarChat } from "@/lib/chat/modo";
import { Dashboard } from "@/components/Dashboard";
import { ProximoTurno } from "@/components/ProximoTurno";
import { SessionCostPanel } from "@/components/SessionCostPanel";
import { ExecutorList, temExecutoras } from "@/components/ExecutorList";
import { useEtapasDasExecutoras } from "@/hooks/useEtapasDasExecutoras";
import { ArtifactsProvider, useArtifacts } from "@/components/artifacts/ArtifactsProvider";
import { PainelArtifact } from "@/components/artifacts/PainelArtifact";
import { GitPanel } from "@/components/GitPanel";
import { DiffView } from "@/components/DiffView";
import { SessionList } from "@/components/SessionList";
import { Settings } from "@/components/Settings";
import { AreaAnexo, bloquearArrasteForaDaArea } from "@/components/AreaAnexo";
import { TerminalView, type TerminalHandle } from "@/components/TerminalView";
import { ICONES, IconeChave } from "@/components/IconeChave";
import { Button } from "@/components/ui";
import { NewSessionDialog, type InicialNovaSessao } from "@/components/NewSessionDialog";
import { PerfilDialog } from "@/components/PerfilDialog";
import { Avatar } from "@/components/Avatar";
import { perfilDe, usePerfis } from "@/lib/perfis";
import { PrimeirosPassos } from "@/components/PrimeirosPassos";
import { DaemonForaDoAr } from "@/components/DaemonForaDoAr";
import { useSetup } from "@/hooks/useSetup";
import { essenciaisPendentes, type Etapa } from "@/lib/setup";
import { esquentarContas, useAccounts } from "@/hooks/useAccounts";
import { ContasView } from "@/components/ContasView";
import { FaixaReinicioPendente } from "@/components/FaixaReinicioPendente";
import { useStatusDaemon } from "@/hooks/useStatusDaemon";
import { OrquestradoraRail } from "@/components/OrquestradoraRail";
import { fadeIn } from "@/lib/motion";
import { SessionMenu, textoVoltarBloqueado } from "@/components/SessionMenu";
import { OrquestradoraDialog, type EscolhaOrquestradora } from "@/components/OrquestradoraDialog";
import { EncerrarDialog } from "@/components/EncerrarDialog";
import { DesfazerAviso } from "@/components/DesfazerAviso";
import { HistoryView } from "@/components/HistoryView";
import { RenewDialog } from "@/components/RenewDialog";
import { CommandPalette } from "@/components/CommandPalette";
import { destacarQuandoCarregar, termosDoAchado } from "@/lib/destaque";
import { Timeline } from "@/components/Timeline";
import { Divisoria } from "@/components/Divisoria";
import { Tour } from "@/components/Tour";
import { useTour } from "@/hooks/useTour";
import { PASSOS_DESKTOP } from "@/lib/tour";
import { EditorDialog } from "@/components/EditorDialog";
import { MoverContaDialog } from "@/components/MoverContaDialog";
import { useColunas } from "@/hooks/useColunas";
import { usePreviaApp } from "@/hooks/usePreviaApp";
import { BotaoRodar } from "@/components/previa/BotaoRodar";
import { CartaoVerRodando } from "@/components/previa/CartaoVerRodando";
import type { Acao } from "@/lib/historico";

/** Ícones da barra lateral (traço estilo Lucide, plano 86). */
const ICONES_TELA = {
  sessoes: (
    <>
      <rect x="3" y="4" width="18" height="16" rx="3" />
      <path d="m7 9 3 3-3 3M12.5 15H17" />
    </>
  ),
  dashboard: <path d="M4 20V10M10 20V4M16 20v-7M22 20H2" />,
  funcionarios: (
    <>
      <circle cx="12" cy="8" r="3.5" />
      <path d="M5 20a7 7 0 0 1 14 0" />
    </>
  ),
  historico: (
    <>
      <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
      <path d="M3 3v5h5M12 7v5l3 2" />
    </>
  ),
  contas: (
    <>
      <circle cx="9" cy="8" r="3.5" />
      <path d="M2.5 20a6.5 6.5 0 0 1 13 0M16 4.5a3.5 3.5 0 0 1 0 7M21.5 20a6.5 6.5 0 0 0-4-6" />
    </>
  ),
} as const;

export function App() {
  const [cfg, setCfg] = useState<DaemonConfig | null | undefined>(undefined);
  const celular = useLayoutCelular();
  const [naRotaPair, setNaRotaPair] = useState(() => !ehElectron() && location.pathname.endsWith("/pair"));
  useEffect(() => {
    void loadConfig().then(setCfg);
  }, []);
  if (cfg === undefined) return null;
  const salvar = (c: DaemonConfig) => {
    void saveConfig(c).then(() => setCfg(c));
  };
  // Plano 09: o cliente web (PWA) não tem preload. Link de pareamento → PairScreen; aberto de fora do Mac sem token → só o caminho certo.
  if (!ehElectron()) {
    if (naRotaPair)
      return (
        <PairScreen
          onPareado={(c) => {
            try {
              history.replaceState(null, "", location.pathname.replace(/\/pair\/?$/, "/") || "/"); // sai da rota /pair: o app abre no começo
            } catch {
              /* sem History: segue na mesma URL */
            }
            setCfg(c);
            setNaRotaPair(false);
          }}
        />
      );
    if (cfg === null && ehAcessoRemoto()) return <NaoPareado />;
  }
  // Plano 56: no app do Mac, sem config é daemon que nunca rodou: mostra como ligar em vez de pedir endereço e token.
  if (cfg === null) return ehElectron() ? <DaemonForaDoAr cfg={null} onTentar={() => void loadConfig().then(setCfg)} onSave={salvar} /> : <Settings initial={null} onSave={salvar} />;
  if (!ehElectron() && celular) return <MobileShell cfg={cfg} />;
  return (
    <ArtifactsProvider>
      <Shell cfg={cfg} onReconfigure={salvar} />
    </ArtifactsProvider>
  );
}


function Shell({ cfg, onReconfigure }: { cfg: DaemonConfig; onReconfigure: (c: DaemonConfig) => void }) {
  // Um store de custo por conexão; recebe os eventos da mesma conexão WebSocket das sessões.
  const store = useMemo(() => new CostStore(new Api(cfg)), [cfg]);
  useEffect(() => () => store.dispose(), [store]);
  const api = useMemo(() => new Api(cfg), [cfg]);
  useEffect(() => esquentarContas(cfg), [cfg]); // contas em cache antes do diálogo abrir: a etapa 1 já nasce com os cartões
  const queue = useQueue(cfg);
  // plano 41: o chat recebe a fila inteira (pendentes e decididos recentes) e filtra os da própria sessão
  const filaDoChat = useMemo(() => ({ pendentes: queue.fila.pendentes, decididos: queue.fila.decididos, onDecidido: queue.decidido }), [queue.fila, queue.decidido]);
  const statusDaemon = useStatusDaemon(cfg); // plano 93: reinício pendente
  const esforcos = useEsforcos(cfg); // plano 59B: esforços e o cartão de aprovação
  const funcionarios = useFuncionarios(cfg); // plano 68
  const inboxAgentes = useInboxAgentes(api); // plano 155
  const tela = useTelaAcesa(cfg);
  // Plano 276: o ponto de erro do botão Configurações volta a olhar também as chaves de ajuste automático (a tela nova lê pelo catálogo).
  const retomadaAuto = useRetomadaAuto(cfg);
  const orquestracaoAuto = useOrquestracaoAuto(cfg);
  const viaRapidaAuto = useViaRapidaAuto(cfg);
  const trocaContaAuto = useTrocaContaAuto(cfg);
  const reinicioAuto = useReinicioAuto(cfg);
  const erroConfig = tela.fase === "erro" || retomadaAuto.fase === "erro" || orquestracaoAuto.vista.fase === "erro" || reinicioAuto.vista.fase === "erro" || trocaContaAuto.vista.fase === "erro" || viaRapidaAuto.vista.fase === "erro";
  const saudeDaemon = useSaudeDaemon(cfg); // plano 28: faixas de hooks fora do ar e daemon velho
  useCarregarModelos(cfg); // plano 59A: modelos e janelas de contexto vêm do daemon
  const moverVisto = useRef<Record<string, string>>({}); // plano 52: sessão -> conta de destino do mover em curso (vem do moving_to)
  const [retomadas, setRetomadas] = useState<RetomadaMap>({}); // plano 42: última retomada automática por sessão
  // Plano 36: o aviso de "precisa de você"/fim de turno não sai para a sessão que o dono já está olhando (aberta na tela, janela ativa);
  // clicar no aviso abre a sessão. Os dois leem refs atualizados a cada render (o Notificador vive entre renders).
  const olhando = useRef<{ id: string | null; telaSessoes: boolean }>({ id: null, telaSessoes: true });
  const aoClicarAviso = useRef<(id: string) => void>(() => {});
  const janelaAtiva = () => document.visibilityState !== "hidden" && document.hasFocus();
  const notificador = useMemo(
    () =>
      new Notificador(enviarPeloSistema((id) => aoClicarAviso.current(id)), {
        emFoco: (id) => olhando.current.telaSessoes && olhando.current.id === id && janelaAtiva(),
      }),
    [cfg],
  );
  const { map, state, message, ultimaAtualizacao, reload } = useSessions(cfg, undefined, {
    onEvent: (e) => {
      store.onEvent(e);
      queue.onEvent(e);
      esforcos.onEvent(e);
      funcionarios.onEvent(e);
      notificador.evento(e);
      // Plano 22: o daemon trocou sozinho a sessão que passou do teto de contexto (abriu a nova e encerrou a antiga). Leva o texto não enviado junto. Só segue quem estava olhando a antiga;
      // recarrega antes para a nova existir no mapa (senão a seleção cairia na primeira sessão).
      moverRascunho(e, lerRascunho, gravarRascunho, apagarRascunho, envioEmCurso);
      const destino = destinoDaRotacao(e, olhando.current.id);
      if (destino) void reload().then(() => setSelectedId(destino));
      setRetomadas((m) => aplicarRetomada(m, e));
      // plano 52: o mover da sessão trabalhando corre no daemon; o fim (sucesso ou falha) chega por evento
      const r = acompanharMover(moverVisto.current, e);
      moverVisto.current = r.visto;
      if (r.aviso) setAviso(r.aviso);
    },
    onReconnect: (sessoes) => {
      if (sessoes) {
        // plano 63 (nit do 52): o move_failed pode ter se perdido na queda; confere o mover em curso pelas sessões recarregadas
        const r = conferirMoverAposReconexao(moverVisto.current, sessoes);
        moverVisto.current = r.visto;
        if (r.aviso) setAviso(r.aviso);
      }
      store.onReconnect();
      void queue.reload(); // eventos perdidos na queda não voltam: a fila é refeita pelo GET
      void esforcos.reload();
      void funcionarios.reload();
    },
  });
  const semConexao = state === "sem_conexao" || state === "fora_do_ar"; // plano 237: ações que dependem do daemon ficam paradas, com motivo
  const conexao = useMemo(() => ({ semConexao, ultimaAtualizacao }), [semConexao, ultimaAtualizacao]);
  const [view, setView] = useState<"sessoes" | "dashboard" | "funcionarios" | "historico" | "contas" | "configuracoes">("sessoes");
  const [perfilAberto, setPerfilAberto] = useState(false);
  const perfis = usePerfis();
  const contasPlano = useAccounts(cfg, view === "dashboard" || perfilAberto); // plano 22: total por conta na aba Custo
  const esperandoDono = useMemo(() => sessoesEsperando(map, queue.fila.pendentes), [map, queue.fila.pendentes]); // plano 175
  const idsEsperando = useMemo(() => new Set(esperandoDono.map((x) => x.id)), [esperandoDono]);
  // Plano 241/285: a contagem do ícone da barra de menus = pedidos pendentes + sessões que precisam do dono sem pedido próprio + reinício pendente.
  const contagemIcone = useMemo(() => {
    const comPedido = new Set(queue.fila.pendentes.map((p) => p.session_id));
    const soSessao = Object.values(map).filter((s) => s.status === "precisa_voce" && !comPedido.has(s.id)).length;
    return queue.fila.pendentes.length + soSessao + (statusDaemon.status?.restart_pending ? 1 : 0);
  }, [queue.fila.pendentes, map, statusDaemon.status]);
  useEffect(() => {
    void window.podium?.enviarContagem?.(contagemIcone).catch(() => {});
  }, [contagemIcone]);
  useEffect(() => window.podium?.aoIrParaSessoes?.(() => setView("sessoes")), []);
  const [tab, setTab] = useState<AbaSessao>("terminal");
  const [aviso, setAviso] = useState<string | null>(null);
  // Plano 64: o login terminou (a conta passou a ter login): a sessão de login se encerra sozinha e o cartão da conta atualiza.
  useLoginConcluido({
    cfg,
    sessoes: Object.values(map),
    encerrar: (id) => api.endSession(id, false),
    aoConcluir: (nome) => {
      setAviso(`Login de ${nome} concluído: encerrei a sessão de login.`);
      void reload();
    },
  });
  const [days, setDays] = useState<DayOption>(readDays);
  const [cap, setCap] = useState<number | null>(readCap);
  // O total do cabeçalho é o today_usd da API (resumo ao abrir, evento cost.updated depois), não a soma local.
  useEffect(() => void store.loadSummary(days), [store]);
  const hoje = useToday(store);
  const nivel = budgetLevel(hoje ?? 0, cap);
  // Notificação do teto só na passagem para "estourado" (não ao abrir o app já acima do teto).
  const nivelAntes = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (hoje === null) return;
    if (nivelAntes.current !== undefined && nivelAntes.current !== "estourado" && nivel === "estourado") notificador.teto(diaEmSP(new Date()));
    nivelAntes.current = nivel;
  }, [nivel, hoje, notificador]);
  // O término de sessão só notifica se a sessão já era conhecida: o mapa carregado vira a base.
  useEffect(() => notificador.semeia(Object.values(map)), [map, notificador]);
  const [selectedId, setSelectedId] = useState<string | null>(() => localStorage.getItem("podium.selected"));
  // Plano 175: link de aviso `#sessao=<id>` abre a sessão (a aba Fila saiu).
  useEffect(() => {
    const abrir = () => {
      const m = /^#sessao=([0-9a-f-]+)$/.exec(location.hash);
      if (!m) return;
      setView("sessoes");
      setSelectedId(m[1]);
      history.replaceState(history.state, "", location.pathname + location.search);
    };
    abrir();
    window.addEventListener("hashchange", abrir);
    return () => window.removeEventListener("hashchange", abrir);
  }, []);
  const [theme, setTheme] = useState<ThemeChoice>(readTheme);
  const [novaAberta, setNovaAberta] = useState(false);
  const [novaInicial, setNovaInicial] = useState<InicialNovaSessao | undefined>(undefined); // plano 13: abre pré-preenchida pela sessão de origem
  const [paletaAberta, setPaletaAberta] = useState(false);
  const [atalhosAberto, setAtalhosAberto] = useState(false);
  const [dispositivosAberto, setDispositivosAberto] = useState(false);
  const [consumoAberto, setConsumoAberto] = useState(false);
  // Plano 56: Primeiros passos. Bloqueia enquanto faltar o essencial; reabre pela paleta e pelo erro de lançamento.
  const [passosAberto, setPassosAberto] = useState(false);
  const setup = useSetup(cfg, passosAberto); // relê por intervalo só com a tela aberta (ou bloqueada)
  const [passosEtapa, setPassosEtapa] = useState<Etapa | undefined>(undefined);
  const [passosDispensado, setPassosDispensado] = useState(false); // abriu a sessão de login: sem isso a tela travaria o terminal
  const abrirPassos = (etapa?: Etapa) => {
    setPassosEtapa(etapa);
    setPassosDispensado(false);
    setPassosAberto(true);
  };
  useEffect(() => {
    if (!ehElectron()) void registrarServiceWorker(); // PWA no desktop: só depois de ter token (Shell só existe com cfg)
  }, []);
  const [renovando, setRenovando] = useState<HistoryItem | null>(null);
  const [buscaHistorico, setBuscaHistorico] = useState("");

  useEffect(() => applyTheme(theme), [theme]);
  useEffect(() => {
    if (selectedId) localStorage.setItem("podium.selected", selectedId);
  }, [selectedId]);

  // Sem seleção válida: escolhe a primeira sessão raiz.
  const selected = selectedId ? map[selectedId] : undefined;
  olhando.current = { id: selected?.id ?? null, telaSessoes: view === "sessoes" };
  useEffect(() => {
    if (state !== "ok" || selected) return;
    const first = Object.values(map).find((s) => (s.parent_id === null || s.orphan) && s.status !== "encerrada");
    if (first) setSelectedId(first.id);
  }, [state, map, selected]);

  const root = selected ? (selected.parent_id && !selected.orphan ? (map[selected.parent_id] ?? selected) : selected) : null;
  const executors = useMemo(() => (root ? childrenOf(map, root.id) : []), [map, root]);
  const etapasDasExecutoras = useEtapasDasExecutoras(cfg, root, executors);
  // Espaço (plano 36): "lida" = o dono viu a sessão parada. Na primeira abertura deste cliente, o que já estava parado é a base (lido);
  // depois só conta o que parar a partir dali. Ver a sessão selecionada na tela das sessões, com a janela ativa, a marca como lida.
  const lidas = useRef<Lidas | null>(null);
  // Plano 43: sessão que o dono marcou como não lida com ela aberta: não conta como vista até ele trocar de sessão ou voltar à janela.
  const naoVista = useRef<string | null>(null);
  const [versaoLidas, setVersaoLidas] = useState(0);
  const marcarVista = useCallback(() => {
    if (state !== "ok") return;
    const todas = Object.values(map);
    if (lidas.current === null) {
      lidas.current = lerLidas() ?? Object.fromEntries(todas.filter((x) => x.status === "parada").map((x) => [x.id, marcador(x)]));
      gravarLidas(lidas.current);
    }
    if (view === "sessoes" && selected?.status === "parada" && janelaAtiva() && naoVista.current !== selected.id && lidas.current[selected.id] !== marcador(selected)) {
      lidas.current[selected.id] = marcador(selected);
      gravarLidas(lidas.current);
      setVersaoLidas((v) => v + 1);
    }
  }, [state, map, view, selected]);
  useEffect(() => {
    if (naoVista.current !== (selected?.id ?? null)) naoVista.current = null;
  }, [selected?.id]);
  useEffect(() => {
    marcarVista();
    const aoVoltar = () => {
      naoVista.current = null;
      marcarVista();
    };
    window.addEventListener("focus", aoVoltar);
    return () => window.removeEventListener("focus", aoVoltar);
  }, [marcarVista]);
  const naoLidas = useMemo(() => {
    void versaoLidas;
    const l = lidas.current;
    return new Set(l ? Object.values(map).filter((s) => naoLida(s, l)).map((s) => s.id) : []);
  }, [map, versaoLidas]);
  const marcarComoNaoLida = (s: Session) => {
    if (lidas.current === null) lidas.current = lerLidas() ?? {};
    if (s.status !== "parada" || s.stopped_reason === "background") return setAviso("Só uma sessão parada pode ficar não lida.");
    marcarNaoLida(lidas.current, s.id);
    gravarLidas(lidas.current);
    if (s.id === selected?.id) naoVista.current = s.id;
    setVersaoLidas((v) => v + 1);
  };
  const abrirTerminal = (id: string) => {
    setSelectedId(id);
    setView("sessoes");
    setTab("terminal");
  };
  // Executora aberta: a orquestradora vira tira vertical e o Chat (terminal dela) passa a ser a última aba.
  const expandida = !!selected?.parent_id && !selected.orphan && !!root && root.id !== selected.id;
  // Linha do tempo: só na orquestradora (a executora aberta mostra o Chat no lugar).
  const ehOrquestradora = !!selected?.orchestrator && !expandida;
  // Plano 67B: sessão em modo chat abre na aba Conversa; o Terminal vira a tela de reserva ("Abrir no terminal").
  const ehChat = selected?.mode === "chat";
  const [reserva, setReserva] = useState(false); // o dono clicou na aba Terminal de uma sessão em chat
  const [trocandoModo, setTrocandoModo] = useState(false);
  const [erroModo, setErroModo] = useState<string | null>(null);
  useEffect(() => {
    setReserva(false);
    setErroModo(null);
  }, [selected?.id]);
  const abaBase: AbaSessao = tab === "chat" && !expandida ? "terminal" : tab === "linha" && !ehOrquestradora ? "terminal" : tab;
  const abaAtual: AbaSessao = ehChat ? (abaBase === "terminal" && !reserva ? "conversa" : abaBase) : abaBase === "conversa" ? "terminal" : abaBase;
  const abasBase = expandida ? (["terminal", "custo", "chat"] as const) : ehOrquestradora ? (["terminal", "custo", "linha"] as const) : (["terminal", "custo"] as const);
  // Plano 268: em sessão de chat a aba Terminal sai (o terminal é a reserva, aberta por "Abrir terminal" no menu ⋯ ou pelo fluxo do chat).
  const abas: readonly AbaSessao[] = ehChat ? ["conversa", ...abasBase.filter((a) => a !== "terminal")] : abasBase;
  const [pedidosDono, setPedidosDono] = useState<PedidosLista | null | "carregando">(null);
  const abrirPedidos = () => {
    setPedidosDono("carregando");
    api.getPedidosDono().then(setPedidosDono, () => { setPedidosDono(null); setAviso("Não consegui ler os seus pedidos."); });
  };
  const escolherAba = (a: AbaSessao) => {
    setReserva(a === "terminal");
    setTab(a);
  };
  const trocarModo = async (s: Session, modo: "terminal" | "chat") => {
    setTrocandoModo(true);
    setErroModo(null);
    try {
      if (modo === "terminal") lembrarChat(s.id);
      await api.setMode(s.id, modo);
      setReserva(false);
      setTab(modo === "chat" ? "conversa" : "terminal");
      await reload();
    } catch (e) {
      const msg = e instanceof ApiError ? e.message : "Não consegui trocar o modo da sessão.";
      setErroModo(msg);
      setAviso(msg);
    } finally {
      setTrocandoModo(false);
    }
  };
  const voltaAoChat = selected ? estadoVoltarAoChat(selected) : null;
  // Largura das colunas laterais (item A do plano 14): a tira da orquestradora tem 64 px (md:w-16).
  const colunas = useColunas(expandida ? 64 : 0);
  // Plano 67d: o painel de prévia ocupa o lugar da coluna Executoras enquanto estiver aberto para a sessão cuja conversa está na tela.
  const artifacts = useArtifacts();
  const sessaoDoPainel = abaAtual === "chat" && root ? root.id : ehChat ? (selected?.id ?? null) : null;
  const painelDaSessao = sessaoDoPainel ? artifacts.painelDe(sessaoDoPainel) : null;
  const painelAberto = !!painelDaSessao?.aberto;
  const previaApp = usePreviaApp(cfg, ehChat ? (selected?.id ?? null) : null); // plano 180
  const painelExpandido = !!painelDaSessao?.expandido;
  // Plano 84 (R2-6): sem orquestradora nem filha, e sem painel de prévia aberto, a coluna da direita (e a alça dela) não existe.
  const temColunaDireita = (painelAberto && !!sessaoDoPainel) || temExecutoras(root, executors);
  // Modo foco (item C): o foco real do teclado está no terminal. `focoPedido` = sessão cujo terminal deve receber o foco.
  const [focoPedido, setFocoPedido] = useState<string | null>(null);
  const [emFoco, setEmFoco] = useState(false);
  const aoMudarFoco = (v: boolean) => {
    setEmFoco(v);
    if (!v) setFocoPedido(null); // sem isto um novo Enter na mesma sessão não repetiria o pedido
  };
  const focarCartao = () => document.querySelector<HTMLElement>(`[data-session-id="${root?.id ?? selected?.id ?? ""}"]`)?.focus();
  const sairDoFoco = () => {
    setFocoPedido(null);
    // devolve o teclado à lista, no cartão da sessão selecionada
    focarCartao();
  };
  // Tela inteira (plano 30): o mesmo <main> do terminal passa a cobrir a janela (fixed), sem remontar o xterm; o resto do layout
  // continua montado e só some do alcance (invisible), então largura das colunas, aba, seleção e rolagem da lista voltam intactas.
  const [telaInteira, setTelaInteira] = useState(false);
  const abaAntes = useRef<AbaSessao>("terminal");
  const devolverFoco = useRef(false);
  const entrarTelaInteira = (id: string) => {
    setSelectedId(id);
    setView("sessoes");
    const alvo = map[id];
    if (!alvo || alvo.status === "encerrada" || alvo.mode === "chat") return; // sem terminal vivo (ou em chat) não há o que abrir em tela inteira
    if (!telaInteira) abaAntes.current = tab;
    setTab("terminal");
    setFocoPedido(id);
    setTelaInteira(true);
  };
  const sairDaTelaInteira = () => {
    setTab(abaAntes.current);
    setFocoPedido(null);
    devolverFoco.current = true;
    setTelaInteira(false);
  };
  useEffect(() => {
    // o cartão só volta a ser focável depois que a lista reaparece
    if (!telaInteira && devolverFoco.current) {
      devolverFoco.current = false;
      focarCartao();
    }
  });
  // Sessão encerrada/removida, ou outra tela (Dashboard…): sai da tela inteira. A sessão que acabou avisa em uma linha.
  useEffect(() => {
    if (!telaInteira || state !== "ok") return;
    if (view !== "sessoes") {
      setTelaInteira(false);
      return;
    }
    if (!selected || selected.status === "encerrada") {
      setAviso(`${selected ? `“${selected.title}”` : "A sessão"} terminou. Voltei à lista.`);
      sairDaTelaInteira();
    }
  });
  // Saída da tela inteira (plano 73): o botão "Sair da tela inteira" da barra está sempre visível; Ctrl+Q e Esc também saem, ambos com o
  // foco fora do terminal (o terminal trata o dele: lá o Esc pertence ao agente e interromperia o turno). ⌘Q segue sendo do macOS.
  useEffect(() => {
    if (!telaInteira) return;
    const k = (e: KeyboardEvent) => {
      if (e.metaKey || e.altKey) return;
      const noTerminal = e.target instanceof Element && e.target.closest(".xterm");
      if (e.key === "Escape") {
        // campo, diálogo e menu usam o Esc para fechar a si mesmos
        if (e.ctrlKey || e.shiftKey || (e.target instanceof Element && e.target.closest(".xterm, input, textarea, [role=dialog], [role=menu]"))) return;
      } else if (!e.ctrlKey || e.key.toLowerCase() !== "q" || noTerminal) return;
      e.preventDefault();
      sairDaTelaInteira();
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  });
  // A linha do tempo se refaz quando o conjunto ou o estado das executoras muda.
  const versaoLinha = executors.map((e) => `${e.id}:${e.status}`).join(",");
  // ⌘K / Ctrl+K abre e fecha a paleta em qualquer tela.
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "k") {
        // Em foco no terminal, Ctrl+K é da sessão (apagar até o fim da linha); ⌘K continua do app.
        if (!e.metaKey && e.target instanceof Element && e.target.closest(".xterm")) return;
        e.preventDefault();
        setPaletaAberta((a) => !a);
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, []);
  // ⌘, abre as Configurações (desenho das Configurações). Fora do terminal: Ctrl+, é da sessão.
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.metaKey && !e.altKey && !e.ctrlKey && e.key === ",") {
        e.preventDefault();
        setView("configuracoes");
      }
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, []);
  // Plano 217: pastas dos projetos (sem os worktrees das executoras) para o seletor Escopo das Configurações.
  const projetosConhecidos = useMemo(() => [...new Set(Object.values(map).map((s) => s.folder).filter((p) => !!p && !p.includes("/.claude/worktrees/")))].sort(), [map]);
  const centro = useRef<HTMLElement>(null);
  // Plano 27: o terminal montado (para anexar arquivo solto em qualquer parte da área da sessão) e o bloqueio do
  // arraste de arquivo fora dela (a janela não abre o arquivo no lugar do app).
  const termRef = useRef<TerminalHandle | null>(null);
  useEffect(() => bloquearArrasteForaDaArea(), []);
  useEffect(() => fadeIn(centro.current, { y: 6 }), [selected?.id]);
  const primeiraTela = useRef(true);
  useEffect(() => {
    if (primeiraTela.current) {
      primeiraTela.current = false;
      return;
    }
    fadeIn(centro.current, { duration: 0.18 }); // entrada e saída da tela inteira: só opacidade, ≤ 200 ms, sem mexer no tamanho
  }, [telaInteira]);
  useEffect(() => {
    if (!expandida || telaInteira) return;
    // Esc volta à orquestradora, exceto dentro do terminal (lá o Esc pertence ao agente)
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || (e.target instanceof Element && e.target.closest(".xterm, input, textarea, [role=dialog], [role=menu]"))) return;
      if (root) setSelectedId(root.id);
    };
    document.addEventListener("keydown", esc);
    return () => document.removeEventListener("keydown", esc);
  }, [expandida, root, telaInteira]);

  // Plano 57 (A): virar com a sessão em turno pergunta antes (Interromper ou Esperar). Plano 71 (A): voltar a normal com executoras
  // vivas é bloqueado (o menu mostra o item desabilitado; o daemon recusa com 409 orchestrator_has_children).
  const [orqDialogo, setOrqDialogo] = useState<{ session: Session; enviando: boolean } | null>(null);
  function alternarOrquestradora(s: Session, on: boolean) {
    setAviso(null);
    if (on && s.status !== "parada" && s.status !== "encerrada") {
      setOrqDialogo({ session: s, enviando: false });
    } else if (!on && executorasVivas(map, s) > 0) {
      setAviso(textoVoltarBloqueado(executorasVivas(map, s)));
    } else {
      void aplicarOrquestradora(s, on, {});
    }
  }
  async function escolherOrquestradora(s: Session, e: EscolhaOrquestradora) {
    setOrqDialogo((d) => (d ? { ...d, enviando: true } : d));
    const ok = await aplicarOrquestradora(s, true, { interrupt: e.interrupt });
    if (ok) setOrqDialogo(null);
    else setOrqDialogo((d) => (d ? { ...d, enviando: false } : d));
  }
  async function aplicarOrquestradora(s: Session, on: boolean, opts: { interrupt?: boolean }): Promise<boolean> {
    try {
      await new Api(cfg).setOrchestrator(s.id, on, opts);
      await reload();
      return true;
    } catch (e) {
      const err = e as ApiError;
      void reload(); // o estado local pode estar velho (ex.: outra executora foi criada ou encerrada)
      setAviso(err.message || "Não consegui alterar a sessão.");
      return false;
    }
  }
  // Plano 19: renomear, encerrar (com cascata e desfazer), retomar e copiar o id. Todo erro da API vira texto na tela.
  const [encerrando, setEncerrando] = useState<{ session: Session; modo: "confirmar" | "cascata"; enviando: boolean } | null>(null);
  const [desfazer, setDesfazer] = useState<{ texto: string; ids: string[]; chave: number } | null>(null);
  const [editandoCab, setEditandoCab] = useState(false);
  const [menuCab, setMenuCab] = useState<{ x: number; y: number } | null>(null);
  const gatilhoCab = useRef<HTMLElement | null>(null);
  const fecharMenuCab = useCallback(() => {
    setMenuCab(null);
    gatilhoCab.current?.focus();
  }, []);
  useEffect(() => {
    setEditandoCab(false);
    setMenuCab(null);
  }, [selectedId]);
  const textoErro = (e: unknown, padrao: string) => (e as ApiError).message || padrao;

  async function renomear(s: Session, titulo: string) {
    setAviso(null);
    try {
      await api.renameSession(s.id, titulo);
      await reload();
    } catch (e) {
      setAviso(textoErro(e, "Não consegui renomear a sessão."));
      void reload();
    }
  }

  async function encerrar(s: Session, cascade: boolean) {
    setAviso(null);
    setEncerrando((x) => x && { ...x, enviando: true });
    try {
      await api.endSession(s.id, cascade);
    } catch (e) {
      if ((e as ApiError).code === "has_active_children" && !cascade) {
        setEncerrando({ session: s, modo: "cascata", enviando: false }); // só o botão explícito do diálogo chama ?cascade=true
        return;
      }
      setEncerrando(null);
      setAviso(textoErro(e, "Não consegui encerrar a sessão."));
      void reload();
      return;
    }
    setEncerrando(null);
    const ids = cascade ? [s.id, ...childrenOf(map, s.id).map((c) => c.id)] : [s.id];
    if (selected && ids.includes(selected.id)) {
      const pai = selected.parent_id && !ids.includes(selected.parent_id) ? map[selected.parent_id] : undefined;
      const outra = Object.values(map).find((x) => (x.parent_id === null || x.orphan) && x.status !== "encerrada" && !ids.includes(x.id));
      if (pai ?? outra) setSelectedId((pai ?? outra)!.id);
    }
    setDesfazer({ texto: ids.length > 1 ? "Encerradas." : "Encerrada.", ids, chave: Date.now() });
    await reload();
  }

  async function retomar(ids: string[], aposFalha: string) {
    setAviso(null);
    try {
      for (const id of ids) await api.resumeSession(id); // a mãe primeiro: as executoras voltam com ela viva
      await reload();
      setSelectedId(ids[0]);
    } catch (e) {
      const err = e as ApiError;
      setAviso(`${aposFalha} ${err.message || ""}${err.status === 429 ? " Tente de novo quando a cota renovar." : ""}`.trim());
      void reload();
    }
  }

  async function copiarId(s: Session) {
    try {
      await navigator.clipboard.writeText(s.id);
      setAviso("Id copiado.");
      setTimeout(() => setAviso((a) => (a === "Id copiado." ? null : a)), 4000);
    } catch {
      setAviso(`Não consegui copiar o id. Ele é ${s.id}.`);
    }
  }

  async function copiarPasta(s: Session) {
    try {
      await navigator.clipboard.writeText(s.folder);
      setAviso("Pasta copiada.");
      setTimeout(() => setAviso((a) => (a === "Pasta copiada." ? null : a)), 4000);
    } catch {
      setAviso(`Não consegui copiar a pasta. Ela é ${s.folder}.`);
    }
  }

  // Plano 38: abrir o PR no navegador, abrir a pasta no editor e mover de conta. Todo erro vira texto na tela.
  const temEditor = !!window.podium?.abrirNoEditor; // só na casca Electron: no PWA/celular o item some
  const [editorAberto, setEditorAberto] = useState(false);
  const [diffAberto, setDiffAberto] = useState(false);
  const [movendo, setMovendo] = useState<{ session: Session; enviando: boolean; erro: string } | null>(null);

  async function abrirPR(url: string) {
    const u = urlDePR(url);
    if (!u) {
      setAviso("O endereço do PR não é de github.com; não abri.");
      return;
    }
    if (!window.podium?.abrirPR) {
      window.open(u, "_blank", "noopener,noreferrer"); // PWA: o navegador abre; o Electron nunca passa por aqui
      return;
    }
    try {
      const r = await window.podium.abrirPR(u);
      if (!r.ok) setAviso(r.erro);
    } catch {
      setAviso("Não consegui abrir o PR no navegador.");
    }
  }

  /** O PR vem do daemon na hora (o git da lista pode estar velho ou nulo); sem PR, a recusa diz isso. */
  async function abrirPRDaSessao(s: Session) {
    setAviso(null);
    const fresca = await api.getSession(s.id).catch(() => s);
    const motivo = motivoSemPR({ title: s.title, git: fresca.git ?? s.git });
    if (motivo) {
      setAviso(motivo);
      return;
    }
    await abrirPR((fresca.git ?? s.git)!.pr!.url);
  }

  async function abrirNoEditor(s: Session, escolhido?: string) {
    if (!window.podium?.abrirNoEditor) return;
    const editor = (escolhido as ReturnType<typeof lerEditor> | undefined) ?? lerEditor();
    const abrindo = `Abrindo “${s.title}” no ${rotuloDoEditor(editor)}…`;
    setAviso(abrindo);
    try {
      const r = await window.podium.abrirNoEditor(s.id, editor);
      setAviso(r.ok ? null : r.erro);
    } catch {
      setAviso("Não consegui abrir a pasta no editor.");
    } finally {
      setAviso((a) => (a === abrindo ? null : a));
    }
  }

  function iniciarMover(s: Session) {
    setAviso(null);
    const motivo = motivoNaoMover(s);
    if (motivo) {
      setAviso(motivo);
      return;
    }
    setMovendo({ session: s, enviando: false, erro: "" });
  }

  async function confirmarMover(destino: Account) {
    if (!movendo) return;
    const s = movendo.session;
    const falhar = (erro: string) => setMovendo((x) => x && { ...x, enviando: false, erro });
    const atual = map[s.id] ?? s;
    const vivas = Math.max(childrenOf(map, s.id).length, atual.children_active ?? 0);
    const modo = modoDeMover(atual, vivas);
    const recusa = motivoNaoMover(atual) || motivoDoDestino(atual, destino);
    if (recusa) return falhar(recusa);
    setMovendo((x) => x && { ...x, enviando: true, erro: "" });
    let encerrou = false;
    try {
      if (modo === "interromper-e-mover" || modo === "mover") {
        // plano 52: o daemon interrompe (se trabalhando), espera parar, troca de conta e manda a retomada; a tela só pede e acompanha por evento.
        // Plano 57: com executoras vivas também é o daemon que move (elas seguem vivas); encerrar daqui seria recusado.
        const nova = await api.moveSession(s.id, { account: destino.id, interrupt: modo === "interromper-e-mover" });
        moverVisto.current = { ...moverVisto.current, [s.id]: nova.moving_to || destino.id };
        setMovendo(null);
        setAviso(`Movendo “${s.title}” para a conta ${destino.id}: interrompendo, trocando e retomando.`);
        void reload();
        return;
      }
      if (modo === "encerrar-e-retomar") {
        // a tela pode estar velha: confere o estado de agora antes de encerrar (nunca interrompe um turno)
        const agora = await api.getSession(s.id);
        const naoPode = motivoNaoMover(agora);
        if (naoPode) return falhar(naoPode);
        // voltou a trabalhar enquanto o dono escolhia: encerrar aqui cortaria o turno sem aviso; o caminho certo é o do daemon (interrompe e retoma)
        if (agora.status === "ativa") return falhar(`“${s.title}” voltou a trabalhar. Feche este quadro e abra “Mover para outra conta” de novo: ela será interrompida e retomada na outra conta.`);
        await api.endSession(s.id, false);
        encerrou = true;
      }
      await api.resumeSession(s.id, destino.id);
      setMovendo(null);
      await reload();
      setSelectedId(s.id);
      setAviso(`“${s.title}” voltou na conta ${destino.id}.`);
    } catch (e) {
      const err = e as ApiError;
      const texto = textoFalhaAoMover({ titulo: s.title, destino: destino.id, encerrouSemRetomar: encerrou, erro: err.message || "", cota: err.status === 429 });
      if (encerrou) {
        setMovendo(null);
        setAviso(texto);
      } else falhar(texto);
      void reload();
    }
  }

  /** Plano 41: duplica a conversa numa sessão nova (mesma pasta ou worktree novo) e a seleciona. A origem não é tocada. */
  async function forkar(s: Session, worktree: boolean) {
    setAviso(null);
    const motivo = motivoNaoForkar(s);
    if (motivo) {
      setAviso(motivo);
      return;
    }
    try {
      const nova = await api.forkSession(s.id, worktree ? { worktree: true } : undefined);
      await reload(); // sem a sessão no mapa, a seleção cairia na primeira da lista
      setView("sessoes");
      setSelectedId(nova.id);
    } catch (e) {
      setAviso(textoErro(e, "Não consegui duplicar a sessão."));
    }
  }

  // Plano 41: f faz o fork na mesma pasta e Shift+F em worktree novo (mesmo padrão dos atalhos do plano 38: foco fora de
  // campo, terminal, menu e diálogo, para não roubar tecla do terminal).
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || e.repeat) return;
      if (e.key !== "f" && e.key !== "F") return;
      if (view !== "sessoes" || !selected || paletaAberta || novaAberta || editorAberto || movendo || encerrando || orqDialogo || renovando || menuCab || atalhosAberto) return;
      if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], .xterm, [role=dialog], [role=menu], [role=combobox]")) return;
      e.preventDefault();
      void forkar(selected, e.key === "F");
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  });

  // Atalhos (com o foco fora de campo, terminal, menu e diálogo): P abre o PR, E abre a pasta no editor, @ move de conta.
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || e.repeat) return;
      const t = e.key;
      const arroba = t === "@";
      const minuscula = t.toLowerCase();
      if (!arroba && (e.shiftKey || (minuscula !== "p" && minuscula !== "e" && minuscula !== "m"))) return;
      if (view !== "sessoes" || !selected || paletaAberta || novaAberta || editorAberto || movendo || encerrando || orqDialogo || renovando || menuCab || atalhosAberto) return;
      if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], .xterm, [role=dialog], [role=menu], [role=combobox]")) return;
      if (arroba) iniciarMover(selected);
      else if (minuscula === "m") marcarComoNaoLida(selected);
      else if (minuscula === "p") void abrirPRDaSessao(selected);
      else if (temEditor) void abrirNoEditor(selected);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  });

  // ? abre a tela de atalhos em qualquer tela, com o foco fora de campo, terminal, menu e diálogo.
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key !== "?" || e.metaKey || e.ctrlKey || e.altKey || e.repeat || e.isComposing || e.defaultPrevented) return;
      if (atalhosAberto || paletaAberta || novaAberta || editorAberto || movendo || encerrando || orqDialogo || renovando || menuCab) return;
      if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], .xterm, [role=dialog], [role=menu], [role=combobox]")) return;
      e.preventDefault();
      setAtalhosAberto(true);
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  });

  const abrirHistorico = (q = "") => {
    setBuscaHistorico(q);
    setView("historico");
  };
  const irParaProxima = () => {
    const prox = proximaQuePrecisa(Object.values(map), selected?.id ?? null, lidas.current ?? {});
    if (!prox) {
      const texto = "Nada esperando você agora.";
      setAviso(texto);
      setTimeout(() => setAviso((a) => (a === texto ? null : a)), 4000);
      return;
    }
    abrirTerminal(prox.id);
    const raiz = prox.parent_id && !prox.orphan ? prox.parent_id : prox.id;
    setTimeout(() => document.querySelector<HTMLElement>(`[data-session-id="${raiz}"]`)?.scrollIntoView?.({ block: "nearest" }), 0);
  };
  aoClicarAviso.current = (id) => {
    if (map[id] && map[id].status !== "encerrada") abrirTerminal(id);
  };
  // Espaço pula para a próxima que precisa de você, só quando o foco está na lista (cartão) ou solto na tela: o terminal, os campos de
  // texto, botões, abas, diálogos e menus seguem com o Espaço deles; a fila tem o Espaço dela (marcar pedido).
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key !== " " || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || e.isComposing) return;
      if (view !== "sessoes" || telaInteira || novaAberta || paletaAberta || renovando || encerrando) return;
      const alvo = e.target;
      if (!(alvo instanceof Element)) return;
      if (alvo.closest(".xterm, input, textarea, select, [contenteditable], [role=dialog], [role=menu], [role=tab]")) return;
      if (alvo !== document.body && !alvo.closest("[data-session-id]")) return; // o cartão é um botão: só ele (e a tela solta) vale
      e.preventDefault();
      irParaProxima();
    };
    // O cartão da lista é um botão: soltar o Espaço nele dispararia o clique e voltaria a seleção para o cartão que estava focado.
    const solta = (e: KeyboardEvent) => {
      if (e.key === " " && e.target instanceof Element && e.target.closest("[data-session-id]") && view === "sessoes" && !telaInteira) e.preventDefault();
    };
    window.addEventListener("keydown", k);
    window.addEventListener("keyup", solta);
    return () => {
      window.removeEventListener("keydown", k);
      window.removeEventListener("keyup", solta);
    };
  });
  // Plano 74 (hook antes de qualquer return antecipado): o tour abre sozinho uma vez, DEPOIS dos Primeiros passos obrigatórios e com a tela de Sessões à frente.
  const essencialPendente = setup.fase === "ok" && !!setup.relatorio && !setup.relatorio.essencial_ok;
  const tour = useTour(state === "ok" && setup.fase !== "carregando" && !essencialPendente && !passosAberto && view === "sessoes" && !telaInteira);
  const acoesPaleta: Acao[] = [
    { id: "nova", rotulo: "Nova sessão", chaves: "criar abrir" },
    { id: "sessoes", rotulo: "Ir para Sessões", chaves: "terminal" },
    { id: "tela-inteira", rotulo: "Abrir a sessão em tela inteira (Enter na lista; Ctrl+Q ou o botão Sair da tela inteira volta)", chaves: "foco terminal cheia atalho" },
    { id: "proxima", rotulo: "Ir para a próxima sessão que precisa de você", chaves: "espaço esperando pergunta parada terminou aviso", atalho: teclasDe("proxima") },
    { id: "historico", rotulo: "Abrir o Histórico", chaves: "sessões encerradas renovar reabrir" },
    { id: "custo", rotulo: "Ir para o Dashboard de custo", chaves: "dashboard gasto" },
    { id: "abrir-pr", rotulo: "Abrir o PR da sessão no navegador", chaves: "github pull request", atalho: teclasDe("abrir-pr") },
    ...(temEditor
      ? [
          { id: "abrir-editor", rotulo: "Abrir a pasta da sessão no editor", chaves: "code cursor zed pasta projeto", atalho: teclasDe("abrir-editor") },
          { id: "escolher-editor", rotulo: "Escolher o editor para abrir a pasta", chaves: "code cursor zed configurar" },
        ]
      : []),
    { id: "mover-conta", rotulo: "Mover a sessão para outra conta", chaves: "trocar retomar cota", atalho: teclasDe("mover-conta") },
    { id: "fork", rotulo: "Fork: duplicar a conversa da sessão numa sessão nova", chaves: "duplicar copiar bifurcar", atalho: teclasDe("fork") },
    { id: "fork-worktree", rotulo: "Fork em worktree: duplicar a conversa num worktree novo", chaves: "duplicar copiar bifurcar branch", atalho: teclasDe("fork-worktree") },
    { id: "nao-lida", rotulo: "Marcar a sessão como não lida", chaves: "lida espaço fila voltar", atalho: teclasDe("nao-lida") },
    { id: "atalhos", rotulo: "Atalhos de teclado", chaves: "teclas ajuda ? comandos", atalho: teclasDe("atalhos") },
    ...(ehElectron() ? [{ id: "dispositivos", rotulo: "Dispositivos: parear o celular e revogar acessos", chaves: "celular android pwa qr pareamento revogar tailscale" }] : []),
    { id: "consumo", rotulo: "Consumo: tolerância do orçamento e teto de contexto", chaves: "orçamento orcamento teto contexto rotação rotacao limite custo tolerância" },
    { id: "tour", rotulo: "Tour de primeiro uso: rever o que é cada parte da tela", chaves: "tutorial onboarding ajuda guia explicar iniciante" },
    { id: "primeiros-passos", rotulo: "Primeiros passos: conferir agente, contas e opcionais", chaves: "onboarding configurar instalar diagnóstico ajuda setup keychain gh" },
    { id: "tema", rotulo: `Alternar tema (${theme})`, chaves: "claro escuro sistema" },
  ];
  const aoEscolherAcao = (id: string) => {
    setPaletaAberta(false);
    if (id === "nova") setNovaAberta(true);
    else if (id === "sessoes") setView("sessoes");
    else if (id === "tela-inteira") {
      if (selected) entrarTelaInteira(selected.id);
      else setAviso("Selecione uma sessão primeiro.");
    }
    else if (id === "proxima") irParaProxima();
    else if (id === "historico") abrirHistorico();
    else if (id === "custo") setView("dashboard");
    else if (id === "primeiros-passos") abrirPassos();
    else if (id === "tour") {
      setView("sessoes"); // o tour explica a tela de Sessões; o Tour só mede os alvos depois que ela está montada
      tour.abrir();
    }
    else if (id === "tema") setTheme(nextTheme(theme));
    else if (id === "atalhos") setAtalhosAberto(true);
    else if (id === "dispositivos") setDispositivosAberto(true);
    else if (id === "consumo") setConsumoAberto(true);
    else if (id === "nao-lida") {
      if (!selected) return setAviso("Selecione uma sessão primeiro.");
      marcarComoNaoLida(selected);
    }
    else if (id === "escolher-editor") setEditorAberto(true);
    else if (id === "fork" || id === "fork-worktree") {
      if (!selected) return setAviso("Selecione uma sessão primeiro.");
      void forkar(selected, id === "fork-worktree");
    } else if (id === "abrir-pr" || id === "abrir-editor" || id === "mover-conta") {
      if (!selected) return setAviso("Selecione uma sessão primeiro.");
      if (id === "abrir-pr") void abrirPRDaSessao(selected);
      else if (id === "abrir-editor") void abrirNoEditor(selected);
      else iniciarMover(selected);
    }
  };
  const aoEscolherSessao = (hit: SearchHit, q: string) => {
    setPaletaAberta(false);
    // Viva: seleciona. Encerrada: não há terminal para abrir, vai para o Histórico com a busca preenchida.
    if (map[hit.session_id] && map[hit.session_id].status !== "encerrada") {
      abrirTerminal(hit.session_id);
      // Achado no texto da conversa (plano 147): rola até a mensagem e a marca, assim que a conversa carregar.
      if (hit.msg_ord) destacarQuandoCarregar(() => document.querySelector('[data-testid="chat-rolagem"]'), termosDoAchado(hit.snippet, q), hit.role);
    } else abrirHistorico(q);
  };
  const abrirSessao = (id: string) => {
    setSelectedId(id);
    setView("sessoes");
    setTab("custo");
  };

  if (state === "nao_autorizado") return <Settings initial={cfg} message={message} onSave={onReconfigure} />;
  // Plano 56: app do Mac sem daemon (e sem nada para mostrar): como ligar, em vez de um aviso solto.
  if (state === "fora_do_ar" && ehElectron() && Object.keys(map).length === 0) {
    return <DaemonForaDoAr cfg={cfg} message={message} onTentar={() => void reload()} onSave={onReconfigure} />;
  }
  const essencialFalta = setup.fase === "ok" && !!setup.relatorio && !setup.relatorio.essencial_ok;
  if ((essencialFalta && !passosDispensado) || passosAberto) {
    return (
      <PrimeirosPassos
        cfg={cfg}
        relatorio={setup.relatorio}
        fase={setup.fase}
        mensagem={setup.mensagem}
        lendo={setup.lendo}
        reler={setup.reler}
        cap={cap}
        onCap={(t) => setCap(saveCap(t))}
        tela={tela}
        onTela={(ligar) => void tela.alternar(ligar)}
        etapaInicial={passosEtapa}
        onConcluir={() => setPassosAberto(false)}
      />
    );
  }

  return (
    <ConexaoContext.Provider value={conexao}>
    <div data-testid="shell" className="flex h-full w-full">
      <header data-testid="barra-lateral" className={cn("relative z-20 flex w-[76px] flex-none flex-col items-center bg-superficie-0 py-3", telaInteira && "invisible")}>
        <span className="sr-only">Podium</span>
        <button
          type="button"
          onClick={() => setPerfilAberto(true)}
          aria-label={perfis.ativo ? `Perfil: ${perfilDe(perfis, perfis.ativo).nome || perfis.ativo}` : "Perfil"}
          title="Perfil (foto, nome e cor de cada conta)"
          className="relative mb-4 grid h-10 w-10 place-items-center rounded-full transition-transform hover:scale-105 motion-reduce:transition-none"
        >
          {perfis.ativo ? (
            <Avatar perfil={perfilDe(perfis, perfis.ativo)} nome={perfis.ativo} tamanho={38} className="ring-2 ring-primary/40 ring-offset-2 ring-offset-card" />
          ) : (
            <span aria-hidden="true" className="grid h-9 w-9 place-items-center rounded-[11px] bg-primary text-[14px] font-bold text-primary-foreground">
              P
            </span>
          )}
        </button>
        <nav aria-label="Telas" data-tour="telas" className="flex w-full flex-col items-center gap-1 px-1.5">
          {(["sessoes", "dashboard", "funcionarios", "historico", "contas"] as const).map((v) => {
            const rotulo = v === "sessoes" ? "Sessões" : v === "dashboard" ? "Dashboard" : v === "historico" ? "Histórico" : v === "contas" ? "Contas" : "Agentes";
            return (
              <button
                key={v}
                type="button"
                aria-pressed={view === v}
                onClick={() => (v === "historico" ? abrirHistorico() : setView(v))}
                className={cn(
                  "relative flex w-full min-h-[44px] flex-col items-center gap-1 rounded-xl py-2 text-[10px] font-medium text-muted-foreground transition-colors hover:bg-superficie-3/60 hover:text-foreground motion-reduce:transition-none",
                  view === v && "bg-superficie-3 text-foreground",
                )}
              >
                                <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" >
                  {ICONES_TELA[v]}
                </svg>
                <span>{rotulo}</span>
                {v === "sessoes" && esperandoDono.length > 0 && (
                  <>
                    <span className="sr-only">{` (${esperandoDono.length} ${esperandoDono.length === 1 ? "sessão espera" : "sessões esperam"} você)`}</span>
                    <span data-testid="indicador-sessoes" aria-hidden="true" className="absolute right-2 top-1 min-w-[16px] rounded-full bg-muted px-1 text-center text-[10px] font-semibold leading-4 text-foreground">
                      {esperandoDono.length > 99 ? "99+" : esperandoDono.length}
                    </span>
                  </>
                )}
              </button>
            );
          })}
        </nav>
        <span className="flex-1" />
        <div className="flex w-full flex-col items-center gap-1.5 px-1">
          <div
            title="Gasto de hoje, de todas as sessões (resumo do daemon)"
            className={cn(
              "flex w-[60px] flex-col items-center rounded-xl px-1 py-1.5 text-center leading-tight",
              nivel === "atencao" ? "bg-wait/12 text-wait-text" : nivel === "estourado" ? "bg-err/12 text-err" : "text-muted-foreground",
            )}
          >
            <span className="sr-only">
              Hoje {hoje === null ? "—" : formatUsd(hoje)}
              {nivel === "atencao" && " · perto do teto"}
              {nivel === "estourado" && " · teto ultrapassado"}
            </span>
            <span aria-hidden="true" className="text-[9px] uppercase tracking-wider">
              hoje
            </span>
            <span aria-hidden="true" className={cn("text-[11px] font-semibold tabular-nums", nivel !== "atencao" && nivel !== "estourado" && "text-muted-foreground")}>
              {hoje === null ? "—" : formatUsd(hoje).replace("US$", "").trim()}
            </span>
          </div>
          <button
            type="button"
            data-tour="preferencias"
            aria-pressed={view === "configuracoes"}
            title="Configurações (⌘,): tema, avisos, tela acesa, orquestração e tudo que o Podium permite ajustar"
            onClick={() => setView("configuracoes")}
            className={cn(
              "relative flex min-h-[44px] w-full flex-col items-center justify-center gap-0.5 rounded-xl px-0.5 text-[10px] font-medium leading-tight transition-colors before:absolute before:-inset-1 before:content-[''] motion-reduce:transition-none",
              view === "configuracoes" ? "bg-superficie-3 text-foreground" : "text-muted-foreground hover:bg-muted/70 hover:text-foreground",
            )}
          >
            <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M4 6h10M18 6h2M4 12h2M10 12h10M4 18h12M20 18h0" />
              <circle cx="16" cy="6" r="2" />
              <circle cx="8" cy="12" r="2" />
              <circle cx="18" cy="18" r="2" />
            </svg>
            <span>Configurações</span>
            {erroConfig && <span data-testid="ponto-erro" aria-hidden="true" className="absolute right-1 top-0.5 h-2.5 w-2.5 rounded-full border border-card bg-err" />}
            {erroConfig && <span className="sr-only"> (há um problema: abra para ver)</span>}
          </button>
          <IconeChave aria-label="Tour de primeiro uso" title="Tour de primeiro uso: o que é cada parte da tela" data-tour="refazer-tour" onClick={() => tour.abrir()}>
            {ICONES.ajuda}
          </IconeChave>
        </div>
      </header>
      <div data-testid="conteudo" className="flex min-h-0 min-w-0 flex-1 flex-col">

      {(nivel === "atencao" || nivel === "estourado") && hoje !== null && cap !== null && (
        <div
          role="status"
          data-testid="aviso-teto"
          className={cn(
            "mx-4 mt-3 rounded-xl border px-4 py-2",
            nivel === "estourado" ? "border-err/50 bg-err/10 text-err" : "border-aviso-borda bg-aviso text-aviso-texto",
          )}
        >
          {nivel === "estourado" ? "Teto diário ultrapassado: " : "Perto do teto diário: "}
          {formatUsd(hoje)} de {formatUsd(cap)} ({formatPct(budgetPct(hoje, cap))}). É só um aviso: nada foi bloqueado.
        </div>
      )}

      {essencialFalta && passosDispensado && (
        <div role="status" data-testid="aviso-primeiros-passos" className="mx-4 mt-3 flex items-center gap-3 rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto">
          <span className="min-w-0 flex-1">Ainda falta o essencial para abrir sessões: {essenciaisPendentes(setup.relatorio!).map((i) => i.titulo).join(" · ")}.</span>
          <Button onClick={() => abrirPassos()} className="min-h-[44px]">
            Abrir Primeiros passos
          </Button>
        </div>
      )}

      <FaixasSaude faixas={saudeDaemon} />
      <FaixaDreno status={statusDaemon.status} />
      <FaixaReinicioPendente status={statusDaemon.status} sessoes={Object.values(map)} api={api} onStatusReload={() => void statusDaemon.reload()} />
      <FaixaVersaoNova />

      {tela.fase === "erro" && !semConexao && (
        <div role="alert" data-testid="aviso-tela-acesa" className="mx-4 mt-3 rounded-xl border border-err/50 bg-err/10 px-4 py-2 text-err">
          Tela acesa: {tela.erro}
        </div>
      )}

      {aviso && (
        <div role="alert" data-testid="aviso-orquestradora" className="mx-4 mt-3 flex items-center gap-3 rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto">
          <span className="min-w-0 flex-1">{aviso}</span>
          <Button variant="ghost" onClick={() => setAviso(null)} className="min-h-[44px]">
            Fechar
          </Button>
        </div>
      )}

      {semConexao ? (
        <div role="status" data-testid="faixa-sem-conexao" className="mx-4 mt-3 flex items-center gap-3 rounded-xl border border-err/50 bg-err/10 px-4 py-2 text-err">
          <span className="min-w-0 flex-1">
            O Podium parou de responder. Tentando de novo…{ultimaAtualizacao ? ` Última atualização ${ultimaAtualizacao}.` : ""}
          </span>
          <Button onClick={() => abrirPassos()} className="min-h-[44px]">
            Abrir diagnóstico
          </Button>
        </div>
      ) : (
        state !== "ok" && (
          <div role="status" className="mx-4 mt-3 rounded-xl border border-border bg-muted px-4 py-2 text-muted-foreground">
            {state === "carregando" ? "Carregando sessões…" : message}
          </div>
        )
      )}

      {view === "funcionarios" ? (
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden px-8 py-6" aria-label="Agentes">
          {(inboxAgentes.itens.length > 0 || inboxAgentes.carga === "erro") && (
            <div className="mb-4 max-h-[40%] shrink-0 overflow-y-auto">
              <InboxAgentes itens={inboxAgentes.itens} carga={inboxAgentes.carga} message={inboxAgentes.message} api={api} onReload={() => void inboxAgentes.reload()} />
            </div>
          )}
          <FuncionariosView
            lista={funcionarios.lista}
            resumo={funcionarios.resumo}
            carga={funcionarios.carga}
            message={funcionarios.message}
            tick={funcionarios.tick}
            ticks={funcionarios.ticks}
            metricas={funcionarios.metricas}
            api={api}
            onAtualizado={funcionarios.atualizado}
            onReload={() => void funcionarios.reload()}
            onOpenSession={abrirTerminal}
          />
        </main>
      ) : view === "configuracoes" ? (
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-superficie-0 px-8 py-6" aria-label="Configurações">
          <ConfiguracoesTela cfg={cfg} tema={theme} onTema={setTheme} tela={tela} onTela={(ligar) => void tela.alternar(ligar)} projetos={projetosConhecidos} onSalvarConexao={onReconfigure} />
        </main>
      ) : view === "contas" ? (
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden px-8 py-6" aria-label="Contas">
          <ContasView cfg={cfg} />
        </main>
      ) : view === "historico" ? (
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden px-8 py-6" aria-label="Histórico">
          <HistoryView
            api={api}
            cfg={cfg}
            onWorktreeRemoved={() => void reload()}
            buscaInicial={buscaHistorico}
            onRenovar={setRenovando}
            onReaberto={(s) => {
              void reload().then(() => abrirTerminal(s.id));
            }}
          />
        </main>
      ) : view === "dashboard" ? (
        <main className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden px-8 py-6" aria-label="Dashboard">
          <Dashboard
            store={store}
            map={map}
            days={days}
            onDays={setDays}
            cap={cap}
            onCap={(t) => setCap(saveCap(t))}
            onOpenSession={abrirSessao}
            contas={contasPlano.items}
          />
        </main>
      ) : (
      <div
        ref={colunas.ref}
        data-testid="colunas"
        style={{ "--col-esq": `${colunas.atual.esq}px`, "--col-dir": `${colunas.atual.dir}px` } as React.CSSProperties}
        className={cn(
          "flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto md:flex-row md:gap-0 md:overflow-visible",
          telaInteira && "[&>*:not(main)]:invisible", // fora do alcance do teclado e do leitor de tela, mas montado: a rolagem da lista fica
        )}
      >
        {expandida && root ? (
          <OrquestradoraRail parent={root} onBack={() => setSelectedId(root.id)} />
        ) : (
          <>
          <FaixaPedidos topo cfg={cfg} itens={pedidosDaFaixa(queue.fila.pendentes, map, null)} sessao="" onDecidido={queue.decidido} />
          <SessionList map={map} selectedId={root?.id ?? null} onSelect={setSelectedId} onFocarTerminal={entrarTelaInteira} onSetOrchestrator={(s, on) => alternarOrquestradora(s, on)} onRename={(s, t) => void renomear(s, t)} onEnd={(s) => setEncerrando({ session: s, modo: "confirmar", enviando: false })} onCopyId={(s) => void copiarId(s)} onAbrirPR={(s) => void abrirPRDaSessao(s)} onAbrirEditor={temEditor ? (s) => void abrirNoEditor(s) : undefined} onMover={iniciarMover} onNaoLida={marcarComoNaoLida} naoLidas={naoLidas} esperando={idsEsperando} onFork={(s, wt) => void forkar(s, wt)} onNovaNestaPasta={(s) => { setNovaInicial({ account: s.account, agent: s.agent, model: s.model, effort: s.effort, folder: s.folder, modo: s.mode ?? "terminal" }); setNovaAberta(true); }} onNova={() => { setNovaInicial(undefined); setNovaAberta(true); }} carregando={state === "carregando"} />
          </>
        )}
        {expandida ? (
          <span aria-hidden="true" className="hidden w-px flex-none bg-border md:block" />
        ) : (
          <Divisoria lado="esq" rotulo="Largura da coluna Sessões" valor={colunas.atual.esq} {...colunas.limites("esq")} onMudar={(px, p) => colunas.mudar("esq", px, p)} onReset={() => colunas.reset("esq")} />
        )}
        <AreaAnexo
          cfg={cfg}
          termRef={termRef}
          ref={centro}
          className={cn(
            "flex min-h-[320px] min-w-0 flex-1 flex-col overflow-hidden bg-superficie-1 transition-colors motion-reduce:transition-none",
            telaInteira && "fixed inset-0 z-40 min-h-0",
            emFoco ? "border-primary shadow-[inset_0_0_0_1px_hsl(var(--primary)/0.7)]" : "border-border",
          )}
          aria-label="Terminal"
          data-tour="painel-central"
          data-tela-inteira={telaInteira ? "true" : "false"}
        >
          {selected ? (
            <>
              {telaInteira ? (
                <BarraTelaInteira session={selected} onVoltar={sairDaTelaInteira} />
              ) : (
                <CabecalhoSessao
                  session={selected}
                  retomada={seloRetomada(retomadas[selected.id], Date.now())}
                  proximoTurno={selected.status !== "encerrada" ? <ProximoTurno store={store} sessionId={selected.id} /> : undefined}
                  abas={abas}
                  abaAtual={abaAtual}
                  onAba={escolherAba}
                  editando={editandoCab}
                  onEditar={() => setEditandoCab(true)}
                  onSalvar={(t) => {
                    setEditandoCab(false);
                    void renomear(selected, t);
                  }}
                  onCancelar={() => setEditandoCab(false)}
                  acoes={
                    <>
                    {ehChat && sessaoDoPainel === selected.id && <BotaoRodar sessionId={selected.id} uso={previaApp} />}
                    {voltaAoChat?.visivel && (
                      <Button onClick={() => void trocarModo(selected, "chat")} carregando={trocandoModo} disabled={!voltaAoChat.habilitado} title={voltaAoChat.motivo} className="min-h-[44px] flex-none md:min-h-[32px]">
                        Voltar ao chat
                      </Button>
                    )}
                    {selected.status !== "encerrada" && !ehChat && (
                      <button
                        type="button"
                        onClick={() => entrarTelaInteira(selected.id)}
                        title="Tela inteira: o terminal ocupa a janela (Enter na lista). Para sair: botão “Sair da tela inteira” ou Ctrl+Q."
                        aria-label="Tela inteira"
                        className="grid h-11 w-11 flex-none place-items-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8 md:w-8"
                      >
                        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                          <path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3" />
                        </svg>
                      </button>
                    )}
                    <button
                      type="button"
                      data-menu-gatilho
                      aria-label={`Ações de ${tituloOuPadrao(selected.title)}`}
                      aria-haspopup="menu"
                      aria-expanded={menuCab !== null}
                      onClick={(e) => {
                        if (menuCab) return fecharMenuCab();
                        gatilhoCab.current = e.currentTarget;
                        const r = e.currentTarget.getBoundingClientRect();
                        setMenuCab({ x: r.right - 264, y: r.bottom + 4 });
                      }}
                      className="inline-flex h-11 flex-none items-center justify-center rounded-full border border-border px-3 text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8"
                    >
                      <span className="text-[12px] font-medium leading-none">Ações</span>
                      <span aria-hidden="true" className="ml-1">⋯</span>
                    </button>
                    </>
                  }
                />
              )}
              {!telaInteira && <GitPanel key={`git-${selected.id}`} cfg={cfg} session={selected} onChanged={() => void reload()} onAbrirPR={(u) => void abrirPR(u)} />}
              {ehChat && (selected.status === "parada" || selected.status === "encerrada") && <CartaoVerRodando sessionId={selected.id} uso={previaApp} />}
              {/* Expandida: a lista some (vira a tira da orquestradora) e levaria junto a faixa dos pedidos sem sessão; ela aparece aqui para não ficarem sem tela. */}
              {!telaInteira && expandida && <FaixaPedidos topo cfg={cfg} itens={pedidosDaFaixa(queue.fila.pendentes, map, null)} sessao="" onDecidido={queue.decidido} />}
              {!telaInteira && <FaixaPedidos cfg={cfg} itens={pedidosDaFaixa(queue.fila.pendentes, map, selected.id)} sessao={selected.title} onDecidido={queue.decidido} />}
              {/* O chat da sessão fica montado (oculto) fora da aba Conversa: trocar de aba não derruba a conexão nem perde o que se digitou. */}
              {ehChat && (
                <ChatView key={`chat-${selected.id}`} cfg={cfg} session={selected} onRotacionou={(id) => void reload().then(() => setSelectedId(id))} fila={filaDoChat} credencial={{ itens: queue.fila.pendentes.filter((i) => ehCredencial(i) && i.session_id === selected.id), onDecidido: queue.decidido }} ativa={abaAtual === "conversa"} handleRef={termRef} onAbrirTerminal={() => escolherAba("terminal")} esforcos={{ lista: esforcos.lista, onAtualizado: esforcos.atualizado, onReload: () => void esforcos.reload() }} />
              )}
              {abaAtual === "conversa" ? null : abaAtual === "terminal" && ehChat ? (
                <TerminalDeReserva session={selected} ocupada={selected.status !== "parada"} trocando={trocandoModo} erro={erroModo} onAbrir={() => void trocarModo(selected, "terminal")} />
              ) : abaAtual === "chat" && root ? (
                root.status === "encerrada" ? (
                  <p className="p-5 text-muted-foreground">A orquestradora foi encerrada.</p>
                ) : root.mode === "chat" ? (
                  <ChatView key={`chat-${root.id}`} cfg={cfg} session={root} onRotacionou={(id) => void reload().then(() => setSelectedId(id))} fila={filaDoChat} credencial={{ itens: queue.fila.pendentes.filter((i) => ehCredencial(i) && i.session_id === root.id), onDecidido: queue.decidido }} handleRef={termRef} onAbrirTerminal={() => escolherAba("terminal")} esforcos={{ lista: esforcos.lista, onAtualizado: esforcos.atualizado, onReload: () => void esforcos.reload() }} />
                ) : (
                  <TerminalView key={root.id} handleRef={termRef} cfg={cfg} sessionId={root.id} focar={focoPedido === root.id} onFoco={aoMudarFoco} onSair={telaInteira ? sairDaTelaInteira : sairDoFoco} />
                )
              ) : abaAtual === "linha" ? (
                <Timeline key={`linha-${selected.id}`} api={api} sessionId={selected.id} versao={versaoLinha} />
              ) : abaAtual === "custo" ? (
                <SessionCostPanel key={selected.id} store={store} session={selected} cfg={cfg} />
              ) : selected.status === "encerrada" ? (
                <div className="flex items-center gap-3 p-5 text-muted-foreground">
                  <span>Sessão encerrada.</span>
                  <Button onClick={() => abrirHistorico(selected.title)} className="min-h-[44px]">
                    Reabrir ou renovar pelo Histórico
                  </Button>
                </div>
              ) : (
                <TerminalView key={selected.id} handleRef={termRef} cfg={cfg} sessionId={selected.id} focar={focoPedido === selected.id} onFoco={aoMudarFoco} onSair={telaInteira ? sairDaTelaInteira : sairDoFoco} />
              )}
            </>
          ) : (
            <p className="p-5 text-muted-foreground">{state === "ok" ? "Nenhuma sessão aberta." : ""}</p>
          )}
        </AreaAnexo>
        {temColunaDireita && <Divisoria lado="dir" rotulo="Largura da coluna Executoras" valor={colunas.atual.dir} {...colunas.limites("dir")} onMudar={(px, p) => colunas.mudar("dir", px, p)} onReset={() => colunas.reset("dir")} />}
        {painelAberto && sessaoDoPainel ? (
          <div data-testid="coluna-painel" className={cn("flex max-h-[60vh] min-h-0 w-full flex-none flex-col overflow-hidden rounded-[28px] bg-superficie-1 md:max-h-none", painelExpandido ? "md:w-[max(var(--col-dir),min(60%,calc(100%_-_var(--col-esq)_-_24px_-_360px)))]" : "md:w-[var(--col-dir,320px)]")}>
            <PainelArtifact key={sessaoDoPainel} cfg={cfg} sessionId={sessaoDoPainel} />
          </div>
        ) : (
        <ExecutorList
          parent={root}
          executors={executors}
          selectedId={selected?.id ?? null}
          onSelect={(id) => { setTab("terminal"); setSelectedId(id); }}
          onRename={(s, t) => void renomear(s, t)}
          onEnd={(s) => setEncerrando({ session: s, modo: "confirmar", enviando: false })}
          onResume={(s) => void retomar([s.id], "Não consegui retomar a sessão.")}
          onCopyId={(s) => void copiarId(s)}
          onAbrirPR={(s) => void abrirPRDaSessao(s)}
          onAbrirEditor={temEditor ? (s) => void abrirNoEditor(s) : undefined}
          onMover={iniciarMover}
          onNaoLida={marcarComoNaoLida}
          onFork={(s, wt) => void forkar(s, wt)}
          etapas={etapasDasExecutoras}
        />
        )}
      </div>
      )}
      {menuCab && selected && (
        <SessionMenu
          session={selected}
          x={menuCab.x}
          y={menuCab.y}
          onClose={fecharMenuCab}
          onChoose={(on) => alternarOrquestradora(selected, on)}
          executorasVivas={executorasVivas(map, selected)}
          onRename={() => setEditandoCab(true)}
          onEnd={() => setEncerrando({ session: selected, modo: "confirmar", enviando: false })}
          onResume={() => void retomar([selected.id], "Não consegui retomar a sessão.")}
          onCopyId={() => void copiarId(selected)}
          onCopyPasta={() => void copiarPasta(selected)}
          onAbrirPR={() => void abrirPRDaSessao(selected)}
          onAbrirEditor={temEditor ? () => void abrirNoEditor(selected) : undefined}
          onVerDiff={() => setDiffAberto(true)}
          onMover={() => iniciarMover(selected)}
          onNaoLida={() => marcarComoNaoLida(selected)}
          onFork={(wt) => void forkar(selected, wt)}
          onNovaComResumo={() => setRenovando({ session_id: selected.id, title: selected.title, area: selected.area, agent: selected.agent, model: selected.model, account: selected.account, summary: null, orchestrator: selected.orchestrator, context_tokens: selected.context_tokens, cost_usd: selected.cost_usd, ended_at: selected.ended_at ?? "" })}
          onAbrirTerminal={ehChat && selected.status !== "encerrada" ? () => escolherAba("terminal") : undefined}
          onPedidos={selected.orchestrator ? abrirPedidos : undefined}
        />
      )}
      {pedidosDono && <PainelPedidos lista={pedidosDono === "carregando" ? null : pedidosDono} onFechar={() => setPedidosDono(null)} />}
      {diffAberto && selected && <DiffView cfg={cfg} session={selected} onClose={() => setDiffAberto(false)} />}
      {perfilAberto && <PerfilDialog contas={contasPlano.items} onClose={() => setPerfilAberto(false)} />}
      {tour.aberto && view === "sessoes" && !telaInteira && <Tour passos={PASSOS_DESKTOP} onFechar={tour.fechar} />}
      {atalhosAberto && <AtalhosDialog onClose={() => setAtalhosAberto(false)} />}
      {consumoAberto && <ConsumoDialog cfg={cfg} onClose={() => setConsumoAberto(false)} />}
      {dispositivosAberto && <DispositivosDialog api={api} onClose={() => setDispositivosAberto(false)} />}
      {movendo && (
        <MoverContaDialog
          cfg={cfg}
          session={movendo.session}
          erro={movendo.erro}
          enviando={movendo.enviando}
          executoras={Math.max(childrenOf(map, movendo.session.id).length, movendo.session.children_active ?? 0)}
          onCancelar={() => setMovendo(null)}
          onConfirmar={(c) => void confirmarMover(c)}
        />
      )}
      {orqDialogo && (
        <OrquestradoraDialog
          session={orqDialogo.session}
          enviando={orqDialogo.enviando}
          onCancelar={() => setOrqDialogo(null)}
          onEscolher={(e) => void escolherOrquestradora(orqDialogo.session, e)}
        />
      )}
      {editorAberto && <EditorDialog onClose={() => setEditorAberto(false)} />}
      {encerrando && (
        <EncerrarDialog
          modo={encerrando.modo}
          session={encerrando.session}
          executoras={Math.max(childrenOf(map, encerrando.session.id).length, encerrando.session.children_active ?? 0, 1)}
          enviando={encerrando.enviando}
          onCancelar={() => setEncerrando(null)}
          onConfirmar={() => void encerrar(encerrando.session, encerrando.modo === "cascata")}
        />
      )}
      {desfazer && (
        <DesfazerAviso
          key={desfazer.chave}
          texto={desfazer.texto}
          onExpirar={() => setDesfazer(null)}
          onDesfazer={() => {
            const d = desfazer;
            setDesfazer(null);
            void retomar(d.ids, "Não foi possível desfazer.");
          }}
        />
      )}
      {paletaAberta && <CommandPalette api={api} acoes={acoesPaleta} onAcao={aoEscolherAcao} onSessao={aoEscolherSessao} onClose={() => setPaletaAberta(false)} />}
      {renovando && (
        <RenewDialog
          cfg={cfg}
          item={renovando}
          onClose={() => setRenovando(null)}
          onRenewed={(s) => {
            setRenovando(null);
            // Recarrega antes de selecionar: sem a sessão nova no mapa, a seleção cairia na primeira da lista.
            void reload().then(() => abrirTerminal(s.id));
          }}
        />
      )}
      {novaAberta && (
        <NewSessionDialog
          cfg={cfg}
          inicial={novaInicial}
          sessoes={Object.values(map)}
          onClose={() => setNovaAberta(false)}
          onIrParaContas={() => setView("contas")}
          onAbrirPassos={() => abrirPassos("agente")}
          onCreated={(s) => {
            setNovaAberta(false);
            // Recarrega antes de selecionar: sem a sessão no mapa, a seleção cairia na primeira da lista.
            void reload().then(() => setSelectedId(s.id));
          }}
        />
      )}
      </div>
    </div>
    </ConexaoContext.Provider>
  );
}
