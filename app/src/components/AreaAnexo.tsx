import { useEffect, useMemo, useRef, useState, type ComponentProps, type DragEvent as ReactDragEvent, type RefObject } from "react";
import { cn } from "@/lib/cn";
import { Api, type DaemonConfig } from "@/lib/api";
import { anexar, ehArrasteDeArquivo, ehArrasteDeLink, mensagemAnexo, type Pronto } from "@/lib/anexo";
import type { TerminalHandle } from "./TerminalView";

// Plano 27, itens B–D: soltar arquivo em QUALQUER parte da área da sessão (cabeçalho, git, abas e terminal) anexa ao
// chat. O arquivo do disco vai por caminho; o que o SO não garante (miniatura do print em /var/folders/…/TemporaryItems,
// /tmp, imagem de página sem caminho) tem os bytes copiados pelo daemon para uma pasta estável e o prompt recebe o
// caminho da cópia.

interface Nota {
  tipo: "ok" | "erro" | "info";
  resumo: string;
  itens: Pronto[];
}

interface Props extends Omit<ComponentProps<"main">, "onDrop" | "onDragEnter" | "onDragOver" | "onDragLeave"> {
  cfg: DaemonConfig;
  /** Terminal montado agora (some nas abas Custo e Linha do tempo). */
  termRef: RefObject<TerminalHandle | null>;
}

const EVENTO_FORA = "podium:anexo-fora-da-area";
const SEM_TERMINAL = "A sessão está sem terminal conectado: nada foi inserido. Espere reconectar e solte de novo.";
const SEM_ABA = "Abra a aba Terminal (ou Chat) da sessão para anexar: aqui não há prompt para receber o arquivo.";

