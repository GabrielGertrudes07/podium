import { useMemo } from "react";
import { cronParaAgenda, INTERVALOS_HORAS, proximasExecucoes, SIGLA_DIA, textoAgenda, type AgendaAmigavel } from "@/lib/agenda";
import { cn } from "@/lib/cn";
import { cronDoForm, type ErrosForm, type FormFuncionario } from "@/lib/funcionarioForm";
import { quandoSP } from "@/lib/funcionarios";
import { Campo, CLASSE_CAMPO } from "./Campo";

interface Props {
  v: FormFuncionario;
  erros: ErrosForm;
  onChange: (p: Partial<FormFuncionario>) => void;
  /** Relógio injetável para os testes. */
  agora?: () => Date;
}

const RELOGIO = () => new Date();

const MODOS: { id: AgendaAmigavel["modo"]; rotulo: string }[] = [
  { id: "diaria", rotulo: "Todo dia" },
  { id: "uteis", rotulo: "Dias úteis (seg a sex)" },
  { id: "semana", rotulo: "Dias da semana" },
  { id: "horas", rotulo: "A cada N horas" },
  { id: "nenhuma", rotulo: "Sem agenda (só manual)" },
];

/** Agenda amigável que gera o `agenda_cron`, com a prévia das próximas execuções em São Paulo e a saída para o cron cru (modo avançado). */
export function AgendaCampo({ v, erros, onChange, agora = RELOGIO }: Props) {
  const cron = cronDoForm(v);
  const proximas = useMemo(() => (cron ? proximasExecucoes(cron, agora(), 3) : null), [cron, agora]);
  const a = v.agenda;
  const set = (agenda: AgendaAmigavel) => onChange({ agenda });
  const hora = a.modo === "diaria" || a.modo === "uteis" || a.modo === "semana" ? a.hora : "08:00";

  function trocaModo(modo: AgendaAmigavel["modo"]) {
    if (modo === "diaria" || modo === "uteis") set({ modo, hora });
    else if (modo === "semana") set({ modo, hora, dias: a.modo === "semana" ? a.dias : [1] });
    else if (modo === "horas") set({ modo, cada: 4 });
    else set({ modo: "nenhuma" });
  }
  function alternaDia(d: number) {
    if (a.modo !== "semana") return;
    set({ ...a, dias: a.dias.includes(d) ? a.dias.filter((x) => x !== d) : [...a.dias, d] });
  }
  const volta = cronParaAgenda(v.cron);

  return (
    <fieldset className="flex flex-col gap-2 rounded-xl border border-border p-3">
      <legend className="px-1 text-[12px] font-medium text-muted-foreground">Agenda (horário de São Paulo)</legend>
      {v.avancado ? (
        <Campo rotulo="Cron (minuto hora dia mês dia-da-semana)" dica="Exemplo: 30 7 * * 1-5 = dias úteis às 7h30." erro={erros.cron}>
          {(p) => <input {...p} className={cn(CLASSE_CAMPO, "font-mono")} value={v.cron} onChange={(e) => onChange({ cron: e.target.value })} spellCheck={false} autoComplete="off" />}
        </Campo>
      ) : (
        <div className="grid gap-2 sm:grid-cols-2">
          <Campo rotulo="Quando roda">
            {(p) => (
              <select {...p} className={CLASSE_CAMPO} value={a.modo} onChange={(e) => trocaModo(e.target.value as AgendaAmigavel["modo"])}>
                {MODOS.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.rotulo}
                  </option>
                ))}
              </select>
            )}
          </Campo>
          {(a.modo === "diaria" || a.modo === "uteis" || a.modo === "semana") && (
            <Campo rotulo="Horário" erro={erros.agenda && a.modo !== "semana" ? erros.agenda : undefined}>
              {(p) => <input {...p} type="time" className={CLASSE_CAMPO} value={a.hora} onChange={(e) => set({ ...a, hora: e.target.value })} />}
            </Campo>
          )}
          {a.modo === "horas" && (
            <Campo rotulo="Intervalo" dica="Roda na hora cheia: de 4 em 4 horas = 0h, 4h, 8h…">
              {(p) => (
                <select {...p} className={CLASSE_CAMPO} value={a.cada} onChange={(e) => set({ modo: "horas", cada: Number(e.target.value) })}>
                  {INTERVALOS_HORAS.map((n) => (
                    <option key={n} value={n}>
                      {n === 1 ? "A cada hora" : `A cada ${n} horas`}
                    </option>
                  ))}
                </select>
              )}
            </Campo>
          )}
          {a.modo === "semana" && (
            <div className="sm:col-span-2">
              <div role="group" aria-label="Dias da semana" className="flex flex-wrap gap-1.5">
                {SIGLA_DIA.map((s, d) => (
                  <button key={s} type="button" aria-pressed={a.dias.includes(d)} onClick={() => alternaDia(d)} className={cn("min-h-[32px] rounded-full border px-3 text-[12px] font-medium", a.dias.includes(d) ? "border-foreground/50 bg-muted text-foreground" : "border-border text-muted-foreground")}>
                    {s}
                  </button>
                ))}
              </div>
              {erros.agenda && (
                <p role="alert" className="mt-1 text-[12px] text-err">
                  {erros.agenda}
                </p>
              )}
            </div>
          )}
        </div>
      )}
      <p data-testid="agenda-previa" className="text-[12px] text-muted-foreground">
        {!cron
          ? "Sem agenda: só roda quando você usar Executar agora."
          : proximas === null
            ? "Corrija o cron para ver as próximas execuções."
            : proximas.length === 0
              ? "Nenhuma execução nos próximos anos com esse cron."
              : `${v.avancado ? "" : `${textoAgenda(a)}. `}Próximas: ${proximas.map((d) => quandoSP(d.toISOString(), agora())).join(" · ")}`}
      </p>
      <button
        type="button"
        className="self-start text-[12px] text-foreground underline-offset-2 hover:underline disabled:cursor-not-allowed disabled:opacity-50 disabled:no-underline"
        disabled={v.avancado && volta === null}
        title={v.avancado && volta === null ? "Esse cron não tem forma amigável" : undefined}
        onClick={() => (v.avancado ? onChange({ avancado: false, agenda: volta ?? a }) : onChange({ avancado: true, cron }))}
      >
        {v.avancado ? "Voltar para a agenda amigável" : "Escrever o cron à mão (avançado)"}
      </button>
    </fieldset>
  );
}
