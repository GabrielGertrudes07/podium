import { useState } from "react";
import { gravarAvisos, lerAvisos, type ModoAvisos } from "@/lib/avisos";
import { GrupoOpcoes, SecaoPreferencia, type Opcao } from "./SecaoPreferencia";

const OPCOES: readonly Opcao<ModoAvisos>[] = [
  { id: "com-som", rotulo: "Com som" },
  { id: "sem-som", rotulo: "Sem som" },
  { id: "desligados", rotulo: "Desligados" },
];
const ESTADO: Record<ModoAvisos, string> = { "com-som": "Avisos com som", "sem-som": "Avisos sem som", desligados: "Avisos desligados" };

/** Avisos (plano 36; plano 79: seção do painel Preferências): notificação do sistema quando uma sessão espera você ou termina o turno. */
export function AvisosToggle() {
  const [modo, setModo] = useState<ModoAvisos>(lerAvisos);
  return (
    <SecaoPreferencia
      id="avisos"
      titulo="Avisos"
      explicacao="Uma notificação do Mac quando uma sessão pede sua resposta, pede aprovação ou termina o turno."
      estado={ESTADO[modo]}
    >
      <GrupoOpcoes
        rotulo="Avisos"
        opcoes={OPCOES}
        valor={modo}
        onEscolher={(m) => {
          gravarAvisos(m);
          setModo(m);
        }}
      />
    </SecaoPreferencia>
  );
}
