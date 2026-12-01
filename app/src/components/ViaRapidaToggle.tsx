import type { ViaRapidaVista } from "@/hooks/useViaRapidaAuto";
import { Interruptor, SecaoPreferencia } from "./SecaoPreferencia";

/**
 * Chave "Via rápida para mudança pequena de app" (plano 78; padrão ligada). PR só de app/src, pequeno e com teste é verificado e
 * mergeado sem esperar a integradora; o merge continua seguindo "mergear lote" (perguntar gera um cartão). Botão de verdade (role=switch).
 */
export function ViaRapidaToggle({ vista, onAlternar }: { vista: ViaRapidaVista; onAlternar: (ligar: boolean) => void }) {
  const { fase, ligada, erro } = vista;
  const marcado = ligada === true;
  const estado = fase === "indisponivel" ? "Indisponível" : fase === "carregando" ? "Carregando…" : marcado ? "Ligada" : "Desligada";
  const rotulo = `Via rápida para mudança pequena de app: ${estado.toLowerCase()}`;
  return (
    <SecaoPreferencia
      id="via-rapida"
      titulo="Via rápida para mudança pequena de app"
      explicacao="PR só de tela (até 300 linhas, com teste) é verificado e mergeado sem esperar a integradora; o app mostra “Atualizar agora”. O merge segue a sua preferência de mergear o lote."
      estado={estado}
      detalhe={
        fase === "erro"
          ? `${ligada === null ? "Não consegui ler o ajuste" : "Não gravei"}: ${erro}`
          : fase === "indisponivel"
            ? "Esta versão do daemon ainda não tem este ajuste: reinstale e reinicie o podiumd quando não houver sessão viva."
            : undefined
      }
      acao={
        <Interruptor
          marcado={marcado}
          aria-label={rotulo}
          aria-busy={fase === "gravando" || undefined}
          disabled={fase === "gravando" || fase === "carregando" || fase === "indisponivel"}
          data-fase={fase}
          onClick={() => onAlternar(!marcado)}
          erro={fase === "erro"}
        />
      }
    />
  );
}
