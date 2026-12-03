// Agenda amigável ↔ cron de 5 campos (plano 132). A pessoa escolhe "todo dia às 8h"; o daemon recebe `agenda_cron`. O que a tela não sabe
// desenhar volta como modo avançado (cron cru), nunca como uma frase errada. Horários sempre em America/Sao_Paulo (sem horário de verão
// desde 2019: UTC-3 fixo, o mesmo recurso do daemon quando a máquina não tem banco de zonas).

export type AgendaAmigavel =
  | { modo: "nenhuma" }
  | { modo: "diaria"; hora: string } // "08:00"
  | { modo: "uteis"; hora: string }
  | { modo: "semana"; dias: number[]; hora: string } // 0 = domingo … 6 = sábado
  | { modo: "horas"; cada: number };

/** Divisores de 24: com passo de N horas os disparos caem sempre nas mesmas horas do dia (5 h, por exemplo, deixaria um intervalo torto à meia-noite). */
export const INTERVALOS_HORAS = [1, 2, 3, 4, 6, 8, 12] as const;

export const NOME_DIA = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"] as const;
export const SIGLA_DIA = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"] as const;

const HORA_RE = /^([01]?\d|2[0-3]):([0-5]\d)$/;

function hm(hora: string): { h: number; m: number } | null {
  const r = HORA_RE.exec(hora.trim());
  return r ? { h: Number(r[1]), m: Number(r[2]) } : null;
}

