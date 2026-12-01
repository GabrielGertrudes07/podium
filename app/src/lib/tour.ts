// Plano 74: tour de primeiro uso (spotlight + balão sobre os elementos reais). Sem React, testável.
// Cada passo aponta para um elemento marcado com `data-tour="<alvo>"` no próprio componente; o teste de tour.test.ts
// falha se um desses atributos sumir do código. Passo cujo elemento não está na tela (sem sessão, tela estreita) é pulado.

export interface PassoTour {
  /** Valor do atributo data-tour do elemento destacado. */
  alvo: string;
  titulo: string;
  texto: string;
}

/** Casca do Mac (e do navegador em tela larga): lista, cartão, painel, cabeçalho, executoras e a barra lateral (telas, Fila, Preferências e ajuda). */
export const PASSOS_DESKTOP: readonly PassoTour[] = [
  {
    alvo: "nova-sessao",
    titulo: "Nova sessão",
    texto: "Comece por aqui. Escolha a conta e a pasta do projeto, e o Podium abre um agente (Claude Code ou Codex, conforme a conta) trabalhando nela.",
  },
  {
    alvo: "lista-sessoes",
    titulo: "Suas sessões",
    texto: "Toda sessão aberta fica nesta lista. O ponto colorido mostra o estado: trabalhando, esperando você ou parada. Arraste para reordenar e filtre por conta.",
  },
  {
    alvo: "cartao-sessao",
    titulo: "Cartão da sessão",
    texto: "Mostra título, estado, conta, modelo e gasto. Clique para abrir no painel central. O ⋯ do cartão tem as ações: renomear, encerrar, abrir o PR, mover de conta.",
  },
  {
    alvo: "painel-central",
    titulo: "Painel central",
    texto: "É o terminal real do agente: você vê e digita como no Claude Code. Enter na lista abre em tela inteira; Ctrl+Q ou o botão Sair da tela inteira voltam.",
  },
  {
    alvo: "cabecalho-sessao",
    titulo: "Cabeçalho da sessão",
    texto: "Título (duplo clique renomeia), estado, gasto e quanto do contexto já foi usado. As abas trocam entre Terminal, Custo e, na orquestradora, a Linha do tempo.",
  },
  {
    alvo: "executoras",
    titulo: "Executoras",
    texto: "Uma sessão pode virar orquestradora: ela divide o trabalho e abre outras sessões, as executoras, que aparecem nesta coluna. A coluna só aparece quando a sessão é orquestradora ou já tem executoras.",
  },
  {
    alvo: "telas",
    titulo: "Telas do app",
    texto: "Na barra lateral à esquerda ficam as telas. Sessões é esta. Dashboard mostra o gasto por dia e por conta; Histórico traz sessões encerradas para reabrir; Contas é onde você adiciona e confere as contas e a cota de cada uma.",
  },
  {
    alvo: "fila",
    titulo: "Fila",
    texto: "Na barra lateral, o botão Fila guarda os pedidos de permissão e as perguntas dos agentes, com um contador. Responda e a sessão segue.",
  },
  {
    alvo: "preferencias",
    titulo: "Preferências",
    texto: "Embaixo na barra lateral, clique em Preferências para abrir o painel: tema claro ou escuro, avisos, tela do Mac acesa, retomada automática e orquestração automática. Cada item tem uma linha explicando o que faz e mostra se está ligado.",
  },
  {
    alvo: "refazer-tour",
    titulo: "Ver de novo",
    texto: "Este botão repete o tour quando quiser. Para achar qualquer comando, use a paleta: Cmd+K (Ctrl+K fora do Mac).",
  },
];

/** Casca do celular (PWA): menos peças, textos para toque. */
export const PASSOS_CELULAR: readonly PassoTour[] = [
  {
    alvo: "m-lista",
    titulo: "Suas sessões",
    texto: "Toque numa sessão para abrir a conversa e responder daqui. As que esperam você vêm primeiro.",
  },
  {
    alvo: "m-custo",
    titulo: "Gasto de hoje",
    texto: "Soma o gasto de todas as sessões no dia, sem abrir o Mac.",
  },
  {
    alvo: "m-secoes",
    titulo: "Navegação",
    texto: "Três telas: Sessões, Fila e Aparelho. A barra fica sempre no pé da tela.",
  },
  {
    alvo: "m-fila",
    titulo: "Fila",
    texto: "Pedidos de permissão e perguntas dos agentes esperam aqui, com um contador. Toque para decidir pelo celular.",
  },
  {
    alvo: "m-aparelho",
    titulo: "Aparelho",
    texto: "Ligue os avisos deste celular para saber quando uma sessão precisa de você. É aqui também que você repete este tour.",
  },
];

// ---- preferência: uma vez por instalação (por aparelho), no localStorage como as demais preferências do app ----
export const TOUR_KEY = "podium.tour";

/** Ponto de teste: os testes de tela do app desligam a abertura automática (senão o tour cobriria todos eles). */
export const tourAuto = { ligado: true };

export function tourVisto(storage: Pick<Storage, "getItem"> = localStorage): boolean {
  try {
    const raw = storage.getItem(TOUR_KEY);
    if (!raw) return false;
    return (JSON.parse(raw) as { visto?: unknown }).visto === true;
  } catch {
    return false; // sem storage ou valor ilegível: trata como não visto (o pior caso é ver o tour uma vez mais)
  }
}

export function marcarTourVisto(storage: Pick<Storage, "setItem"> = localStorage, agora = new Date()): void {
  try {
    storage.setItem(TOUR_KEY, JSON.stringify({ visto: true, em: agora.toISOString() }));
  } catch {
    /* sem armazenamento: vale só nesta abertura */
  }
}

/** O elemento de um passo, se estiver na tela (existe e não está escondido por display/visibility). */
export function acharAlvo(alvo: string, raiz: ParentNode = document): HTMLElement | null {
  const el = raiz.querySelector<HTMLElement>(`[data-tour="${alvo}"]`);
  if (!el || !el.isConnected) return null;
  const cs = getComputedStyle(el);
  if (cs.display === "none" || cs.visibility === "hidden") return null;
  if (el.closest("[hidden]")) return null;
  return el;
}

/** Só os passos cujo elemento está na tela agora; a ordem do roteiro se mantém. */
export function passosNaTela(passos: readonly PassoTour[], raiz: ParentNode = document): PassoTour[] {
  return passos.filter((p) => acharAlvo(p.alvo, raiz) !== null);
}

export interface Retangulo {
  top: number;
  left: number;
  width: number;
  height: number;
}

/** Posição do balão: abaixo do alvo se couber, senão acima; sem espaço (alvo enorme), no meio do alvo. Sempre dentro da janela. */
export function posicaoBalao(alvo: Retangulo, balao: { width: number; height: number }, janela: { width: number; height: number }, folga = 12): { top: number; left: number } {
  const larg = Math.min(balao.width, janela.width - 2 * folga);
  const clampX = (x: number) => Math.max(folga, Math.min(x, janela.width - larg - folga));
  const left = clampX(alvo.left + alvo.width / 2 - larg / 2);
  const abaixo = alvo.top + alvo.height + folga;
  if (abaixo + balao.height + folga <= janela.height) return { top: abaixo, left };
  const acima = alvo.top - folga - balao.height;
  if (acima >= folga) return { top: acima, left };
  const meio = alvo.top + alvo.height / 2 - balao.height / 2;
  return { top: Math.max(folga, Math.min(meio, janela.height - balao.height - folga)), left };
}
