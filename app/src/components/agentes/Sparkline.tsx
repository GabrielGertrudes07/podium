import { cn } from "@/lib/cn";

const L = 120;
const A = 28;
const MARGEM = 2;

/** Linha de tendência sem eixos (cartão do painel). `rotulo` descreve a série em texto para leitor de tela: o desenho é só reforço. */
export function Sparkline({ valores, rotulo, className }: { valores: number[]; rotulo: string; className?: string }) {
  if (valores.length < 2) return null;
  const max = Math.max(...valores, 0);
  const passo = L / (valores.length - 1);
  const pontos = valores
    .map((v, i) => {
      const y = max > 0 ? A - MARGEM - (Math.max(v, 0) / max) * (A - 2 * MARGEM) : A - MARGEM;
      return `${+(i * passo).toFixed(1)},${+y.toFixed(1)}`;
    })
    .join(" ");
  return (
    <svg role="img" aria-label={rotulo} viewBox={`0 0 ${L} ${A}`} preserveAspectRatio="none" className={cn("h-7 w-full", className)}>
      <polyline points={pontos} fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}