/** "" quando não há agenda ou o horário é inválido (a validação do formulário avisa antes de chegar aqui). */
export function agendaParaCron(a: AgendaAmigavel): string {
  if (a.modo === "nenhuma") return "";
  if (a.modo === "horas") return a.cada <= 1 ? "0 * * * *" : `0 */${a.cada} * * *`;
  const t = hm(a.hora);
  if (!t) return "";
  if (a.modo === "diaria") return `${t.m} ${t.h} * * *`;
  if (a.modo === "uteis") return `${t.m} ${t.h} * * 1-5`;
  const dias = [...new Set(a.dias.map((d) => d % 7))].sort((x, y) => x - y);
  if (dias.length === 0) return "";
  return `${t.m} ${t.h} * * ${dias.join(",")}`;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** Cron que a tela sabe desenhar no modo amigável; `null` = modo avançado. */
export function cronParaAgenda(cron: string | undefined): AgendaAmigavel | null {
  const bruto = (cron ?? "").trim();
  if (!bruto) return { modo: "nenhuma" };
  const c = bruto.split(/\s+/);
  if (c.length !== 5) return null;
  const [min, hr, dom, mes, dow] = c as [string, string, string, string, string];
  if (dom !== "*" || mes !== "*") return null;
  if (min === "0" && dow === "*") {
    if (hr === "*") return { modo: "horas", cada: 1 };
    const p = /^\*\/(\d+)$/.exec(hr);
    if (p && (INTERVALOS_HORAS as readonly number[]).includes(Number(p[1]))) return { modo: "horas", cada: Number(p[1]) };
  }
  if (!/^\d+$/.test(min) || !/^\d+$/.test(hr) || Number(min) > 59 || Number(hr) > 23) return null;
  const hora = `${pad(Number(hr))}:${pad(Number(min))}`;
  if (dow === "*") return { modo: "diaria", hora };
  const dias = new Set<number>();
  for (const parte of dow.split(",")) {
    const r = /^([0-7])(?:-([0-7]))?$/.exec(parte);
    if (!r) return null;
    const a = Number(r[1]);
    const b = r[2] === undefined ? a : Number(r[2]);
    if (a > b) return null;
    for (let d = a; d <= b; d++) dias.add(d % 7);
  }
  const lista = [...dias].sort((x, y) => x - y);
  if (lista.join(",") === "1,2,3,4,5") return { modo: "uteis", hora };
  if (lista.length === 7) return { modo: "diaria", hora };
  return { modo: "semana", dias: lista, hora };
}

function horaFalada(hora: string): string {
  const t = hm(hora);
  if (!t) return hora;
  return t.m === 0 ? `${t.h}h` : `${t.h}h${pad(t.m)}`;
}

/** A frase que a tela mostra para a escolha amigável: "todo dia às 8h", "dias úteis às 8h", "toda segunda às 9h30", "a cada 4 horas". */
export function textoAgenda(a: AgendaAmigavel): string {
  switch (a.modo) {
    case "nenhuma":
      return "sem agenda (só roda quando você mandar)";
    case "diaria":
      return `todo dia às ${horaFalada(a.hora)}`;
    case "uteis":
      return `dias úteis às ${horaFalada(a.hora)}`;
    case "horas":
      return a.cada === 1 ? "a cada hora" : `a cada ${a.cada} horas`;
    case "semana": {
      const dias = [...a.dias].sort((x, y) => (x || 7) - (y || 7)); // semana começa na segunda
      const nomes = dias.map((d) => NOME_DIA[d]!);
      const artigo = dias.length === 1 ? (dias[0] === 0 || dias[0] === 6 ? "todo" : "toda") : "";
      if (dias.length === 1) return `${artigo} ${nomes[0]} às ${horaFalada(a.hora)}`;
      return `${nomes.slice(0, -1).join(", ")} e ${nomes[nomes.length - 1]}, às ${horaFalada(a.hora)}`;
    }
  }
}

// ---------- validação e prévia do cron (mesma regra do ParseCron do daemon) ----------

interface Agenda {
  min: Set<number>;
  hora: Set<number>;
  dom: Set<number>;
  mes: Set<number>;
  dow: Set<number>;
  domRestrito: boolean;
  dowRestrito: boolean;
}

const CAMPOS = [
  { nome: "minuto", min: 0, max: 59 },
  { nome: "hora", min: 0, max: 23 },
  { nome: "dia do mês", min: 1, max: 31 },
  { nome: "mês", min: 1, max: 12 },
  { nome: "dia da semana", min: 0, max: 7 },
] as const;

function campo(c: string, l: (typeof CAMPOS)[number]): Set<number> | string {
  if (c === "") return `campo ${l.nome} vazio`;
  const out = new Set<number>();
  for (const parte of c.split(",")) {
    const [faixa, passoS] = parte.split("/") as [string, string | undefined];
    let passo = 1;
    if (passoS !== undefined) {
      if (!/^\d+$/.test(passoS) || Number(passoS) < 1) return `passo inválido "${passoS}" no campo ${l.nome}`;
      passo = Number(passoS);
    }
    let lo: number = l.min;
    let hi: number = l.max;
    if (faixa === "*") {
      if (passoS !== undefined && l.nome === "dia da semana") hi = 6;
    } else {
      const r = /^(\d+)(?:-(\d+))?$/.exec(faixa);
      if (!r) return `valor inválido "${faixa}" no campo ${l.nome}`;
      lo = Number(r[1]);
      hi = r[2] === undefined ? (passoS !== undefined ? l.max : lo) : Number(r[2]);
      if (lo < l.min || hi > l.max || lo > hi) return `${l.nome} fora de ${l.min} a ${l.max}`;
    }
    for (let v = lo; v <= hi; v += passo) out.add(v);
  }
  return out;
}

function interpretar(cron: string): Agenda | string {
  const c = cron.trim().split(/\s+/);
  if (c.length !== 5) return "a agenda precisa de 5 campos: minuto hora dia mês dia-da-semana";
  const v: Set<number>[] = [];
  for (let i = 0; i < 5; i++) {
    const r = campo(c[i]!, CAMPOS[i]!);
    if (typeof r === "string") return r;
    v.push(r);
  }
  const dow = v[4]!;
  if (dow.has(7)) dow.add(0);
  return { min: v[0]!, hora: v[1]!, dom: v[2]!, mes: v[3]!, dow, domRestrito: c[2] !== "*", dowRestrito: c[4] !== "*" };
}

/** Mensagem em português do que está errado no cron, ou `null` se vale. Vazio vale (sem agenda). */
export function validarCron(cron: string): string | null {
  if (!cron.trim()) return null;
  const r = interpretar(cron);
  return typeof r === "string" ? r : null;
}

const OFFSET_SP_MS = -3 * 3600_000;

/**
 * As próximas `n` execuções depois de `agora` (instantes UTC), contadas no relógio de São Paulo. Dia do mês e dia da semana ambos
 * restritos casam por OU, como no daemon. `null` = cron inválido; lista vazia = nada nos próximos ~4 anos (ex.: 30 de fevereiro).
 */
export function proximasExecucoes(cron: string, agora: Date, n = 3): Date[] | null {
  const a = interpretar(cron);
  if (typeof a === "string" || !cron.trim()) return null;
  const horas = [...a.hora].sort((x, y) => x - y);
  const minutos = [...a.min].sort((x, y) => x - y);
  const local = new Date(agora.getTime() + OFFSET_SP_MS); // campos UTC deste Date = relógio de parede de São Paulo
  const out: Date[] = [];
  for (let i = 0; i < 366 * 4 && out.length < n; i++) {
    const dia = new Date(Date.UTC(local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate() + i));
    const mes = dia.getUTCMonth() + 1;
    const dom = dia.getUTCDate();
    const dow = dia.getUTCDay();
    if (!a.mes.has(mes)) continue;
    const casaDom = a.dom.has(dom);
    const casaDow = a.dow.has(dow);
    const casa = a.domRestrito && a.dowRestrito ? casaDom || casaDow : a.domRestrito ? casaDom : a.dowRestrito ? casaDow : true;
    if (!casa) continue;
    for (const h of horas) {
      for (const m of minutos) {
        const t = new Date(Date.UTC(dia.getUTCFullYear(), dia.getUTCMonth(), dom, h, m) - OFFSET_SP_MS);
        if (t.getTime() > agora.getTime()) {
          out.push(t);
          if (out.length >= n) return out;
        }
      }
    }
  }
  return out;
}
