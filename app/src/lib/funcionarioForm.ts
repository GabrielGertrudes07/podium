// Formulário de agente (plano 132): estado de tela, validação local, corpo do POST por tipo, PATCH só do que mudou e o mapa do erro
// do daemon para o campo. Sem React aqui: é tudo função pura, testada em tabela.
import type { FuncionarioTipo } from "@contrato/types";
import { agendaParaCron, cronParaAgenda, validarCron, type AgendaAmigavel } from "@/lib/agenda";
import type { EntradaComAvatar, FuncionarioComAvatar } from "@/lib/avatares";

export type PerfilLeitura = "" | "web" | "local";
export type Aviso = "sempre" | "so_alerta" | "nunca";
export type Politica = "recuperar_uma" | "pular";

export interface FormFuncionario {
  tipo: FuncionarioTipo;
  nome: string;
  avatar: string;
  cor: string;
  papel: string;
  instrucoes: string;
  comando_coleta: string;
  pasta: string;
  modelo: string;
  esforco: string;
  conta: string;
  perfil_leitura: PerfilLeitura;
  /** Uma pasta por linha. */
  pastas_leitura: string;
  agenda: AgendaAmigavel;
  /** Modo avançado: o cron escrito à mão. Quando ligado, vale em vez de `agenda`. */
  avancado: boolean;
  cron: string;
  prazo_min: string;
  teto_execucao_usd: string;
  teto_dia_usd: string;
  teto_mes_usd: string;
  aviso: Aviso;
  politica_perdida: Politica;
}

export type CampoForm = keyof FormFuncionario | "geral";
export type ErrosForm = Partial<Record<CampoForm, string>>;

export const MAX_INSTRUCOES = 8 << 10;

/** Valores iniciais de um agente novo: os mesmos padrões do daemon (aviso só em alerta, prazo de 5 min, recupera 1 execução perdida). */
export function formVazio(tipo: FuncionarioTipo = "script", extra: Partial<FormFuncionario> = {}): FormFuncionario {
  return {
    tipo, nome: "", avatar: "", cor: "", papel: "", instrucoes: "", comando_coleta: "", pasta: "", modelo: "", esforco: "", conta: "", perfil_leitura: "", pastas_leitura: "",
    agenda: { modo: "diaria", hora: "08:00" }, avancado: false, cron: "", prazo_min: "5",
    teto_execucao_usd: tipo === "script" ? "" : "0.25", teto_dia_usd: "", teto_mes_usd: "", aviso: "so_alerta", politica_perdida: "recuperar_uma", ...extra,
  };
}

const usd = (n: number | undefined) => (n && n > 0 ? String(n) : "");

/** Formulário de edição preenchido com o que o daemon tem. Cron que a tela não sabe desenhar abre direto no modo avançado. */
export function formDe(f: FuncionarioComAvatar): FormFuncionario {
  const agenda = cronParaAgenda(f.agenda_cron);
  return {
    tipo: f.tipo, nome: f.nome, avatar: f.avatar ?? "", cor: f.cor ?? "", papel: f.papel ?? "", instrucoes: f.instrucoes ?? "", comando_coleta: f.comando_coleta ?? "",
    pasta: f.pasta ?? "", modelo: f.modelo ?? "", esforco: f.esforco ?? "", conta: f.conta ?? "", perfil_leitura: (f.perfil_leitura as PerfilLeitura) ?? "",
    pastas_leitura: (f.pastas_leitura ?? []).join("\n"), agenda: agenda ?? { modo: "diaria", hora: "08:00" }, avancado: agenda === null, cron: f.agenda_cron ?? "",
    prazo_min: String(f.prazo_s / 60), teto_execucao_usd: usd(f.teto_execucao_usd), teto_dia_usd: usd(f.teto_dia_usd), teto_mes_usd: usd(f.teto_mes_usd),
    aviso: f.aviso, politica_perdida: f.politica_perdida,
  };
}

/** O cron que o formulário vai mandar: o escrito à mão (modo avançado) ou o gerado pela escolha amigável. */
export function cronDoForm(v: FormFuncionario): string {
  return v.avancado ? v.cron.trim() : agendaParaCron(v.agenda);
}

const num = (s: string): number => Number(s.trim().replace(",", "."));
const pastas = (s: string): string[] => s.split("\n").map((l) => l.trim()).filter(Boolean);
const bytes = (s: string): number => new TextEncoder().encode(s).length;

/** Campos que cada tipo usa. O resto não vai ao daemon (nem no POST, nem no PATCH). */
const USA = {
  script: ["comando_coleta", "pasta"],
  analista: ["instrucoes", "comando_coleta", "pasta", "modelo", "esforco", "conta"],
  leitor: ["instrucoes", "modelo", "esforco", "conta", "perfil_leitura", "pastas_leitura"],
} as const satisfies Record<FuncionarioTipo, readonly (keyof FormFuncionario)[]>;

