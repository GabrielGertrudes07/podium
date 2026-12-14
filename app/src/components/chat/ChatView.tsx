// Aba "Conversa" (plano 67B): mensagens + compositor de uma sessão em modo chat. A conexão, a fila local e o histórico
// ficam no useChat; aqui só se juntam as peças e se explica o que acontece quando algo falha.
import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import type { ChatBgTask, Esforco, PedidoSalvo, QueueItem, Session } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { useChat } from "@/hooks/useChat";
import { Button } from "@/components/ui";
import { Spinner } from "@/components/Spinner";
import type { TerminalHandle } from "@/components/TerminalView";
import { Mensagens } from "./Mensagens";
import type { EnviarPara } from "./AcoesResposta";
import { sessoesDeDestino, textoRepassado } from "@/lib/chat/pedidos";
import { Compositor, type CompositorHandle } from "./Compositor";
import type { MenuMaisDados } from "./MenuMais";
import { EsforcosNoChat } from "./CartaoEsforco";
import { PedidosNoChat } from "./CartaoPedidoNoChat";
import { FilaBolhas } from "./FilaBolhas";
import { pedidosNoChat } from "@/lib/queue";
import { HistoricoAnterior } from "./HistoricoAnterior";
import { entradaDosChips, escolherChips } from "@/lib/chat/chips";
import { ColunaChat } from "./ColunaChat";
import { CredencialNoChat, PainelCredencial } from "./CartaoCredencial";
import { SessaoDoChatProvider } from "@/components/artifacts/ArtifactsProvider";
import { BotaoPainel, ColunaPainel, SecaoPainelCelular, usePainelAberto, useProgresso } from "./PainelProgresso";
import { temConteudo } from "@/lib/chat/progresso";
import { useAlimentarArtifacts } from "@/components/artifacts/useAlimentarArtifacts";

export interface ChatViewProps {
  cfg: DaemonConfig;
  session: Session;
  /** Falso = montado mas oculto (outra aba da sessão está na frente): a conexão e o rascunho continuam vivos. */
  ativa?: boolean;
  /** O AreaAnexo (soltar arquivo em qualquer parte da área da sessão) fala com o chat por aqui. */
  handleRef?: RefObject<TerminalHandle | null>;
  /** O dono quer o terminal de reserva (aba Terminal). Ausente no celular (não há terminal lá): o botão some. */
  onAbrirTerminal?: () => void;
  /** Plano 67E: o celular usa o mesmo chat, com o compositor fixo (safe-area), foto da câmera e e, desde o plano 26, também anexa qualquer arquivo pela cópia do daemon (/anexos). */
  celular?: boolean;
  /** Plano 67E: veio do push "Precisa de você": rola até o cartão de decisão pendente assim que ele aparecer. */
  irAoPendente?: boolean | number; // número novo = rolar de novo ao cartão pendente (push com a sessão já aberta)
  /** Orquestradora: os esforços dela (plano/corte para aprovar aparecem na conversa, com o cartão do 59B). */
  esforcos?: { lista: Esforco[]; onAtualizado: (e: Esforco) => void; onReload: () => void };
  /**
   * A fila "Precisa de você" (a mesma do app, por eventos). O chat filtra os desta sessão: pedidos que a sessão fez ao dono viram cartão
   * aqui (plano 41: virar orquestradora, pasta fora da área, pedir_ao_dono, automação) e a linha da ferramenta mostra o estado do pedido.
   */
  fila?: { pendentes: QueueItem[]; decididos?: QueueItem[]; onDecidido: (item: QueueItem) => void };
  /** Plano 22: esta sessão continua outra que passou do teto de contexto (a troca é do daemon, sem aprovação): só avisa e leva à antiga. */
  /**
   * Segredos no Podium: pedidos de credencial pendentes desta sessão (mesmo item da fila). Presente = dá para mandar credencial (só no
   * Mac): o item "Mandar credencial" no menu "+" sempre; o cadeado do compositor só com pedido pendente (plano 41).
   */
  credencial?: { itens: QueueItem[]; onDecidido: (item: QueueItem) => void };
  /** Plano 80: a mensagem foi para a sucessora desta sessão (rotação); o app seleciona a nova. */
  onRotacionou?: (novaId: string) => void;
}

