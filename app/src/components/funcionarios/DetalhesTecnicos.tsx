import { useState } from "react";
import type { Funcionario } from "@contrato/types";
import { ESFORCO_ROTULO, rotuloModeloEsforco } from "@/lib/modelos";
import { encurtarCaminho, usaIA } from "./detalhe";

/** Comando, pasta, modelo, prazo e ponto de leitura: recolhidos por padrão, caminhos com ~ e botão de copiar (copia o texto completo). */
export function DetalhesTecnicos({ f, cursor }: { f: Funcionario; cursor?: string }) {
  const ia = usaIA(f);
  const linhas: { rotulo: string; valor?: string; copiar?: boolean; mono?: boolean }[] = [
    { rotulo: "Comando", valor: f.comando_coleta, copiar: true, mono: true },
    { rotulo: "Pasta de trabalho", valor: f.pasta, copiar: true, mono: true },
    { rotulo: "Lê", valor: f.tipo === "leitor" ? (f.perfil_leitura === "web" ? "a web" : (f.pastas_leitura ?? []).map(encurtarCaminho).join(", ")) : undefined },
    { rotulo: "Modelo", valor: ia ? rotuloModeloEsforco({ model: f.modelo ?? "", effort: (f.esforco ?? "") as keyof typeof ESFORCO_ROTULO }) || f.modelo : undefined },
    { rotulo: "Conta", valor: ia ? f.conta : undefined },
    { rotulo: "Prazo", valor: `${Math.round(f.prazo_s / 60)} min por execução; passou disso, é encerrada` },
    { rotulo: "Execução perdida", valor: f.politica_perdida === "recuperar_uma" ? "recupera a última que perdeu" : "pula" },
    { rotulo: "Onde parou", valor: cursor || undefined, mono: true },
    { rotulo: "Versão", valor: String(f.versao) },
  ];
  return (
    <details data-testid="detalhes-tecnicos" className="group rounded-2xl bg-superficie-2 px-3 py-2">
      <summary className="cursor-pointer select-none py-1 text-[13px] font-medium text-muted-foreground hover:text-foreground">Detalhes técnicos</summary>
      <dl className="mt-1 grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-1.5 pb-1 text-[13px]">
        {linhas
          .filter((l): l is typeof l & { valor: string } => !!l.valor)
          .map((l) => (
            <div key={l.rotulo} className="contents">
              <dt className="text-muted-foreground">{l.rotulo}</dt>
              <dd className="m-0 flex min-w-0 items-center gap-2">
                <span title={l.valor} className={l.mono ? "min-w-0 truncate rounded-md bg-superficie-3 px-1.5 py-0.5 font-mono text-[12px]" : "min-w-0 break-words"}>
                  {l.mono ? encurtarCaminho(l.valor) : l.valor}
                </span>
                {l.copiar && <Copiar texto={l.valor} rotulo={l.rotulo} />}
              </dd>
            </div>
          ))}
      </dl>
    </details>
  );
}

function Copiar({ texto, rotulo }: { texto: string; rotulo: string }) {
  const [estado, setEstado] = useState<"" | "ok" | "erro">("");
  return (
    <button
      type="button"
      aria-label={`Copiar ${rotulo.toLowerCase()}`}
      onClick={() => {
        Promise.resolve(navigator.clipboard?.writeText(texto))
          .then(() => setEstado(navigator.clipboard ? "ok" : "erro"))
          .catch(() => setEstado("erro"));
        setTimeout(() => setEstado(""), 1500);
      }}
      className="shrink-0 rounded-full px-2 py-0.5 text-[12px] text-muted-foreground hover:bg-superficie-3 hover:text-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary"
    >
      {estado === "ok" ? "Copiado" : estado === "erro" ? "Não copiou" : "Copiar"}
    </button>
  );
}
