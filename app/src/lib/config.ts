// Onde o cliente descobre o endereço e o token do daemon. Casca Electron: preload (`window.podium`).
// Casca web (fase 09): mesma origem do daemon e token guardado no navegador.
import type { DaemonConfig } from "./api";

export type ResultadoAbrir = { ok: true; via?: string } | { ok: false; erro: string };

export type ResultadoFoto = { ok: true; dataUrl: string } | { ok: false; erro?: string; cancelado?: boolean };

export interface PodiumBridge {
  getConfig(): Promise<DaemonConfig | null>;
  setConfig(cfg: DaemonConfig): Promise<void>;
  /** Plano 77 (só na casca Electron): reabre o Podium.app para carregar o bundle novo. */
  relaunch?(): Promise<void>;
  /** Plano 77 (só na casca Electron): `build` do version.json que está no disco; null se ilegível. */
  versaoNoDisco?(): Promise<string | null>;
  /** Caminho absoluto do arquivo arrastado (webUtils.getPathForFile); "" se o SO não informa. */
  caminhoDoArquivo?(file: File): string;
  /** Plano 38 (só na casca Electron): abre o PR no navegador padrão. */
  abrirPR?(url: string): Promise<ResultadoAbrir>;
  /** Plano 26 (só na casca Electron): abre no navegador a URL de login de um conector (só https). */
  abrirLogin?(url: string): Promise<ResultadoAbrir>;
  /** Plano 56 (só na casca Electron): abre um Ajuste do macOS ou página de instalação da lista fechada. */
  abrirAjuste?(url: string): Promise<ResultadoAbrir>;
  /** Plano 38 (só na casca Electron): abre a pasta da sessão no editor. A pasta vem do daemon, nunca da tela. */
  /** Plano 194 (só na casca Electron): ids dos editores instalados nesta máquina (PATH ou /Applications). */
  editoresInstalados?(): Promise<string[]>;
  abrirNoEditor?(sessionId: string, editor: string): Promise<ResultadoAbrir>;
  /** Plano 67d (só na casca Electron): grava a prévia (HTML já com CSP) num arquivo temporário e abre no navegador padrão. */
  abrirArtifact?(titulo: string, html: string): Promise<ResultadoAbrir>;
  /** Plano 180 (só na casca Electron): libera o iframe a carregar a prévia do app do worktree (http://127.0.0.1:porta). */
  registrarPreviaApp?(url: string): Promise<ResultadoAbrir>;
  /** Plano 241 (só na casca Electron): contagem "precisa de você" mostrada no ícone da barra de menus. */
  enviarContagem?(n: number): Promise<{ ok: boolean }>;
  /** Plano 241 (só na casca Electron): lê (sem argumento) ou define "Abrir ao iniciar o Mac". */
  abrirAoIniciar?(ligar?: boolean): Promise<{ ok: boolean; suportado: boolean; ligado: boolean }>;
  /** Plano 241 (só na casca Electron): o menu do Tray pediu a tela Sessões; devolve a função que cancela. */
  aoIrParaSessoes?(fn: () => void): () => void;
  /** Plano 86 (só na casca Electron): seletor nativo de foto (Mídia › Fotos do iCloud); devolve a imagem já lida e reduzida. */
  escolherFoto?(): Promise<ResultadoFoto>;
  /** Plano 86 (só na casca Electron): lê uma imagem pelo macOS (entende HEIC); recusa caminho relativo e arquivo que não é imagem. */
  lerFoto?(caminho: string): Promise<ResultadoFoto>;
}

declare global {
  interface Window {
    podium?: PodiumBridge;
  }
}

const KEY = "podium.config";

export async function loadConfig(): Promise<DaemonConfig | null> {
  if (window.podium) return window.podium.getConfig();
  try {
    const raw = localStorage.getItem(KEY);
    return raw ? (JSON.parse(raw) as DaemonConfig) : null;
  } catch {
    return null;
  }
}

export async function saveConfig(cfg: DaemonConfig): Promise<void> {
  if (window.podium) return window.podium.setConfig(cfg);
  localStorage.setItem(KEY, JSON.stringify(cfg));
}

/** "Esquecer este dispositivo" (cliente web): apaga o token guardado no navegador. A revogação no daemon é feita pelo dono, no Mac. */
export function esquecerConfig(): void {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* sem armazenamento: nada a apagar */
  }
}
