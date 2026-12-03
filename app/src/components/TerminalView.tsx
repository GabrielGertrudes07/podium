import { useEffect, useRef, useState, type ClipboardEvent, type RefObject } from "react";
import { cn } from "@/lib/cn";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import type { DaemonConfig } from "@/lib/api";
import { agruparPorQuadro, attachStream, cronometroTroca, type ConnState, type StreamHandle } from "@/lib/terminal";
import { colagemSoImagem, CTRL_V, paraPty } from "@/lib/anexo";
import { effectiveTheme, terminalTheme } from "@/lib/theme";

const FONTE = '"Geist Mono", ui-monospace, monospace';

const AVISO: Record<ConnState, string> = {
  conectando: "Conectando ao terminal…",
  conectado: "",
  reconectando: "Conexão caída. Reconectando e refazendo o replay…",
  encerrada: "Sessão encerrada.",
  recusada: "O daemon recusou a conexão (token inválido ou sessão inexistente). Confira as configurações.",
};

/** O que a área da sessão (AreaAnexo, plano 27) precisa do terminal para anexar um arquivo arrastado. */
export interface TerminalHandle {
  sessionId: string;
  /** Digita o texto no prompt (bracketed paste se o agente o liga) e foca o terminal. false = sem terminal conectado. */
  inserir(texto: string): boolean;
  /** Chat (plano 67B): em vez de digitar caminhos no prompt, entrega os arquivos soltos ao compositor. */
  anexarArquivos?(arquivos: File[]): Promise<{ ok: number; erros: string[] }>;
}

/** Terminal xterm anexado ao stream da sessão. Remonta por sessão (key = id). */
interface Props {
  /** Plano 27: recebe o gancho para anexar arquivo arrastado em qualquer parte da área da sessão. */
  handleRef?: RefObject<TerminalHandle | null>;
  cfg: DaemonConfig;
  sessionId: string;
  /** Modo foco (plano 14, item C): true leva o teclado ao terminal (Enter na lista). */
  focar?: boolean;
  /** O terminal ganhou/perdeu o foco do teclado (clique, Enter na lista, Ctrl+Q, clique fora). */
  onFoco?: (emFoco: boolean) => void;
  /** Ctrl+Q: o dono quer sair do modo foco. O Esc NÃO sai: ele pertence ao agente. */
  onSair?: () => void;
}

