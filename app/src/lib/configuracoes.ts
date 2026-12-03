// Lógica pura da tela de Configurações (plano 217; desenho das Configurações): formatação de valores, quando vale, busca,
// agrupamento e a ordem das seções. Nada aqui fala com o daemon nem com a tela.
import type { ConfigItem, ConfigOpcao, ConfigSecao, ConfigValor } from "@contrato/types";

/** Texto de "quando vale" para cada classe de aplicação do catálogo (desenho das Configurações). */
export const QUANDO_VALE: Record<string, string> = {
  agora: "Vale na hora",
  novas_sessoes: "Vale para as sessões novas",
  proxima_parada: "Vale na próxima parada da sessão",
  proximo_inicio: "Vale na próxima vez que o Podium iniciar",
};

export function quandoVale(aplica: string): string {
  return QUANDO_VALE[aplica] ?? "Vale na hora";
}

/** Seção da tela: as do catálogo mais as que só existem neste dispositivo ou no app (Geral, Aparência, Dados). */
export interface SecaoTela extends ConfigSecao {
  /** Só aparece com um projeto escolhido no seletor de escopo. */
  soComProjeto?: boolean;
}

/** Ordem de uso (desenho das Configurações). O que o catálogo ainda não declara aparece como seção vazia só se houver item de dispositivo. */
export const ORDEM_SECOES = ["geral", "aparencia", "notificacoes", "sessoes", "automacao", "custo", "projeto", "sistema", "dados"] as const;

const SECOES_DO_APP: SecaoTela[] = [
  { id: "geral", rotulo: "Geral", explicacao: "Como o Podium abre arquivos e começa neste computador." },
  { id: "aparencia", rotulo: "Aparência", explicacao: "Cores e animações deste dispositivo. Cada aparelho pode ter as suas." },
  // Só têm ajuste deste dispositivo quando o daemon está fora do ar; o catálogo, quando chega, troca estes textos pelos dele.
  { id: "notificacoes", rotulo: "Notificações", explicacao: "Quando e como o Podium avisa que uma sessão precisa de você." },
  { id: "sistema", rotulo: "Sistema", explicacao: "Este computador, o repouso do Mac e a conexão com o daemon." },
  { id: "dados", rotulo: "Dados", explicacao: "Exporte, importe e desfaça mudanças de configuração." },
];

export function montarSecoes(doCatalogo: ConfigSecao[]): SecaoTela[] {
  const todas = new Map<string, SecaoTela>();
  for (const s of SECOES_DO_APP) todas.set(s.id, s);
  for (const s of doCatalogo) todas.set(s.id, s.id === "projeto" ? { ...s, soComProjeto: true } : s);
  const ordem = (id: string) => {
    const i = (ORDEM_SECOES as readonly string[]).indexOf(id);
    return i < 0 ? ORDEM_SECOES.length : i;
  };
  return [...todas.values()].sort((a, b) => ordem(a.id) - ordem(b.id));
}

/** Origem que a tela mostra como "Alterado por você": instalação ou projeto. Padrão, predefinição e ambiente não são alteração. */
export function foiAlterado(origem: string | undefined): boolean {
  return origem === "instalacao" || origem === "projeto";
}

const NUM = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 2 });

/** Escreve um valor do jeito que a pessoa lê ("150 mil tokens", "1,5 ×", "Ligado"). */
export function formatarValor(item: Pick<ConfigItem, "tipo" | "unidade" | "opcoes">, valor: unknown): string {
  if (valor === null || valor === undefined || valor === "") return "vazio";
  switch (item.tipo) {
    case "bool":
      return valor ? "Ligado" : "Desligado";
    case "escolha":
      return item.opcoes?.find((o) => o.id === valor)?.rotulo ?? String(valor);
    case "lista": {
      const ids = Array.isArray(valor) ? (valor as string[]) : [];
      if (ids.length === 0) return "nenhum";
      return ids.map((id) => item.opcoes?.find((o) => o.id === id)?.rotulo ?? id).join(", ");
    }
    case "inteiro":
    case "decimal":
    case "duracao": {
      const n = Number(valor);
      if (!Number.isFinite(n)) return String(valor);
      const u = item.unidade ?? "";
      if (u === "tokens" && n >= 1000) return `${NUM.format(n / 1000)} mil tokens`;
      if (u === "US$") return `US$ ${NUM.format(n)}`;
      return u ? `${NUM.format(n)} ${u}` : NUM.format(n);
    }
    default:
      return typeof valor === "string" ? valor : JSON.stringify(valor);
  }
}

