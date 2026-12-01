// Plano 84 (item A): a etapa que cada executora reportou por último (reportar_status), para o card da coluna direita.
// A fonte é o aviso `child_report` do daemon (GET /v1/sessions/{mãe}/child-events); o app lê com `peek=1`, então não mexe no
// cursor da orquestradora. Só os campos usados aqui; o resto do ChildEvent não é contrato do app.

export interface AvisoDeFilha {
  id: number;
  kind: string;
  child_id: string;
  report?: { etapa?: string; concluida?: boolean };
}

export interface AvisosDeFilhas {
  events: AvisoDeFilha[];
  cursor: number;
}

/** Junta os avisos novos à tabela filha → etapa. O mais recente de cada filha vence; etapa vazia não apaga a anterior. */
export function juntarEtapas(atual: Record<string, string>, avisos: AvisoDeFilha[]): Record<string, string> {
  let saida = atual;
  for (const a of avisos) {
    const etapa = a.kind === "child_report" ? (a.report?.etapa ?? "").replace(/\s+/g, " ").trim() : "";
    if (!etapa || saida[a.child_id] === etapa) continue;
    if (saida === atual) saida = { ...atual };
    saida[a.child_id] = etapa;
  }
  return saida;
}