export function usaCampo(tipo: FuncionarioTipo, campo: keyof FormFuncionario): boolean {
  return (USA[tipo] as readonly string[]).includes(campo);
}

/** Validação local, antes de gastar uma ida ao daemon. Mesmas regras do daemon (validarCampos), em português e no campo certo. */
export function validarForm(v: FormFuncionario): ErrosForm {
  const e: ErrosForm = {};
  const nome = v.nome.trim();
  if (!nome) e.nome = "Dê um nome ao agente.";
  else if (nome.length > 80) e.nome = "O nome pode ter até 80 caracteres.";
  if (usaCampo(v.tipo, "instrucoes") && bytes(v.instrucoes) > MAX_INSTRUCOES) e.instrucoes = "As instruções passam de 8 KB.";
  if ((v.tipo === "analista" || v.tipo === "leitor") && !v.instrucoes.trim()) e.instrucoes = "Diga o que o agente deve fazer a cada execução.";
  if (usaCampo(v.tipo, "comando_coleta") && !v.comando_coleta.trim()) e.comando_coleta = v.tipo === "script" ? "Informe o comando que o script executa." : "Informe o comando que traz os dados para o analista ler.";
  if (usaCampo(v.tipo, "pasta") && !v.pasta.trim().startsWith("/")) e.pasta = "Use o caminho completo da pasta, começando por /.";
  if (v.tipo === "analista" || v.tipo === "leitor") {
    if (!v.modelo.trim()) e.modelo = "Escolha o modelo.";
    if (!(num(v.teto_execucao_usd) > 0)) e.teto_execucao_usd = "Defina o teto de gasto por execução (maior que zero).";
  }
  if (v.tipo === "leitor") {
    if (v.perfil_leitura !== "web" && v.perfil_leitura !== "local") e.perfil_leitura = "Escolha o que o leitor pode ler: a web ou pastas do computador.";
    else if (v.perfil_leitura === "local") {
      const ps = pastas(v.pastas_leitura);
      if (ps.length < 1 || ps.length > 10) e.pastas_leitura = "Informe de 1 a 10 pastas, uma por linha.";
      else if (ps.some((p) => !p.startsWith("/"))) e.pastas_leitura = "Cada pasta precisa de caminho completo, começando por /.";
    }
  }
  if (v.avancado) {
    const c = validarCron(v.cron);
    if (c) e.cron = c;
  } else if (v.agenda.modo !== "nenhuma" && v.agenda.modo !== "horas" && !agendaParaCron(v.agenda)) {
    e.agenda = v.agenda.modo === "semana" && v.agenda.dias.length === 0 ? "Escolha pelo menos um dia da semana." : "Informe o horário no formato 08:00.";
  }
  const prazo = num(v.prazo_min);
  if (!Number.isFinite(prazo) || prazo < 1 || prazo > 1440 || !Number.isInteger(prazo)) e.prazo_min = "O prazo vai de 1 a 1440 minutos (24 h).";
  for (const k of ["teto_execucao_usd", "teto_dia_usd", "teto_mes_usd"] as const) {
    if (v[k].trim() !== "" && !(num(v[k]) >= 0)) e[k] = "Use um valor em dólares, zero ou maior.";
  }
  return e;
}

/** Corpo do POST: só os campos do tipo escolhido; opcional vazio fica de fora (o daemon aplica o padrão). */
export function corpoCriar(v: FormFuncionario): EntradaComAvatar {
  const c: EntradaComAvatar = { tipo: v.tipo, nome: v.nome.trim(), aviso: v.aviso, politica_perdida: v.politica_perdida, prazo_s: Math.round(num(v.prazo_min) * 60) };
  if (v.papel.trim()) c.papel = v.papel.trim();
  if (v.avatar) c.avatar = v.avatar;
  if (v.cor) c.cor = v.cor;
  const cron = cronDoForm(v);
  if (cron) c.agenda_cron = cron;
  if (usaCampo(v.tipo, "instrucoes")) c.instrucoes = v.instrucoes;
  if (usaCampo(v.tipo, "comando_coleta")) c.comando_coleta = v.comando_coleta.trim();
  if (usaCampo(v.tipo, "pasta")) c.pasta = v.pasta.trim();
  if (usaCampo(v.tipo, "modelo")) c.modelo = v.modelo;
  if (usaCampo(v.tipo, "esforco") && v.esforco) c.esforco = v.esforco;
  if (usaCampo(v.tipo, "conta") && v.conta) c.conta = v.conta;
  if (usaCampo(v.tipo, "perfil_leitura")) {
    c.perfil_leitura = v.perfil_leitura;
    if (v.perfil_leitura === "local") c.pastas_leitura = pastas(v.pastas_leitura);
  }
  for (const k of ["teto_execucao_usd", "teto_dia_usd", "teto_mes_usd"] as const) if (v[k].trim() !== "") c[k] = num(v[k]);
  return c;
}

