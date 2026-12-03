import type { ButtonHTMLAttributes, ReactNode } from "react";
import { cn } from "@/lib/cn";

/**
 * Plano 79 (A): uma preferência no painel "Preferências", sempre com as mesmas três coisas à vista: o nome, uma linha
 * dizendo o que muda e o estado atual em texto (nunca só cor ou ícone). `acao` é o controle de liga/desliga à direita;
 * `children` são as opções de uma escolha com várias saídas (tema, avisos, orquestração).
 */
export function SecaoPreferencia({
  id,
  titulo,
  explicacao,
  estado,
  detalhe,
  acao,
  children,
}: {
  id: string;
  titulo: string;
  explicacao: string;
  estado: string;
  /** Erro ou aviso em vermelho, embaixo (ex.: "Não consegui falar com o daemon"). */
  detalhe?: string;
  acao?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <section aria-labelledby={`pref-${id}`} data-pref={id} className="border-b border-border py-3 first:pt-0 last:border-b-0 last:pb-0">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <h3 id={`pref-${id}`} className="text-[13px] font-semibold">
            {titulo}
          </h3>
          <p className="mt-0.5 text-[12px] leading-snug text-muted-foreground">{explicacao}</p>
          <p data-testid={`pref-estado-${id}`} className="mt-1 text-[12px] font-medium text-foreground">
            {estado}
          </p>
        </div>
        {acao}
      </div>
      {detalhe && (
        <p role="alert" className="mt-1.5 text-[12px] text-err">
          {detalhe}
        </p>
      )}
      {children}
    </section>
  );
}

/** Interruptor de liga/desliga (role=switch): Tab chega, Espaço e Enter alternam. O texto do estado fica na seção ao lado. */
export function Interruptor({ marcado, erro, className, ...rest }: { marcado: boolean; erro?: boolean } & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={marcado}
      {...rest}
      className={cn(
        "relative mt-0.5 h-6 w-11 flex-none rounded-full border transition-colors before:absolute before:-inset-2 before:content-[''] disabled:cursor-not-allowed disabled:opacity-50 motion-reduce:transition-none",
        marcado ? "border-primary bg-primary" : "border-controle bg-muted",
        erro && "border-err",
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn("absolute top-0.5 h-4 w-4 rounded-full bg-card shadow-sm transition-[left] motion-reduce:transition-none", marcado ? "left-[22px]" : "left-0.5")}
      />
      {erro && <span data-testid="ponto-erro" aria-hidden="true" className="absolute -right-1 -top-1 h-2.5 w-2.5 rounded-full border border-card bg-err" />}
    </button>
  );
}

export interface Opcao<T extends string> {
  id: T;
  rotulo: string;
  descricao?: string;
}

/** Escolha entre poucas opções (radiogrupo, texto além da cor). Com `descricao`, cada opção é um cartão; sem, vira botões lado a lado. */
export function GrupoOpcoes<T extends string>({
  rotulo,
  opcoes,
  valor,
  onEscolher,
  desabilitado,
}: {
  rotulo: string;
  opcoes: readonly Opcao<T>[];
  valor: T | null;
  onEscolher: (v: T) => void;
  desabilitado?: boolean;
}) {
  const comDescricao = opcoes.some((o) => o.descricao);
  return (
    <div role="radiogroup" aria-label={rotulo} className={cn("mt-2", comDescricao ? "space-y-1.5" : "flex gap-1 rounded-full bg-muted p-1")}>
      {opcoes.map((o) => {
        const on = valor === o.id;
        return (
          <button
            key={o.id}
            type="button"
            role="radio"
            aria-checked={on}
            disabled={desabilitado}
            onClick={() => onEscolher(o.id)}
            className={cn(
              "text-left disabled:opacity-60",
              comDescricao
                ? cn("block w-full rounded-xl border px-3 py-2", on ? "border-foreground/50 bg-muted" : "border-controle hover:bg-muted")
                : cn("min-h-[32px] flex-1 rounded-full px-2 py-1 text-center text-[12px] font-medium", on ? "bg-card text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"),
            )}
          >
            <span className={cn("block", comDescricao && "text-[13px] font-medium")}>{o.rotulo}</span>
            {o.descricao && <span className="block text-[12px] text-muted-foreground">{o.descricao}</span>}
          </button>
        );
      })}
    </div>
  );
}