export function AreaAnexo({ cfg, termRef, className, children, ...rest }: Props) {
  const [arrastando, setArrastando] = useState(false);
  const entradas = useRef(0); // dragenter/dragleave disparam também nos filhos: conta para não piscar
  const [nota, setNota] = useState<Nota | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const relogio = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const api = useMemo(() => new Api(cfg), [cfg]);
  const avisar = (n: Nota) => {
    setNota(n);
    clearTimeout(timer.current);
    if (n.tipo !== "info") timer.current = setTimeout(() => setNota(null), n.tipo === "ok" ? TEMPO_CHIP_MS : 10000);
  };
  useEffect(() => () => clearTimeout(timer.current), []);
  useEffect(() => {
    const fora = () =>
      avisar({ tipo: "erro", resumo: "Solte o arquivo dentro da área da sessão (cabeçalho ou terminal) para anexar: aqui ele não foi anexado.", itens: [] });
    window.addEventListener(EVENTO_FORA, fora);
    return () => window.removeEventListener(EVENTO_FORA, fora);
  }, []);

  const parar = () => {
    clearTimeout(relogio.current);
    entradas.current = 0;
    setArrastando(false);
  };
  // O contador de dragenter/dragleave desbalanceia (Esc no meio, soltar fora da janela, filhos que somem): sem dragover
  // por 1 s o arraste acabou, então o destaque não pode ficar preso.
  const armar = () => {
    clearTimeout(relogio.current);
    relogio.current = setTimeout(parar, 1000);
  };
  useEffect(() => () => clearTimeout(relogio.current), []);

  const aoArrastar = (e: ReactDragEvent) => {
    const dt = e.dataTransfer;
    if (ehArrasteDeLink(dt?.types, dt?.items)) {
      e.preventDefault(); // não deixa a janela navegar para a URL; o aviso sai no drop
      return;
    }
    if (!ehArrasteDeArquivo(dt?.types, dt?.items)) return; // texto da página: comportamento normal
    e.preventDefault(); // sem isso o drop não dispara e a janela tentaria abrir o arquivo
    if (e.type === "dragenter") {
      entradas.current++;
      setArrastando(true);
    } else if (e.type === "dragleave") {
      entradas.current = Math.max(0, entradas.current - 1);
      if (entradas.current === 0) parar();
    } else if (dt) dt.dropEffect = "copy";
    if (e.type !== "dragleave") armar();
  };

  const aoSoltar = async (e: ReactDragEvent) => {
    const dt = e.dataTransfer;
    if (ehArrasteDeLink(dt?.types, dt?.items)) {
      e.preventDefault();
      parar();
      avisar({
        tipo: "erro",
        resumo: "Isso é um link ou imagem de uma página, não um arquivo: nada foi anexado. Salve a imagem (ou arraste o arquivo do Finder) e solte de novo.",
        itens: [],
      });
      return;
    }
    if (!ehArrasteDeArquivo(dt?.types, dt?.items)) return;
    e.preventDefault();
    parar();
    // lido antes de qualquer await (o DataTransfer esvazia depois do evento). Arquivo prometido pelo SO às vezes só
    // aparece em items.
    let arquivos = Array.from(dt.files ?? []);
    if (arquivos.length === 0) {
      arquivos = Array.from(dt.items ?? [])
        .filter((i) => i.kind === "file")
        .map((i) => i.getAsFile())
        .filter((f): f is File => !!f);
    }
    const term = termRef.current;
    if (!term) {
      avisar({ tipo: "erro", resumo: SEM_ABA, itens: [] });
      return;
    }
    if (arquivos.length === 0) {
      avisar({ tipo: "erro", resumo: "O sistema não entregou nenhum arquivo nesse arraste. Tente de novo ou salve o arquivo antes de arrastar.", itens: [] });
      return;
    }
    avisar({ tipo: "info", resumo: `Anexando ${arquivos.length} arquivo${arquivos.length > 1 ? "s" : ""}…`, itens: [] });
    if (term.anexarArquivos) {
      // Aba Conversa: os arquivos viram anexos do compositor (miniatura, remover) e saem junto com a próxima mensagem.
      try {
        const r = await term.anexarArquivos(arquivos);
        avisar(r.erros.length > 0 ? { tipo: "erro", resumo: r.erros.join(" "), itens: [] } : { tipo: "info", resumo: `${r.ok} anexo${r.ok > 1 ? "s" : ""} no compositor: vão com a próxima mensagem.`, itens: [] });
        if (r.erros.length === 0) timer.current = setTimeout(() => setNota(null), TEMPO_CHIP_MS);
      } catch (err) {
        avisar({ tipo: "erro", resumo: `Não consegui anexar: ${err instanceof Error ? err.message : "erro desconhecido"}.`, itens: [] });
      }
      return;
    }
    try {
      const caminho = window.podium?.caminhoDoArquivo;
      const r = await anexar(arquivos, {
        caminho: (f) => {
          try {
            return caminho?.(f) ?? "";
          } catch {
            return ""; // o SO não soube o caminho: cai na cópia dos bytes
          }
        },
        copiar: async (f) => (await api.anexar(term.sessionId, f)).path,
      });
      if (r.anexados.length > 0 && !term.inserir(r.texto)) {
        avisar({ tipo: "erro", resumo: SEM_TERMINAL, itens: [] });
        return;
      }
      const m = mensagemAnexo(r);
      avisar({ tipo: m.tipo, resumo: m.texto, itens: r.anexados });
    } catch (err) {
      // nunca em silêncio: qualquer falha inesperada vira aviso
      avisar({ tipo: "erro", resumo: `Não consegui anexar: ${err instanceof Error ? err.message : "erro desconhecido"}.`, itens: [] });
    }
  };

  return (
    <main
      {...rest}
      data-area-anexo=""
      onDragEnter={aoArrastar}
      onDragOver={aoArrastar}
      onDragLeave={aoArrastar}
      onDrop={(e) => void aoSoltar(e)}
      className={cn("relative", className)}
    >
      {children}
      {arrastando && (
        <div
          data-testid="solte-para-anexar"
          className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center rounded-[28px] border-2 border-dashed border-primary bg-card/85 text-[14px] font-medium text-foreground"
        >
          Solte para anexar
        </div>
      )}
      {nota && <NotaAnexo nota={nota} fechar={() => setNota(null)} />}
    </main>
  );
}

