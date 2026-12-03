import { useId, useRef, type ReactNode, type RefObject } from "react";
import { cn } from "@/lib/cn";
import { useDialog } from "@/hooks/useDialog";
import { useSaida } from "@/hooks/useSaida";

/** Larguras do plano 26: confirmação 380, padrão 480, 640 só para o que realmente precisa. */
export const LARGURA_MODAL = { sm: 380, md: 480, lg: 640 } as const;
export type TamanhoModal = keyof typeof LARGURA_MODAL;

/**
 * Plano 280: foco na janela. Fundo bem escurecido (sem backdrop-filter: lag em tela grande, ver acima), caixa com borda sutil e sombra forte.
 * Todo diálogo do app usa estas duas classes (Modal, Marcar o print, paleta de comandos).
 */
export const FUNDO_MODAL = "bg-black/65";
export const CAIXA_MODAL = "border border-border bg-superficie-2 shadow-[0_28px_80px_-12px_rgba(0,0,0,0.7),0_8px_24px_-8px_rgba(0,0,0,0.5)]";

// Classes literais (o Tailwind só gera o que lê no código). Abaixo de 640 px o diálogo vira folha inferior.
const CLASSE_LARGURA: Record<TamanhoModal, string> = {
  sm: "sm:max-w-[380px]",
  md: "sm:max-w-[480px]",
  lg: "sm:max-w-[640px]",
};

function Icone({ tipo }: { tipo: "info" | "perigo" }) {
  return (
    <span data-testid="modal-icone" aria-hidden="true" className={cn("mt-0.5 flex h-5 w-5 flex-none items-center justify-center", tipo === "perigo" ? "text-err" : "text-muted-foreground")}>
      <svg viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
        {tipo === "perigo" ? (
          <>
            <path d="M10 3 18 17H2L10 3Z" />
            <path d="M10 8v4M10 14.2v.1" />
          </>
        ) : (
          <>
            <circle cx="10" cy="10" r="7.5" />
            <path d="M10 9v5M10 6.2v.1" />
          </>
        )}
      </svg>
    </span>
  );
}

interface Props {
  titulo: ReactNode;
  /** Nome acessível quando precisa diferir do título visível. */
  nome?: string;
  /** Uma linha de contexto sob o título. */
  descricao?: ReactNode;
  tamanho?: TamanhoModal;
  icone?: "info" | "perigo";
  /** Ação irreversível: o clique no fundo não fecha. */
  destrutivo?: boolean;
  /** Enviando: Esc e clique no fundo não fecham. */
  bloqueado?: boolean;
  onClose: () => void;
  /** Rodapé fixo: secundário à esquerda, primário à direita. */
  esquerda?: ReactNode;
  direita?: ReactNode;
  /** Mensagem curta fixa acima do rodapé (o que falta para continuar). */
  aviso?: ReactNode;
  /** Quando o pai precisa da caixa (foco próprio). */
  caixaRef?: RefObject<HTMLDivElement | null>;
  primeiroAlvo?: RefObject<HTMLElement | null>;
  children: ReactNode;
}

/**
 * Diálogo único do app (plano 26): largura por token, no máximo 80% da altura, corpo que rola com cabeçalho e rodapé fixos,
 * Esc fecha, foco preso e devolvido. Sem backdrop-filter (lag em tela grande): o foco vem do fundo escuro, da sombra e da borda. Abaixo de 640 px vira folha inferior.
 */
export function Modal(p: Props) {
  const interna = useRef<HTMLDivElement>(null);
  const caixa = p.caixaRef ?? interna;
  const id = useId();
  const tamanho = p.tamanho ?? "md";
  const { saindo, fechar } = useSaida(p.onClose); // Esc e fundo fecham de trás para frente; botões do rodapé chamam o onClose do pai direto
  useDialog(caixa, fechar, p.bloqueado, p.primeiroAlvo);
  const fechaNoFundo = !p.destrutivo && !p.bloqueado;
  return (
    <div
      data-testid="modal-fundo"
      className={cn("fixed inset-0 z-50 flex items-center justify-center", FUNDO_MODAL, "p-4 max-sm:items-end max-sm:p-0", saindo ? "anim-fade-sai" : "anim-fade")}
      onMouseDown={(e) => e.target === e.currentTarget && fechaNoFundo && fechar()}
    >
      <div
        ref={caixa}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={p.nome}
        aria-labelledby={p.nome ? undefined : `${id}-t`}
        aria-describedby={p.descricao ? `${id}-d` : undefined}
        className={cn(
          saindo ? "anim-pop-sai" : "anim-pop",
          "flex max-h-[80vh] w-full flex-col overflow-hidden rounded-[22px] text-[13px] outline-none",
          CAIXA_MODAL,
          CLASSE_LARGURA[tamanho],
          "max-sm:max-w-none max-sm:rounded-b-none max-sm:[&_button]:min-h-[44px]",
        )}
      >
        <header className="flex flex-none items-start gap-3 px-5 pb-2 pt-4">
          {p.icone && <Icone tipo={p.icone} />}
          <div className="min-w-0 flex-1">
            <h2 id={`${id}-t`} className="break-words text-[15px] font-semibold leading-snug">
              {p.titulo}
            </h2>
            {p.descricao && (
              <p id={`${id}-d`} className="mt-0.5 text-[12px] text-muted-foreground">
                {p.descricao}
              </p>
            )}
          </div>
        </header>
        <div data-testid="modal-corpo" className="scroll min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-5 py-2">
          {p.children}
        </div>
        {p.aviso && <div className="flex-none px-5 pt-1 text-[12px] text-muted-foreground">{p.aviso}</div>}
        <footer data-testid="modal-rodape" className="flex flex-none items-center justify-between gap-2 px-5 pb-4 pt-3">
          <div className="flex items-center gap-2">{p.esquerda}</div>
          <div className="flex items-center gap-2">{p.direita}</div>
        </footer>
      </div>
    </div>
  );
}
