// Anexar arquivo ao chat da sessão (plano 15): o Claude Code lê imagem/arquivo pelo CAMINHO que aparece
// no prompt, como num terminal comum. Aqui só lógica pura; DOM e Electron ficam no TerminalView/preload.
import { ApiError } from "./api";

/** Caractere de controle (inclui \n, \r, ESC): num nome de arquivo viraria comando digitado no pty. */
// eslint-disable-next-line no-control-regex
const CONTROLE = /[\u0000-\u001f\u007f-\u009f]/;

/** Escapa com barra invertida tudo que o shell leria como sintaxe (espaço, aspas, parênteses, &…), como o Terminal.app.
 *  Letras acentuadas ficam como estão. Nome com caractere de controle é recusado (null). */
export function escaparCaminho(p: string): string | null {
  if (!p || CONTROLE.test(p)) return null;
  return p.replace(/[^\w\-.,/:@%+=~¡-￿]/g, (c) => "\\" + c);
}

export interface Anexos {
  /** Caminhos escapados, cada um seguido de espaço, sem Enter. */
  texto: string;
  /** Quantos arquivos entraram em `texto`. */
  n: number;
  /** Nomes que não deu para anexar (sem caminho, ou com caractere de controle). */
  recusados: string[];
}

/** `itens` = [nome para mensagem de erro, caminho absoluto ("" quando não há)]. */
export function montarAnexos(itens: Array<[string, string]>): Anexos {
  const ok: string[] = [];
  const recusados: string[] = [];
  for (const [nome, caminho] of itens) {
    const esc = escaparCaminho(caminho);
    if (esc === null) recusados.push(nome || "(sem nome)");
    else ok.push(esc);
  }
  return { texto: ok.map((c) => c + " ").join(""), n: ok.length, recusados };
}

/** Maior anexo que o daemon aceita (plano 27); o app confere antes de ler os bytes. */
export const MAX_ANEXO = 20 * 1024 * 1024;

/** Caminho que o SO pode apagar (ou negar leitura) antes de o agente ler: miniatura flutuante do print do macOS
 *  (…/TemporaryItems/NSIRD_screencaptureui_…), /var/folders, /tmp e caches. Plano 27, hipótese H1. */
export function caminhoVolatil(p: string): boolean {
  if (!p) return false;
  return (
    /^(\/private)?\/(var\/folders|var\/tmp|tmp)(\/|$)/.test(p) || p.includes("/TemporaryItems/") || p.includes("/Caches/")
  );
}

/** Imagem ou PDF (os únicos tipos que o daemon guarda), pelo tipo MIME ou, se o SO não informa, pela extensão. */
export function ehAnexavel(nome: string, tipo: string): boolean {
  if (tipo) return tipo.startsWith("image/") || tipo === "application/pdf";
  return /\.(png|jpe?g|gif|webp|heic|bmp|tiff?|pdf)$/i.test(nome);
}

export interface Pronto {
  nome: string;
  /** Caminho (não escapado) que vai para o prompt: o do disco ou o da cópia estável. */
  caminho: string;
  /** true = os bytes foram copiados para a pasta de anexos do Podium. */
  copiado: boolean;
  /** O arquivo original quando é imagem (para a miniatura do aviso). */
  miniatura: File | null;
}
export interface Falha {
  nome: string;
  motivo: string;
}
export interface ResultadoAnexo {
  /** Caminhos escapados, cada um seguido de espaço, sem Enter. */
  texto: string;
  anexados: Pronto[];
  falhas: Falha[];
}
export interface DepAnexo {
  /** Caminho do arquivo no disco informado pelo SO ("" se não há). */
  caminho(f: File): string;
  /** Grava os bytes no daemon e devolve o caminho da cópia estável. */
  copiar(f: File): Promise<string>;
}

function motivoDaCopia(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 501 || (e.status === 404 && /rota inexistente/.test(e.message)))
      return "o daemon em execução ainda não tem a rota de anexos: peça ao dono para reiniciar o podiumd e solte de novo";
    return e.message;
  }
  return "não consegui copiar o arquivo para a pasta de anexos do Podium";
}

/** Decide, para cada arquivo solto, entre o caminho do disco e uma cópia dos bytes numa pasta estável:
 *  caminho volátil (miniatura do print, /var/folders, /tmp, caches) ou ausente (imagem de uma página) → cópia;
 *  arquivo comum do disco → caminho direto. Só imagem e PDF são copiados. */
