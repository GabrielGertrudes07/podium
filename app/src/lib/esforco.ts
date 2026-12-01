// Plano 59B: regras puras da tela de Esforços (rótulos, o que espera o dono, alertas de orçamento, eventos do SSE).
import type { Esforco, EsforcoEstado, EsforcoPergunta, EsforcoPlano, EsforcoSessao, PodiumEvent } from "@contrato/types";

export const ROTULO_ESTADO: Record<EsforcoEstado, string> = {
  triagem: "Triagem",
  planejando: "Planejando",
  aguardando_aprovacao: "Aguardando você",
  cortando_orcamento: "Cortando o orçamento",
  executando: "Executando",
  concluido: "Concluído",
  recusado: "Recusado",
};

export const ROTULO_RISCO: Record<EsforcoPlano["risk"], string> = { baixo: "Baixo", medio: "Médio", alto: "Alto", critico: "Crítico" };

export const ROTULO_PAPEL: Record<EsforcoSessao["papel"], string> = {
  planejar: "Planejadora",
  cortar_orcamento: "Cortadora",
  executar: "Executora",
  revisar: "Revisora",
  decidir: "Decisora",
};

/** Esforço que espera decisão do dono agora. */
export function precisaDoDono(e: Esforco): boolean {
  return e.state === "aguardando_aprovacao" && !!e.proposal;
}

/** Aprovar um plano com risco Crítico exige a confirmação do dono (o daemon também recusa sem ela). */
export function temCritico(e: Esforco): boolean {
  return !!e.proposal?.plans.some((p) => p.risk === "critico");
}

/** Mais recente primeiro; os que esperam o dono vêm antes. */
export function ordenaEsforcos(lista: Esforco[]): Esforco[] {
  const peso = (e: Esforco) => (precisaDoDono(e) ? 0 : e.state === "executando" || e.state === "planejando" || e.state === "cortando_orcamento" ? 1 : 2);
  return [...lista].sort((a, b) => peso(a) - peso(b) || b.updated_at.localeCompare(a.updated_at));
}

/** Aplica effort.updated / effort.approval: troca o esforço pelo id (ou o põe na lista). Versão antiga do mesmo esforço não volta. */
export function aplicaEventoEsforco(lista: Esforco[], ev: PodiumEvent): Esforco[] {
  if (ev.type !== "effort.updated" && ev.type !== "effort.approval") return lista;
  const novo = ev.data;
  const i = lista.findIndex((e) => e.id === novo.id);
  if (i < 0) return [novo, ...lista];
  if (lista[i].updated_at > novo.updated_at) return lista;
  const c = [...lista];
  c[i] = novo;
  return c;
}

export type NivelAlerta = "aviso" | "esgotado";

/** Alerta de orçamento do esforço: o real passou do previsto (esgotado) ou alguma sessão está em 80%+ (aviso). */
export function alertaDoEsforco(e: Esforco): NivelAlerta | null {
  if (e.over_budget || e.sessions.some((s) => s.alert === "esgotado")) return "esgotado";
  if (e.sessions.some((s) => s.alert === "aviso")) return "aviso";
  return null;
}

/** Resposta do dono a cada pergunta: começa na alternativa recomendada (ou na primeira). */
export function respostasIniciais(perguntas: EsforcoPergunta[] | undefined): Record<number, string> {
  const r: Record<number, string> = {};
  (perguntas ?? []).forEach((p, i) => {
    const op = p.options.find((o) => o.recommended) ?? p.options[0];
    if (op) r[i] = op.label;
  });
  return r;
}

/** Mensagem para o erro do daemon na decisão; versão velha pede para reler o cartão. */
export function erroDeDecisao(code: string, message: string): string {
  if (code === "stale_version") return "O plano mudou enquanto você olhava. Atualizei o cartão: confira e decida de novo.";
  if (code === "critico_nao_confirmado") return "Há plano de risco Crítico: marque a confirmação para aprovar.";
  return message || "Não consegui registrar a decisão.";
}
