// Plano 177: reconhece a pergunta de andamento ("iai?", "falta muito?", "acabou?") por uma lista FECHADA de padrões, sem LLM. O texto inteiro
// tem de ser a pergunta: qualquer pedido junto ("iai, mergeia o PR") não casa e segue direto para a orquestradora. Errar para o lado de
// não reconhecer é o seguro: o cartão Agora nunca bloqueia o envio.

/** Minúsculas, sem acento, sem pontuação final e com espaços colapsados. */
export function normalizarPergunta(texto: string): string {
  return texto
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[,;]+/g, " ")
    .replace(/[?!.…\s]+$/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

const SAUDACAO = "(?:iai|e ai|eai)";
const PROGRESSO = "(?:ja )?(?:acabou|acabaram|terminou|terminaram|ficou pronto|ficaram prontas?)";
const FALTA = "(?:falta (?:muito|pouco|quanto(?: tempo)?)|quanto(?: tempo)? falta)";
const COMO = "(?:como (?:esta|ta|anda|andam)(?: (?:isso|o andamento|tudo|ai|as coisas))?|qual (?:o )?(?:andamento|status|situacao)|em que pe (?:esta|ta)(?: isso)?)";
const NOVIDADE = "(?:alguma(?:s)? (?:novidade|noticia)s?|novidades?|andamento|status)";

const CORPO = `(?:${PROGRESSO}|${FALTA}|${COMO}|${NOVIDADE}|esta pronto|ta pronto)`;
// "iai", "iai falta quanto", "falta muito", "ja acabou", "como esta isso"...
const PADRAO = new RegExp(`^(?:${SAUDACAO}(?: ${CORPO})?|${CORPO})$`);

/** O texto inteiro é uma pergunta de andamento? (Frase longa nunca é: o teto evita regex em texto grande.) */
export function ehPerguntaDeAndamento(texto: string): boolean {
  if (texto.length > 60) return false;
  const t = normalizarPergunta(texto);
  return t !== "" && PADRAO.test(t);
}
