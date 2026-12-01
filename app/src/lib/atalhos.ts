// Plano 43: registro único dos atalhos de teclado. A tela "Atalhos de teclado" (?) e os rótulos da paleta saem daqui;
// `fonte` + `trecho` apontam o handler real e um teste confere que o trecho ainda existe lá (lista que fica velha quebra o teste).

export type GrupoAtalho = "Lista" | "Sessão" | "Fila" | "Tela inteira" | "Global";

export interface Atalho {
  id: string;
  grupo: GrupoAtalho;
  teclas: string;
  descricao: string;
  /** Arquivo (relativo a app/src) onde o handler vive e um trecho literal do código dele. */
  fonte: string;
  trecho: string;
}

export const GRUPOS: GrupoAtalho[] = ["Lista", "Sessão", "Fila", "Tela inteira", "Global"];

export const ATALHOS: Atalho[] = [
  { id: "proxima", grupo: "Lista", teclas: "Espaço", descricao: "Ir para a próxima sessão que precisa de você", fonte: "App.tsx", trecho: 'e.key !== " "' },
  { id: "tela-inteira", grupo: "Lista", teclas: "Enter", descricao: "Abrir a sessão em tela inteira (com o foco no cartão)", fonte: "components/SessionList.tsx", trecho: 'e.key === "Enter"' },
  { id: "reordenar", grupo: "Lista", teclas: "Alt + ↑ / ↓", descricao: "Mover a sessão na lista", fonte: "components/SessionList.tsx", trecho: 'e.key === "ArrowUp" || e.key === "ArrowDown"' },
  { id: "menu", grupo: "Lista", teclas: "Shift + F10", descricao: "Abrir o menu da sessão (tecla de menu também)", fonte: "components/SessionList.tsx", trecho: '"ContextMenu"' },
  { id: "abrir-pr", grupo: "Sessão", teclas: "P", descricao: "Abrir o PR da sessão no navegador", fonte: "App.tsx", trecho: 'minuscula !== "p"' },
  { id: "abrir-editor", grupo: "Sessão", teclas: "E", descricao: "Abrir a pasta da sessão no editor", fonte: "App.tsx", trecho: 'minuscula !== "e"' },
  { id: "mover-conta", grupo: "Sessão", teclas: "@", descricao: "Mover a sessão para outra conta", fonte: "App.tsx", trecho: 't === "@"' },
  { id: "nao-lida", grupo: "Sessão", teclas: "M", descricao: "Marcar a sessão como não lida (volta para a fila do Espaço)", fonte: "App.tsx", trecho: 'minuscula !== "m"' },
  { id: "fork", grupo: "Sessão", teclas: "F", descricao: "Fork: duplicar a conversa da sessão numa sessão nova (só Claude)", fonte: "App.tsx", trecho: 'e.key !== "f" && e.key !== "F"' },
  { id: "fork-worktree", grupo: "Sessão", teclas: "⇧F", descricao: "Fork em worktree: duplicar a conversa num worktree novo (só Claude)", fonte: "App.tsx", trecho: 'void forkar(selected, e.key === "F")' },
  { id: "fila-marcar", grupo: "Fila", teclas: "Espaço", descricao: "Marcar ou desmarcar o pedido", fonte: "components/QueueView.tsx", trecho: 'e.key === " "' },
  { id: "fila-aprovar", grupo: "Fila", teclas: "A", descricao: "Aprovar o pedido", fonte: "components/QueueView.tsx", trecho: 'e.key === "a"' },
  { id: "fila-negar", grupo: "Fila", teclas: "N", descricao: "Negar o pedido", fonte: "components/QueueView.tsx", trecho: 'e.key === "n"' },
  { id: "fila-navegar", grupo: "Fila", teclas: "↑ / ↓", descricao: "Passar de um pedido a outro", fonte: "components/QueueView.tsx", trecho: 'e.key === "ArrowDown"' },
  { id: "sair-tela-inteira", grupo: "Tela inteira", teclas: "Ctrl + Q", descricao: "Voltar da tela inteira para a lista", fonte: "App.tsx", trecho: 'e.key.toLowerCase() !== "q"' },
  { id: "paleta", grupo: "Global", teclas: "⌘ K / Ctrl + K", descricao: "Abrir a paleta de comandos e a busca", fonte: "App.tsx", trecho: 'e.key.toLowerCase() === "k"' },
  { id: "atalhos", grupo: "Global", teclas: "?", descricao: "Mostrar esta tela de atalhos", fonte: "App.tsx", trecho: 'e.key !== "?"' },
];

/** Teclas de um atalho (para o rótulo da paleta), a partir do registro. */
export function teclasDe(id: string): string | undefined {
  return ATALHOS.find((a) => a.id === id)?.teclas;
}