/** Tempo que o chip fica na tela (ok); erros ficam mais para dar tempo de ler. */
export const TEMPO_CHIP_MS = 3000;

/** Nome curto: o fim do nome preservado (a extensão é o que identifica). */
export function nomeCurto(n: string, max = 28) {
  if (n.length <= max) return n;
  const i = n.lastIndexOf(".");
  const ext = i > 0 && n.length - i <= 6 ? n.slice(i) : "";
  return n.slice(0, max - ext.length - 1) + "…" + ext;
}

// Chip compacto no canto inferior direito do painel: não cobre a linha de entrada (que fica à esquerda) nem o texto
// do chat, some sozinho em ~3 s, e o X fecha na hora. Só o nome curto: o caminho inteiro fica no title.
function NotaAnexo({ nota, fechar }: { nota: Nota; fechar: () => void }) {
  const it = nota.itens[0];
  const texto = nota.tipo !== "ok" || !it ? nota.resumo : nomeCurto(it.nome) + (nota.itens.length > 1 ? ` +${nota.itens.length - 1}` : "");
  return (
    <div
      role={nota.tipo === "erro" ? "alert" : "status"}
      data-testid="nota-anexo"
      data-copiado={it?.copiado ? "true" : "false"}
      title={nota.itens.map((i) => i.caminho).join("\n") || undefined}
      className={cn(
        "absolute bottom-2 right-2 z-30 flex max-w-[min(60%,320px)] items-center gap-2 rounded-full border py-1 pl-1.5 pr-1 text-[12px] shadow-sm",
        nota.tipo === "erro" ? "border-aviso-borda bg-aviso text-aviso-texto" : "border-border bg-card text-foreground",
      )}
    >
      {nota.tipo === "ok" && it && <MiniaturaAnexo item={it} />}
      <span data-testid="nota-resumo" className={cn("min-w-0", nota.tipo === "erro" ? "line-clamp-3" : "truncate")}>
        {texto}
      </span>
      <button
        type="button"
        data-testid="nota-fechar"
        aria-label="Fechar aviso"
        onClick={fechar}
        className="flex h-5 w-5 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted"
      >
        ×
      </button>
    </div>
  );
}

function MiniaturaAnexo({ item }: { item: Pronto }) {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    if (!item.miniatura || typeof URL.createObjectURL !== "function") return;
    const u = URL.createObjectURL(item.miniatura);
    setUrl(u);
    return () => URL.revokeObjectURL(u);
  }, [item.miniatura]);
  if (!url) return null;
  return <img data-testid="anexo-miniatura" src={url} alt="" onError={() => setUrl(null)} className="h-5 w-5 flex-none rounded object-cover" />;
}

/** Fora da área da sessão soltar arquivo não faz nada: sem isso a janela tenta abrir o arquivo no lugar do app.
 *  Devolve a função que desfaz. */
export function bloquearArrasteForaDaArea(): () => void {
  const dentro = (e: Event) => e.target instanceof Element && !!e.target.closest("[data-area-anexo]");
  const sobre = (e: Event) => {
    const dt = (e as DragEvent).dataTransfer;
    if (!ehArrasteDeArquivo(dt?.types, dt?.items) || dentro(e)) return;
    e.preventDefault();
    if (dt) dt.dropEffect = "none";
  };
  const solta = (e: Event) => {
    const dt = (e as DragEvent).dataTransfer;
    if (!ehArrasteDeArquivo(dt?.types, dt?.items) || dentro(e)) return;
    e.preventDefault();
    window.dispatchEvent(new CustomEvent(EVENTO_FORA)); // a área da sessão mostra o aviso: nunca em silêncio
  };
  window.addEventListener("dragover", sobre);
  window.addEventListener("drop", solta);
  return () => {
    window.removeEventListener("dragover", sobre);
    window.removeEventListener("drop", solta);
  };
}
