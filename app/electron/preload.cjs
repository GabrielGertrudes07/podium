const { contextBridge, ipcRenderer, webUtils } = require("electron");

contextBridge.exposeInMainWorld("podium", {
  // Plano 77: reabre o Podium.app (o bundle novo só carrega num processo novo). O processo principal valida a origem.
  relaunch: () => ipcRenderer.invoke("podium:relaunch"),
  // Plano 77: versão do bundle que está no disco agora (version.json), para comparar com a do código carregado.
  versaoNoDisco: () => ipcRenderer.invoke("podium:versao-no-disco"),
  // Plano 241: contagem do Tray, "Abrir ao iniciar o Mac" e o pedido do menu do Tray para abrir Sessões.
  enviarContagem: (n) => ipcRenderer.invoke("podium:contagem", n),
  abrirAoIniciar: (ligar) => ipcRenderer.invoke("podium:abrir-ao-iniciar", ligar),
  aoIrParaSessoes: (fn) => {
    const h = () => fn();
    ipcRenderer.on("podium:ir-para-sessoes", h);
    return () => ipcRenderer.removeListener("podium:ir-para-sessoes", h);
  },
  getConfig: () => ipcRenderer.invoke("podium:get-config"),
  setConfig: (cfg) => ipcRenderer.invoke("podium:set-config", cfg),
  // Plano 38: o processo principal valida tudo de novo (só PR do github.com; a pasta vem da sessão, nunca da tela).
  abrirPR: (url) => ipcRenderer.invoke("podium:abrir-pr", url),
  abrirLogin: (url) => ipcRenderer.invoke("podium:abrir-login", url), // plano 26: login de conector (https, validado no processo principal)
  abrirAjuste: (url) => ipcRenderer.invoke("podium:abrir-ajuste", url), // plano 56: lista fechada validada no processo principal
  editoresInstalados: () => ipcRenderer.invoke("podium:editores-instalados"), // plano 194: ids detectados nesta máquina
  abrirNoEditor: (sessionId, editor) => ipcRenderer.invoke("podium:abrir-no-editor", sessionId, editor),
  // Plano 86: foto de perfil. Seletor nativo (Mídia › Fotos do iCloud) e leitura de imagem pelo macOS (HEIC).
  escolherFoto: () => ipcRenderer.invoke("podium:escolher-foto"),
  lerFoto: (caminho) => ipcRenderer.invoke("podium:ler-foto", caminho),
  abrirArtifact: (titulo, html) => ipcRenderer.invoke("podium:abrir-artifact", titulo, html), // plano 67d: o processo principal valida e grava o arquivo
  // Plano 180: registra a origem 127.0.0.1:porta da prévia do app do worktree (o processo principal valida) antes de o iframe carregá-la.
  registrarPreviaApp: (url) => ipcRenderer.invoke("podium:previa-app", url),
  // Caminho absoluto de um arquivo arrastado: vem do SO (File.path não existe mais no Electron recente).
  caminhoDoArquivo: (file) => {
    try {
      return webUtils.getPathForFile(file) || "";
    } catch {
      return "";
    }
  },
});
