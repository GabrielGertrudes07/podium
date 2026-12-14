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

/** Rascunho do formulário "Adicionar conector" (tudo texto, como o dono digita). */
export interface RascunhoConector {
  nome: string;
  tipo: "http" | "sse" | "stdio";
  escopo: "usuario" | "local" | "projeto";
  /** URL (http/sse) ou comando com argumentos numa linha só (stdio). */
  alvo: string;
  /** Uma por linha: "Nome: valor" (headers, http/sse) ou "NOME=valor" (env, stdio). */
  credenciais: string;
}

/** O que vai no POST /connectors, ou o erro para mostrar no formulário. */
export type PedidoConector =
  | { ok: true; pedido: { nome: string; tipo: RascunhoConector["tipo"]; escopo: RascunhoConector["escopo"]; url?: string; headers?: Record<string, string>; comando?: string; args?: string[]; env?: Record<string, string>; ligar: boolean } }
  | { ok: false; erro: string };

/** Separa uma linha de comando em palavras, respeitando aspas simples e duplas ("npx -y 'meu pacote'" → 3 partes). */
export function separarComando(linha: string): string[] | null {
  const out: string[] = [];
  let atual = "";
  let aspa: string | null = null;
  let tem = false;
  for (const ch of linha) {
    if (aspa) {
      if (ch === aspa) aspa = null;
      else atual += ch;
    } else if (ch === '"' || ch === "'") {
      aspa = ch;
      tem = true;
    } else if (/\s/.test(ch)) {
      if (tem) out.push(atual);
      atual = "";
      tem = false;
    } else {
      atual += ch;
      tem = true;
    }
  }
  if (aspa) return null;
  if (tem) out.push(atual);
  return out;
}

/** Valida o rascunho e monta o pedido. O daemon valida de novo; aqui é para o dono ver o erro antes de enviar. */
export function montarPedidoConector(r: RascunhoConector): PedidoConector {
  const nome = r.nome.trim();
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(nome)) return { ok: false, erro: "Nome: use letras, números, - ou _ (sem espaço)." };
  const remoto = r.tipo !== "stdio";
  const mapa: Record<string, string> = {};
  for (const bruta of r.credenciais.split("\n")) {
    const linha = bruta.trim();
    if (!linha) continue;
    const i = linha.indexOf(remoto ? ":" : "=");
    const k = i > 0 ? linha.slice(0, i).trim() : "";
    if (!k) return { ok: false, erro: remoto ? "Cada header numa linha, no formato Nome: valor." : "Cada variável numa linha, no formato NOME=valor." };
    mapa[k] = linha.slice(i + 1).trim();
  }
  const temCred = Object.keys(mapa).length > 0;
  if (temCred && r.escopo === "projeto") return { ok: false, erro: "O escopo Projeto grava no .mcp.json (que costuma ir para o git): para credenciais, use Todas as pastas ou Só esta pasta." };
  const base = { nome, tipo: r.tipo, escopo: r.escopo, ligar: true };
  if (remoto) {
    const url = r.alvo.trim();
    if (!/^https?:\/\/[^\s/]+/.test(url)) return { ok: false, erro: "Endereço: use uma URL que comece com https://." };
    return { ok: true, pedido: { ...base, url, ...(temCred ? { headers: mapa } : {}) } };
  }
  const partes = separarComando(r.alvo.trim());
  if (!partes || partes.length === 0) return { ok: false, erro: partes ? "Informe o comando que inicia o servidor (ex.: npx -y pacote)." : "Feche as aspas do comando." };
  const [comando, ...args] = partes;
  return { ok: true, pedido: { ...base, comando, ...(args.length ? { args } : {}), ...(temCred ? { env: mapa } : {}) } };
}
