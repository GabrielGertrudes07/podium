import type { AutomationPref } from "@contrato/types";
import type { PrefAutoVista } from "@/hooks/useReinicioAuto";
import { GrupoOpcoes, SecaoPreferencia, type Opcao } from "./SecaoPreferencia";

export const OPCOES_TROCA_CONTA: readonly Opcao<AutomationPref>[] = [
  { id: "sempre", rotulo: "Sempre", descricao: "Quando a cota acaba, o Podium continua a sessão em outra conta livre do mesmo provedor, sem perguntar." },
  { id: "perguntar", rotulo: "Perguntar", descricao: "O Podium te pergunta antes de trocar a sessão de conta." },
  { id: "nunca", rotulo: "Nunca", descricao: "Não troca nem pergunta: só avisa que a sessão parou por cota e espera a janela reabrir." },
];

function rotulo(v: AutomationPref | null): string {
  return OPCOES_TROCA_CONTA.find((o) => o.id === v)?.rotulo ?? "Erro";
}

/** Plano 259: "Trocar de conta quando a cota acaba" (a preferência `trocar_conta`, a mesma chave que o motor do daemon lê; o padrão é perguntar). */
export function TrocaContaMenu({ vista, onEscolher }: { vista: PrefAutoVista; onEscolher: (v: AutomationPref) => void }) {
  const { fase, valor, erro } = vista;
  const estado = fase === "indisponivel" ? "Indisponível" : fase === "carregando" ? "Carregando…" : rotulo(valor);
  const detalhe =
    fase === "erro"
      ? `${valor === null ? "Não consegui ler o ajuste" : "Não gravei"}: ${erro}`
      : fase === "indisponivel"
        ? "Esta versão do daemon ainda não tem este ajuste: reinstale e reinicie o podiumd quando nenhuma sessão estiver trabalhando."
        : undefined;
  return (
    <SecaoPreferencia
      id="troca-conta"
      titulo="Trocar de conta quando a cota acaba"
      explicacao="Se a cota da conta termina, o Podium pode continuar a sessão em outra conta do mesmo provedor. Com “Sempre”, gasta a cota de outra conta sua sem pedir de novo."
      estado={estado}
      detalhe={detalhe}
    >
      <div data-fase={fase}>
        <GrupoOpcoes rotulo="Troca de conta" opcoes={OPCOES_TROCA_CONTA} valor={valor} desabilitado={fase === "gravando" || fase === "carregando" || fase === "indisponivel"} onEscolher={onEscolher} />
      </div>
    </SecaoPreferencia>
  );
}
