// Plano 167: a fila (mensagens mandadas com o agente trabalhando) aparece no fim da conversa como bolhas do dono, esmaecidas, com
// Editar e Cancelar; embaixo da última, "Enviar agora ⌘↵" (a mesma ação do antigo "Parar e enviar a fila"). Só muda onde aparece.
import type { MensagemNaFila } from "@/hooks/useChat";

interface Props {
  fila: MensagemNaFila[];
  rodando: boolean;
  parando: boolean;
  esperaPergunta?: boolean; // plano 239: a fila só sai depois da resposta à pergunta aberta
  onEnviarAgora?: () => void | Promise<void>;
  onCancelar: (id: string) => void;
  onEditar: (m: MensagemNaFila) => void;
}

const BOTAO = "min-h-[44px] rounded-full px-3 text-[12px] text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]";

export function FilaBolhas({ fila, rodando, parando, esperaPergunta, onEnviarAgora, onCancelar, onEditar }: Props) {
  if (fila.length === 0) return null;
  return (
    <ul data-testid="fila-bolhas" aria-label="Mensagens na fila" className="flex flex-col gap-2">
      {fila.map((m) => (
        <li key={m.id} data-testid="bolha-fila" className="group flex flex-col items-end gap-0.5">
          <div className="max-w-[82%] whitespace-pre-wrap break-words rounded-[20px] bg-muted px-[15px] py-2.5 text-[14px] leading-[1.55] opacity-60">
            {m.texto || "(anexo)"}
          </div>
          <div className="flex items-center gap-1 text-[11px] text-muted-foreground">
            <span>na fila</span>
            {esperaPergunta && <span data-testid="fila-motivo">espera a sua resposta à pergunta</span>}
            <span className="flex gap-0.5 md:opacity-0 md:transition-opacity md:group-focus-within:opacity-100 md:group-hover:opacity-100">
              <button type="button" onClick={() => onEditar(m)} aria-label={`Editar a mensagem na fila: ${m.texto.slice(0, 40)}`} className={BOTAO}>Editar</button>
              <button type="button" onClick={() => onCancelar(m.id)} aria-label={`Cancelar a mensagem na fila: ${m.texto.slice(0, 40)}`} className={BOTAO}>Cancelar</button>
            </span>
          </div>
        </li>
      ))}
      {rodando && onEnviarAgora && (
        <li className="flex justify-end">
          <button type="button" onClick={() => void onEnviarAgora()} disabled={parando} title="Para o turno agora; o daemon manda as mensagens da fila juntas, em ordem, no turno seguinte" className="min-h-[44px] rounded-full border border-border px-3 text-[12px] text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50 md:min-h-[32px]">
            Enviar agora <kbd className="ml-1 font-sans text-[11px] opacity-70">⌘↵</kbd>
          </button>
        </li>
      )}
    </ul>
  );
}
