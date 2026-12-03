// Registro dos artifacts de cada sessão e estado do painel (plano 67d). Funções puras: o provider só empurra ações.
// Regras do dono (§6.4 do plano 67): o daemon decide pequeno × grande (`size_class`); um artifact que já foi ao painel continua
// no painel nas versões seguintes; o painel abre sozinho só na primeira vez que aparece um artifact grande AO VIVO na sessão
// (nunca por causa do histórico); fechado, só abre de novo por clique num chip.
import type { ChatArtifactEvent } from "@contrato/types";

export interface RegistroArtifact {
  id: string;
  path: string;
  title: string;
  type: ChatArtifactEvent["type"];
  /** Versões vistas (crescente). A última é a atual. */
  versoes: number[];
  bytes: number;
  /** Algum evento já veio como "panel": daqui em diante o artifact mora no painel. */
  noPainel: boolean;
}

export interface PainelSessao {
  aberto: boolean;
  /** Ids dos artifacts nas abas, na ordem em que foram abertos. */
  abas: string[];
  ativa: string | null;
  /** Versão fixada por artifact (o dono escolheu uma antiga). Ausente = acompanha a última. */
  fixada: Record<string, number>;
  expandido: boolean;
  /** Já abriu sozinho nesta sessão: não abre de novo. */
  abriuSozinho: boolean;
  /** Plano 180: URL (127.0.0.1) do app do worktree rodando, mostrada no painel no lugar dos artifacts; ausente/null = painel normal. */
  previaApp?: string | null;
}

export interface EstadoArtifacts {
  registros: Record<string, Record<string, RegistroArtifact>>;
  paineis: Record<string, PainelSessao>;
}

export const ESTADO_INICIAL: EstadoArtifacts = { registros: {}, paineis: {} };

export const PAINEL_VAZIO: PainelSessao = { aberto: false, abas: [], ativa: null, fixada: {}, expandido: false, abriuSozinho: false };

export type Acao =
  | { tipo: "evento"; sessao: string; ev: ChatArtifactEvent; vivo: boolean; abrirSozinho: boolean }
  | { tipo: "abrir"; sessao: string; id: string; versao?: number }
  | { tipo: "fechar"; sessao: string }
  | { tipo: "fecharAba"; sessao: string; id: string }
  | { tipo: "ativar"; sessao: string; id: string }
  | { tipo: "fixarVersao"; sessao: string; id: string; versao: number | null }
  | { tipo: "expandir"; sessao: string; valor?: boolean }
  | { tipo: "previaApp"; sessao: string; url: string | null };

const painelDe = (e: EstadoArtifacts, s: string): PainelSessao => e.paineis[s] ?? PAINEL_VAZIO;

function comPainel(e: EstadoArtifacts, s: string, p: PainelSessao): EstadoArtifacts {
  return { ...e, paineis: { ...e.paineis, [s]: p } };
}

