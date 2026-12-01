// Plano 86: foto de perfil lida pelo macOS (HEIC incluso). Puro e injetável (sem Electron aqui) para testar:
// quem chama passa `abrirImagem(caminho)` (nativeImage) e `tamanhoDoArquivo(caminho)`.
const path = require("node:path");

const EXTENSOES_FOTO = ["jpg", "jpeg", "png", "heic", "heif", "gif", "webp", "tif", "tiff", "bmp"];
const LADO_MAXIMO = 1600;
const BYTES_MAXIMOS = 60 * 1024 * 1024;

/**
 * Valida o caminho (absoluto, extensão de imagem, tamanho razoável) e devolve JPEG reduzido em data URL.
 * Nunca devolve o caminho nem outro conteúdo do arquivo; qualquer outra coisa que não seja imagem é recusada antes de abrir.
 * @param {{ caminho: unknown, abrirImagem: (p: string) => { isEmpty(): boolean, getSize(): {width:number,height:number}, resize(o: object): any, toJPEG(q: number): Buffer }, tamanhoDoArquivo?: (p: string) => number }} a
 */
function lerFoto({ caminho, abrirImagem, tamanhoDoArquivo }) {
  if (typeof caminho !== "string" || !path.isAbsolute(caminho)) return { ok: false, erro: "Arquivo inválido." };
  const ext = path.extname(caminho).slice(1).toLowerCase();
  if (!EXTENSOES_FOTO.includes(ext)) return { ok: false, erro: "Escolha um arquivo de imagem." };
  try {
    if (tamanhoDoArquivo && tamanhoDoArquivo(caminho) > BYTES_MAXIMOS) return { ok: false, erro: "Essa imagem é grande demais. Escolha uma com menos de 60 MB." };
    let img = abrirImagem(caminho);
    if (img.isEmpty()) return { ok: false, erro: "Não consegui abrir essa imagem. Se ela está só no iCloud, abra no app Fotos para baixar e tente de novo." };
    const { width, height } = img.getSize();
    if (Math.max(width, height) > LADO_MAXIMO) img = img.resize(width >= height ? { width: LADO_MAXIMO, quality: "good" } : { height: LADO_MAXIMO, quality: "good" });
    return { ok: true, dataUrl: "data:image/jpeg;base64," + img.toJPEG(90).toString("base64") };
  } catch {
    return { ok: false, erro: "Não consegui abrir essa imagem." };
  }
}

module.exports = { EXTENSOES_FOTO, lerFoto };