/** Um item sem controle próprio nesta tela (papéis e predefinições são da seção Orquestração, plano G). */
export function temControle(item: Pick<ConfigItem, "tipo">): boolean {
  return item.tipo !== "papel" && item.tipo !== "predefinicao";
}

/** Texto digitado em campo numérico → número, ou erro em português. */
export function lerNumero(texto: string, item: Pick<ConfigItem, "tipo" | "min" | "max" | "unidade">): { ok: true; valor: number } | { ok: false; erro: string } {
  const limpo = texto.trim().replace(/\s/g, "").replace(",", ".");
  if (limpo === "") return { ok: false, erro: "Digite um número." };
  const n = Number(limpo);
  if (!Number.isFinite(n)) return { ok: false, erro: "Digite só números." };
  if (item.tipo !== "decimal" && !Number.isInteger(n)) return { ok: false, erro: "Use um número inteiro." };
  if (item.min !== undefined && n < item.min) return { ok: false, erro: `O mínimo é ${formatarValor(item, item.min)}.` };
  if (item.max !== undefined && n > item.max) return { ok: false, erro: `O máximo é ${formatarValor(item, item.max)}.` };
  return { ok: true, valor: n };
}

/** Itens que ficam visíveis: no modo simples some o avançado; um item de projeto só vale com projeto escolhido. */
export function visiveis(itens: ConfigItem[], opts: { avancado: boolean; temProjeto: boolean }): ConfigItem[] {
  return itens.filter((it) => {
    if (it.nivel === "avancado" && !opts.avancado) return false;
    if (!it.escopos.includes("instalacao") && !opts.temProjeto) return false;
    return true;
  });
}

/** Agrupa por subtítulo, mantendo a ordem em que o catálogo declarou. */
export function porGrupo<T extends { grupo: string }>(itens: T[]): { grupo: string; itens: T[] }[] {
  const out: { grupo: string; itens: T[] }[] = [];
  for (const it of itens) {
    const g = out.find((x) => x.grupo === it.grupo);
    if (g) g.itens.push(it);
    else out.push({ grupo: it.grupo, itens: [it] });
  }
  return out;
}

function semAcento(s: string): string {
  return s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
}

/** Busca por rótulo, explicação, efeito e grupo, sem acento. Acha também os avançados (quem filtra é a tela). */
export function buscar<T extends { rotulo: string; explicacao: string; efeito?: string; grupo?: string }>(itens: T[], termo: string): T[] {
  const palavras = semAcento(termo).split(/\s+/).filter(Boolean);
  if (palavras.length === 0) return itens;
  return itens.filter((it) => {
    const alvo = semAcento([it.rotulo, it.explicacao, it.efeito ?? "", it.grupo ?? ""].join(" "));
    return palavras.every((p) => alvo.includes(p));
  });
}

export function opcaoDe(item: Pick<ConfigItem, "opcoes">, id: string): ConfigOpcao | undefined {
  return item.opcoes?.find((o) => o.id === id);
}

/** Linha "Padrão: X" do rodapé de um ajuste. */
export function textoPadrao(item: ConfigItem): string {
  return `Padrão: ${formatarValor(item, item.padrao)}`;
}

export function valorEfetivo(valores: Record<string, ConfigValor> | undefined, item: ConfigItem): unknown {
  const v = valores?.[item.chave];
  return v ? v.valor : item.padrao;
}
