// Baixar um artifact (plano 27): o conteúdo que o daemon já validou vira um arquivo do dono. Funções puras onde dá, para testar.
import type { ConteudoArtifact } from "@/lib/api";

/** Nome seguro para o arquivo baixado: sem barras nem caracteres de controle; vazio vira "artifact". */
export function nomeDoDownload(titulo: string, tipo: ConteudoArtifact["tipo"]): string {
  // eslint-disable-next-line no-control-regex
  const limpo = titulo.replace(/[\u0000-\u001f\\/:*?"<>|]/g, "_").replace(/^\.+/, "").trim().slice(0, 120);
  const ext = { html: ".html", md: ".md", svg: ".svg", image: "" }[tipo];
  const base = limpo || "artifact";
  return ext && !base.toLowerCase().endsWith(ext) ? base + ext : base;
}

/** Blob do conteúdo: texto como veio, imagem decodificada do data URI (sem fetch: a CSP do app não deixa buscar data:). */
export function blobDoConteudo(c: ConteudoArtifact): Blob {
  if (c.tipo === "image" && c.dataUrl) {
    const m = /^data:([^;,]+);base64,(.*)$/s.exec(c.dataUrl);
    if (m) {
      const bin = atob(m[2]);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return new Blob([bytes], { type: m[1] });
    }
  }
  return new Blob([c.texto], { type: c.mime.split(";")[0] || "text/plain" });
}

/** Dispara o download pelo navegador/Electron. */
export function baixarArquivo(nome: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = nome;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
