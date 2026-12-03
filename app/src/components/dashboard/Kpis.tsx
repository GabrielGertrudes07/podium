import { useEffect, useRef, useState, type ReactNode } from "react";
import type { CostSummary } from "@contrato/types";
import { cn } from "@/lib/cn";
import { budgetLevel, budgetPct, parseCap } from "@/lib/budget";
import { formatPct, formatTokens, formatUsd } from "@/lib/format";
import { Button } from "../ui";
import { LIMIAR_REGRAVADO_PCT, pctDe, type Tom } from "./rotulos";

const COR_DO_TOM: Record<Tom, string> = {
  neutro: "text-foreground",
  atencao: "text-wait-text",
  alerta: "text-err",
};

const NIVEL_TEXTO = {
  sem_teto: "sem teto configurado",
  ok: "dentro do teto",
  atencao: "perto do teto",
  estourado: "teto ultrapassado",
} as const;

/** Ícone de aviso (triângulo): acompanha o texto quando o número sai do neutro; a cor nunca é a única pista. */
function IconeAviso() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="mt-[2px] shrink-0">
      <path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z" />
      <path d="M12 9v4M12 17h.01" />
    </svg>
  );
}

/**
 * Cartão de número do topo. O número é neutro; `tom` só muda a cor quando há significado (perto/acima do teto,
 * desperdício alto), e aí o texto de `sub` diz o porquê, com ícone. `fundo` é o dado de segundo plano (tokens),
 * sempre o último da linha e mais apagado (plano 79, P6).
 */
export function Stat({ label, value, sub, fundo, tom = "neutro", children }: { label: string; value: string; sub?: ReactNode; fundo?: string; tom?: Tom; children?: ReactNode }) {
  return (
    <div className="min-w-0 rounded-2xl bg-superficie-2 p-4" role="group" aria-label={label}>
      <div className="text-[12px] font-medium text-muted-foreground">{label}</div>
      <div data-testid="stat-valor" data-tom={tom} className={cn("mt-0.5 text-2xl font-semibold tabular-nums", COR_DO_TOM[tom])}>
        {value}
      </div>
      {sub && (
        <div className={cn("mt-1 flex items-start gap-1 text-[12px]", tom === "neutro" ? "text-muted-foreground" : COR_DO_TOM[tom])}>
          {tom !== "neutro" && <IconeAviso />}
          <span className="min-w-0">{sub}</span>
        </div>
      )}
      {children}
      {fundo && (
        <div data-testid="stat-fundo" className="mt-1 text-[12px] tabular-nums text-muted-foreground">
          {fundo}
        </div>
      )}
    </div>
  );
}

/**
 * Teto diário no cartão "Hoje" (plano 270: saiu da barra de filtros). Fechado, é um link discreto ("Definir teto" /
 * "Alterar teto"); aberto, um campo inline com Salvar e Cancelar (Esc também cancela). Mesma validação de antes: vazio =
 * sem teto, número > 0 = teto, o resto mostra erro e não grava nem desliga o aviso.
 */
