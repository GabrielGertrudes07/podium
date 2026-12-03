// Plano 59A (item E): modelos e janelas de contexto vêm do daemon (GET /v1/models), a única lista do produto.
// O app não guarda lista própria: sem o catálogo (daemon antigo ou ainda carregando), o modelo fica "sem referência".
import { useEffect, useSyncExternalStore } from "react";
import type { Agent, Effort, ModelInfo, Session } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";

let catalogo: ModelInfo[] = [];
const ouvintes = new Set<() => void>();

/** Troca o catálogo inteiro (o daemon é a fonte). Também é o ponto de entrada dos testes. */
export function registrarModelos(lista: ModelInfo[]): void {
  catalogo = lista;
  ouvintes.forEach((f) => f());
}

export function modelosConhecidos(): ModelInfo[] {
  return catalogo;
}

/** Rótulo único do modelo para as telas: nome do catálogo ("Sonnet 5.5"); fora dele, o id. */
export function rotuloModelo(id: string | null | undefined): string {
  const m = id?.trim();
  if (!m) return "";
  return modeloPorId(m)?.label ?? m;
}

export function modeloPorId(id: string): ModelInfo | undefined {
  return catalogo.find((m) => m.id === id);
}

/** Rótulos do esforço, os mesmos do modal de nova sessão. */
export const ESFORCO_ROTULO: Record<Effort, string> = { low: "Baixo", medium: "Médio", high: "Alto", xhigh: "Extra", max: "Máx" };

/** Todos os níveis, do menor ao maior (a ordem vale para "o maior aceito ≤ o atual"). */
export const ESFORCOS_ORDEM: Effort[] = ["low", "medium", "high", "xhigh", "max"];
/** Lista de um modelo sem `efforts` no catálogo (daemon antigo ou modelo que não declara): os quatro níveis de antes do plano 14. */
export const ESFORCOS_PADRAO: Effort[] = ["low", "medium", "high", "xhigh"];
/** Aviso discreto de uso nos níveis altos. */
export const ESFORCO_AVISO: Partial<Record<Effort, string>> = { xhigh: "usa bem mais dos limites", max: "usa muito mais dos limites" };

/** Esforços que o modelo aceita, do menor ao maior. Fonte: o catálogo do daemon (`efforts`); ausente = lista padrão. */
export function esforcosDoModelo(id: string): Effort[] {
  const lista = modeloPorId(id)?.efforts;
  if (!lista?.length) return ESFORCOS_PADRAO;
  const ok = ESFORCOS_ORDEM.filter((e) => lista.includes(e));
  return ok.length ? ok : ESFORCOS_PADRAO;
}

/** Esforço a usar ao trocar de modelo: o atual se o modelo aceita; senão o maior aceito abaixo dele (ou o menor aceito se nenhum). */
export function ajustarEsforco(atual: Effort, aceitos: Effort[]): { effort: Effort; ajustado: boolean } {
  if (aceitos.includes(atual)) return { effort: atual, ajustado: false };
  const pos = ESFORCOS_ORDEM.indexOf(atual);
  const abaixo = aceitos.filter((e) => ESFORCOS_ORDEM.indexOf(e) <= pos);
  return { effort: abaixo.length ? abaixo[abaixo.length - 1]! : aceitos[0]!, ajustado: true };
}

/**
 * Plano 70 (D): texto secundário do cartão, "Opus 5.5 · Alto". O nome vem do catálogo do daemon; fora dele vale o id do modelo.
 * Sem modelo, não mostra nada; esforço desconhecido (daemon antigo) só some do texto.
 */
export function rotuloModeloEsforco(s: Pick<Session, "model" | "effort">): string {
  const modelo = s.model?.trim();
  if (!modelo) return "";
  const esforco = ESFORCO_ROTULO[s.effort as Effort];
  return [rotuloModelo(modelo), esforco].filter(Boolean).join(" · ");
}

export function modelosDoAgente(lista: ModelInfo[], agent: Agent): ModelInfo[] {
  return lista.filter((m) => m.agent === agent);
}

/** Modelo que o diálogo "Nova sessão" já escolhe (plano 87): no chat do Claude o padrão é o Sonnet (o Opus segue escolhível; um
 *  turno em Opus custa ~5x), senão o primeiro do agente. Catálogo sem Sonnet: o primeiro. */
export function modeloPadrao(modelos: ModelInfo[], agent: Agent, emChat: boolean): string {
  const sonnet = agent === "claude" && emChat ? modelos.find((m) => /sonnet/i.test(m.id)) : undefined;
  return (sonnet ?? modelos[0])?.id ?? "";
}

function assinar(f: () => void): () => void {
  ouvintes.add(f);
  return () => ouvintes.delete(f);
}

/** Catálogo atual; re-renderiza quem usa quando ele chega ou muda. */
export function useCatalogoModelos(): ModelInfo[] {
  return useSyncExternalStore(assinar, modelosConhecidos);
}

/** Carrega o catálogo do daemon. Daemon antigo (404/501): para (reiniciar o podiumd o traz). Fora do ar/erro: tenta de novo com espera crescente. */
export function useCarregarModelos(cfg: DaemonConfig): void {
  useEffect(() => {
    let vivo = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let espera = 2_000;
    const tentar = () => {
      new Api(cfg)
        .getModelos()
        .then((r) => {
          if (!vivo) return;
          if (Array.isArray(r?.models)) registrarModelos(r.models); // resposta fora do contrato: mantém o que já havia
        })
        .catch((e) => {
          if (!vivo || (e instanceof ApiError && (e.status === 404 || e.status === 501))) return;
          timer = setTimeout(tentar, espera);
          espera = Math.min(espera * 2, 30_000);
        });
    };
    tentar();
    return () => {
      vivo = false;
      if (timer) clearTimeout(timer);
    };
  }, [cfg]);
}

/** Plano 18: uma linha curta por família de modelo (o catálogo do daemon não traz descrição; esta é a única tabela). */
const DESCRICAO_FAMILIA: { re: RegExp; texto: string }[] = [
  { re: /opus/i, texto: "O mais capaz, para o trabalho difícil" },
  { re: /sonnet/i, texto: "Equilíbrio entre qualidade e custo" },
  { re: /haiku/i, texto: "O mais rápido, para tarefas simples" },
  { re: /fable/i, texto: "Estilo e texto criativo" },
];
export function descricaoModelo(id: string): string | undefined {
  return DESCRICAO_FAMILIA.find((f) => f.re.test(id))?.texto;
}
