import { useEffect, useState } from "react";
import type { FuncionarioExecucao, FuncionarioPasso } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { formatUsd } from "@/lib/format";
import { horaSP } from "@/lib/funcionarios";
import type { FuncionariosApi } from "../FuncionarioDetalhe";

const ENCERRADA = "execução encerrada antes do retorno da ferramenta";

export function duracaoPasso(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`;
  const s = ms / 1000;
  return s < 60 ? `${s.toFixed(1).replace(".", ",")} s` : `${Math.floor(s / 60)} min ${Math.round(s % 60)} s`;
}

type Carga = { t: "carregando" } | { t: "ok"; passos: FuncionarioPasso[] } | { t: "sem" } | { t: "erro" };

/** Passos da execução em ordem (ferramenta, duração, custo, erro). Execução antiga ou daemon sem a rota (404) cai no resumo atual. */
export function LinhaDoTempo({ e, api }: { e: FuncionarioExecucao; api: FuncionariosApi }) {
  const [c, setC] = useState<Carga>({ t: "carregando" });
  const [n, setN] = useState(0);
  useEffect(() => {
    let vivo = true;
    setC({ t: "carregando" });
    Promise.resolve()
      .then(() => api.passosExecucaoFuncionario(e.id))
      .then((r) => vivo && setC(r.passos.length ? { t: "ok", passos: r.passos } : { t: "sem" }))
      .catch((x) => vivo && setC(x instanceof ApiError && x.status !== 404 ? { t: "erro" } : { t: "sem" }));
    return () => {
      vivo = false;
    };
  }, [api, e.id, n]);

  if (c.t === "sem") {
    return (
      <p aria-label="Passos da execução" className="text-[12px] text-muted-foreground">
        Sem passos registrados para esta execução.{e.custo_usd > 0 ? ` Custo total ${formatUsd(e.custo_usd)}.` : ""}
      </p>
    );
  }
  if (c.t === "carregando") return <p className="text-[12px] text-muted-foreground">Carregando os passos…</p>;
  if (c.t === "erro") {
    return (
      <p role="alert" className="text-[12px] text-err">
        Não consegui carregar os passos.{" "}
        <button type="button" className="underline" onClick={() => setN(n + 1)}>Tentar de novo</button>
      </p>
    );
  }
  return (
    <ol aria-label="Passos da execução" className="flex flex-col gap-1">
      {c.passos.map((p) => {
        const pendente = p.erro === ENCERRADA;
        const aviso = p.tipo === "aviso";
        const erro = !!p.erro && !pendente && !aviso;
        return (
          <li
            key={p.ordem}
            className={cn("flex flex-col gap-0.5 rounded-lg border border-border/60 px-2 py-1 text-[12px]", erro && "border-err/60", (aviso || pendente) && "border-aviso-borda")}
          >
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">{p.ordem}.</span>
              <span className="font-medium">{aviso ? "Aviso" : p.nome}</span>
              <span className="text-muted-foreground">{horaSP(p.iniciou_em)}</span>
              {!aviso && !pendente && <span className="text-muted-foreground">{duracaoPasso(p.duracao_ms)}</span>}
              {p.custo_usd > 0 && <span className="text-muted-foreground">{formatUsd(p.custo_usd)}</span>}
              {pendente && <span className="text-aviso-texto">pendente</span>}
            </div>
            {p.resumo && <span className="break-all text-muted-foreground">{p.resumo}</span>}
            {p.erro && <span role={erro ? "alert" : undefined} className={erro ? "text-err" : "text-aviso-texto"}>{aviso ? `Fallback: ${p.erro}` : pendente ? "Execução encerrada antes do retorno da ferramenta." : p.erro}</span>}
          </li>
        );
      })}
    </ol>
  );
}
