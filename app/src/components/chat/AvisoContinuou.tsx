// Plano 22: a troca de sessão no teto de contexto é automática; o dono só é avisado. Este aviso aparece no chat da sessão NOVA
// ("Continuou em nova sessão") e, quando dá, leva à antiga. Não tem botão de aprovação: não há o que decidir.
import { useState } from "react";

// "Entendi" é por id da sessão NOVA, lembrado neste dispositivo (localStorage): sobrevive a remontagem, troca de sessão e reabertura do app.
const chave = (id: string) => `podium:continuou-entendido:${id}`;
function jaEntendeu(id: string): boolean {
  try {
    return localStorage.getItem(chave(id)) === "1";
  } catch {
    return false;
  }
}

export function AvisoContinuou({ sessaoId, tituloAntiga, onAbrirAntiga, celular }: { sessaoId: string; tituloAntiga?: string; onAbrirAntiga?: () => void; celular?: boolean }) {
  const [fechadoAgora, setFechadoAgora] = useState<string | null>(null); // id fechado nesta montagem (vale mesmo sem storage)
  if (fechadoAgora === sessaoId || jaEntendeu(sessaoId)) return null;
  const botao = celular ? "min-h-[44px]" : "min-h-[34px]";
  return (
    <section data-testid="continuou-em-nova" role="status" aria-label="Continuou em nova sessão" className="rounded-[22px] border border-border bg-popover px-4 py-3.5">
      <h3 className="text-[15px] font-semibold leading-snug">Continuou em nova sessão</h3>
      <p className="mt-1 text-[13px] text-muted-foreground">
        {tituloAntiga ? `“${tituloAntiga}” passou do limite de contexto.` : "A sessão anterior passou do limite de contexto."} O Podium abriu esta no lugar, com o estado gravado, e encerrou a antiga.
      </p>
      <div className="mt-2 flex flex-wrap gap-2">
        {onAbrirAntiga && (
          <button type="button" data-testid="continuou-abrir-antiga" onClick={onAbrirAntiga} className={`inline-flex ${botao} items-center rounded-full border border-border px-4 text-[13px] font-medium hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}>
            Ver a sessão antiga
          </button>
        )}
        <button type="button" onClick={() => {
          try {
            localStorage.setItem(chave(sessaoId), "1");
          } catch {
            /* sem storage: vale só até remontar */
          }
          setFechadoAgora(sessaoId);
        }} className={`inline-flex ${botao} items-center rounded-full px-4 text-[13px] text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring`}>
          Entendi
        </button>
      </div>
    </section>
  );
}
