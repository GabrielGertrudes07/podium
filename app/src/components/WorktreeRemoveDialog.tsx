import { useState } from "react";
import type { Session } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  session: Session;
  onClose: () => void;
  /** Chamado depois da remoção (ou de "já removido"): o pai recarrega as sessões. */
  onRemoved: () => void;
}

/** Confirmação de "Remover worktree": mostra exatamente o que será apagado e, se não der, por quê. Nunca força nada. */
export function WorktreeRemoveDialog({ cfg, session, onClose, onRemoved }: Props) {
  const wt = session.git?.worktree ?? null;
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  if (!wt) return null;
  const bloqueios = wt.blockers;
  const podeRemover = wt.removable && bloqueios.length === 0;

  async function remover() {
    setEnviando(true);
    setErro("");
    try {
      await new Api(cfg).removeWorktree(session.id);
      onRemoved();
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 0 ? "Não consegui falar com o daemon. Nada foi apagado que eu saiba: confira antes de tentar de novo." : err.message);
      setEnviando(false);
    }
  }

  // Foco inicial no Cancelar (primeiro botão da caixa): o padrão nunca é apagar.
  return (
    <Modal
      tamanho="sm"
      icone="perigo"
      destrutivo
      bloqueado={enviando}
      titulo="Remover worktree"
      descricao={<>Sessão: <span className="text-foreground">{session.title}</span></>}
      onClose={onClose}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onClose}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="danger" disabled={!podeRemover || enviando} onClick={() => void remover()}>
          {enviando ? "Removendo…" : "Remover worktree"}
        </Button>
      }
    >
      <div className="rounded-2xl bg-muted p-3 text-[12px]">
        <p>Será apagada a pasta:</p>
        <p data-testid="wt-pasta" className="break-all font-medium">{wt.path}</p>
        <p className="mt-2">A branch <span className="font-medium">{wt.branch}</span> só é apagada se já estiver mergeada na main; senão ela fica.</p>
        <p className="mt-2 text-muted-foreground">Nada fora dessa pasta é tocado. Sem força: alteração não commitada e arquivo ignorado que não dá para recriar (como .env) bloqueiam a remoção.</p>
      </div>
      {!podeRemover && (
        <div role="status" data-testid="wt-bloqueios" className="mt-3 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          <p className="font-medium">Não dá para remover agora:</p>
          <ul className="list-disc pl-5">
            {(bloqueios.length > 0 ? bloqueios : ["o daemon ainda não considera o worktree removível"]).map((b) => (
              <li key={b}>{b}</li>
            ))}
          </ul>
        </div>
      )}
      {erro && <p role="alert" className="mt-3 rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">{erro}</p>}
    </Modal>
  );
}
