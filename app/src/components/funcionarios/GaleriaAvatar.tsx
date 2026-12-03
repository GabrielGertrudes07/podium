import { AVATARES, CORES } from "@/lib/avatares";
import { cn } from "@/lib/cn";
import { estiloCor, Figura } from "./AvatarFuncionario";

interface Props {
  avatar: string;
  cor: string;
  /** Cor usada para tingir a galeria (a escolhida ou a automática do agente). */
  corEfetiva: string;
  onAvatar: (id: string) => void;
  onCor: (id: string) => void;
}

const BOTAO = "grid h-10 w-10 place-items-center rounded-full border transition-colors focus-visible:outline-2 focus-visible:outline-offset-2";

/** Escolha do bonequinho e da cor. "Auto" = vazio: o app escolhe pelo id e o agente mantém a mesma cara. */
export function GaleriaAvatar({ avatar, cor, corEfetiva, onAvatar, onCor }: Props) {
  const tinta = estiloCor((CORES.find((c) => c.id === corEfetiva) ?? CORES[0]!).id);
  return (
    <div className="flex flex-col gap-2">
      <div role="radiogroup" aria-label="Bonequinho" className="flex flex-wrap gap-1.5">
        <button type="button" role="radio" aria-checked={avatar === ""} aria-label="Automático" title="Automático: o app escolhe" onClick={() => onAvatar("")} className={cn(BOTAO, "text-[11px] font-medium text-muted-foreground", avatar === "" ? "border-foreground/50 bg-muted text-foreground" : "border-border hover:bg-muted")}>
          Auto
        </button>
        {AVATARES.map((a) => (
          <button
            key={a.id}
            type="button"
            role="radio"
            aria-checked={avatar === a.id}
            aria-label={a.nome}
            title={a.nome}
            onClick={() => onAvatar(a.id)}
            style={avatar === a.id ? tinta : { color: tinta.color }}
            className={cn(BOTAO, avatar === a.id ? "" : "border-border hover:bg-muted")}
          >
            <Figura def={a} tamanho={26} />
          </button>
        ))}
      </div>
      <div role="radiogroup" aria-label="Cor" className="flex flex-wrap items-center gap-2">
        <button type="button" role="radio" aria-checked={cor === ""} aria-label="Cor automática" title="Automática" onClick={() => onCor("")} className={cn("h-6 rounded-full border px-2 text-[11px]", cor === "" ? "border-primary text-foreground" : "border-border text-muted-foreground")}>
          Auto
        </button>
        {CORES.map((c) => (
          <button
            key={c.id}
            type="button"
            role="radio"
            aria-checked={cor === c.id}
            aria-label={c.nome}
            title={c.nome}
            onClick={() => onCor(c.id)}
            style={{ background: `hsl(var(${c.token}))` }}
            className={cn("h-6 w-6 rounded-full border-2", cor === c.id ? "border-foreground" : "border-transparent")}
          />
        ))}
      </div>
    </div>
  );
}
