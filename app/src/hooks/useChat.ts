// Conexão do chat de uma sessão (plano 67B): histórico estruturado + WebSocket `/chat?since=`, com reconexão e `gap`.
// Plano 92: a fila de mensagens do dono mora no DAEMON (enviar com turno em andamento enfileira lá; DELETE cancela). O app só
// mostra o retrato que o evento `queue` do WebSocket traz: recarregar a tela ou abrir de outro aparelho mostra a mesma fila.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ChatAnexo, ChatEvent, ChatQueued, ChatQueuedAnexo, DecideRequest, Decision } from "@contrato/types";
import { Api, ApiError, chatUrl, wsProtocols, type DaemonConfig } from "@/lib/api";
import { aplicar, aplicarVarios, ESTADO_VAZIO, type EstadoChat } from "@/lib/chat/estado";
import { backoffDelay } from "@/lib/terminal";

export type ConexaoChat = "carregando" | "conectado" | "reconectando" | "encerrada" | "recusada";

/** Mensagem que o daemon guarda até o turno fechar (anexos sem os bytes). */
export interface MensagemNaFila {
  id: string;
  texto: string;
  anexos: ChatQueuedAnexo[];
}

export interface UseChat {
  estado: EstadoChat;
  conexao: ConexaoChat;
  /** Mensagens que esperam o turno acabar, na fila do daemon (cancelar tira da fila). */
  fila: MensagemNaFila[];
  /** Erro de envio ou de histórico, em português, para o dono ver. */
  erro: string | null;
  limparErro: () => void;
  /** Há histórico mais antigo no daemon. */
  temMais: boolean;
  carregandoMais: boolean;
  carregarMais: () => Promise<void>;
  enviar: (texto: string, anexos?: ChatAnexo[]) => Promise<boolean>;
  cancelarFila: (id: string) => Promise<void>;
  parar: () => Promise<boolean>;
  /** Plano 92: para o turno; o daemon entrega a fila inteira, junta e em ordem, no turno seguinte. Sem turno rodando não faz nada. */
  pararEEnviarFila: () => Promise<void>;
  parando: boolean;
  decidir: (queueId: string, decision: Decision, extra?: Omit<DecideRequest, "decision">) => Promise<boolean>;
  /** Como `decidir`, mas o erro volta para o cartão (rejeita com o ApiError) em vez de ir para o aviso global da conversa. */
  decidirItem: (queueId: string, decision: Decision, extra?: Omit<DecideRequest, "decision">) => Promise<void>;
}

interface Opcoes {
  cfg: DaemonConfig;
  sessionId: string;
  WebSocketImpl?: typeof WebSocket;
  baseDelayMs?: number;
  maxDelayMs?: number;
  /** A sessão acabou de ser encerrada (vem do estado da lista): não tenta reconectar. */
  encerrada?: boolean;
  /** Plano 80: o daemon entregou a mensagem à sessão sucessora (rotated_to): o app tem que ir até ela, senão o prompt não aparece aqui. */
  onRotacionou?: (novaId: string) => void;
}

const PAGINA = 200;
const TENTATIVAS_HISTORICO = 3;

function daFila(q: ChatQueued): MensagemNaFila {
  return { id: q.id, texto: q.text, anexos: q.anexos ?? [] };
}