export function TerminalView({ cfg, sessionId, focar = false, onFoco, onSair, handleRef }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const [conn, setConn] = useState<ConnState>("conectando");
  const [emFoco, setEmFoco] = useState(false);
  const streamRef = useRef<StreamHandle | null>(null);
  // Colar print (plano 15) envia Ctrl+V; arrastar arquivo é da AreaAnexo (plano 27), que usa o handleRef.
  const [nota, setNota] = useState<{ tipo: "ok" | "erro"; texto: string } | null>(null);
  const notaTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const avisar = (n: { tipo: "ok" | "erro"; texto: string }) => {
    setNota(n);
    clearTimeout(notaTimer.current);
    notaTimer.current = setTimeout(() => setNota(null), n.tipo === "ok" ? 3000 : 8000);
  };
  // callbacks em ref: trocá-los não pode remontar o terminal nem refazer a conexão
  const cb = useRef({ onFoco, onSair });
  cb.current = { onFoco, onSair };

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const term = new Terminal({
      fontFamily: FONTE,
      fontSize: 13,
      cursorBlink: true,
      convertEol: false,
      scrollback: 5000,
      theme: terminalTheme(effectiveTheme()),
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    termRef.current = term;

    const mudouFoco = (v: boolean) => {
      setEmFoco(v);
      cb.current.onFoco?.(v);
    };
    const ta = term.textarea;
    const aoFocar = () => mudouFoco(true);
    const aoDesfocar = () => mudouFoco(false);
    ta?.addEventListener("focus", aoFocar);
    ta?.addEventListener("blur", aoDesfocar);
    // Só Ctrl+Q sai do foco; todo o resto (Esc, Tab, setas, Ctrl+K…) segue para a sessão.
    term.attachCustomKeyEventHandler((e) => {
      if (e.type === "keydown" && e.ctrlKey && !e.metaKey && !e.altKey && e.key.toLowerCase() === "q") {
        e.preventDefault();
        term.blur();
        cb.current.onSair?.();
        return false;
      }
      return true;
    });

    // Mede antes de conectar (plano 35): a conexão já abre com o tamanho real na URL e o daemon o aplica ao pty
    // antes do primeiro byte, em vez de o agente desenhar a primeira tela em 120x32.
    const medir = () => {
      try {
        fit.fit();
      } catch {
        /* container sem tamanho ainda */
      }
    };
    medir();

    // Uma escrita por quadro, não uma por mensagem do WebSocket (plano 24).
    const troca = cronometroTroca(); // troca de sessão: tempo até o replay aparecer (DevTools → Timings)
    const sink = agruparPorQuadro({ write: (d) => term.write(d, troca.escrita()), reset: () => term.write("", () => term.reset()) });
    const handle = attachStream({
      cfg,
      sessionId,
      sink,
      onState: setConn,
      tamanho: () => ({ cols: term.cols, rows: term.rows }),
    });
    streamRef.current = handle;
    // O pty só é avisado quando colunas ou linhas de fato mudam (tela inteira: uma vez ao entrar, uma ao sair).
    let enviado = "";
    const doFit = () => {
      medir();
      const tam = `${term.cols}x${term.rows}`;
      if (tam === enviado) return;
      enviado = tam;
      handle.resize(term.cols, term.rows);
    };
    doFit();
    const data = term.onData((d) => handle.sendInput(d));
    // Largura mudando (arraste das colunas): refaz o fit no máximo uma vez por quadro.
    let quadro = 0;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(quadro);
      quadro = requestAnimationFrame(doFit);
    });
    ro.observe(el);

    // A Geist Mono carrega sob demanda: o primeiro fit pode ter medido a célula com a fonte reserva (colunas e linhas erradas,
    // o rodapé do agente fora da área). O xterm só remede a célula quando a opção de fonte muda; depois refaz o fit e reenvia o tamanho.
    let vivo = true;
    void document.fonts?.load(`13px ${FONTE}`).then(() => {
      if (!vivo) return;
      term.options.fontFamily = "monospace";
      term.options.fontFamily = FONTE;
      doFit();
    });

    // Tema do terminal acompanha data-theme e prefers-color-scheme.
    const retheme = () => {
      term.options.theme = terminalTheme(effectiveTheme());
    };
    const mo = new MutationObserver(retheme);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    const mq = window.matchMedia?.("(prefers-color-scheme: light)");
    mq?.addEventListener?.("change", retheme);

    return () => {
      vivo = false;
      cancelAnimationFrame(quadro);
      ta?.removeEventListener("focus", aoFocar);
      ta?.removeEventListener("blur", aoDesfocar);
      termRef.current = null;
      streamRef.current = null;
      cb.current.onFoco?.(false); // remover o terminal focado não dispara blur de forma confiável
      mq?.removeEventListener?.("change", retheme);
      mo.disconnect();
      ro.disconnect();
      data.dispose();
      handle.close();
      sink.dispose();
      term.dispose();
    };
  }, [cfg, sessionId]);

  useEffect(() => () => clearTimeout(notaTimer.current), []);

  // Gancho para a AreaAnexo: o mesmo caminho do paste normal (bracketed paste quando o agente o liga).
  useEffect(() => {
    if (!handleRef) return;
    const h: TerminalHandle = {
      sessionId,
      inserir: (texto) => {
        const enviado = streamRef.current?.sendInput(paraPty(texto, termRef.current?.modes.bracketedPasteMode ?? false));
        if (enviado) termRef.current?.focus();
        return !!enviado;
      },
    };
    handleRef.current = h;
    return () => {
      if (handleRef.current === h) handleRef.current = null;
    };
  }, [handleRef, sessionId]);

  // Cmd+V com só imagem (print): o Claude Code lê a imagem do clipboard com Ctrl+V. Texto segue pelo paste normal do xterm.
  const aoColar = (e: ClipboardEvent) => {
    if (!colagemSoImagem(e.clipboardData)) return;
    e.preventDefault();
    e.stopPropagation();
    if (!window.podium) {
      avisar({ tipo: "erro", texto: "Colar imagem só funciona no app instalado: no navegador a imagem não chega ao computador da sessão." });
      return;
    }
    if (!streamRef.current?.sendInput(CTRL_V)) avisar({ tipo: "erro", texto: "A sessão está sem terminal conectado: a imagem não foi colada." });
  };

  // O Enter na lista pede o foco; o terminal já existe (esta effect roda depois da que o cria).
  useEffect(() => {
    if (focar) termRef.current?.focus();
  }, [focar, sessionId]);

  return (
    <div
      data-testid="chat"
      data-foco={emFoco ? "true" : "false"}
      onPasteCapture={aoColar}
      className={cn(
        "relative flex min-h-0 flex-1 flex-col border-t border-border transition-shadow motion-reduce:transition-none",
        emFoco && "shadow-[inset_0_0_0_2px_hsl(var(--primary))]",
      )}
    >
      {nota && (
        <div
          role={nota.tipo === "erro" ? "alert" : "status"}
          data-testid="nota-anexo"
          className={cn(
            "pointer-events-none absolute bottom-2 right-2 z-20 max-w-[60%] truncate rounded-full border px-3 py-1 text-[12px] font-medium",
            nota.tipo === "erro" ? "border-aviso-borda bg-aviso text-aviso-texto" : "border-primary/60 bg-card text-foreground",
          )}
        >
          {nota.texto}
        </div>
      )}
      {emFoco && (
        <span
          data-testid="rotulo-foco"
          className="pointer-events-none absolute right-3 top-2 z-10 rounded-full border border-primary/60 bg-card px-2 py-0.5 text-[11px] font-medium text-foreground"
        >
          foco: Ctrl+Q sai
        </span>
      )}
      {AVISO[conn] && (
        <div role="status" className="border-b border-border bg-muted px-5 py-1.5 text-[12px] text-muted-foreground">
          {AVISO[conn]}
        </div>
      )}
      {/* O respiro (12 px) fica FORA do elemento medido: o FitAddon lê a altura do pai do xterm com box-sizing border-box,
          padding incluso, e com `p-3` nele sobravam 24 px de linhas além da área (o rodapé do agente era cortado). */}
      <div className="relative min-h-0 flex-1">
        <div ref={host} data-testid="terminal" className="absolute inset-3" />
      </div>
    </div>
  );
}
