// Como cada ferramenta aparece no chat (plano 67B): verbo em português, alvo curto e o que mostrar ao expandir.
// O input chega do daemon como JSON do claude; nada aqui confia no formato (tudo opcional, tudo texto puro na tela).

type Obj = Record<string, unknown>;

function obj(v: unknown): Obj {
  return v && typeof v === "object" && !Array.isArray(v) ? (v as Obj) : {};
}
function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

export function nomeCurto(caminho: string): string {
  const p = caminho.replace(/\/+$/, "").split("/");
  return p[p.length - 1] || caminho;
}

export interface Rotulo {
  verbo: string;
  alvo: string;
  /** true = o alvo é texto corrido (não caminho ou comando), então vai na fonte normal. */
  texto?: boolean;
}

const VERBOS: Record<string, string> = {
  Read: "Leu",
  NotebookRead: "Leu",
  Glob: "Listou",
  LS: "Listou",
  Grep: "Buscou",
  Edit: "Editou",
  MultiEdit: "Editou",
  NotebookEdit: "Editou",
  Write: "Criou",
  Bash: "Rodou",
  BashOutput: "Leu a saída de",
  KillShell: "Encerrou",
  WebFetch: "Abriu",
  WebSearch: "Pesquisou",
  Task: "Subagente",
  Agent: "Subagente",
  TodoWrite: "Atualizou a lista de tarefas",
  ExitPlanMode: "Propôs um plano",
  AskUserQuestion: "Perguntou",
  Skill: "Usou a skill",
};

/** Ferramentas MCP do Podium, em português. `alvo` sai do input quando há título/nome. */
function rotuloPodium(nome: string, input: Obj): Rotulo | null {
  const m = /^mcp__podium__(.+)$/.exec(nome);
  if (!m) return null;
  const alvo = str(input.titulo) || str(input.title) || str(input.nome) || str(input.sessao) || "";
  switch (m[1]) {
    case "criar_sessao":
      return { verbo: "Criou a sessão", alvo: alvo || str(input.plano) || "", texto: true };
    case "reportar_status":
      return { verbo: "Reportou o status", alvo: str(input.etapa), texto: true };
    case "esperar":
      return { verbo: "Esperou uma sessão", alvo: str(input.sessao), texto: true };
    case "ler":
      return { verbo: "Leu a saída de uma sessão", alvo: str(input.sessao), texto: true };
    case "decidir_pedido":
      return { verbo: "Decidiu um pedido", alvo: str(input.acao), texto: true };
    case "responder_filha":
      return { verbo: "Respondeu a pergunta de uma executora", alvo: str(input.pedido), texto: true };
    case "pedir_ao_dono":
      return { verbo: "Pediu ao dono", alvo: str(input.texto), texto: true };
    case "pedir_aprovacao":
      return { verbo: "Pediu aprovação", alvo: str(input.esforco), texto: true };
    case "tornar_orquestradora":
      return { verbo: "Virou orquestradora", alvo: "", texto: true };
    default:
      return { verbo: "Usou o Podium", alvo: m[1].replace(/_/g, " "), texto: true };
  }
}

export function rotuloFerramenta(nome: string, entrada: unknown): Rotulo {
  const input = obj(entrada);
  const podium = rotuloPodium(nome, input);
  if (podium) return podium;
  const mcp = /^mcp__([^_]+(?:_[^_]+)*)__(.+)$/.exec(nome);
  if (mcp) return { verbo: `Usou ${mcp[1]}`, alvo: mcp[2].replace(/_/g, " "), texto: true };
  const verbo = VERBOS[nome] ?? `Usou ${nome}`;
  switch (nome) {
    case "Read":
    case "NotebookRead":
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit":
    case "Write":
      return { verbo, alvo: nomeCurto(str(input.file_path) || str(input.notebook_path) || str(input.path)) };
    case "Glob":
      return { verbo, alvo: str(input.pattern) };
    case "LS":
      return { verbo, alvo: nomeCurto(str(input.path)) };
    case "Grep":
      return { verbo, alvo: str(input.pattern) };
    case "Bash":
      return { verbo, alvo: str(input.command).split("\n")[0] };
    case "WebFetch":
      return { verbo, alvo: str(input.url) };
    case "WebSearch":
      return { verbo, alvo: str(input.query), texto: true };
    case "Task":
    case "Agent":
      return { verbo, alvo: str(input.description) || str(input.subagent_type), texto: true };
    case "Skill":
      return { verbo, alvo: str(input.skill) || str(input.command) };
    case "AskUserQuestion":
      return { verbo, alvo: "", texto: true };
    default:
      return { verbo, alvo: "", texto: true };
  }
}