const igual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Corpo do PATCH: só o que mudou em relação ao agente salvo (ausente = o daemon não mexe). `tipo` nunca vai. Vazio = nada a salvar. */
export function corpoEditar(f: FuncionarioComAvatar, v: FormFuncionario): EntradaComAvatar {
  const c: EntradaComAvatar = {};
  if (v.nome.trim() !== f.nome) c.nome = v.nome.trim();
  if (v.papel.trim() !== (f.papel ?? "")) c.papel = v.papel.trim();
  if (v.avatar !== (f.avatar ?? "")) c.avatar = v.avatar;
  if (v.cor !== (f.cor ?? "")) c.cor = v.cor;
  const cron = cronDoForm(v);
  if (cron !== (f.agenda_cron ?? "")) c.agenda_cron = cron;
  if (usaCampo(f.tipo, "instrucoes") && v.instrucoes !== (f.instrucoes ?? "")) c.instrucoes = v.instrucoes;
  if (usaCampo(f.tipo, "comando_coleta") && v.comando_coleta.trim() !== (f.comando_coleta ?? "")) c.comando_coleta = v.comando_coleta.trim();
  if (usaCampo(f.tipo, "pasta") && v.pasta.trim() !== (f.pasta ?? "")) c.pasta = v.pasta.trim();
  if (usaCampo(f.tipo, "modelo") && v.modelo !== (f.modelo ?? "")) c.modelo = v.modelo;
  if (usaCampo(f.tipo, "esforco") && v.esforco !== (f.esforco ?? "")) c.esforco = v.esforco;
  if (usaCampo(f.tipo, "conta") && v.conta !== (f.conta ?? "")) c.conta = v.conta;
  if (usaCampo(f.tipo, "perfil_leitura") && v.perfil_leitura !== (f.perfil_leitura ?? "")) c.perfil_leitura = v.perfil_leitura;
  if (usaCampo(f.tipo, "pastas_leitura")) {
    const novas = v.perfil_leitura === "local" ? pastas(v.pastas_leitura) : [];
    if (!igual(novas, f.pastas_leitura ?? [])) c.pastas_leitura = novas;
  }
  const prazo = Math.round(num(v.prazo_min) * 60);
  if (prazo !== f.prazo_s) c.prazo_s = prazo;
  const tetos = [["teto_execucao_usd", f.teto_execucao_usd], ["teto_dia_usd", f.teto_dia_usd], ["teto_mes_usd", f.teto_mes_usd]] as const;
  for (const [k, atual] of tetos) {
    const novo = v[k].trim() === "" ? 0 : num(v[k]);
    if (novo !== atual) c[k] = novo;
  }
  if (v.aviso !== f.aviso) c.aviso = v.aviso;
  if (v.politica_perdida !== f.politica_perdida) c.politica_perdida = v.politica_perdida;
  return c;
}

/** Em qual campo o erro do daemon cai. O daemon responde 422 `invalido` com a frase em português; sem pista, vira erro geral do formulário. */
const PISTAS: [RegExp, CampoForm][] = [
  [/nome/i, "nome"],
  [/instru/i, "instrucoes"],
  [/pastas?[ _]de[ _]leitura|pastas_leitura/i, "pastas_leitura"],
  [/perfil|web e local/i, "perfil_leitura"],
  [/comando de coleta/i, "comando_coleta"],
  [/pasta/i, "pasta"],
  [/modelo/i, "modelo"],
  [/teto de gasto por execu|teto.*execu/i, "teto_execucao_usd"],
  [/teto|janela/i, "teto_dia_usd"],
  [/agenda|cron|campo (minuto|hora|dia|mês)/i, "cron"],
  [/prazo/i, "prazo_min"],
  [/aviso/i, "aviso"],
  [/pol[ií]tica/i, "politica_perdida"],
  [/avatar/i, "avatar"],
  [/\bcor\b/i, "cor"],
];

export function campoDoErro(codigo: string, mensagem: string): CampoForm {
  if (codigo === "instrucoes_grandes") return "instrucoes";
  if (codigo !== "invalido") return "geral";
  return PISTAS.find(([re]) => re.test(mensagem))?.[1] ?? "geral";
}

/** Resumo de uma linha para o cartão e o detalhe. */
export const ROTULO_TIPO: Record<FuncionarioTipo, string> = { script: "Script", analista: "Analista", leitor: "Leitor" };
export const EXPLICA_TIPO: Record<FuncionarioTipo, string> = {
  script: "Roda um comando seu na agenda e guarda o que ele imprime. Não usa IA nem gasta cota.",
  analista: "Roda um comando para coletar dados e um modelo de IA lê e escreve o relatório. Gasta cota, com teto por execução.",
  leitor: "Um modelo de IA lê a web ou pastas que você liberar e entrega um resumo. Gasta cota, com teto por execução.",
};
