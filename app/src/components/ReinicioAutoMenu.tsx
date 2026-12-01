import type { AutomationPref } from "@contrato/types";
import type { ReinicioVista } from "@/hooks/useReinicioAuto";
import { GrupoOpcoes, SecaoPreferencia, type Opcao } from "./SecaoPreferencia";

export const OPCOES_REINICIO: readonly Opcao<AutomationPref>[] = [
  { id: "perguntar", rotulo: "Perguntar", descricao: "O Podium te pergunta antes de reiniciar (só quando nenhuma sessão está trabalhando)." },
  { id: "sempre", rotulo: "Quando ocioso", descricao: "Reinicia sozinho depois de 10 min sem nenhuma sessão trabalhando ou esperando você." },
  { id: "dreno", rotulo: "Com dreno", descricao: "Segura turnos novos e reinicia quando os atuais terminarem (até 15 min)." },
  { id: "nunca", rotulo: "Nunca", descricao: "Só reinicia quando você mandar." },
];

function rotulo(v: AutomationPref | null): string {
  return OPCOES_REINICIO.find((o) => o.id === v)?.rotulo ?? "Erro";
}

/** Plano 75: "Reiniciar sozinho depois de instalar" (a preferência `reiniciar_ocioso`; o padrão continua perguntar). */
export function ReinicioAutoMenu({ vista, onEscolher }: { vista: ReinicioVista; onEscolher: (v: AutomationPref) => void }) {
  const { fase, valor, erro } = vista;
  const estado = fase === "indisponivel" ? "Indisponível" : fase === "carregando" ? "Carregando…" : rotulo(valor);
  const detalhe =
    fase === "erro" ? `${valor === null ? "Não consegui ler o ajuste" : "Não gravei"}: ${erro}` : fase === "indisponivel" ? "Esta versão do daemon ainda não tem este ajuste: reinstale e reinicie o podiumd quando não houver sessão viva." : undefined;
  return (
    <SecaoPreferencia
      id="reinicio"
      titulo="Reiniciar sozinho depois de instalar"
      explicacao="Com versão nova do daemon instalada: com dreno, segura turnos novos e reinicia quando os atuais terminarem (até 15 min)."
      estado={estado}
      detalhe={detalhe}
    >
      <div data-fase={fase}>
        <GrupoOpcoes rotulo="Reinício" opcoes={OPCOES_REINICIO} valor={valor} desabilitado={fase === "gravando" || fase === "carregando" || fase === "indisponivel"} onEscolher={onEscolher} />
      </div>
    </SecaoPreferencia>
  );
}
