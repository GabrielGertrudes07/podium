import { Modal } from "@/components/Modal";
import { Button } from "@/components/ui";
import { ATALHOS, GRUPOS } from "@/lib/atalhos";

/** Tela de atalhos (plano 43): tudo que o teclado faz, agrupado, gerado de `lib/atalhos.ts`. Esc fecha (Modal). */
export function AtalhosDialog({ onClose }: { onClose: () => void }) {
  return (
    <Modal titulo="Atalhos de teclado" tamanho="md" icone="info" onClose={onClose} descricao="Não valem com o foco no terminal ou num campo de texto." direita={<Button variant="ghost" onClick={onClose}>Fechar</Button>}>
      <div className="flex flex-col gap-4 pb-2">
        {GRUPOS.map((g) => (
          <section key={g} aria-label={g}>
            <h3 className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{g}</h3>
            <ul className="flex flex-col gap-1">
              {ATALHOS.filter((a) => a.grupo === g).map((a) => (
                <li key={a.id} className="flex items-center justify-between gap-3">
                  <span>{a.descricao}</span>
                  <kbd className="flex-none rounded-md border border-border bg-muted px-2 py-0.5 text-[12px] font-medium">{a.teclas}</kbd>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </Modal>
  );
}
