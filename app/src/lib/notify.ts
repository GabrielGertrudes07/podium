// Notificações do sistema (plano 05, dono; plano 36 acrescentou "precisa de você" e "fim de turno"): texto FIXO e sem conteúdo sensível.
// O comando exato fica só dentro do app; aqui o texto nunca recebe dado de fora (nem título de sessão).
import type { PodiumEvent } from "@contrato/types";
import { lerAvisos } from "./avisos";

export type CasoNotificacao = "aprovacao" | "termino" | "teto" | "loop" | "pergunta" | "turno";

export const TEXTO_NOTIFICACAO: Record<CasoNotificacao, { titulo: string; corpo: string }> = {
  aprovacao: { titulo: "Podium: aprovação pendente", corpo: "Uma sessão está esperando a sua decisão. Abra o Podium para ver o pedido." },
  termino: { titulo: "Podium: sessão terminou", corpo: "Uma sessão foi encerrada. Abra o Podium para ver o resultado." },
  teto: { titulo: "Podium: teto de gasto", corpo: "O gasto de hoje ultrapassou o teto diário que você definiu." },
  pergunta: { titulo: "Podium: precisa de você", corpo: "Uma sessão está esperando uma resposta ou uma permissão sua. Abra o Podium para ver qual." },
  turno: { titulo: "Podium: sessão terminou o turno", corpo: "Uma sessão parou e espera a sua próxima instrução. Abra o Podium para ver o resultado." },
  loop: { titulo: "Podium: possível loop", corpo: "Uma sessão parece estar repetindo a mesma ação. Abra o Podium para conferir." },
};

/** `sessionId` (quando o aviso é de uma sessão) serve só para o clique abrir a sessão; nunca vai no texto. */
export type Enviar = (titulo: string, corpo: string, tag: string, sessionId?: string) => void;

export interface OpcoesNotificador {
  /** A sessão está aberta na tela com a janela ativa: o dono já está olhando, não avisa. */
  emFoco?: (sessionId: string) => boolean;
  agora?: () => number;
}

/** Aprovação e "precisa de você" da mesma sessão chegam juntas (o pedido põe a sessão a esperar): um aviso só nesta janela. */
const JANELA_JUNTOS_MS = 30_000;

/** Plano 62: parada esperando tarefa de segundo plano é trabalho (o dono não tem o que fazer): conta como "ativa" para o aviso de fim de turno. */
function efetivo(status: string, motivo: string | undefined): string {
  return status === "parada" && motivo === "background" ? "ativa" : status;
}

interface Conhecida {
  status: string;
  executora: boolean;
}

/**
 * Decide se um evento merece notificação e evita repetir: cada chave (pedido, sessão, dia do teto) avisa uma vez.
 * Só reage a eventos novos: o que já estava pendente ao abrir o app não gera aviso.
 */
export class Notificador {
  private vistas = new Set<string>();
  private conhecidas = new Map<string, Conhecida>(); // sessão -> último status visto
  private avisadaEm = new Map<string, number>(); // sessão -> quando saiu o último aviso dela (aprovação ou espera)
  private seq = 0;

  constructor(
    private enviar: Enviar,
    private opcoes: OpcoesNotificador = {},
  ) {}

  /** Sessões que já existiam ao carregar: transição e término só contam para sessão conhecida. */
  semeia(sessoes: { id: string; status: string; stopped_reason?: string; parent_id?: string | null; orphan?: boolean }[]) {
    for (const s of sessoes) this.conhecidas.set(s.id, { status: efetivo(s.status, s.stopped_reason), executora: !!s.parent_id && !s.orphan });
  }

  private uma(chave: string, caso: CasoNotificacao, sessionId?: string) {
    if (this.vistas.has(chave)) return;
    this.vistas.add(chave);
    this.mandar(caso, chave, sessionId);
  }

  private mandar(caso: CasoNotificacao, tag: string, sessionId?: string) {
    const t = TEXTO_NOTIFICACAO[caso];
    if (sessionId && (caso === "aprovacao" || caso === "pergunta")) this.avisadaEm.set(sessionId, (this.opcoes.agora ?? Date.now)());
    this.enviar(t.titulo, t.corpo, tag, sessionId);
  }

  private juntoDeOutroAviso(sessionId: string) {
    const quando = this.avisadaEm.get(sessionId);
    return quando !== undefined && (this.opcoes.agora ?? Date.now)() - quando < JANELA_JUNTOS_MS;
  }

