import { useEffect, useId, useRef, useState } from "react";
import type { AutomationPref, OrquestracaoAutoModo } from "@contrato/types";
import type { OrquestracaoVista } from "@/hooks/useOrquestracaoAuto";
import type { ReinicioVista } from "@/hooks/useReinicioAuto";
import type { ViaRapidaVista } from "@/hooks/useViaRapidaAuto";
import type { RetomadaVista } from "@/hooks/useRetomadaAuto";
import type { TelaVista } from "@/hooks/useTelaAcesa";
import type { ThemeChoice } from "@/lib/theme";
import { cn } from "@/lib/cn";
import type { DaemonConfig } from "@/lib/api";
import { AvisosToggle } from "./AvisosToggle";
import { BuscaFerramentasPapeis } from "./BuscaFerramentasPapeis";
import { OrquestracaoAutoMenu } from "./OrquestracaoAutoMenu";
import { ReinicioAutoMenu } from "./ReinicioAutoMenu";
import { RetomadaToggle } from "./RetomadaToggle";
import { GrupoOpcoes, SecaoPreferencia, type Opcao } from "./SecaoPreferencia";
import { TelaAcesaToggle } from "./TelaAcesaToggle";
import { ViaRapidaToggle } from "./ViaRapidaToggle";

const TEMAS: readonly Opcao<ThemeChoice>[] = [
  { id: "sistema", rotulo: "Do sistema" },
  { id: "escuro", rotulo: "Escuro" },
  { id: "claro", rotulo: "Claro" },
];
const TEMA_ESTADO: Record<ThemeChoice, string> = { sistema: "Segue o tema do Mac", escuro: "Escuro", claro: "Claro" };

/**
 * Plano 79 (A): um só botão "Preferências" no cabeçalho (antes eram cinco ícones sem texto). O painel traz cada chave com
 * nome, uma linha de explicação e o estado em texto. Esc e clique fora fecham; o foco volta ao botão.
 * `data-tour="preferencias"` fica no botão (o tour aponta para ele).
 */
export function PreferenciasPainel({
  tema,
  onTema,
  tela,
  onTela,
  retomada,
  onRetomada,
  orquestracao,
  onOrquestracao,
  reinicio,
  onReinicio,
  viaRapida,
  onViaRapida,
  cfg,
  lateral = false,
}: {
  tema: ThemeChoice;
  onTema: (t: ThemeChoice) => void;
  tela: TelaVista;
  onTela: (ligar: boolean) => void;
  retomada: RetomadaVista;
  onRetomada: (ligar: boolean) => void;
  orquestracao: OrquestracaoVista;
  onOrquestracao: (m: OrquestracaoAutoModo) => void;
  /** Plano 75: "Reiniciar sozinho depois de instalar" (opcional: sem ele a seção não aparece). */
  reinicio?: ReinicioVista;
  onReinicio?: (v: AutomationPref) => void;
  /** Plano 78: "Via rápida para mudança pequena de app" (opcional: sem ela a seção não aparece). */
  viaRapida?: ViaRapidaVista;
  onViaRapida?: (ligar: boolean) => void;
  /** Plano 60: com a conexão com o daemon, aparece a seção "Busca de ferramentas" (sem ela a seção some). */
  cfg?: DaemonConfig;
  /** Plano 86: botão na barra lateral (rótulo curto embaixo do ícone; o painel abre ao lado, não embaixo). */
  lateral?: boolean;
}) {
  const [aberto, setAberto] = useState(false);
  const raiz = useRef<HTMLDivElement>(null);
  const botao = useRef<HTMLButtonElement>(null);
  const idPainel = useId();

  useEffect(() => {
    if (!aberto) return;
    const fora = (e: MouseEvent) => {
      if (raiz.current && !raiz.current.contains(e.target as Node)) setAberto(false);
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setAberto(false);
      botao.current?.focus();
    };
    document.addEventListener("mousedown", fora);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", fora);
      document.removeEventListener("keydown", esc);
    };
  }, [aberto]);

  const problema = tela.fase === "erro" || retomada.fase === "erro" || orquestracao.fase === "erro" || reinicio?.fase === "erro" || viaRapida?.fase === "erro";
  return (
    <div ref={raiz} className={cn("relative", lateral && "w-full")}>
      <button
        ref={botao}
        type="button"
        data-tour="preferencias"
        aria-haspopup="dialog"
        aria-expanded={aberto}
        aria-controls={aberto ? idPainel : undefined}
        title="Tema, avisos, tela acesa, retomada automática e orquestração automática"
        onClick={() => setAberto((v) => !v)}
        className={cn(
          "relative min-h-[36px] border text-[12px] font-medium transition-colors before:absolute before:-inset-1 before:content-[''] motion-reduce:transition-none",
          lateral ? "flex min-h-[44px] w-full flex-col items-center justify-center gap-0.5 rounded-xl px-0.5 text-[10px] leading-tight" : "rounded-full px-3",
          aberto ? "border-primary bg-primary/15 text-foreground" : lateral ? "border-transparent text-muted-foreground hover:bg-muted/70 hover:text-foreground" : "border-border text-muted-foreground hover:bg-muted hover:text-foreground",
        )}
      >
        {lateral && (
          <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M4 6h10M18 6h2M4 12h2M10 12h10M4 18h12M20 18h0" />
            <circle cx="16" cy="6" r="2" />
            <circle cx="8" cy="12" r="2" />
            <circle cx="18" cy="18" r="2" />
          </svg>
        )}
        <span>Preferências</span>
        {problema && <span data-testid="ponto-erro" aria-hidden="true" className="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full border border-card bg-err" />}
        {problema && <span className="sr-only"> (há um problema: abra para ver)</span>}
      </button>
      {aberto && (
        <div
          id={idPainel}
          role="dialog"
          aria-label="Preferências"
          className={cn(
            "absolute z-30 max-h-[min(36rem,calc(100vh-6rem))] w-[min(24rem,calc(100vw-2rem))] overflow-y-auto rounded-2xl border border-border bg-card p-4 shadow-lg",
            lateral ? "bottom-0 left-full ml-3" : "right-0 top-11",
          )}
        >
          <SecaoPreferencia id="tema" titulo="Tema" explicacao="Cores claras ou escuras para o app e o terminal." estado={TEMA_ESTADO[tema]}>
            <GrupoOpcoes rotulo="Tema" opcoes={TEMAS} valor={tema} onEscolher={onTema} />
          </SecaoPreferencia>
          <AvisosToggle />
          <TelaAcesaToggle vista={tela} onAlternar={onTela} />
          <RetomadaToggle vista={retomada} onAlternar={onRetomada} />
          <OrquestracaoAutoMenu vista={orquestracao} onEscolher={onOrquestracao} />
          {reinicio && onReinicio && <ReinicioAutoMenu vista={reinicio} onEscolher={onReinicio} />}
          {viaRapida && onViaRapida && <ViaRapidaToggle vista={viaRapida} onAlternar={onViaRapida} />}
          {cfg && <BuscaFerramentasPapeis cfg={cfg} />}
        </div>
      )}
    </div>
  );
}
