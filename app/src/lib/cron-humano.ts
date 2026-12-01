// Agenda em português a partir de um cron de 5 campos ("0 8 * * 1-5" → "seg a sex, 8h"). O que não reconhece volta como veio:
// melhor mostrar o cron cru do que uma frase errada.
const DIAS = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];

function hora(h: number, m: number): string {
  return m === 0 ? `${h}h` : `${h}h${String(m).padStart(2, "0")}`;
}

function lista(itens: string[]): string {
  if (itens.length <= 1) return itens.join("");
  return itens.slice(0, -1).join(", ") + " e " + itens[itens.length - 1];
}

/** "1-5" / "1,3,5" / "0" / "7" → dias 0..6 ordenados, ou null. */
function dias(campo: string): number[] | null {
  const set = new Set<number>();
  for (const parte of campo.split(",")) {
    const m = /^(\d)(?:-(\d))?$/.exec(parte);
    if (!m) return null;
    const a = Number(m[1]);
    const b = m[2] === undefined ? a : Number(m[2]);
    if (a > 7 || b > 7 || a > b) return null;
    for (let d = a; d <= b; d++) set.add(d % 7);
  }
  return [...set].sort((x, y) => x - y);
}

function nomeDias(d: number[]): string {
  const ordem = d.map((x) => (x === 0 ? 7 : x)).sort((x, y) => x - y); // semana começa na segunda
  const consecutivos = ordem.length >= 3 && ordem.every((v, i) => i === 0 || v === ordem[i - 1]! + 1);
  const n = (v: number) => DIAS[v % 7]!;
  if (consecutivos) return `${n(ordem[0]!)} a ${n(ordem[ordem.length - 1]!)}`;
  return lista(ordem.map(n));
}

const INT = /^\d+$/;

export function cronHumano(cron: string | undefined): string {
  const bruto = (cron ?? "").trim();
  if (!bruto) return "sem agenda";
  const c = bruto.split(/\s+/);
  if (c.length !== 5) return bruto;
  const [min, hr, dom, mes, dow] = c as [string, string, string, string, string];
  if (mes !== "*") return bruto;

  // a cada N min / a cada hora / a cada N h
  const passoMin = /^\*\/(\d+)$/.exec(min);
  if (passoMin && hr === "*" && dom === "*" && dow === "*") return `a cada ${Number(passoMin[1])} min`;
  if (INT.test(min) && Number(min) < 60 && hr === "*" && dom === "*" && dow === "*") return Number(min) === 0 ? "a cada hora" : `a cada hora, no minuto ${Number(min)}`;
  const passoH = /^\*\/(\d+)$/.exec(hr);
  if (INT.test(min) && Number(min) < 60 && passoH && dom === "*" && dow === "*") {
    const n = Number(passoH[1]);
    if (n < 1) return bruto;
    return n === 1 ? "a cada hora" : `a cada ${n} h`;
  }

  // horários fixos (um ou vários)
  if (!INT.test(min) || Number(min) > 59) return bruto;
  const horas = hr.split(",");
  if (!horas.every((h) => INT.test(h) && Number(h) < 24)) return bruto;
  const quando = lista(horas.map((h) => hora(Number(h), Number(min))));

  if (dom === "*" && dow === "*") return `todo dia, ${quando}`;
  if (dom === "*") {
    const d = dias(dow);
    return d && d.length ? `${nomeDias(d)}, ${quando}` : bruto;
  }
  if (dow === "*" && /^\d+(,\d+)*$/.test(dom)) {
    const ds = dom.split(",").map(Number);
    if (ds.some((d) => d < 1 || d > 31)) return bruto;
    return `${ds.length === 1 ? "dia" : "dias"} ${lista(ds.map(String))} de cada mês, ${quando}`;
  }
  return bruto;
}