function novoId(): string {
  return typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `c-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function mensagemDe(e: unknown, padrao: string): string {
  return e instanceof ApiError ? e.message : padrao;
}

export function useChat({ cfg, sessionId, WebSocketImpl, baseDelayMs, maxDelayMs, encerrada, onRotacionou }: Opcoes): UseChat {
  const api = useMemo(() => new Api(cfg), [cfg.addr, cfg.token]); // eslint-disable-line react-hooks/exhaustive-deps
  const [estado, setEstado] = useState<EstadoChat>(ESTADO_VAZIO);
  const [conexao, setConexao] = useState<ConexaoChat>("carregando");
  const [fila, setFila] = useState<MensagemNaFila[]>([]);
  const [erro, setErro] = useState<string | null>(null);
  const [antes, setAntes] = useState<string | null>(null);
  const [carregandoMais, setCarregandoMais] = useState(false);
  const [parando, setParando] = useState(false);
  const ref = useRef<EstadoChat>(ESTADO_VAZIO);
  const filaVersao = useRef(0); // versão do último retrato da fila: retrato mais velho que ele (fora de ordem) é descartado
  // A sessão encerrar com a tela aberta não pode refazer a conexão (e apagar a conversa na tela): lê-se por ref.
  const encerradaRef = useRef(!!encerrada);
  encerradaRef.current = !!encerrada;
  const onRotacionouRef = useRef(onRotacionou);
  onRotacionouRef.current = onRotacionou;

  useEffect(() => {
    if (encerrada) setConexao("encerrada");
  }, [encerrada]);

  // Troca de sessão: tudo recomeça (nada da conversa anterior vaza para a nova). A fila volta pelo retrato que o daemon manda ao conectar.
  useEffect(() => {
    ref.current = ESTADO_VAZIO;
    filaVersao.current = 0;
    setEstado(ESTADO_VAZIO);
    setFila([]);
    setErro(null);
    setAntes(null);
    setParando(false);
    setConexao("carregando");
    let vivo = true;
    let ws: WebSocket | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let tentativa = 0;
    let carregando = false; // histórico em curso depois de um gap: o ao vivo espera aqui
    let buffer: ChatEvent[] = [];
    let geracao = 0; // cada gap abre uma geração: o histórico de um gap anterior que chega tarde é descartado
    let quadro = 0;
    const WS = WebSocketImpl ?? WebSocket;

    // Uma renderização por quadro, não uma por pedaço de texto do streaming.
    const publicar = () => {
      if (quadro) return;
      const agendar = typeof requestAnimationFrame === "function" ? requestAnimationFrame : (f: () => void) => setTimeout(f, 0) as unknown as number;
      quadro = agendar(() => {
        quadro = 0;
        if (vivo) setEstado(ref.current);
      });
    };
    const empurrar = (ev: ChatEvent) => {
      if (carregando) {
        buffer.push(ev);
        return;
      }
      ref.current = aplicar(ref.current, ev);
      publicar();
    };
    // Devolve se o histórico entrou; o erro só aparece para o dono quando `avisar` (a última tentativa).
    const historico = async (g: number, avisar = true): Promise<boolean> => {
      try {
        const h = await api.getConversation(sessionId, { limit: PAGINA });
        if (!vivo || g !== geracao) return false;
        ref.current = aplicarVarios(ESTADO_VAZIO, h.events);
        setAntes(h.before ?? null);
        return true;
      } catch (e) {
        if (vivo && g === geracao && avisar) setErro(mensagemDe(e, "Não consegui carregar a conversa."));
        return false;
      }
    };
    const conectar = () => {
      if (!vivo) return;
      let sock: WebSocket;
      try {
        sock = new WS(chatUrl(cfg, sessionId, ref.current.ultimaSeq), wsProtocols(cfg));
      } catch {
        setConexao("recusada");
        return;
      }
      ws = sock;
      let abriu = false;
      sock.onopen = () => {
        abriu = true;
        tentativa = 0;
        setConexao(encerradaRef.current ? "encerrada" : "conectado");
      };
      sock.onmessage = (e: MessageEvent) => {
        if (typeof e.data !== "string") return;
        let ev: ChatEvent;
        try {
          ev = JSON.parse(e.data) as ChatEvent;
        } catch {
          return; // quadro que não é um evento: ignora
        }
        if (ev.kind === "queue") {
          // Retrato completo da fila no daemon, fora do histórico (sem seq): vale na hora, mesmo com o histórico carregando.
          const q = ev.queue;
          if (q && q.version >= filaVersao.current) {
            filaVersao.current = q.version;
            setFila(q.items.map(daFila));
          }
          return;
        }
        if (ev.kind === "gap") {
          // O que o app perdeu já saiu do anel (ou o daemon reiniciou): o histórico do daemon vira a base e o ao vivo segue em cima.
          const g = ++geracao;
          carregando = true;
          buffer = [];
          void historico(g).then(() => {
            if (!vivo || g !== geracao) return;
            carregando = false;
            const b = buffer;
            buffer = [];
            for (const x of b) ref.current = aplicar(ref.current, x);
            setEstado(ref.current);
          });
          return;
        }
        empurrar(ev);
      };
      sock.onclose = () => {
        if (ws === sock) ws = null;
        if (!vivo) return;
        // Sem conexão a fila é desconhecida: o daemon manda o retrato de novo ao reconectar (e se o agente reiniciou, ela vem vazia).
        filaVersao.current = 0;
        setFila([]);
        if (encerradaRef.current) return setConexao("encerrada"); // sessão encerrada: não há o que reconectar
        const tentar = () => {
          setConexao("reconectando");
          timer = setTimeout(conectar, backoffDelay(tentativa++, baseDelayMs, maxDelayMs));
        };
        if (abriu) return tentar();
        // Nunca abriu: daemon fora do ar (tenta de novo) ou recusa permanente (401, 404, sessão encerrada).
        void api
          .getSession(sessionId)
          .then((s) => {
            if (!vivo) return;
            if (s.status === "encerrada") return setConexao("encerrada");
            tentar();
          })
          .catch((e: unknown) => {
            if (!vivo) return;
            const st = e instanceof ApiError ? e.status : 0;
            if (st === 401 || st === 403 || st === 404) return setConexao("recusada");
            tentar();
          });
      };
      sock.onerror = () => {
        /* o onclose cuida da reconexão */
      };
    };

    void (async () => {
      carregando = true;
      // Daemon ainda subindo ou rede falhando: tenta de novo antes de mostrar a conversa vazia; sem histórico, conecta mesmo assim.
      for (let i = 0; i < TENTATIVAS_HISTORICO; i++) {
        if (await historico(0, i === TENTATIVAS_HISTORICO - 1)) break;
        if (!vivo) return;
        if (i < TENTATIVAS_HISTORICO - 1) await new Promise((r) => setTimeout(r, backoffDelay(i, baseDelayMs, maxDelayMs)));
        if (!vivo) return;
      }
      if (!vivo) return;
      carregando = false;
      for (const x of buffer) ref.current = aplicar(ref.current, x);
      buffer = [];
      setEstado(ref.current);
      if (encerradaRef.current) return setConexao("encerrada");
      conectar();
    })();

    return () => {
      vivo = false;
      if (timer) clearTimeout(timer);
      if (quadro && typeof cancelAnimationFrame === "function") cancelAnimationFrame(quadro);
      if (ws) {
        ws.onmessage = ws.onopen = ws.onclose = null;
        ws.close();
      }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, sessionId, cfg.addr, cfg.token, WebSocketImpl]);

  const postar = useCallback(
    async (m: { id: string; texto: string; anexos: ChatAnexo[] }): Promise<boolean> => {
      try {
        const r = await api.sendChatMessage(sessionId, { client_id: m.id, text: m.texto, ...(m.anexos.length ? { anexos: m.anexos } : {}) });
        if (r.rotated_to) onRotacionouRef.current?.(r.rotated_to);
        return true;
      } catch (e) {
        setErro(mensagemDe(e, "Não consegui enviar a mensagem."));
        return false;
      }
    },
    [api, sessionId],
  );

  // Com turno em andamento o daemon enfileira (202 queued) e o evento `queue` traz a fila de volta; sem turno, vai direto.
  const enviar = useCallback(
    async (texto: string, anexos: ChatAnexo[] = []): Promise<boolean> => {
      setErro(null);
      return postar({ id: novoId(), texto, anexos });
    },
    [postar],
  );

  const cancelarFila = useCallback(
    async (id: string) => {
      try {
        await api.cancelQueuedMessage(sessionId, id);
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 404)) return setErro(mensagemDe(e, "Não consegui cancelar a mensagem da fila.")); // 404: já saiu ou foi cancelada
      }
      setFila((f) => f.filter((m) => m.id !== id)); // o retrato do daemon, quando chega, confirma
    },
    [api, sessionId],
  );

  const rodando = estado.rodando;
  useEffect(() => {
    if (!rodando) setParando(false);
  }, [rodando]);

  const parar = useCallback(async (): Promise<boolean> => {
    setParando(true);
    try {
      await api.interruptChat(sessionId);
      return true;
    } catch (e) {
      setErro(mensagemDe(e, "Não consegui parar o turno."));
      setParando(false);
      return false;
    }
  }, [api, sessionId]);

  const pararEEnviarFila = useCallback(async () => {
    if (!ref.current.rodando) return; // o turno já fechou: o daemon já entregou a fila
    await parar();
  }, [parar]);

  const decidir = useCallback(
    async (queueId: string, decision: Decision, extra: Omit<DecideRequest, "decision"> = {}) => {
      try {
        await api.decideQueue(queueId, decision, extra);
        return true;
      } catch (e) {
        setErro(mensagemDe(e, "Não consegui registrar a decisão."));
        return false;
      }
    },
    [api],
  );

  const decidirItem = useCallback(
    async (queueId: string, decision: Decision, extra: Omit<DecideRequest, "decision"> = {}) => {
      await api.decideQueue(queueId, decision, extra);
    },
    [api],
  );

  const carregarMais = useCallback(async () => {
    if (!antes || carregandoMais) return;
    setCarregandoMais(true);
    try {
      const h = await api.getConversation(sessionId, { before: antes, limit: PAGINA });
      // Mais antigas entram na frente; o que já está na tela não repete (por seq).
      const vistas = new Set(ref.current.entradas.map((e) => e.seq));
      const velho = aplicarVarios(ESTADO_VAZIO, h.events).entradas.filter((e) => !vistas.has(e.seq));
      ref.current = { ...ref.current, entradas: [...velho, ...ref.current.entradas] };
      setEstado(ref.current);
      setAntes(h.before ?? null);
    } catch (e) {
      setErro(mensagemDe(e, "Não consegui carregar o histórico."));
    } finally {
      setCarregandoMais(false);
    }
  }, [api, sessionId, antes, carregandoMais]);

  return { estado, conexao, fila, erro, limparErro: () => setErro(null), temMais: !!antes, carregandoMais, carregarMais, enviar, cancelarFila, parar, pararEEnviarFila, parando, decidir, decidirItem };
}
