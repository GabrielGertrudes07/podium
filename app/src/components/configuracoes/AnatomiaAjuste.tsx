import type { ReactNode } from "react";
import { cn } from "@/lib/cn";
import { DetalhesAjuste, Etiqueta } from "./Pecas";

/**
 * Anatomia de um ajuste (desenho das Configurações), igual em todas as seções e para ajustes do daemon e do dispositivo:
 * rótulo, controle à direita, explicação, Efeito, Custo/risco e rodapé com padrão + quando vale. Estado nunca só por cor.
 */
export function AnatomiaAjuste({
  id,
  rotulo,
  explicacao,
  efeito,
  custo,
  rodape,
  alterado,
  onPadrao,
  controle,
  gravacao,
  erro,
  travado,
  bloqueio,
  extra,
  escopoLocal,
  avancado,
}: {
  /** Vai em `data-ajuste` (chave do catálogo ou `dispositivo:<id>`). */
  id: string;
  rotulo: string;
  explicacao: string;
  efeito: string;
  custo: string;
  rodape: string;
  alterado: boolean;
  onPadrao?: () => void;
  controle: ReactNode;
  gravacao?: "salvando" | "salvo";
  erro?: string;
  /** Texto de "definido por variável de ambiente" (controle já vem desabilitado). */
  travado?: string;
  /** Faixa de bloqueio por skill (plano H); hoje só reservada. */
  bloqueio?: ReactNode;
  extra?: ReactNode;
  /** "Só neste dispositivo" ou similar, ao lado do rótulo. */
  escopoLocal?: string;
  /** Ajuste do modo avançado (aparece na busca mesmo com o modo desligado). */
  avancado?: boolean;
}) {
  const rid = `ajuste-${id.replace(/[^a-z0-9]+/gi, "-")}`;
  return (
    <section aria-labelledby={rid} data-ajuste={id} className="rounded-2xl border border-border bg-superficie-2 p-4">
      <div className="flex items-start gap-4">
        <div className="min-w-0 flex-1">
          <h3 id={rid} className="flex flex-wrap items-center gap-2 text-[13px] font-semibold">
            <span>{rotulo}</span>
            {alterado && (
              <Etiqueta tom="forte" testid={`alterado-${id}`}>
                <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-foreground" />
                Alterado
              </Etiqueta>
            )}
            {avancado && <Etiqueta tom="contorno">Avançado</Etiqueta>}
            {escopoLocal && <Etiqueta>{escopoLocal}</Etiqueta>}
          </h3>
          <p className="mt-1 text-[13px] leading-snug text-muted-foreground">{explicacao}</p>
        </div>
        <div className="flex-none">{controle}</div>
      </div>
      <DetalhesAjuste itens={[{ rotulo: "Efeito", texto: efeito }, { rotulo: "Custo ou risco", texto: custo }]} />
      {travado && (
        <p data-testid={`travado-${id}`} className="mt-2 flex items-start gap-1.5 rounded-xl border border-border bg-background/60 px-3 py-2 text-[12px]">
          <Cadeado />
          <span>{travado}</span>
        </p>
      )}
      {bloqueio}
      {extra}
      {erro && (
        <p role="alert" className="mt-2 text-[12px] text-err">
          {erro}
        </p>
      )}
      <p className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-[12px] text-muted-foreground">
        <span>{rodape}</span>
        {gravacao && (
          <span role="status" data-testid={`gravacao-${id}`} className={cn("font-medium", gravacao === "salvo" ? "text-foreground" : "text-muted-foreground")}>
            {gravacao === "salvando" ? "Salvando…" : "Salvo"}
          </span>
        )}
        {alterado && onPadrao && (
          <button type="button" onClick={onPadrao} className="min-h-[24px] rounded text-foreground underline underline-offset-2 hover:text-foreground">
            Voltar ao padrão
          </button>
        )}
      </p>
    </section>
  );
}

/** Cadeado em SVG (nunca emoji): campo travado por variável de ambiente ou por skill desligada. */
export function Cadeado() {
  return (
    <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="mt-0.5 flex-none">
      <rect x="5" y="11" width="14" height="9" rx="2" />
      <path d="M8 11V8a4 4 0 0 1 8 0v3" />
    </svg>
  );
}
