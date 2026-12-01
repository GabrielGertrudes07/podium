const { contextBridge, ipcRenderer, webUtils } = require("electron");

contextBridge.exposeInMainWorld("podium", {
  // Plano 77: reabre o Podium.app (o bundle novo só carrega num processo novo). O processo principal valida a origem.
  relaunch: () => ipcRenderer.invoke("podium:relaunch"),
  // Plano 77: versão do bundle que está no disco agora (version.json), para comparar com a do código carregado.
  versaoNoDisco: () => ipcRenderer.invoke("podium:versao-no-disco"),
  getConfig: () => ipcRenderer.invoke("podium:get-config"),
  setConfig: (cfg) => ipcRenderer.invoke("podium:set-config", cfg),
  // Plano 38: o processo principal valida tudo de novo (só PR do github.com; a pasta vem da sessão, nunca da tela).
  abrirPR: (url) => ipcRenderer.invoke("podium:abrir-pr", url),
  abrirLogin: (url) => ipcRenderer.invoke("podium:abrir-login", url), // plano 26: login de conector (https, validado no processo principal)
  abrirAjuste: (url) => ipcRenderer.invoke("podium:abrir-ajuste", url), // plano 56: lista fechada validada no processo principal
  abrirNoEditor: (sessionId, editor) => ipcRenderer.invoke("podium:abrir-no-editor", sessionId, editor),
  // Plano 86: foto de perfil. Seletor nativo (Mídia › Fotos do iCloud) e leitura de imagem pelo macOS (HEIC).
  escolherFoto: () => ipcRenderer.invoke("podium:escolher-foto"),
  lerFoto: (caminho) => ipcRenderer.invoke("podium:ler-foto", caminho),
  // Plano 88 (G): ditado local. O processo principal valida o WAV e roda o whisper.cpp; o áudio não sai do Mac.
  vozEstado: () => ipcRenderer.invoke("podium:voz-estado"),
  vozMicrofone: () => ipcRenderer.invoke("podium:voz-microfone"),
  vozTranscrever: (bytes) => ipcRenderer.invoke("podium:voz-transcrever", bytes),
  abrirArtifact: (titulo, html) => ipcRenderer.invoke("podium:abrir-artifact", titulo, html), // plano 67d: o processo principal valida e grava o arquivo
  // Caminho absoluto de um arquivo arrastado: vem do SO (File.path não existe mais no Electron recente).
  caminhoDoArquivo: (file) => {
    try {
      return webUtils.getPathForFile(file) || "";
    } catch {
      return "";
    }
  },
});
