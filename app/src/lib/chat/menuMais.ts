// Plano 26: partes puras do menu "+" do compositor (tamanho legível, tipo do arquivo para o chip, conectores com problema).
import type { ConectorSessao } from "@contrato/types";

/** 1536 → "1,5 KB"; 20 MB → "20 MB". Decimal com vírgula (pt-BR); sem casa decimal quando é inteiro. */
export function formatarTamanho(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "";
  const un = ["B", "KB", "MB", "GB"];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < un.length - 1) {
    v /= 1024;
    i++;
  }
  const arred = i === 0 ? Math.round(v) : Math.round(v * 10) / 10;
  return `${String(arred).replace(".", ",")} ${un[i]}`;
}

export type TipoArquivo = "imagem" | "pdf" | "compactado" | "planilha" | "codigo" | "texto" | "arquivo";

/** Tipo para o ícone do chip, pelo MIME e, na falta dele, pela extensão. */
export function tipoDoArquivo(nome: string, mime: string): TipoArquivo {
  const ext = /\.([A-Za-z0-9]{1,8})$/.exec(nome)?.[1]?.toLowerCase() ?? "";
  if (mime.startsWith("image/")) return "imagem";
  if (mime === "application/pdf" || ext === "pdf") return "pdf";
  if (/zip|tar|gzip|x-7z|rar/.test(mime) || ["zip", "tar", "gz", "tgz", "7z", "rar", "bz2", "xz"].includes(ext)) return "compactado";
  if (mime === "text/csv" || /spreadsheet|excel/.test(mime) || ["csv", "tsv", "xls", "xlsx", "ods"].includes(ext)) return "planilha";
  if (["js", "ts", "tsx", "jsx", "go", "py", "rb", "rs", "java", "c", "cpp", "h", "sh", "sql", "json", "yaml", "yml", "html", "css", "php", "swift", "kt"].includes(ext)) return "codigo";
  if (mime.startsWith("text/") || ["txt", "md", "log", "rtf", "doc", "docx"].includes(ext)) return "texto";
  return "arquivo";
}

/** Conectores que pedem atenção (erro ou login): é o número do item "Conectores" do menu. */
export function conectoresComProblema(itens: ConectorSessao[]): number {
  return itens.filter((c) => c.estado !== "ok").length;
}
