import type { RetomadaVista } from "@/hooks/useRetomadaAuto";
import { Interruptor, SecaoPreferencia } from "./SecaoPreferencia";

const DICA = "Quando o turno acaba por erro de API (instabilidade, rede), o daemon manda \"continue\" sozinho: até 3 por hora por sessão. Limite da conta e Esc nunca retomam.";

/**
 * Chave "Retomada automática" (plano 42; plano 79: seção do painel Preferências; padrão ligada). Botão de verdade (role=switch): Tab chega,
 * Espaço e Enter alternam. Sempre com texto além da cor.
 */
export function RetomadaToggle({ vista, onAlternar }: { vista: RetomadaVista; onAlternar: (ligar: boolean) => void }) {
  const { fase, erro } = vista;
  const marcado = fase === "ligada" || fase === "erro";
  const estado = fase === "indisponivel" ? "indisponível" : fase === "erro" ? "erro" : fase === "carregando" ? "carregando…" : marcado ? "ligada" : "desligada";
  const rotulo = `Retomada automática: ${estado}`;
  const dica =
    fase === "indisponivel"
      ? `${DICA} O daemon em uso é anterior a esta chave: reinicie o podiumd quando não houver sessão viva.`
      : fase === "erro"
        ? `${DICA} Erro: ${erro}`
        : DICA;
  const texto = estado.charAt(0).toUpperCase() + estado.slice(1);
  return (
    <SecaoPreferencia
      id="retomada"
      titulo="Retomada automática"
      explicacao="Se uma sessão parar por erro de rede ou da API, o Podium manda “continue” sozinho (até 3 vezes por hora)."
      estado={texto}
      detalhe={fase === "erro" ? erro : fase === "indisponivel" ? "Esta versão do daemon ainda não tem esta chave: reinicie o podiumd quando não houver sessão viva." : undefined}
      acao={
        <Interruptor
          marcado={marcado}
          aria-label={rotulo}
          aria-busy={fase === "gravando" || undefined}
          disabled={fase === "gravando" || fase === "carregando" || fase === "indisponivel"}
          title={`${rotulo}. ${dica}`}
          data-fase={fase}
          onClick={() => onAlternar(!marcado)}
          erro={fase === "erro"}
        />
      }
    />
  );
}
