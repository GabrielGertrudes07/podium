/** Plano 147: leva o dono até a mensagem achada na busca de conteúdo, dentro da conversa já carregada na tela. */

const norm = (t: string) => t.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/\s+/g, " ");

/** Palavras que a busca marcou (entre « e ») no trecho; sem marca, as palavras da própria busca. */
export function termosDoAchado(snippet: string, q: string): string[] {
  const marcados = [...snippet.matchAll(/«([^»]+)»/g)].map((m) => m[1]);
  const base = marcados.length ? marcados : q.split(/\s+/);
  return base.map(norm).filter((t) => t.length >= 2);
}

/**
 * Procura, nas mensagens (`msg-usuario` e `msg-assistente`) do container, a que tem todos os termos (sem acento nem caixa),
 * rola até ela e a marca por alguns segundos. Devolve false se a mensagem não está carregada (conversa antiga fora da janela do chat).
 */
export function destacarMensagem(raiz: ParentNode, termos: string[], papel?: string): boolean {
  if (termos.length === 0) return false;
  const msgs = Array.from(raiz.querySelectorAll<HTMLElement>('[data-testid="msg-usuario"], [data-testid="msg-assistente"]'));
  const quer = papel === "dono" ? "msg-usuario" : papel === "agente" ? "msg-assistente" : "";
  const alvo = msgs.find((m) => (!quer || m.dataset.testid === quer) && termos.every((t) => norm(m.textContent ?? "").includes(t)));
  if (!alvo) return false;
  alvo.scrollIntoView?.({ block: "center", behavior: "smooth" });
  alvo.setAttribute("data-achado", "true");
  alvo.style.outline = "2px solid var(--primary, #888)";
  alvo.style.outlineOffset = "4px";
  setTimeout(() => {
    alvo.removeAttribute("data-achado");
    alvo.style.outline = "";
    alvo.style.outlineOffset = "";
  }, 4000);
  return true;
}

/** Tenta de novo por alguns segundos: a conversa carrega depois que a aba abre. */
export function destacarQuandoCarregar(raiz: () => ParentNode | null, termos: string[], papel?: string, tentativas = 12, intervaloMs = 250): void {
  const vai = (n: number) => {
    const r = raiz();
    if (r && destacarMensagem(r, termos, papel)) return;
    if (n > 1) setTimeout(() => vai(n - 1), intervaloMs);
  };
  setTimeout(() => vai(tentativas), 0);
}