/**
 * Plano 84 (R2-2): "Pensou · ~312 tokens" era jargão. O texto fica em palavras por faixa (sem número); os tokens vão só no hover.
 * Sem contagem: "Pensou". Até 500 tokens: "Pensou um pouco"; a partir de 4000: "Pensou bastante".
 */
export function rotuloPensou(tokens: number | undefined): string {
  if (!tokens || tokens <= 0) return "Pensou";
  if (tokens < 500) return "Pensou um pouco";
  if (tokens >= 4000) return "Pensou bastante";
  return "Pensou";
}

/**
 * Plano 84 (R2-4): a frase do cartão de permissão, para quem não sabe o que é "Bash". O nome técnico não some: vai no hover
 * do cartão. Ferramenta desconhecida cai numa frase genérica (nunca o id cru como título).
 */
export function fraseDaPermissao(nome: string | undefined): string {
  if (!nome) return "Quer usar uma ferramenta";
  switch (nome) {
    case "Bash":
    case "BashOutput":
    case "KillShell":
      return "Quer rodar um comando no seu computador";
    case "Write":
      return "Quer criar um arquivo";
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit":
      return "Quer alterar um arquivo";
    case "Read":
    case "NotebookRead":
    case "Glob":
    case "Grep":
    case "LS":
      return "Quer ler arquivos do seu computador";
    case "WebFetch":
      return "Quer abrir uma página da internet";
    case "WebSearch":
      return "Quer pesquisar na internet";
    case "Task":
    case "Agent":
      return "Quer chamar um agente auxiliar";
    case "Skill":
      return "Quer usar uma habilidade (skill)";
    default:
      return nome.startsWith("mcp__") ? "Quer usar um serviço conectado" : "Quer usar uma ferramenta";
  }
}

/** O arquivo de uma ferramenta de arquivo (caminho inteiro, para o cartão de permissão), "" nas demais. */
export function arquivoDaFerramenta(nome: string | undefined, entrada: unknown): string {
  if (!nome || !["Read", "NotebookRead", "Edit", "MultiEdit", "NotebookEdit", "Write"].includes(nome)) return "";
  const i = obj(entrada);
  return str(i.file_path) || str(i.notebook_path) || str(i.path);
}

/** Uma linha de diff: tipo + texto, sem o prefixo. */
export interface LinhaDiff {
  t: "+" | "-" | " ";
  texto: string;
}

export interface DiffArquivo {
  arquivo: string;
  linhas: LinhaDiff[];
  /** Write de arquivo novo: tudo adicionado. */
  novo?: boolean;
}

/** Edit / MultiEdit / Write → diff para mostrar ao expandir (null = a ferramenta não edita arquivo). */
export function diffDaFerramenta(nome: string, entrada: unknown, calcular: (antes: string, depois: string) => LinhaDiff[]): DiffArquivo | null {
  const input = obj(entrada);
  const arquivo = str(input.file_path) || str(input.notebook_path);
  if (nome === "Write") {
    const c = str(input.content);
    if (!c && !arquivo) return null;
    return { arquivo, novo: true, linhas: c.split("\n").map((t) => ({ t: "+" as const, texto: t })) };
  }
  if (nome === "Edit") {
    return { arquivo, linhas: calcular(str(input.old_string), str(input.new_string)) };
  }
  if (nome === "MultiEdit") {
    const ed = Array.isArray(input.edits) ? input.edits : [];
    const linhas: LinhaDiff[] = [];
    ed.forEach((e, i) => {
      const o = obj(e);
      if (i > 0) linhas.push({ t: " ", texto: "⋯" });
      linhas.push(...calcular(str(o.old_string), str(o.new_string)));
    });
    return { arquivo, linhas };
  }
  return null;
}

/** Arquivos que uma leitura toca (para a lista de "Leu N arquivos"). */
export function alvoDaLeitura(nome: string, entrada: unknown): string {
  const input = obj(entrada);
  if (nome === "Read" || nome === "NotebookRead") return str(input.file_path) || str(input.notebook_path);
  if (nome === "Grep") return `buscou ${str(input.pattern)}${str(input.path) ? ` em ${str(input.path)}` : ""}`;
  if (nome === "Glob") return `listou ${str(input.pattern)}`;
  if (nome === "LS") return str(input.path);
  return "";
}

export const SAIDA_MAX_LINHAS = 200;

export function cortarSaida(texto: string, max = SAIDA_MAX_LINHAS): { texto: string; cortou: boolean; total: number } {
  const ls = texto.split("\n");
  if (ls.length <= max) return { texto, cortou: false, total: ls.length };
  return { texto: ls.slice(0, max).join("\n"), cortou: true, total: ls.length };
}
