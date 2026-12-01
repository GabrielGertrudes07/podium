import type { Session } from "@contrato/types";
import { Modal } from "./Modal";
import { Button } from "./ui";

export type EscolhaOrquestradora = { interrupt: boolean };

interface Props {
  session: Session;
  enviando: boolean;
  onEscolher: (e: EscolhaOrquestradora) => void;
  onCancelar: () => void;
}

/**
 * Plano 57 (A): virar orquestradora com a sessão no meio de um turno nunca fica sem saída: pergunta o que fazer.
 * Plano 71: "voltar a normal" com executoras vivas deixou de ser pergunta (o item do menu fica desabilitado e o daemon recusa).
 * O foco começa em Cancelar (o padrão nunca corta um turno).
 */
export function OrquestradoraDialog(p: Props) {
  return (
    <Modal
      tamanho="sm"
      icone="info"
      bloqueado={p.enviando}
      titulo="Interromper o turno e virar orquestradora?"
      onClose={p.onCancelar}
      esquerda={
        <Button variant="ghost" disabled={p.enviando} onClick={p.onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <>
          <Button variant="ghost" disabled={p.enviando} onClick={() => p.onEscolher({ interrupt: false })}>
            Esperar o turno acabar
          </Button>
          <Button disabled={p.enviando} onClick={() => p.onEscolher({ interrupt: true })}>
            {p.enviando ? "Interrompendo…" : "Interromper e virar"}
          </Button>
        </>
      }
    >
      <p>«{p.session.title}» está trabalhando. O turno atual é interrompido (como um Esc), a sessão reabre com as ferramentas de orquestradora e volta a trabalhar com uma mensagem explicando o que houve.</p>
      <p className="mt-2 text-muted-foreground">“Esperar o turno acabar” marca agora e reabre quando ela parar sozinha.</p>
    </Modal>
  );
}
