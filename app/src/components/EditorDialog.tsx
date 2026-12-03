import { useRef, useState } from "react";
import { EDITORES, lerEditor, salvarEditor, type EditorId } from "@/lib/acoesSessao";
import { cn } from "@/lib/cn";
import { setasNoGrupo } from "@/lib/radios";
import { Modal } from "./Modal";
import { Button } from "./ui";

/** Escolha do editor para "Abrir no editor" (plano 38, item B). Vale ao escolher; fica guardada neste computador. */
export function EditorDialog({ onClose }: { onClose: () => void }) {
  const [atual, setAtual] = useState<EditorId>(lerEditor);
  const primeiro = useRef<HTMLButtonElement>(null);
  return (
    <Modal
      tamanho="sm"
      titulo="Editor para abrir a pasta"
      descricao="Se o comando do editor não estiver no PATH, o app abre pelo aplicativo instalado."
      primeiroAlvo={primeiro}
      onClose={onClose}
      direita={
        <Button variant="primary" onClick={onClose}>
          Concluir
        </Button>
      }
    >
      <div role="radiogroup" aria-label="Editor" onKeyDown={setasNoGrupo} className="flex flex-col gap-1.5">
        {EDITORES.map((e) => {
          const on = atual === e.id;
          return (
            <button
              key={e.id}
              ref={on ? primeiro : undefined}
              type="button"
              role="radio"
              aria-checked={on}
              tabIndex={on ? 0 : -1}
              onClick={() => {
                setAtual(e.id);
                salvarEditor(e.id);
              }}
              className={cn("min-h-[44px] rounded-2xl border px-3 py-1.5 text-left font-medium", on ? "border-foreground/50 bg-muted" : "border-border hover:bg-muted/60")}
            >
              {e.rotulo}
            </button>
          );
        })}
      </div>
    </Modal>
  );
}
