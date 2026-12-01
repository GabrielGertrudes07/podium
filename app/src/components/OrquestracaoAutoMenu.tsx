import type { OrquestracaoAutoModo } from "@contrato/types";
import type { OrquestracaoVista } from "@/hooks/useOrquestracaoAuto";
import { AVISO_SO_NOVAS, MODOS_ORQUESTRACAO, rotuloModo } from "@/lib/orquestracaoAuto";
import { GrupoOpcoes, SecaoPreferencia } from "./SecaoPreferencia";

/**
 * Orquestração automática (plano 58; padrão ligada; plano 79: seção do painel Preferências): os 3 modos com a descrição de
 * cada um (radiogrupo, texto além da cor). Vale só para sessões abertas depois da mudança.
 */
export function OrquestracaoAutoMenu({ vista, onEscolher }: { vista: OrquestracaoVista; onEscolher: (m: OrquestracaoAutoModo) => void }) {
  const { fase, modo, erro } = vista;
  const estado = fase === "indisponivel" ? "Indisponível" : fase === "carregando" ? "Carregando…" : modo ? rotuloModo(modo) : "Erro";
  const detalhe =
    fase === "erro" ? `${modo === null ? "Não consegui ler o ajuste" : "Não gravei"}: ${erro}` : fase === "indisponivel" ? "Esta versão do daemon ainda não tem este ajuste: reinicie o podiumd quando não houver sessão viva." : undefined;
  return (
    <SecaoPreferencia
      id="orquestracao"
      titulo="Orquestração automática"
      explicacao={`Deixa a sessão se dividir em várias quando o pedido precisa. ${AVISO_SO_NOVAS}`}
      estado={estado}
      detalhe={detalhe}
    >
      <div data-fase={fase}>
        <GrupoOpcoes
          rotulo="Modo"
          opcoes={MODOS_ORQUESTRACAO}
          valor={modo}
          desabilitado={fase === "gravando" || fase === "carregando" || fase === "indisponivel"}
          onEscolher={onEscolher}
        />
      </div>
    </SecaoPreferencia>
  );
}
