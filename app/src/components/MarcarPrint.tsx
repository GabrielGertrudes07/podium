import { useEffect, useRef, useState, type PointerEvent } from "react";
import { Button } from "./ui";
import { desenharMarcas, espessura, legendaDasMarcas, exportarMarcado, type Ferramenta, type Marca } from "@/lib/marcas";

// Plano 179: editor de marcas sobre o print. Canvas por cima da imagem, pointer events (mouse e dedo).
const FERRAMENTAS: { id: Ferramenta; rotulo: string }[] = [
  { id: "seta", rotulo: "Seta" },
  { id: "circulo", rotulo: "Círculo" },
  { id: "retangulo", rotulo: "Retângulo" },
  { id: "texto", rotulo: "Texto" },
];

interface Props {
  src: string;
  nome: string;
  onAplicar: (arquivo: File, legenda: string) => void;
  onCancelar: () => void;
  /** Injetável nos testes (jsdom não tem canvas). */
  exportar?: typeof exportarMarcado;
}

export function MarcarPrint({ src, nome, onAplicar, onCancelar, exportar = exportarMarcado }: Props) {
  const img = useRef<HTMLImageElement>(null);
  const tela = useRef<HTMLCanvasElement>(null);
  const [tam, setTam] = useState<{ w: number; h: number } | null>(null);
  const [ferr, setFerr] = useState<Ferramenta>("seta");
  const [marcas, setMarcas] = useState<Marca[]>([]);
  const [rascunho, setRascunho] = useState<Marca | null>(null);
  const [erro, setErro] = useState("");
  // Texto inline: o Electron não tem window.prompt. `ancora` = onde o dono tocou (px da imagem e px da tela).
  const [ancora, setAncora] = useState<{ x: number; y: number; left: number; top: number } | null>(null);
  const campo = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ancora) campo.current?.focus();
  }, [ancora]);

  const carregou = () => {
    const el = img.current;
    if (el && el.naturalWidth > 0) setTam({ w: el.naturalWidth, h: el.naturalHeight });
  };
  useEffect(carregou, []);

  useEffect(() => {
    const c = tela.current;
    if (!c || !tam) return;
    c.width = tam.w;
    c.height = tam.h;
    const ctx = c.getContext?.("2d");
    if (!ctx) return;
    ctx.clearRect(0, 0, tam.w, tam.h);
    desenharMarcas(ctx, rascunho ? [...marcas, rascunho] : marcas, espessura(Math.max(tam.w, tam.h)));
  }, [marcas, rascunho, tam]);

  const ponto = (e: PointerEvent<HTMLCanvasElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const w = tam?.w ?? 1;
    const h = tam?.h ?? 1;
    return { x: ((e.clientX - r.left) / (r.width || 1)) * w, y: ((e.clientY - r.top) / (r.height || 1)) * h };
  };
  const aoApertar = (e: PointerEvent<HTMLCanvasElement>) => {
    if (!tam) return;
    e.currentTarget.setPointerCapture?.(e.pointerId);
    const p = ponto(e);
    if (ferr === "texto") {
      e.preventDefault(); // não deixa o clique no canvas tirar o foco do campo que vai abrir
      const r = e.currentTarget.getBoundingClientRect();
      setAncora({ x: p.x, y: p.y, left: e.clientX - r.left, top: e.clientY - r.top });
      return;
    }
    setRascunho({ tipo: ferr, x1: p.x, y1: p.y, x2: p.x, y2: p.y });
  };
  const aoMover = (e: PointerEvent<HTMLCanvasElement>) => {
    if (!rascunho) return;
    const p = ponto(e);
    setRascunho({ ...rascunho, x2: p.x, y2: p.y });
  };
  const aoSoltar = () => {
    if (rascunho && Math.hypot(rascunho.x2 - rascunho.x1, rascunho.y2 - rascunho.y1) > 4) setMarcas((m) => [...m, rascunho]);
    setRascunho(null);
  };

  function confirmarTexto(valor: string) {
    const t = valor.trim().slice(0, 60);
    if (t && ancora) setMarcas((m) => [...m, { tipo: "texto", x1: ancora.x, y1: ancora.y, x2: ancora.x, y2: ancora.y, texto: t }]);
    setAncora(null);
  }

  async function aplicar() {
    if (!img.current) return;
    try {
      onAplicar(await exportar(img.current, marcas, nome), legendaDasMarcas(marcas));
    } catch (e) {
      setErro((e as Error).message);
    }
  }

  return (
    <div className="flex max-h-[85vh] w-[min(92vw,720px)] flex-col gap-3" data-testid="marcar-print">
      <p className="text-[13px] font-medium">Marcar o print</p>
      <div role="toolbar" aria-label="Ferramentas de marcação" className="flex flex-wrap gap-2">
        {FERRAMENTAS.map((f) => (
          <Button key={f.id} variant={ferr === f.id ? "primary" : "ghost"} aria-pressed={ferr === f.id} onClick={() => setFerr(f.id)}>
            {f.rotulo}
          </Button>
        ))}
        <Button variant="ghost" disabled={marcas.length === 0} onClick={() => setMarcas((m) => m.slice(0, -1))}>
          Desfazer
        </Button>
        <Button variant="ghost" disabled={marcas.length === 0} onClick={() => setMarcas([])}>
          Limpar tudo
        </Button>
      </div>
      <div className="relative mx-auto min-h-0 overflow-auto bg-muted">
        <img ref={img} src={src} alt="" draggable={false} onLoad={carregou} className="block max-h-[60vh] max-w-full select-none" />
        <canvas
          ref={tela}
          data-testid="marcar-canvas"
          aria-label="Área de marcação: arraste para desenhar"
          onPointerDown={aoApertar}
          onPointerMove={aoMover}
          onPointerUp={aoSoltar}
          onPointerCancel={aoSoltar}
          className="absolute inset-0 h-full w-full cursor-crosshair touch-none"
        />
        {ancora && (
          <input
            ref={campo}
            data-testid="marcar-texto"
            aria-label="Texto da marca (Enter confirma, Esc cancela)"
            maxLength={60}
            placeholder="Texto…"
            style={{ left: ancora.left, top: ancora.top }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                confirmarTexto(e.currentTarget.value);
              } else if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                setAncora(null);
              }
            }}
            onBlur={(e) => confirmarTexto(e.currentTarget.value)}
            className="absolute z-10 w-40 max-w-[90%] rounded border border-primary bg-card px-1.5 py-0.5 text-[13px] text-foreground outline-none"
          />
        )}
      </div>
      <p className="text-[11px] text-muted-foreground" data-testid="marcar-legenda">{legendaDasMarcas(marcas) || "Arraste sobre a imagem para marcar."}</p>
      {erro && <p role="alert" className="text-[12px] text-err">{erro}</p>}
      <div className="flex gap-2 self-end">
        <Button variant="ghost" onClick={onCancelar}>Cancelar</Button>
        <Button variant="primary" disabled={!tam} onClick={() => void aplicar()}>Usar com marcas</Button>
      </div>
    </div>
  );
}
