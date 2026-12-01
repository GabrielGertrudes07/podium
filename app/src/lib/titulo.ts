/** Título que a interface mostra para uma sessão nova, ainda sem título. */
export const TITULO_PADRAO = "Novo chat";

/** Sessão sem título (vazio ou só espaços). */
export function semTitulo(titulo: string | null | undefined): boolean {
  return !titulo || titulo.trim() === "";
}

/** O título da sessão, ou "Novo chat" quando está vazio. Só para exibir: nunca grave este texto como título. */
export function tituloOuPadrao(titulo: string | null | undefined): string {
  return semTitulo(titulo) ? TITULO_PADRAO : (titulo as string);
}