  /**
   * Transição de uma sessão já conhecida (nunca na primeira vez que a vemos, nem repetida pelo segundo evento da mesma mudança):
   * - passou a esperar o dono (pergunta, menu, permissão): avisa, salvo se ele já está nela;
   * - ativa → parada (fim de turno): avisa (a espera de segundo plano não é parada: avisa quando ela acaba e o turno termina), salvo se ele está nela, se foi o reinício do daemon (todas param juntas) ou se é
   *   executora de orquestradora (a mãe é acordada e confere; avisar cada filha vira ruído). A executora que PRECISA de você avisa.
   */
  private transicao(id: string, novoStatus: string, motivo: string | undefined, executora?: boolean) {
    const antes = this.conhecidas.get(id);
    if (!antes) return;
    const novo = efetivo(novoStatus, motivo);
    this.conhecidas.set(id, { status: novo, executora: executora ?? antes.executora });
    if (antes.status === novo || this.opcoes.emFoco?.(id)) return;
    if (novo === "precisa_voce" && antes.status !== "encerrada") {
      if (!this.juntoDeOutroAviso(id)) this.mandar("pergunta", `voce:${id}:${++this.seq}`, id);
    } else if (novo === "parada" && antes.status === "ativa" && motivo !== "daemon_reiniciou" && !(executora ?? antes.executora)) {
      this.mandar("turno", `turno:${id}:${++this.seq}`, id);
    }
  }

  evento(ev: PodiumEvent) {
    switch (ev.type) {
      case "queue.added":
        // O pedido da orquestradora (plano 05, item E) e o pedido para virar orquestradora (plano 71) também esperam uma decisão só do dono: mesmo aviso fixo.
        // O texto do pedido vem de um agente e fica só dentro do app, nunca na notificação do sistema.
        // Pergunta não: ela se responde no terminal, não na fila.
        if (ev.data.status === "pendente" && (ev.data.kind === "aprovacao" || ev.data.kind === "pedido_orquestradora" || ev.data.kind === "virar_orquestradora")) {
          const sid = ev.data.session_id;
          if (sid && this.juntoDeOutroAviso(sid)) this.vistas.add("aprov:" + ev.data.id); // o aviso de "precisa de você" já saiu
          else this.uma("aprov:" + ev.data.id, "aprovacao", sid || undefined);
        }
        return;
      case "session.created":
      case "session.updated": {
        const antes = this.conhecidas.get(ev.data.id);
        const executora = !!ev.data.parent_id && !ev.data.orphan;
        if (antes === undefined) this.conhecidas.set(ev.data.id, { status: efetivo(ev.data.status, ev.data.stopped_reason), executora });
        else {
          this.transicao(ev.data.id, ev.data.status, ev.data.stopped_reason, executora);
          if (ev.data.status === "encerrada" && antes.status !== "encerrada") this.uma("fim:" + ev.data.id, "termino");
        }
        return;
      }
      case "session.status": {
        const antes = this.conhecidas.get(ev.data.session_id);
        this.transicao(ev.data.session_id, ev.data.status, ev.data.stopped_reason);
        if (ev.data.status === "encerrada" && antes !== undefined && antes.status !== "encerrada") this.uma("fim:" + ev.data.session_id, "termino");
        return;
      }
      default:
        return;
    }
  }

  /** Chamado quando o gasto do dia passa do teto; `dia` (AAAA-MM-DD, São Paulo) limita a um aviso por dia. */
  teto(dia: string) {
    this.uma("teto:" + dia, "teto");
  }

  /** Reservado para o evento de loop (ainda não existe no contrato da API): quando existir, o app chama aqui. */
  loop(sessionId: string) {
    this.uma("loop:" + sessionId, "loop");
  }
}

/**
 * Envia pela API Notification do navegador/Electron, respeitando a chave "Avisos" (desligados não envia; sem som envia em silêncio).
 * Pede permissão uma vez e, se negada, não faz nada. Clicar abre a sessão do aviso.
 */
export function enviarPeloSistema(aoClicar?: (sessionId: string) => void): Enviar {
  return (titulo, corpo, tag, sessionId) => {
    if (typeof Notification === "undefined") return;
    const modo = lerAvisos();
    if (modo === "desligados") return;
    const mostra = () => {
      try {
        const n = new Notification(titulo, { body: corpo, tag, silent: modo === "sem-som" });
        if (n && sessionId && aoClicar) {
          n.onclick = () => {
            window.focus();
            aoClicar(sessionId);
          };
        }
      } catch {
        /* sistema recusou: o sino e a fila continuam avisando dentro do app */
      }
    };
    if (Notification.permission === "granted") mostra();
    else if (Notification.permission === "default") void Notification.requestPermission().then((p) => p === "granted" && mostra());
  };
}

export function diaEmSP(d: Date): string {
  return new Intl.DateTimeFormat("sv-SE", { timeZone: "America/Sao_Paulo", year: "numeric", month: "2-digit", day: "2-digit" }).format(d);
}
