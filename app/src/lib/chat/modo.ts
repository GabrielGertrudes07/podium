// Sessões que estiveram em chat neste app (plano 67B): só elas ganham "Voltar ao chat" depois de "Abrir no terminal".
// O contrato não diz se uma sessão em terminal pode virar chat (a flag PODIUM_CHAT é do daemon), então a memória é local;
// se a flag estiver desligada o daemon responde 424 e a tela mostra a mensagem dele.
const CHAVE = "podium.chat.sessoes";
const NOVAS = "podium.chat.novas";

function ler(chave: string): string | null {
  try {
    return localStorage.getItem(chave);
  } catch {
    return null;
  }
}
function gravar(chave: string, valor: string) {
  try {
    localStorage.setItem(chave, valor);
  } catch {
    /* sem armazenamento: a preferência só não persiste */
  }
}

export function sessoesQueForamChat(): Set<string> {
  try {
    const v = JSON.parse(ler(CHAVE) ?? "[]") as unknown;
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);
  } catch {
    return new Set();
  }
}

export function lembrarChat(id: string) {
  const s = sessoesQueForamChat();
  s.add(id);
  gravar(CHAVE, JSON.stringify([...s].slice(-200)));
}

/** Preferência do diálogo "Nova sessão": abrir em chat. Plano 67C (Q5): o chat é o padrão; só quem desligou de propósito ("0") fica em terminal. */
export function abrirNovasEmChat(): boolean {
  return ler(NOVAS) !== "0";
}
export function definirNovasEmChat(v: boolean) {
  gravar(NOVAS, v ? "1" : "0");
}

/** Plano 175: "Voltar ao chat" vale para qualquer sessão Claude em terminal (o daemon decide); sem poder, o botão fica e explica. */
export function estadoVoltarAoChat(s: { mode?: string; agent: string; status: string }): { visivel: boolean; habilitado: boolean; motivo: string } {
  if (s.mode !== "terminal") return { visivel: false, habilitado: false, motivo: "" };
  if (s.agent !== "claude") return { visivel: true, habilitado: false, motivo: "Só o Claude tem modo chat." };
  if (s.status !== "parada" && s.status !== "encerrada") return { visivel: true, habilitado: false, motivo: "A sessão está trabalhando: espere ela parar (ou interrompa) para voltar ao chat." };
  return { visivel: true, habilitado: true, motivo: "Volta a conversar pelo chat" };
}
