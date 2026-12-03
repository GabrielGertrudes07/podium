import { useState } from "react";
import type { Funcionario, FuncionarioCaderno } from "@contrato/types";
import type { Api } from "@/lib/api";
import { quandoSP } from "@/lib/funcionarios";
import { Button } from "../ui";
import { CLASSE_CAMPO } from "./Campo";

const ORIGEM = { execucao: "execução", conversa: "conversa", dono: "você" } as const;
const VISIVEIS = 3;

interface Props {
  f: Funcionario;
  /** `undefined` = carregando; `null` = não consegui carregar. */
  c: FuncionarioCaderno | null | undefined;
  api: Pick<Api, "notasFuncionario">;
  onNotasSalvas: (notas: string) => void;
  somenteLeitura?: boolean;
}

/** Caderno compacto: as notas do dono em texto (o campo só aparece ao editar) e as últimas anotações do agente. */
export function CadernoAgente({ f, c, api, onNotasSalvas, somenteLeitura }: Props) {
  const [editando, setEditando] = useState(false);
  const [rascunho, setRascunho] = useState("");
  const [salvando, setSalvando] = useState(false);
  const [msg, setMsg] = useState("");
  const [todas, setTodas] = useState(false);
  const notas = c?.notas ?? "";
  const itens = c?.itens ?? [];

  function abrir() {
    setRascunho(notas);
    setMsg("");
    setEditando(true);
  }
  async function salvar() {
    setSalvando(true);
    setMsg("");
    try {
      await api.notasFuncionario(f.id, rascunho);
      onNotasSalvas(rascunho);
      setEditando(false);
      setMsg("Notas salvas. Valem a partir da próxima execução.");
    } catch (e) {
      setMsg((e as Error).message || "Não consegui salvar as notas."); // o texto digitado fica no campo
    } finally {
      setSalvando(false);
    }
  }

  return (
    <section aria-label="Caderno" className="flex flex-col gap-2 rounded-2xl bg-superficie-2 p-3">
      <header className="flex flex-wrap items-baseline gap-x-2">
        <h3 className="m-0 font-semibold">Caderno</h3>
        <span className="text-[12px] text-muted-foreground">o que ele anota para lembrar na próxima execução</span>
      </header>
      {c === undefined && <p className="text-[12px] text-muted-foreground">Carregando…</p>}
      {c === null && <p className="text-[12px] text-muted-foreground">Não consegui carregar o caderno.</p>}

      {c && !editando && (
        <div className="flex flex-wrap items-start gap-2 text-[13px]">
          {notas ? (
            <p data-testid="notas" className="m-0 min-w-0 flex-1 whitespace-pre-wrap"><span className="text-muted-foreground">Suas notas: </span>{notas}</p>
          ) : (
            <p className="m-0 min-w-0 flex-1 text-muted-foreground">Sem notas suas. Ele lê suas notas toda vez que roda.</p>
          )}
          {!somenteLeitura && <Button variant="ghost" onClick={abrir}>{notas ? "Editar notas" : "Escrever nota"}</Button>}
        </div>
      )}
      {c && editando && (
        <div className="flex flex-col gap-1.5">
          <label className="flex flex-col gap-1 text-[12px] text-muted-foreground">
            Suas notas (ele lê a cada execução)
            <textarea className={CLASSE_CAMPO} rows={3} maxLength={2048} value={rascunho} onChange={(e) => setRascunho(e.target.value)} autoFocus />
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="primary" carregando={salvando} onClick={() => void salvar()}>Salvar notas</Button>
            <Button variant="ghost" disabled={salvando} onClick={() => setEditando(false)}>Cancelar</Button>
            <span className="text-[11px] text-muted-foreground">{new TextEncoder().encode(rascunho).length} de 2048 bytes</span>
          </div>
        </div>
      )}
      {msg && <p role="status" className="text-[12px] text-muted-foreground">{msg}</p>}

      {c && itens.length === 0 && <p className="text-[12px] text-muted-foreground">Nada anotado ainda: o agente anota aqui o que quer lembrar na próxima execução.</p>}
      {itens.length > 0 && (
        <ul aria-label="Anotações" className="flex flex-col gap-1.5">
          {(todas ? itens : itens.slice(0, VISIVEIS)).map((i) => (
            <li key={i.id} className="rounded-xl bg-superficie-1 px-2.5 py-1.5 text-[13px]">
              <span className="text-[11px] text-muted-foreground">{ORIGEM[i.origem]} · {quandoSP(i.criado_em)}</span>
              <p className="m-0 whitespace-pre-wrap">{i.texto}</p>
            </li>
          ))}
        </ul>
      )}
      {itens.length > VISIVEIS && (
        <Button variant="ghost" className="self-start" onClick={() => setTodas((t) => !t)}>{todas ? "Mostrar só as últimas" : `Ver todas (${itens.length})`}</Button>
      )}
    </section>
  );
}
