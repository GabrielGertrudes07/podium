// Daemon de mentira da tela de Configurações (testes): catálogo escrito à mão com as chaves do inventário e o estado das rotas /v1/config.
import { vi } from "vitest";
import type { ConfigCatalogo, ConfigItem, ConfigValor } from "@contrato/types";

const base = { escopos: ["instalacao"], nivel: "basico", aplica: "agora", requer: [] as string[], efeito: "Efeito de teste.", custo: "Custo de teste." };

export const ITENS: ConfigItem[] = [
  { ...base, chave: "sessoes.retomada_auto", secao: "sessoes", grupo: "Orquestração", tipo: "bool", padrao: true, rotulo: "Retomada automática", explicacao: "Retoma a sessão que o daemon derrubou." },
  {
    ...base,
    chave: "sessoes.orquestracao_auto",
    secao: "sessoes",
    grupo: "Orquestração",
    tipo: "escolha",
    padrao: "ligada",
    rotulo: "Orquestração automática",
    explicacao: "Quando uma sessão vira orquestradora sozinha.",
    opcoes: [
      { id: "ligada", rotulo: "Ligada", explicacao: "Sempre que o trabalho for grande." },
      { id: "desligada", rotulo: "Desligada", explicacao: "Só quando você pedir." },
    ],
  },
  { ...base, chave: "sessoes.teto_contexto", secao: "sessoes", grupo: "Contexto", tipo: "inteiro", padrao: 150000, min: 100000, max: 1000000, unidade: "tokens", rotulo: "Teto de contexto", explicacao: "Tamanho em que a sessão é trocada." },
  { ...base, chave: "sessoes.tolerancia_orcamento", secao: "sessoes", grupo: "Orçamento", tipo: "decimal", padrao: 1, min: 1, max: 1.5, unidade: "×", nivel: "avancado", rotulo: "Tolerância do orçamento", explicacao: "Quanto o orçamento pode passar antes de parar." },
  {
    ...base,
    chave: "sessoes.busca_ferramentas_papeis",
    secao: "sessoes",
    grupo: "Contexto",
    tipo: "lista",
    padrao: ["revisora", "integradora"],
    rotulo: "Busca de ferramentas por papel",
    explicacao: "Papéis que carregam as ferramentas sob demanda.",
    opcoes: [
      { id: "revisora", rotulo: "Revisora de PR", explicacao: "" },
      { id: "integradora", rotulo: "Integradora", explicacao: "" },
      { id: "executora", rotulo: "Executora de plano", explicacao: "" },
    ],
  },
  ...["reiniciar_ocioso", "trocar_conta", "via_rapida"].map(
    (t): ConfigItem => ({
      ...base,
      chave: `automacao.${t}`,
      secao: "automacao",
      grupo: "Ações automáticas",
      tipo: "escolha",
      padrao: "perguntar",
      rotulo: { reiniciar_ocioso: "Reiniciar sozinho", trocar_conta: "Trocar de conta", via_rapida: "Via rápida" }[t]!,
      explicacao: `Explicação de ${t}.`,
      opcoes: [
        { id: "perguntar", rotulo: "Perguntar", explicacao: "Pede sua decisão." },
        { id: "sempre", rotulo: "Sempre", explicacao: "Faz sozinho." },
        { id: "nunca", rotulo: "Nunca", explicacao: "Só avisa." },
      ],
    }),
  ),
  { ...base, chave: "notificacoes.janela_aviso_s", secao: "notificacoes", grupo: "Avisos no celular", tipo: "duracao", padrao: 90, min: 1, max: 3600, unidade: "s", rotulo: "Janela do aviso", explicacao: "Tempo para agrupar avisos." },
  { ...base, chave: "sistema.repouso_automatico", secao: "sistema", grupo: "Repouso do Mac", tipo: "bool", padrao: true, rotulo: "Manter o Mac acordado no trabalho", explicacao: "Impede o repouso enquanto há sessão trabalhando.", ambiente: "PODIUM_REPOUSO" },
  { ...base, chave: "projeto.comando_verificacao", secao: "projeto", grupo: "Comandos", tipo: "texto", padrao: "", escopos: ["projeto"], rotulo: "Comando de verificação", explicacao: "Comando que verifica o repositório." },
];

