import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { semTitulo, tituloOuPadrao } from "@/lib/titulo";

interface Props {
  valor: string;
  editando: boolean;
  /** Duplo clique no título. */
  onEditar: () => void;
  /** Texto novo, já sem espaços nas pontas, diferente do atual e não vazio. */
  onSalvar: (titulo: string) => void;
  onCancelar: () => void;
  className?: string;
}

/** Título que vira campo de texto: Enter salva, Esc cancela, vazio não salva, perder o foco salva se houver texto novo (plano 19, item A). */
export function TituloEditavel({ valor, editando, onEditar, onSalvar, onCancelar, className }: Props) {
  if (!editando) {
    return (
      <span data-titulo className={cn("block truncate", semTitulo(valor) && "text-muted-foreground", className)} onDoubleClick={onEditar}>
        {tituloOuPadrao(valor)}
      </span>
    );
  }
  return <Campo valor={valor} onSalvar={onSalvar} onCancelar={onCancelar} className={className} />;
}

function Campo({ valor, onSalvar, onCancelar, className }: Omit<Props, "editando" | "onEditar">) {
  const campo = useRef<HTMLInputElement>(null);
  const [texto, setTexto] = useState(semTitulo(valor) ? "" : valor); // sessão sem título: o campo começa vazio, "Novo chat" não vira título
  const [vazio, setVazio] = useState(false);
  // Enter e Esc já decidiram: o blur que o desmonte pode provocar não decide de novo.
  const fechado = useRef(false);

  useEffect(() => {
    campo.current?.focus();
    campo.current?.select();
  }, []);

  function confirmar(porBlur: boolean) {
    if (fechado.current) return;
    const novo = texto.trim();
    if (novo === "") {
      if (porBlur) {
        fechado.current = true;
        onCancelar();
      } else setVazio(true);
      return;
    }
    fechado.current = true;
    if (novo === valor) onCancelar();
    else onSalvar(novo);
  }

  return (
    <span className="block min-w-0">
      <input
        ref={campo}
        type="text"
        aria-label="Novo título"
        aria-invalid={vazio || undefined}
        maxLength={200}
        value={texto}
        onChange={(e) => {
          setTexto(e.target.value);
          setVazio(false);
        }}
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          e.stopPropagation(); // Enter/Esc/setas são do campo, não do cartão nem dos atalhos do app
          if (e.key === "Enter") {
            e.preventDefault();
            confirmar(false);
          } else if (e.key === "Escape") {
            e.preventDefault();
            fechado.current = true;
            onCancelar();
          }
        }}
        onBlur={() => confirmar(true)}
        className={cn("h-9 w-full min-w-0 rounded-lg border border-primary bg-background px-2 font-medium text-foreground outline-none focus-visible:ring-2 focus-visible:ring-primary", vazio && "border-err", className)}
      />
      {vazio && (
        <span role="alert" className="block pt-0.5 text-[12px] text-err">
          O título não pode ficar vazio.
        </span>
      )}
    </span>
  );
}
