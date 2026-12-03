import type { AvisoRetido } from "@contrato/types";
import type { FaixasDaSaude } from "@/hooks/useSaudeDaemon";

function textoRetido(r: AvisoRetido): string {
  const filhas = r.filhas === 1 ? "1 filha" : `${r.filhas} filhas`;
  const mae = r.titulo ? `«${r.titulo}»` : "uma orquestradora";
  const porque = r.motivo === "hooks_fora" ? "os hooks estão fora do ar" : "ela está ativa sem nenhum evento";
  return `Aviso de ${filhas} retido para ${mae}: ${porque}, então o daemon não digitou nada no terminal dela. A mãe lê pelo esperar_filhas; o aviso sai sozinho quando ela ficar ociosa.`;
}

/**
 * Plano 28/33: as faixas da saúde do daemon. Vermelha: hooks fora do ar (status e avisos não são confiáveis). Laranja: hooks silenciosos
 * e avisos retidos (o daemon NÃO digita no terminal da mãe sem prova por evento de que ela está ociosa; um Enter aprovaria um diálogo de
 * permissão). Amarela: o daemon roda código mais velho que o binário instalado (reiniciar mata as sessões vivas).
 */
export function FaixasSaude({ faixas, className = "mx-4 mt-3" }: { faixas: FaixasDaSaude; className?: string }) {
  if (!faixas.hooksFora && !faixas.versaoAntiga && !faixas.hooksSilenciosos && faixas.avisosRetidos.length === 0) return null;
  const s = faixas.saude;
  return (
    <>
      {faixas.hooksFora && (
        <div role="alert" data-testid="faixa-hooks-fora" className={`${className} rounded-xl border border-err/50 bg-err/10 px-4 py-2 text-err`}>
          Hooks fora do ar: status e avisos não confiáveis.
        </div>
      )}
      {faixas.hooksSilenciosos && (
        <div role="status" data-testid="faixa-hooks-silenciosos" className={`${className} rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto`}>
          Há sessão trabalhando há mais de 10 min sem nenhum hook chegar ao daemon: o status e os avisos podem estar defasados. Confira a instalação dos hooks.
        </div>
      )}
      {faixas.avisosRetidos.map((r) => (
        <div key={r.mae_id} role="status" data-testid="faixa-aviso-retido" className={`${className} rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto`}>
          {textoRetido(r)}
        </div>
      ))}
      {faixas.versaoAntiga && (
        <div role="status" data-testid="faixa-versao-antiga" className={`${className} rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto`}>
          Daemon rodando versão antiga. Reinicie só quando não houver sessões vivas: reiniciar derruba os agentes e perde os turnos em andamento.
          {s && s.versao_rodando && s.versao_instalada ? ` (rodando ${s.versao_rodando}; instalada ${s.versao_instalada})` : ""}
        </div>
      )}
    </>
  );
}