export async function anexar(arquivos: File[], dep: DepAnexo): Promise<ResultadoAnexo> {
  const prontos: Pronto[] = [];
  const falhas: Falha[] = [];
  for (const f of arquivos) {
    const nome = f.name || "(sem nome)";
    const caminho = dep.caminho(f);
    // sem tipo e sem extensão (imagem de página, arquivo ainda sem metadados): o daemon decide pelo conteúdo
    const anexavel = ehAnexavel(f.name, f.type) || (!caminho && !f.type && !/\.\w{1,5}$/.test(f.name));
    const copiar = !caminho || (caminhoVolatil(caminho) && anexavel);
    if (!copiar) {
      prontos.push({ nome, caminho, copiado: false, miniatura: null });
      continue;
    }
    if (!anexavel) {
      falhas.push({ nome, motivo: "sem caminho no disco, só imagem e PDF podem ser anexados" });
      continue;
    }
    if (f.size > MAX_ANEXO) {
      falhas.push({ nome, motivo: "passa de 20 MB" });
      continue;
    }
    try {
      prontos.push({ nome, caminho: await dep.copiar(f), copiado: true, miniatura: f.type.startsWith("image/") ? f : null });
    } catch (e) {
      falhas.push({ nome, motivo: motivoDaCopia(e) });
    }
  }
  const anexados: Pronto[] = [];
  const texto: string[] = [];
  for (const p of prontos) {
    const esc = escaparCaminho(p.caminho);
    if (esc === null) falhas.push({ nome: p.nome, motivo: "o nome ou o caminho tem caractere inválido" });
    else {
      anexados.push(p);
      texto.push(esc + " ");
    }
  }
  return { texto: texto.join(""), anexados, falhas };
}

/** Texto como o terminal o enviaria ao colar: com bracketed paste quando o agente o liga (assim o Claude Code
 *  trata o caminho como colagem e anexa a imagem). Descarta qualquer ESC que viesse dentro do texto. */
export function paraPty(texto: string, bracketed: boolean): string {
  const limpo = texto.replace(/\u001b/g, "");
  return bracketed ? `\u001b[200~${limpo}\u001b[201~` : limpo;
}

export function mensagemAnexo(r: ResultadoAnexo): { tipo: "ok" | "erro"; texto: string } {
  const n = r.anexados.length;
  if (r.falhas.length === 0) return { tipo: "ok", texto: `${n} arquivo${n > 1 ? "s" : ""} anexado${n > 1 ? "s" : ""}` };
  const nao = "não anexei " + r.falhas.map((f) => `${f.nome}: ${f.motivo}`).join("; ");
  if (n > 0) return { tipo: "erro", texto: `${n} anexado${n > 1 ? "s" : ""}; ${nao}.` };
  return { tipo: "erro", texto: nao[0]!.toUpperCase() + nao.slice(1) + "." };
}

/** O drag carrega arquivo (e não texto ou link da página)? */
export function ehArrasteDeArquivo(tipos: ReadonlyArray<string> | undefined, itens?: ArrayLike<{ kind: string }> | null): boolean {
  if (tipos && Array.from(tipos).includes("Files")) return true;
  // alguns arrastes trazem o arquivo só em items (kind "file"), sem "Files" em types
  return !!itens && Array.from(itens).some((i) => i.kind === "file");
}

/** Link ou imagem de uma PÁGINA (sem arquivo): só a URL viaja. Não há bytes para anexar; o app avisa em vez de calar. */
export function ehArrasteDeLink(tipos: ReadonlyArray<string> | undefined, itens?: ArrayLike<{ kind: string }> | null): boolean {
  const t = tipos ? Array.from(tipos) : [];
  return t.includes("text/uri-list") && !ehArrasteDeArquivo(tipos, itens);
}

/** Colagem só com imagem (print de tela): o Claude Code lê a imagem da área de transferência com Ctrl+V.
 *  Texto junto com a imagem continua pelo paste normal. */
export function colagemSoImagem(d: { types?: ReadonlyArray<string>; items?: ArrayLike<{ kind: string; type: string }> } | null | undefined): boolean {
  if (!d) return false;
  const tipos = Array.from(d.types ?? []);
  if (tipos.some((t) => t === "text/plain" || t === "text/html" || t === "text/uri-list")) return false;
  const itens = Array.from(d.items ?? []);
  return itens.some((i) => i.kind === "file" && i.type.startsWith("image/"));
}

export const CTRL_V = "\u0016";