export function ChatView({ cfg, session, ativa = true, handleRef, onAbrirTerminal, celular = false, irAoPendente = false, esforcos, fila, credencial, onRotacionou }: ChatViewProps) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const encerrada = session.status === "encerrada";
  const chat = useChat({ cfg, sessionId: session.id, encerrada, onRotacionou });
  const compositor = useRef<CompositorHandle>(null);
  // Plano 26: o menu "+" (skills e conectores desta sessão). Estável por sessão: o menu relê as listas só ao abrir.
  const menuMais = useMemo<MenuMaisDados>(
    () => ({
      carregarSkills: () => api.getSkills(session.id),
      carregarConectores: () => api.getConectores(session.id),
      ligarConector: (id, ligado) => api.setConector(session.id, id, ligado),
      autenticarConector: (id) => api.autenticarConector(session.id, id),
      adicionarConector: (pedido) => api.adicionarConector(session.id, pedido),
      removerConector: (id) => api.removerConector(session.id, id),
      carregarIcone: (id) => api.iconeConector(session.id, id),
      abrirLogin: async (url) => {
        if (window.podium?.abrirLogin) return (await window.podium.abrirLogin(url)).ok;
        return window.open(url, "_blank", "noopener,noreferrer") !== null; // PWA/celular: o navegador abre; o Electron nunca cai aqui
      },
    }),
    [api, session.id],
  );
  const [credAberto, setCredAberto] = useState(false);
  // Plano 111: pedidos salvos (com as variáveis desta sessão) e "Enviar para…".
  const [pedidos, setPedidos] = useState<PedidoSalvo[]>([]);
  useEffect(() => {
    let vivo = true;
    api.getPedidosSalvos(session.id).then((p) => vivo && setPedidos(p)).catch(() => vivo && setPedidos([]));
    return () => {
      vivo = false;
    };
  }, [api, session.id, session.status, session.git?.pr?.number]); // o estado e o PR entram nas variáveis
  const enviarPara = useMemo<EnviarPara>(
    () => ({
      listar: async () => sessoesDeDestino(await api.listSessions(), session.id),
      enviar: async (destino, trecho) => {
        const r = await api.sendChatMessage(destino, { client_id: `repasse-${session.id}-${Date.now()}`, text: textoRepassado(session.title, trecho) });
        return { queued: !!r.queued };
      },
    }),
    [api, session.id, session.title],
  );

  useEffect(() => {
    if (!handleRef || !ativa) return;
    const h: TerminalHandle = {
      sessionId: session.id,
      inserir: () => false, // não há prompt de terminal aqui: o arquivo entra pelo compositor
      anexarArquivos: async (arquivos) => (await compositor.current?.receberArquivos(arquivos)) ?? { ok: 0, erros: ["O compositor do chat não está aberto."] },
    };
    handleRef.current = h;
    return () => {
      if (handleRef.current === h) handleRef.current = null;
    };
  }, [handleRef, session.id, ativa]);

  const { estado, conexao } = chat;
  useAlimentarArtifacts(session.id, estado, conexao);
  const sessaoDoChat = useMemo(() => ({ cfg, sessionId: session.id }), [cfg, session.id]);
  const fatal = estado.fatal;
  const progresso = useProgresso(estado.entradas);
  const [painelAberto, setPainelAberto] = usePainelAberto(session.id, !celular);
  const painelComConteudo = temConteudo(progresso);
  const semConexao = conexao === "reconectando" || conexao === "recusada";
  const bloqueio = encerrada ? "Sessão encerrada: só dá para ler a conversa." : fatal ? "O agente parou com um erro: veja acima." : undefined;
  // Plano 177: respostas rápidas por regra (motivo da parada + última resposta); o cartão "Agora" só existe para a orquestradora.
  const chips = useMemo(
    () => escolherChips(entradaDosChips({ session, entradas: estado.entradas, rodando: estado.rodando, fila: chat.fila.length, bloqueado: !!bloqueio })),
    [session, estado.entradas, estado.rodando, chat.fila.length, bloqueio],
  );
  // Plano 239: pergunta aberta → o compositor avisa; com UMA pergunta, "Enviar como resposta" fecha o cartão com o texto livre ("Outro").
  const perguntaPendente = useMemo(() => {
    const e = estado.entradas.find((x) => x.tipo === "ask" && !x.resolvido && x.ask.kind === "question");
    if (!e || e.tipo !== "ask") return undefined;
    const qs = e.ask.questions ?? [];
    const pergunta = qs.length === 1 ? qs[0].question : undefined;
    return { pergunta, responder: async (texto: string) => { if (pergunta) await chat.decidirItem(e.ask.queue_id, "aprovar", { answers: { [pergunta]: texto } }); } };
  }, [estado.entradas, chat.decidirItem]);
  const bg = estado.segundoPlano.filter((t) => t.status === "running");
  // Plano 41: o cadeado só aparece com pedido de credencial pendente desta sessão (o mesmo item da fila) e leva ao cartão seguro dele;
  // sem pedido, "Mandar credencial" fica no menu "+" e abre o painel livre. Só no Mac (presença de `credencial`).
  const credPendentes = credencial?.itens.filter((i) => i.session_id === session.id && i.status === "pendente") ?? [];
  const raiz = useRef<HTMLElement>(null);
  function abrirCredencial() {
    const cartao = raiz.current?.querySelector<HTMLElement>('[data-testid="credencial-pendente"]');
    if (!cartao) {
      setCredAberto((v) => !v);
      return;
    }
    cartao.scrollIntoView?.({ block: "center", behavior: "smooth" });
    (cartao.querySelector<HTMLElement>("input, textarea, button") ?? cartao).focus({ preventScroll: true });
  }
  const pedidosPendentes = useMemo(() => (fila ? pedidosNoChat(fila.pendentes, session.id) : []), [fila, session.id]);
  // itens desta sessão (pendentes e decididos conhecidos) para a linha da ferramenta que fez o pedido
  const itensDaSessao = useMemo(() => {
    if (!fila) return [];
    const pend = fila.pendentes.filter((i) => i.session_id === session.id);
    const ids = new Set(pend.map((i) => i.id));
    return [...pend, ...(fila.decididos ?? []).filter((i) => i.session_id === session.id && !ids.has(i.id))];
  }, [fila, session.id]);

  return (
    <SessaoDoChatProvider value={sessaoDoChat}>
    <section ref={raiz} aria-label="Conversa" data-testid="chat-view" hidden={!ativa} className={ativa ? "flex min-h-0 flex-1 flex-row" : "hidden"}>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      {painelComConteudo && celular && <SecaoPainelCelular progresso={progresso} aberto={painelAberto} onAlternar={() => setPainelAberto(!painelAberto)} />}
      {painelComConteudo && !celular && (
        <div className="flex flex-none justify-end px-3 pt-1"><BotaoPainel aberto={painelAberto} onAlternar={() => setPainelAberto(!painelAberto)} /></div>
      )}
      {semConexao && (
        <p role="status" data-testid="chat-conexao" className="flex-none px-5 py-1.5 text-center text-[12.5px] text-aviso-texto">
          {conexao === "reconectando" ? "Reconectando ao daemon… a conversa continua de onde parou." : "O daemon recusou a conexão do chat. Confira o login do app e tente de novo."}
        </p>
      )}
      <Mensagens
        estado={estado}
        temMais={chat.temMais}
        carregandoMais={chat.carregandoMais}
        onCarregarMais={() => void chat.carregarMais()}
        acoes={{ decidir: chat.decidirItem }}
        irAoPendente={irAoPendente}
        agent={session.agent}
        sessaoId={session.id}
        onTentarDeNovo={(t) => void chat.enviar(t)}
        enviarPara={enviarPara}
        pedidos={itensDaSessao}
        topo={session.renewed_from ? <HistoricoAnterior cfg={cfg} sessionId={session.id} agent={session.agent} renovadaDe={session.renewed_from} /> : undefined}
        rodape={
          (pedidosPendentes.length > 0 || esforcos || credencial || chat.fila.length > 0) && (
            <>
              {credencial && <CredencialNoChat cfg={cfg} itens={credencial.itens} onDecidido={credencial.onDecidido} celular={celular} />}
              {fila && <PedidosNoChat cfg={cfg} itens={pedidosPendentes} sessao={session.title} onDecidido={fila.onDecidido} celular={celular} />}
              <FilaBolhas
                fila={chat.fila}
                rodando={estado.rodando}
                parando={chat.parando}
                esperaPergunta={!!perguntaPendente}
                onEnviarAgora={chat.pararEEnviarFila}
                onCancelar={(id) => void chat.cancelarFila(id)}
                onEditar={(m) => { void chat.cancelarFila(m.id); compositor.current?.inserirTexto(m.texto); }}
              />
              {esforcos && <EsforcosNoChat cfg={cfg} esforcos={esforcos.lista.filter((e) => e.orchestrator_id === session.id)} onAtualizado={esforcos.onAtualizado} onReload={esforcos.onReload} />}
            </>
          )
        }
        vazio={conexao === "carregando" ? "Carregando a conversa…" : "Ainda não há mensagens. Escreva abaixo para começar."}
      />
      {fatal && !encerrada && (
        <ColunaChat celular={celular}>
        <div role="alert" data-testid="chat-fatal" className="mb-2 flex flex-wrap items-center gap-3 rounded-[16px] border border-err/50 px-4 py-2 text-[13px]">
          <span className="min-w-0 flex-1">{fatal.message || "O agente parou com um erro."}</span>
          {onAbrirTerminal && <Button onClick={onAbrirTerminal} className="min-h-[44px] md:min-h-[32px]">Abrir no terminal</Button>}
        </div>
        </ColunaChat>
      )}
      {chat.erro && (
        <ColunaChat celular={celular}>
        <p role="alert" data-testid="chat-erro" className="mb-2 flex items-start gap-2 rounded-[14px] border border-err/50 px-3 py-1.5 text-[12.5px] text-err">
          <span className="min-w-0 flex-1">{chat.erro}</span>
          <button type="button" aria-label="Fechar erro" onClick={chat.limparErro} className="-my-2 flex h-11 w-11 flex-none items-center justify-center md:my-0 md:h-auto md:w-auto md:px-1">×</button>
        </p>
        </ColunaChat>
      )}
      {bg.length > 0 && <FaixaSegundoPlano tarefas={bg} celular={celular} />}
      {credAberto && !celular && (
        <PainelCredencial
          cfg={cfg}
          onFechar={() => setCredAberto(false)}
          onSalvo={(linha) => {
            setCredAberto(false);
            compositor.current?.inserirTexto(linha); // só a linha sem valor; o dono decide se envia
          }}
        />
      )}
      <Compositor
        ref={compositor}
        session={session}
        pedidos={pedidos}
        chips={chips}
        perguntaPendente={perguntaPendente}
        agora={session.orchestrator ? () => api.getAgora(session.id) : undefined}
        rodando={estado.rodando}
        parando={chat.parando}
        fila={chat.fila}
        desabilitado={bloqueio}
        onEnviar={chat.enviar}
        onParar={() => void chat.parar()}
        onPararEEnviarFila={chat.pararEEnviarFila}
        celular={celular}
        onTrocarModelo={async (patch) => { await api.updateSession(session.id, patch); }}
        onTrocarPermissao={async (modo) => { await api.setPermissionMode(session.id, modo); }}
        menuMais={menuMais}
        copiar={(f) => api.anexar(session.id, f)}
        completar={celular ? undefined : async (p) => (await api.completePath(p)).items}
        onCredencial={credencial && !celular && credPendentes.length > 0 ? abrirCredencial : undefined}
        onMandarCredencial={credencial && !celular ? abrirCredencial : undefined}
        onRascunho={(id, temTexto) => void api.setRascunho(id, temTexto).catch(() => {})} // o aviso é só uma cortesia: falhar não atrapalha o chat
      />
      </div>
      {painelComConteudo && !celular && painelAberto && <ColunaPainel progresso={progresso} />}
    </section>
    </SessaoDoChatProvider>
  );
}

