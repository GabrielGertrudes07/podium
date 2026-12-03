// Plano 151: o que o subagente (Task/Agent do Claude) fez: ferramentas, resposta final e uso. Carrega só ao expandir a linha.
// O conteúdo vem do agente: sempre texto puro. O US$ já está no custo da sessão (parte, não extra).
import { useEffect, useState } from "react";
import type { Subagente } from "@contrato/types";
import { Api, ApiError } from "@/lib/api";
import { useSessaoDoChat } from "@/components/artifacts/ArtifactsProvider";

export function usd(v: number): string {
  return v < 0.01 ? "< US$ 0,01" : `US$ ${v.toFixed(2).replace(".", ",")}`;
}

export function tokens(n: number): string {
  return n >= 1000 ? `${(n / 1000).toFixed(1).replace(".", ",")} mil` : String(n);
}

type Estado = { t: "carregando" } | { t: "ok"; s: Subagente } | { t: "sem" } | { t: "erro" };

export function SubagenteDetalhe({ toolUseId, agent }: { toolUseId: string; agent: string }) {
  const sessao = useSessaoDoChat();
  const [e, setE] = useState<Estado>({ t: "carregando" });
  useEffect(() => {
    if (agent !== "claude" || !sessao) return;
    let vivo = true;
    new Api(sessao.cfg)
      .getSubagente(sessao.sessionId, toolUseId)
      .then((s) => vivo && setE({ t: "ok", s }))
      .catch((x) => vivo && setE(x instanceof ApiError && x.status === 404 ? { t: "sem" } : { t: "erro" }));
    return () => {
      vivo = false;
    };
  }, [sessao, toolUseId, agent]);

  const nota = "px-3 py-2 text-[12px] text-muted-foreground";
  if (agent !== "claude") return <p className={nota}>O Codex não grava a transcrição do subagente, então não há detalhe para mostrar.</p>;
  if (e.t === "carregando") return <p className={nota}>Carregando o que o subagente fez…</p>;
  if (e.t === "sem") return <p className={nota}>Sem transcrição do subagente no disco (sessão antiga ou arquivo removido).</p>;
  if (e.t === "erro") return <p className={nota}>Não consegui ler o subagente agora.</p>;
  const s = e.s;
  return (
    <div data-testid="subagente-detalhe">
      <p className={nota}>
        {s.terminou ? "Terminou" : "Ainda rodando"} · {s.ferramentas.length} {s.ferramentas.length === 1 ? "ferramenta" : "ferramentas"} · {tokens(s.tokens_in + s.cache_read + s.cache_write)} entrada, {tokens(s.tokens_out)} saída
        {s.cost_usd > 0 && ` · ${usd(s.cost_usd)}`}
        {s.parte_do_custo_da_sessao && s.cost_usd > 0 && " (já incluído no custo da sessão)"}
      </p>
      {s.ferramentas.length > 0 && (
        <ol className="border-t border-border px-3 py-1.5">
          {s.ferramentas.map((f) => (
            <li key={f.ordem} className="flex gap-2 py-0.5 text-foreground/85">
              <span className="flex-none">{f.name}</span>
              <span className="min-w-0 truncate text-muted-foreground">{f.resumo}</span>
              {f.falhou && <span className="flex-none text-err">falhou</span>}
            </li>
          ))}
        </ol>
      )}
      {s.resposta && (
        <pre className="whitespace-pre-wrap break-words border-t border-border px-3 py-2">
          {s.resposta}
          {s.resposta_cortada && "\n(resposta cortada)"}
        </pre>
      )}
    </div>
  );
}
