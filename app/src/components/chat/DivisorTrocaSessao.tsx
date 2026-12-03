// Plano 199: o divisor "Trocou de sessão" que separa o histórico de uma sessão anterior do que veio depois. Só visual: aparece no chat
// da sessão nova, entre a conversa da antiga e a da nova (de → para, hora em America/Sao_Paulo e o motivo).
import type { SessionAnterior } from "@contrato/types";

export function horaDaTroca(ts: string): string {
  const t = new Date(ts);
  if (Number.isNaN(t.getTime())) return "";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }).format(t).replace(",", " às");
}

export function motivoDaTroca(motivo: string): string {
  return motivo === "contexto" ? "teto de contexto" : "sessão renovada";
}

export function DivisorTrocaSessao({ item }: { item: SessionAnterior }) {
  const quando = horaDaTroca(item.trocou_em);
  const de = item.title || "sessão anterior";
  return (
    <div data-testid="divisor-troca-sessao" role="separator" aria-label={`Trocou de sessão: de ${de} para ${item.para_title}`} className="flex items-center gap-3 py-1 text-[11.5px] text-muted-foreground">
      <span className="h-px flex-1 bg-border" />
      <p className="max-w-[80%] text-center leading-snug">
        <span className="font-medium text-foreground/80">Trocou de sessão</span>
        {" · "}“{de}” → “{item.para_title}”
        {quando && ` · ${quando}`}
        {` · ${motivoDaTroca(item.motivo)}`}
      </p>
      <span className="h-px flex-1 bg-border" />
    </div>
  );
}