/** Aba Terminal numa sessão em modo chat: o terminal não está aberto (só o chat fala com o agente). Trocar o modo só com a sessão parada. */
export function TerminalDeReserva({ session, ocupada, trocando, erro, onAbrir }: { session: Session; ocupada: boolean; trocando: boolean; erro: string | null; onAbrir: () => void }) {
  return (
    <div data-testid="terminal-reserva" className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
      <p className="text-[15px]">Esta sessão está no chat.</p>
      <p className="max-w-[420px] text-[13px] text-muted-foreground">
        O terminal fica de reserva: para usá-lo, a sessão precisa estar parada (o agente não pode estar no meio de um turno). A conversa continua no histórico quando você voltar.
      </p>
      <Button onClick={onAbrir} disabled={ocupada || session.status === "encerrada"} carregando={trocando} className="min-h-[44px]">
        Abrir no terminal
      </Button>
      {ocupada && session.status !== "encerrada" && <p className="text-[12.5px] text-muted-foreground">Aguarde o turno terminar ou pare a sessão para trocar.</p>}
      {erro && <p role="alert" className="text-[12.5px] text-err">{erro}</p>}
    </div>
  );
}

const MAX_TAREFAS_VISIVEIS = 3;

/** Tarefas em segundo plano (só as que rodam): cartão discreto, uma linha por tarefa (descrição em fonte normal, truncada, completa no tooltip). Mais de 3: mostra 3 e "+N" expande. */
export function FaixaSegundoPlano({ tarefas, celular }: { tarefas: Pick<ChatBgTask, "description">[]; celular?: boolean }) {
  const [expandida, setExpandida] = useState(false);
  const n = tarefas.length;
  const visiveis = expandida ? tarefas : tarefas.slice(0, MAX_TAREFAS_VISIVEIS);
  const resto = n - MAX_TAREFAS_VISIVEIS;
  return (
    <ColunaChat celular={celular}>
    <section aria-label="Rodando em segundo plano" data-testid="chat-segundo-plano" className="mb-2 min-w-0 rounded-[14px] border border-border px-3 py-2 text-[12.5px]">
      <h3 data-testid="segundo-plano-titulo" className="flex items-center gap-2 text-[12.5px] font-medium">
        <Spinner />
        <span>Rodando em segundo plano{n > 1 ? ` · ${n}` : ""}</span>
      </h3>
      <ul className="mt-1.5 flex flex-col gap-1">
        {visiveis.map((t, i) => (
          <li key={i} data-testid="segundo-plano-tarefa" title={t.description || undefined} className="flex min-w-0 items-center gap-2 text-muted-foreground">
            <span aria-hidden="true" className="h-1.5 w-1.5 flex-none rounded-full bg-run" />
            <span className="min-w-0 flex-1 truncate">{t.description || "Tarefa sem descrição"}</span>
          </li>
        ))}
      </ul>
      {resto > 0 && (
        <button
          type="button"
          data-testid="segundo-plano-mais"
          aria-expanded={expandida}
          onClick={() => setExpandida((v) => !v)}
          className="mt-1 min-h-[44px] rounded-full px-2 text-left text-[12px] text-muted-foreground hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[28px]"
        >
          {expandida ? "mostrar menos" : `+${resto}`}
        </button>
      )}
      <p className="mt-1 text-[11.5px] text-muted-foreground">O agente continua sozinho quando terminarem.</p>
    </section>
    </ColunaChat>
  );
}
