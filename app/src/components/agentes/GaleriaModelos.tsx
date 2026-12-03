import { cn } from "@/lib/cn";
import { MODELOS_AGENTE, type ModeloAgente } from "@/lib/agenteModelos";
import { ROTULO_TIPO } from "@/lib/funcionarioForm";

interface Props {
  /** `null` = agente em branco. */
  onEscolher: (m: ModeloAgente | null) => void;
}

const CARTAO = "flex h-full flex-col gap-1 rounded-xl border border-border p-3 text-left hover:bg-muted focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary";

/** Primeiro passo do "Novo agente" (plano 150): partir de um modelo ou do zero. Botões nativos: Tab e Enter funcionam; uma coluna no celular. */
export function GaleriaModelos({ onEscolher }: Props) {
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[12px] text-muted-foreground">
        Escolha um ponto de partida. Tudo fica editável no formulário. Um agente criado a partir de modelo nasce em <strong>rascunho</strong> e só roda em teste até você ativar.
      </p>
      <ul aria-label="Modelos de agente" className="grid gap-2 sm:grid-cols-2">
        <li>
          <button type="button" onClick={() => onEscolher(null)} className={cn(CARTAO, "border-dashed")}>
            <span className="font-semibold">Em branco</span>
            <span className="text-[12px] leading-snug text-muted-foreground">Começa com o formulário vazio e você escolhe tudo.</span>
          </button>
        </li>
        {MODELOS_AGENTE.map((m) => (
          <li key={m.id}>
            <button type="button" onClick={() => onEscolher(m)} className={CARTAO}>
              <span className="flex items-baseline justify-between gap-2">
                <span className="font-semibold">{m.nome}</span>
                <span className="text-[11px] text-muted-foreground">{ROTULO_TIPO[m.campos.tipo]}</span>
              </span>
              <span className="text-[12px] leading-snug text-muted-foreground">{m.descricao}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
