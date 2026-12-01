import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type WheelEvent } from "react";
import { Button } from "./ui";
import { centralizar, escalaBase, exportarRecorte, limitar, zoomNoCentro, type Pos } from "@/lib/foto";

const QUADRO = 260;
const ZOOM_MAX = 4;
const PASSO_TECLA = 8;

interface Props {
  src: string;
  onAplicar: (dataUrl: string) => void;
  onCancelar: () => void;
  /** Injetável nos testes (jsdom não tem canvas). */
  exportar?: typeof exportarRecorte;
}

/** Quem usa deve dar `key={src}`: uma foto nova começa do zero (zoom 1, centralizada). */
/** Recorte circular: arraste para posicionar, zoom pelo controle, pela roda/trackpad ou por + e −; setas ajustam. */
export function RecorteFoto({ src, onAplicar, onCancelar, exportar = exportarRecorte }: Props) {
  const img = useRef<HTMLImageElement>(null);
  const [tam, setTam] = useState<{ w: number; h: number } | null>(null);
  const [zoom, setZoom] = useState(1);
  const [pos, setPos] = useState<Pos>({ x: 0, y: 0 });
  const arraste = useRef<{ px: number; py: number; x: number; y: number } | null>(null);
  const [erro, setErro] = useState("");

  const base = tam ? escalaBase(tam.w, tam.h, QUADRO) : 1;
  const escala = base * zoom;

  useEffect(() => {
    if (img.current?.complete && img.current.naturalWidth > 0) aoCarregar();
  }, []);

  function aoCarregar() {
    const el = img.current;
    if (!el) return;
    const w = el.naturalWidth || QUADRO;
    const h = el.naturalHeight || QUADRO;
    setTam({ w, h });
    setPos(centralizar(w, h, escalaBase(w, h, QUADRO), QUADRO));
  }

  function mover(p: Pos) {
    if (tam) setPos(limitar(p, tam.w, tam.h, escala, QUADRO));
  }

  function mudarZoom(z: number) {
    const novo = Math.min(ZOOM_MAX, Math.max(1, z));
    if (!tam || novo === zoom) return;
    const depois = base * novo;
    setPos(limitar(zoomNoCentro(pos, escala, depois, QUADRO), tam.w, tam.h, depois, QUADRO));
    setZoom(novo);
  }

  function aoApertar(e: PointerEvent<HTMLDivElement>) {
    e.currentTarget.setPointerCapture?.(e.pointerId);
    arraste.current = { px: e.clientX, py: e.clientY, x: pos.x, y: pos.y };
  }
  function aoMover(e: PointerEvent<HTMLDivElement>) {
    const a = arraste.current;
    if (a) mover({ x: a.x + e.clientX - a.px, y: a.y + e.clientY - a.py });
  }
  function aoSoltar() {
    arraste.current = null;
  }
  function aoRolar(e: WheelEvent<HTMLDivElement>) {
    mudarZoom(zoom * Math.exp(-e.deltaY * 0.002));
  }
  function aoTecla(e: KeyboardEvent<HTMLDivElement>) {
    const d: Record<string, [number, number]> = { ArrowLeft: [PASSO_TECLA, 0], ArrowRight: [-PASSO_TECLA, 0], ArrowUp: [0, PASSO_TECLA], ArrowDown: [0, -PASSO_TECLA] };
    if (d[e.key]) {
      e.preventDefault();
      mover({ x: pos.x + d[e.key][0], y: pos.y + d[e.key][1] });
    } else if (e.key === "+" || e.key === "=") {
      e.preventDefault();
      mudarZoom(zoom + 0.1);
    } else if (e.key === "-") {
      e.preventDefault();
      mudarZoom(zoom - 0.1);
    }
  }

  function aplicar() {
    if (!img.current || !tam) return;
    try {
      onAplicar(exportar(img.current, pos, escala, QUADRO));
    } catch (e) {
      setErro((e as Error).message);
    }
  }

  return (
    <div className="flex flex-col items-center gap-3" data-testid="recorte-foto">
      <p className="self-start text-[13px] font-medium">Ajustar foto</p>
      <div
        role="application"
        aria-label="Área de recorte: arraste para posicionar, setas movem, + e − dão zoom"
        tabIndex={0}
        onPointerDown={aoApertar}
        onPointerMove={aoMover}
        onPointerUp={aoSoltar}
        onPointerCancel={aoSoltar}
        onWheel={aoRolar}
        onKeyDown={aoTecla}
        style={{ width: QUADRO, height: QUADRO }}
        className="relative cursor-grab touch-none select-none overflow-hidden bg-muted outline-none focus-visible:ring-2 focus-visible:ring-primary active:cursor-grabbing"
      >
        <img
          ref={img}
          src={src}
          alt=""
          draggable={false}
          onLoad={aoCarregar}
          style={tam ? { width: tam.w * escala, height: tam.h * escala, transform: `translate(${pos.x}px, ${pos.y}px)` } : { opacity: 0 }}
          className="pointer-events-none absolute left-0 top-0 max-w-none origin-top-left"
        />
        {/* Máscara: escurece fora do círculo e mostra o contorno do avatar. */}
        <div aria-hidden="true" className="pointer-events-none absolute inset-0 rounded-full shadow-[0_0_0_9999px_rgb(0_0_0/0.55)] ring-2 ring-white/80" />
      </div>
      <label className="flex w-[260px] items-center gap-3 text-[12px] text-muted-foreground">
        <span aria-hidden="true">−</span>
        <input
          type="range"
          aria-label="Zoom"
          min={1}
          max={ZOOM_MAX}
          step={0.01}
          value={zoom}
          onChange={(e) => mudarZoom(Number(e.target.value))}
          className="flex-1 accent-[hsl(var(--primary))]"
        />
        <span aria-hidden="true">+</span>
      </label>
      <p className="text-center text-[11px] text-muted-foreground">Arraste a foto para posicionar. Use o controle ou o trackpad para aproximar.</p>
      {erro && <p role="alert" className="text-[12px] text-err">{erro}</p>}
      <div className="flex gap-2 self-end">
        <Button variant="ghost" className="rounded-none" onClick={onCancelar}>
          Cancelar
        </Button>
        <Button variant="primary" className="rounded-none" disabled={!tam} onClick={aplicar}>
          Usar esta foto
        </Button>
      </div>
    </div>
  );
}
