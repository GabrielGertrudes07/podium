import type { Session } from "@contrato/types";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  modo: "confirmar" | "cascata";
  session: Session;
  /** Só no modo "cascata": quantas executoras seguem vivas. */
  executoras?: number;
  onConfirmar: () => void;
  onCancelar: () => void;
  enviando: boolean;
}

/** Confirmação de "Encerrar" (plano 19, itens C e D). O foco começa em Cancelar: o padrão nunca é encerrar. */
export function EncerrarDialog(p: Props) {
  const cascata = p.modo === "cascata";
  const n = p.executoras ?? 1;
  const titulo = cascata ? "Encerrar a orquestradora e as executoras?" : `Encerrar «${p.session.title}»?`;
  return (
    <Modal
      tamanho="sm"
      icone="perigo"
      destrutivo
      bloqueado={p.enviando}
      titulo={titulo}
      onClose={p.onCancelar}
      esquerda={
        <Button variant="ghost" disabled={p.enviando} onClick={p.onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="danger" disabled={p.enviando} onClick={p.onConfirmar}>
          {p.enviando ? "Encerrando…" : cascata ? "Encerrar todas" : "Encerrar"}
        </Button>
      }
    >
      {cascata ? (
        <p>
          {n === 1 ? "1 executora ainda roda" : `${n} executoras ainda rodam`}. Encerrar só a orquestradora não é possível. Encerrar todas?
        </p>
      ) : (
        <>
          <p>Ela vai para o Histórico e pode ser retomada.</p>
          {p.session.status === "ativa" && (
            <p className="mt-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">O agente está trabalhando e será interrompido.</p>
          )}
        </>
      )}
    </Modal>
  );
}