function TetoDiario({ cap, onCap }: { cap: number | null; onCap: (text: string) => void }) {
  const [aberto, setAberto] = useState(false);
  const [texto, setTexto] = useState("");
  const [erro, setErro] = useState(false);
  const campo = useRef<HTMLInputElement>(null);
  const botao = useRef<HTMLButtonElement>(null);
  const voltarFoco = useRef(false);

  useEffect(() => {
    if (aberto) campo.current?.focus();
    else if (voltarFoco.current) {
      voltarFoco.current = false;
      botao.current?.focus();
    }
  }, [aberto]);

  function abrir() {
    setTexto(cap === null ? "" : String(cap).replace(".", ","));
    setErro(false);
    setAberto(true);
  }
  function fechar() {
    voltarFoco.current = true;
    setAberto(false);
  }

  if (!aberto) {
    return (
      <div className="mt-1 text-[12px] text-muted-foreground">
        {cap !== null && <span className="tabular-nums">Teto: {formatUsd(cap)} · </span>}
        <button ref={botao} type="button" onClick={abrir} className="rounded font-medium text-foreground underline underline-offset-2 hover:no-underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {cap === null ? "Definir teto" : "Alterar teto"}
        </button>
      </div>
    );
  }
  return (
    <form
      className="mt-2 flex flex-col gap-1.5 text-[12px]"
      aria-label="Teto diário"
      onSubmit={(e) => {
        e.preventDefault();
        if (!parseCap(texto).ok) {
          setErro(true); // não grava nem desliga o aviso sem dizer nada
          return;
        }
        onCap(texto);
        fechar();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          fechar();
        }
      }}
    >
      <label htmlFor="teto" className="text-muted-foreground">
        Teto diário (US$)
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <input
          ref={campo}
          id="teto"
          inputMode="decimal"
          value={texto}
          onChange={(e) => {
            setTexto(e.target.value);
            setErro(false);
          }}
          aria-invalid={erro || undefined}
          aria-describedby={erro ? "teto-erro teto-dica" : "teto-dica"}
          placeholder="ex.: 150"
          className={cn("w-24 min-w-0 rounded-full border bg-background px-3 py-1 tabular-nums text-foreground", erro ? "border-err" : "border-border")}
        />
        <Button type="submit" variant="outline">
          Salvar
        </Button>
        <Button variant="ghost" onClick={fechar}>
          Cancelar
        </Button>
      </div>
      <span id="teto-dica" className="text-muted-foreground">
        Só avisa quando o dia chega perto; não bloqueia nada. Vazio = sem teto.
      </span>
      {erro && (
        <span id="teto-erro" role="alert" className="text-err">
          Digite um número maior que zero (ou deixe vazio para ficar sem teto).
        </span>
      )}
    </form>
  );
}

/** Os 4 números do topo (plano 270): neutros por padrão, cor só com significado. */
export function Kpis({ s, hoje, cap, onCap, nomeConta }: { s: CostSummary; hoje: number; cap: number | null; onCap: (text: string) => void; nomeConta: string | null }) {
  const nivel = budgetLevel(hoje, cap);
  // Filtrado por conta, o teto (que é de todas as contas) não colore o número da conta.
  const tomHoje: Tom = nomeConta ? "neutro" : nivel === "estourado" ? "alerta" : nivel === "atencao" ? "atencao" : "neutro";
  const subHoje = nomeConta ? `só a conta ${nomeConta}; o teto diário vale para todas as contas` : cap === null ? NIVEL_TEXTO.sem_teto : `${formatPct(budgetPct(hoje, cap))} do teto (${NIVEL_TEXTO[nivel]})`;
  const totalPeriodo = s.by_day.reduce((a, d) => a + d.cost_usd, 0);
  const pctRegravado = pctDe(s.totals.cold_cache_usd, totalPeriodo);
  const tomRegravado: Tom = s.totals.cold_cache_usd > 0 && pctRegravado >= LIMIAR_REGRAVADO_PCT ? "atencao" : "neutro";
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4" data-testid="kpis">
      <Stat label="Hoje" value={formatUsd(hoje)} tom={tomHoje} sub={subHoje} fundo={`${formatTokens(s.totals.tokens_today)} tokens`}>
        <TetoDiario cap={cap} onCap={onCap} />
      </Stat>
      <Stat label="Últimos 7 dias" value={formatUsd(s.totals.last_7d_usd)} sub={`média de ${formatUsd(s.totals.last_7d_usd / 7)} por dia`} />
      <Stat label="Projeção do mês" value={formatUsd(s.totals.month_projection_usd)} sub="se o ritmo de gasto continuar" />
      <Stat
        label="Contexto regravado"
        value={formatUsd(s.totals.cold_cache_usd)}
        tom={tomRegravado}
        sub={`${pctRegravado}% do gasto do período. O cache expirou ou mudou e a conversa foi reenviada inteira (estimativa).`}
      />
    </div>
  );
}
