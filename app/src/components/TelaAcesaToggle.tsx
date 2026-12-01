import type { TelaVista } from "@/hooks/useTelaAcesa";
import { Interruptor, SecaoPreferencia } from "./SecaoPreferencia";

/** Texto para quem nunca viu isto (plano 73): o que faz, quando usar e o que NÃO faz. */
export const DICA = "Impede a tela do Mac de apagar e de entrar em repouso. Ligue quando for deixar os agentes trabalhando e ficar um tempo sem mexer no computador; desligue depois para poupar bateria. Não impede o Mac de dormir se você fechar a tampa.";

/**
 * Chave "Tela acesa" (plano 32; plano 79: seção do painel Preferências, com texto). Estados, sempre em texto além da cor:
 * desligada, ligando/desligando (aguardando o daemon), ligada e erro (ligada mas o caffeinate não roda).
 * É um botão de verdade (role=switch): Tab chega, Espaço e Enter alternam.
 */
export function TelaAcesaToggle({ vista, onAlternar }: { vista: TelaVista; onAlternar: (ligar: boolean) => void }) {
  const { fase, erro, ligado } = vista; // a mensagem completa aparece na faixa de alerta do App; aqui vai na dica
  const ocupado = fase === "ligando" || fase === "desligando";
  const marcado = ligado; // o desejo do dono (vem do daemon ou do pedido em andamento), não a cor do estado
  const estado =
    fase === "ligando" ? "ligando…" : fase === "desligando" ? "desligando…" : fase === "erro" ? "erro" : fase === "indisponivel" ? "indisponível" : fase === "ligada" ? "ligada" : fase === "carregando" ? "carregando…" : "desligada";
  const rotulo = `Tela acesa: ${estado}`;
  const dica =
    fase === "erro"
      ? `${DICA}. Erro: ${erro}`
      : fase === "indisponivel"
        ? `${DICA}. O daemon em uso é anterior a esta chave: reinicie o podiumd quando não houver sessão viva.`
        : DICA;
  const texto = estado.charAt(0).toUpperCase() + estado.slice(1);
  return (
    <SecaoPreferencia
      id="tela-acesa"
      titulo="Tela acesa"
      explicacao="Mantém a tela do Mac acesa enquanto os agentes trabalham."
      estado={texto}
      detalhe={fase === "erro" ? erro : fase === "indisponivel" ? "Esta versão do daemon ainda não tem esta chave: reinicie o podiumd quando não houver sessão viva." : undefined}
      acao={
        <Interruptor
          marcado={marcado}
          aria-label={rotulo}
          aria-busy={ocupado || undefined}
          aria-description={DICA}
          disabled={ocupado || fase === "carregando" || fase === "indisponivel"}
          title={`${rotulo}. ${dica}`}
          data-fase={fase}
          onClick={() => onAlternar(!marcado)}
          erro={fase === "erro"}
          className={ocupado ? "animate-pulse motion-reduce:animate-none" : undefined}
        />
      }
    />
  );
}