export function reduzir(e: EstadoArtifacts, a: Acao): EstadoArtifacts {
  switch (a.tipo) {
    case "evento": {
      const reg = e.registros[a.sessao] ?? {};
      const atual = reg[a.ev.id];
      const versoes = atual ? [...new Set([...atual.versoes, a.ev.version])].sort((x, y) => x - y) : [a.ev.version];
      // Evento mais antigo que o já visto (histórico carregado depois) só acrescenta a versão: título e tamanho ficam os da última.
      const antigo = !!atual && a.ev.version < atual.versoes[atual.versoes.length - 1];
      const novo: RegistroArtifact = {
        id: a.ev.id,
        path: antigo ? atual.path : a.ev.path,
        title: antigo ? atual.title : a.ev.title,
        type: antigo ? atual.type : a.ev.type,
        versoes,
        bytes: antigo ? atual.bytes : a.ev.bytes,
        noPainel: (atual?.noPainel ?? false) || a.ev.size_class === "panel",
      };
      let prox: EstadoArtifacts = { ...e, registros: { ...e.registros, [a.sessao]: { ...reg, [a.ev.id]: novo } } };
      const p = painelDe(prox, a.sessao);
      // Plano 27: com o painel já aberto, um artifact NOVO (primeira versão vista) ao vivo vira aba e fica ativo: o dono pediu e quer ver.
      // Fechado de propósito, continua fechado (só a primeira vez da sessão abre sozinho); versão nova não troca de aba.
      const novoNoPainelAberto = p.aberto && !atual;
      if (a.vivo && a.abrirSozinho && a.ev.size_class === "panel" && (!p.abriuSozinho || novoNoPainelAberto)) {
        prox = comPainel(prox, a.sessao, { ...p, aberto: true, abas: p.abas.includes(a.ev.id) ? p.abas : [...p.abas, a.ev.id], ativa: a.ev.id, abriuSozinho: true });
      }
      return prox;
    }
    case "abrir": {
      if (!e.registros[a.sessao]?.[a.id]) return e;
      const p = painelDe(e, a.sessao);
      const fixada = a.versao ? { ...p.fixada, [a.id]: a.versao } : p.fixada;
      return comPainel(e, a.sessao, { ...p, aberto: true, abas: p.abas.includes(a.id) ? p.abas : [...p.abas, a.id], ativa: a.id, fixada });
    }
    case "fechar":
      return comPainel(e, a.sessao, { ...painelDe(e, a.sessao), aberto: false, expandido: false, previaApp: null });
    case "previaApp": {
      const p = painelDe(e, a.sessao);
      if (a.url) return comPainel(e, a.sessao, { ...p, aberto: true, previaApp: a.url });
      // Fecha só a vista do app: com artifacts em abas o painel segue neles; sem nenhum, fecha.
      return comPainel(e, a.sessao, { ...p, previaApp: null, ...(p.abas.length === 0 ? { aberto: false, expandido: false } : {}) });
    }
    case "fecharAba": {
      const p = painelDe(e, a.sessao);
      const abas = p.abas.filter((x) => x !== a.id);
      const { [a.id]: _descartada, ...fixada } = p.fixada;
      void _descartada;
      if (abas.length === 0) return comPainel(e, a.sessao, { ...p, abas, ativa: null, fixada, aberto: false, expandido: false });
      const idx = p.abas.indexOf(a.id);
      return comPainel(e, a.sessao, { ...p, abas, fixada, ativa: p.ativa === a.id ? abas[Math.min(idx, abas.length - 1)] : p.ativa });
    }
    case "ativar": {
      const p = painelDe(e, a.sessao);
      return p.abas.includes(a.id) ? comPainel(e, a.sessao, { ...p, ativa: a.id }) : e;
    }
    case "fixarVersao": {
      const p = painelDe(e, a.sessao);
      const { [a.id]: _antiga, ...resto } = p.fixada;
      void _antiga;
      return comPainel(e, a.sessao, { ...p, fixada: a.versao ? { ...resto, [a.id]: a.versao } : resto });
    }
    case "expandir": {
      const p = painelDe(e, a.sessao);
      return comPainel(e, a.sessao, { ...p, expandido: a.valor ?? !p.expandido });
    }
  }
}

/** Versão que o painel mostra: a fixada pelo dono ou a última. */
export function versaoMostrada(reg: RegistroArtifact, p: PainelSessao): number {
  return p.fixada[reg.id] ?? reg.versoes[reg.versoes.length - 1];
}

/**
 * Como um evento aparece na conversa: "cartao" (inline, só a primeira vez que o artifact aparece e se ele nunca foi ao painel),
 * "chip" (linha com o nome que abre o painel: grande, ou já no painel) ou "atualizacao" (artifact que já apareceu antes na conversa).
 */
export function formaNaConversa(reg: RegistroArtifact | undefined, ev: ChatArtifactEvent, primeiraVez: boolean): "cartao" | "chip" | "atualizacao" {
  if (ev.size_class === "panel" || reg?.noPainel) return "chip";
  return primeiraVez ? "cartao" : "atualizacao";
}

// Preferência "abrir sozinho" (padrão ligado): fica salva, como o resto do layout.
const CHAVE_PREF = "podium.artifacts.abrirSozinho";

export function lerAbrirSozinho(padrao = true): boolean {
  try {
    const v = localStorage.getItem(CHAVE_PREF);
    return v === null ? padrao : v !== "0";
  } catch {
    return padrao;
  }
}

export function gravarAbrirSozinho(v: boolean): void {
  try {
    localStorage.setItem(CHAVE_PREF, v ? "1" : "0");
  } catch {
    /* sem armazenamento: a preferência só não persiste */
  }
}
