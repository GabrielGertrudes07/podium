// Chave "Avisos" (plano 36): notificações do sistema com som, sem som ou desligadas; lembrada neste cliente.
export type ModoAvisos = "com-som" | "sem-som" | "desligados";
const KEY = "podium.avisos";

export function lerAvisos(): ModoAvisos {
  try {
    const v = localStorage.getItem(KEY);
    if (v === "sem-som" || v === "desligados") return v;
  } catch {
    /* sem storage */
  }
  return "com-som";
}

export function gravarAvisos(m: ModoAvisos) {
  try {
    localStorage.setItem(KEY, m);
  } catch {
    /* sem storage */
  }
}

export function proximoAviso(m: ModoAvisos): ModoAvisos {
  return m === "com-som" ? "sem-som" : m === "sem-som" ? "desligados" : "com-som";
}
