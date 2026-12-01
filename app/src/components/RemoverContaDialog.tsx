import { useState } from "react";
import type { Account } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  conta: Account;
  onRemovida: (a: Account) => void;
  onCancelar: () => void;
}

/** Confirmação de "Remover conta" (plano 53). O foco começa em Cancelar; a pasta de login nunca é apagada. */
export function RemoverContaDialog({ cfg, conta, onRemovida, onCancelar }: Props) {
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");

  async function remover() {
    if (enviando) return;
    setEnviando(true);
    setErro("");
    try {
      await new Api(cfg).deleteAccount(conta.id);
      onRemovida(conta);
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 0 ? "Não consegui falar com o daemon. Tente de novo." : err.message);
      setEnviando(false);
    }
  }

  return (
    <Modal
      tamanho="sm"
      icone="perigo"
      destrutivo
      bloqueado={enviando}
      titulo={`Remover a conta ${conta.name}?`}
      onClose={onCancelar}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="danger" carregando={enviando} onClick={() => void remover()}>
          {enviando ? "Removendo…" : "Remover conta"}
        </Button>
      }
    >
      <p>A conta deixa de aparecer no Podium e não pode mais abrir sessões.</p>
      <p className="mt-2 text-muted-foreground">
        A pasta do agente (login e histórico) <strong className="font-medium text-foreground">não é apagada</strong>: ao cadastrar a conta de novo na mesma pasta, o login volta. As sessões encerradas
        continuam no Histórico.
      </p>
      {erro && (
        <p role="alert" className="mt-2 text-err">
          {erro}
        </p>
      )}
    </Modal>
  );
}