export const CATALOGO: ConfigCatalogo = {
  secoes: [
    { id: "sessoes", rotulo: "Sessões", explicacao: "Como as sessões nascem, crescem e são retomadas." },
    { id: "automacao", rotulo: "Automação", explicacao: "O que o Podium faz sem perguntar." },
    { id: "notificacoes", rotulo: "Notificações", explicacao: "Avisos." },
    { id: "sistema", rotulo: "Sistema", explicacao: "Este computador e o daemon." },
    { id: "projeto", rotulo: "Projeto", explicacao: "Ajustes de um repositório." },
  ],
  itens: ITENS,
  funcionalidades: [],
  predefinicoes: [],
};

export interface DaemonFalso {
  valores: Record<string, ConfigValor>;
  versao: number;
  patches: { versao: number; projeto?: string; valores: Record<string, unknown> }[];
  /** Próximo PATCH responde 409 com estes valores (versão já avançada por outro dispositivo). */
  conflitoCom?: { chave: string; valor: unknown };
  /** Próximo PATCH responde 400 com este texto na chave. */
  recusa?: { chave: string; erro: string };
  foraDoAr: boolean;
  desfeitos: string[];
}

const json = (corpo: unknown, status = 200) => new Response(JSON.stringify(corpo), { status, headers: { "Content-Type": "application/json" } });

/** Instala um fetch falso com as rotas de configuração e devolve o estado para o teste mexer e conferir. */
export function instalarDaemonFalso(inicial: Partial<DaemonFalso> = {}): DaemonFalso {
  const d: DaemonFalso = { valores: {}, versao: 1, patches: [], foraDoAr: false, desfeitos: [], ...inicial };
  const efetivos = () => Object.fromEntries(ITENS.map((i) => [i.chave, d.valores[i.chave] ?? { valor: i.padrao, origem: "padrao" }]));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = new URL(url);
      const m = init?.method ?? "GET";
      if (d.foraDoAr) throw new TypeError("fora do ar");
      if (u.pathname === "/v1/config/catalogo") return json(CATALOGO);
      if (u.pathname === "/v1/config" && m === "GET") return json({ versao: d.versao, valores: efetivos(), ambiente: [] });
      if (u.pathname === "/v1/config" && m === "PATCH") {
        const b = JSON.parse(String(init?.body));
        d.patches.push(b);
        if (d.recusa) {
          const { chave, erro } = d.recusa;
          d.recusa = undefined;
          return json({ error: { code: "invalid_argument", message: erro }, erros: { [chave]: erro } }, 400);
        }
        if (d.conflitoCom) {
          const { chave, valor } = d.conflitoCom;
          d.conflitoCom = undefined;
          d.versao += 1;
          d.valores[chave] = { valor, origem: "instalacao" };
          return json({ error: { code: "versao_desatualizada", message: "A configuração mudou." }, versao: d.versao, valores: { [chave]: d.valores[chave] } }, 409);
        }
        d.versao += 1;
        for (const [k, v] of Object.entries(b.valores as Record<string, unknown>)) {
          if (v === null) delete d.valores[k];
          else d.valores[k] = { valor: v, origem: "instalacao" };
        }
        return json({ versao: d.versao, valores: Object.fromEntries(Object.keys(b.valores).map((k) => [k, efetivos()[k]])), impacto: { sessoes: [], funcionalidades: [], avisos: [] }, lote: `lote-${d.versao}` });
      }
      if (u.pathname.endsWith("/desfazer")) {
        d.desfeitos.push(u.pathname);
        d.versao += 1;
        return json({ versao: d.versao, valores: efetivos(), impacto: { sessoes: [], funcionalidades: [], avisos: [] }, lote: "" });
      }
      if (u.pathname === "/v1/config/historico") return json({ lotes: [] });
      if (u.pathname === "/v1/awake/repouso") return json({ ligado: true, rodando: true, ativas: 2, erro: "" });
      if (u.pathname === "/v1/health") return json({ status: "ok", hooks_ok: true, ultimo_hook_em: null, socket_reparos: 0, versao_rodando: "v9", versao_instalada: "v9", versao_divergente: false, iniciado_em: "2026-12-03T10:00:00Z" });
      return json({ error: { code: "not_found", message: "não existe" } }, 404);
    }),
  );
  return d;
}
