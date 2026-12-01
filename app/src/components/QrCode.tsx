import { useMemo } from "react";
import qrcode from "qrcode-generator";

/** QR como SVG (um só <path>). Sempre preto sobre branco, com a zona de silêncio de 4 módulos: leitor nenhum lê QR "tematizado". */
export function QrCode({ texto, tamanho = 224, rotulo }: { texto: string; tamanho?: number; rotulo: string }) {
  const { n, d } = useMemo(() => {
    const qr = qrcode(0, "M");
    qr.addData(texto);
    qr.make();
    const n = qr.getModuleCount();
    let d = "";
    for (let r = 0; r < n; r++) {
      for (let c = 0; c < n; c++) {
        if (qr.isDark(r, c)) d += `M${c + 4} ${r + 4}h1v1h-1z`;
      }
    }
    return { n, d };
  }, [texto]);
  const lado = n + 8;
  return (
    <svg role="img" aria-label={rotulo} viewBox={`0 0 ${lado} ${lado}`} width={tamanho} height={tamanho} shapeRendering="crispEdges" className="rounded-2xl bg-white">
      <rect width={lado} height={lado} fill="#fff" />
      <path d={d} fill="#000" />
    </svg>
  );
}
