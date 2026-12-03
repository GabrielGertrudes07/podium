// Lógica pura do compositor do chat (plano 67B): comandos `/`, menção `@` e anexos.

/** Comandos que funcionam no modo estruturado (`claude -p`). A lista real (slash_commands − terminal_slash_commands) vem do
 *  system/init do claude e ainda não está no contrato do daemon; até lá o app oferece só os que a prova do 67 confirmou
 *  (/compact) e os que não dependem de tela do terminal. Comando fora da lista também pode ser digitado à mão. */
export const COMANDOS: { nome: string; descricao: string }[] = [
  { nome: "compact", descricao: "Compacta a conversa para liberar contexto" },
  { nome: "context", descricao: "Mostra o uso do contexto" },
  { nome: "cost", descricao: "Mostra o custo da sessão" },
  { nome: "init", descricao: "Cria o CLAUDE.md do projeto" },
  { nome: "review", descricao: "Revisa as mudanças" },
  { nome: "security-review", descricao: "Revisão de segurança das mudanças" },
];

/** `/co` → comandos que começam por "co". Só vale com a barra no começo do texto e sem espaço depois. */
export function comandosPara(texto: string): typeof COMANDOS {
  const m = /^\/([\w-]*)$/.exec(texto);
  if (!m) return [];
  const p = m[1].toLowerCase();
  return COMANDOS.filter((c) => c.nome.startsWith(p));
}

/** O trecho "@caminho" que termina na posição do cursor (null se o cursor não está numa menção). */
export function mencaoNoCursor(texto: string, cursor: number): { inicio: number; caminho: string } | null {
  const ate = texto.slice(0, cursor);
  const m = /(?:^|\s)@([^\s@]*)$/.exec(ate);
  if (!m) return null;
  return { inicio: cursor - m[1].length - 1, caminho: m[1] };
}

/** Caminho de `completePath` para a menção: absoluto/`~` fica como está; relativo parte da pasta da sessão. */
export function caminhoDaMencao(pasta: string, caminho: string): string {
  if (caminho.startsWith("/") || caminho.startsWith("~")) return caminho;
  const base = pasta.replace(/\/+$/, "");
  return `${base}/${caminho}`;
}

export const IMAGENS_INLINE = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
/** Limite do bloco de imagem no corpo da mensagem (o daemon recusa acima disso); maior vai pela cópia do /anexos (até 20 MB). */
export const MAX_IMAGEM_INLINE = 5 * 1024 * 1024;

export function lerComoBase64(arquivo: Blob): Promise<string> {
  return new Promise((ok, falha) => {
    const r = new FileReader();
    r.onerror = () => falha(r.error ?? new Error("leitura falhou"));
    r.onload = () => {
      const s = String(r.result);
      ok(s.slice(s.indexOf(",") + 1));
    };
    r.readAsDataURL(arquivo);
  });
}

/** Foto de câmera de celular passa fácil de 5 MB; acima deste tamanho ela é reduzida antes de ir como bloco de imagem. */
export const LIMITE_FOTO_CELULAR = 1_500_000;
/** Lado maior da foto reduzida (basta para o modelo ler texto e tela; uma foto de 12 MP não ajuda em nada). */
export const LADO_FOTO_CELULAR = 2000;

/**
 * Reduz a foto do celular (JPEG, qualidade 0,85, lado maior até 2000 px) para caber no bloco de imagem (limite do daemon: 5 MB),
 * já que o celular não pode copiar arquivo para o Mac (`/anexos` é só do app do Mac). GIF fica como está (perderia a animação).
 * Sem suporte do navegador (ou falha ao decodificar) devolve o arquivo original: quem chama confere o tamanho.
 */
export async function prepararFotoCelular(arquivo: File, limite = LIMITE_FOTO_CELULAR): Promise<File> {
  if (!["image/jpeg", "image/png", "image/webp"].includes(arquivo.type) || arquivo.size <= limite) return arquivo;
  if (typeof createImageBitmap !== "function" || typeof document === "undefined") return arquivo;
  try {
    const img = await createImageBitmap(arquivo);
    const escala = Math.min(1, LADO_FOTO_CELULAR / Math.max(img.width, img.height));
    const c = document.createElement("canvas");
    c.width = Math.max(1, Math.round(img.width * escala));
    c.height = Math.max(1, Math.round(img.height * escala));
    const ctx = c.getContext("2d");
    if (!ctx) return arquivo;
    if (arquivo.type !== "image/jpeg") {
      ctx.fillStyle = "#fff"; // JPEG não tem transparência: fundo branco em vez de preto
      ctx.fillRect(0, 0, c.width, c.height);
    }
    ctx.drawImage(img, 0, 0, c.width, c.height);
    img.close?.();
    const blob = await new Promise<Blob | null>((ok) => c.toBlob(ok, "image/jpeg", 0.85));
    if (!blob || blob.size >= arquivo.size) return arquivo;
    const nome = (arquivo.name || "foto").replace(/\.[^.]+$/, "") + ".jpg";
    return new File([blob], nome, { type: "image/jpeg" });
  } catch {
    return arquivo;
  }
}
