import { useState } from "react";
import type { Account } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { cn } from "@/lib/cn";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  conta: Account;
  onRenomeada: (a: Account) => void;
  onCancelar: () => void;
}

/** Renomear conta (plano 53): só o nome muda; o id, a pasta e as sessões seguem iguais. */
export function RenomearContaDialog({ cfg, conta, onRenomeada, onCancelar }: Props) {
  const [nome, setNome] = useState(conta.name);
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const novo = nome.trim();
  const pode = novo !== "" && novo !== conta.name;

  async function salvar() {
    if (!pode || enviando) return;
    setEnviando(true);
    setErro("");
    try {
      onRenomeada(await new Api(cfg).renameAccount(conta.id, novo));
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 0 ? "Não consegui falar com o daemon. Tente de novo." : err.message);
      setEnviando(false);
    }
  }

  return (
    <Modal
      tamanho="sm"
      titulo="Renomear conta"
      descricao="As sessões e a pasta da conta continuam as mesmas."
      bloqueado={enviando}
      onClose={onCancelar}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="primary" disabled={!pode} carregando={enviando} onClick={() => void salvar()}>
          {enviando ? "Salvando…" : "Salvar"}
        </Button>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void salvar();
        }}
      >
        <label className="block text-[12px] text-muted-foreground">
          Novo nome
          <input
            autoFocus
            value={nome}
            onChange={(e) => setNome(e.target.value)}
            maxLength={60}
            autoComplete="off"
            className={cn("mt-1 h-9 w-full rounded-full border border-border bg-muted px-4 text-foreground")}
          />
        </label>
        {erro && (
          <p role="alert" className="mt-2 text-err">
            {erro}
          </p>
        )}
      </form>
    </Modal>
  );
}
