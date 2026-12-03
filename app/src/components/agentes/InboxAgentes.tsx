import { useState } from "react";
import type { FuncionarioDecisao, FuncionarioInboxItem } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { quandoSP } from "@/lib/funcionarios";
import { Button } from "../ui";
import type { InboxCarga } from "@/hooks/useInboxAgentes";

export interface InboxAgentesApi {
  decidirAprovacao(id: string, decisao: "aprovar" | "recusar"): Promise<FuncionarioDecisao>;
}

interface Props {
  itens: FuncionarioInboxItem[];
  carga: InboxCarga;
  message?: string;
  api: InboxAgentesApi;
  onReload: () => void;
  /** Celular só lê a inbox (decisão do plano 142: decide-se no Mac). */
  celular?: boolean;
  onVerExecucao?: (funcionarioId: string, execucaoId: string) => void;
}

const ROTULO = { aprovacao: "Aprovação", pausa: "Pausa", alerta: "Alerta", falha: "Falha" } as const;

/** Mensagem para a resposta do servidor a uma decisão; nunca otimista: o texto vem do que o daemon devolveu. */
function mensagemDecisao(d: FuncionarioDecisao, decisao: "aprovar" | "recusar"): string {
  if (d.repetido) return `Esse pedido já estava ${d.aprovacao.estado}.`;
  if (decisao === "aprovar") return d.execucao ? `Aprovado: a execução está ${d.execucao.estado}.` : "Aprovado: o agente foi reativado.";
  return d.execucao ? `Recusado: a execução ficou ${d.execucao.estado}.` : "Recusado.";
}

function mensagemErro(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 410 || e.code === "expirado") return "Este pedido expirou sem decisão (24 h); a execução foi cancelada.";
    if (e.status === 409 || e.code === "ja_decidido") return "Este pedido já foi decidido no sentido oposto.";
    if (e.status === 422) return `${e.message} O pedido continua na inbox.`;
    return e.message;
  }
  return (e as Error).message || "Não consegui decidir.";
}

export function InboxAgentes({ itens, carga, message, api, onReload, celular, onVerExecucao }: Props) {
  const [ocupado, setOcupado] = useState<string | null>(null);
  const [resultado, setResultado] = useState<Record<string, { ok: boolean; texto: string }>>({});
  const alvo = celular ? "min-h-[44px] min-w-[44px]" : "";

  async function decidir(it: FuncionarioInboxItem, decisao: "aprovar" | "recusar") {
    const id = it.aprovacao!.id;
    setOcupado(id);
    try {
      const d = await api.decidirAprovacao(id, decisao);
      setResultado((r) => ({ ...r, [id]: { ok: true, texto: mensagemDecisao(d, decisao) } }));
    } catch (e) {
      setResultado((r) => ({ ...r, [id]: { ok: false, texto: mensagemErro(e) } }));
    } finally {
      setOcupado(null);
      onReload(); // a lista é sempre a do servidor
    }
  }

  if (carga === "carregando") return <p className="p-4 text-sm text-muted-foreground">Carregando a inbox dos agentes…</p>;
  if (carga === "erro") return <p role="alert" className="p-4 text-sm text-destructive">{message || "Não consegui carregar a inbox dos agentes."}</p>;
  if (itens.length === 0) return <p className="p-4 text-sm text-muted-foreground">Nada esperando por você nos agentes.</p>;

  return (
    <ul aria-label="Inbox dos agentes" className="flex flex-col gap-2 p-1">
      {itens.map((it, i) => {
        const ap = it.aprovacao;
        const chave = ap?.id ?? `${it.tipo}-${it.funcionario_id}-${it.execucao_id ?? i}`;
        const res = ap ? resultado[ap.id] : undefined;
        const pendente = ap?.estado === "pendente";
        return (
          <li key={chave} data-testid={`inbox-${it.tipo}`} className="rounded-lg border border-border bg-card p-3">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-[13px] font-semibold">{ROTULO[it.tipo]} · {it.funcionario_nome}</span>
              <span className="text-xs text-muted-foreground">{quandoSP(it.quando ?? ap?.criado_em)}</span>
            </div>
            <p className="mt-1 text-sm">{it.texto}</p>
            {ap && pendente && (
              <p className="mt-1 text-xs text-muted-foreground">
                Estimativa US$ {ap.estimativa_usd.toFixed(2)} · teto US$ {ap.teto_usd.toFixed(2)} · vale até {quandoSP(ap.expira_em)}
              </p>
            )}
            {res && <p role={res.ok ? "status" : "alert"} className={res.ok ? "mt-2 text-sm" : "mt-2 text-sm text-destructive"}>{res.texto}</p>}
            <div className="mt-2 flex flex-wrap gap-2">
              {ap && pendente && !celular && (
                <>
                  <Button type="button" variant="primary" disabled={ocupado === ap.id} onClick={() => void decidir(it, "aprovar")}>Aprovar</Button>
                  <Button type="button" variant="outline" disabled={ocupado === ap.id} onClick={() => void decidir(it, "recusar")}>Recusar</Button>
                </>
              )}
              {ap && pendente && celular && <p className="text-xs text-muted-foreground">Decida no Mac.</p>}
              {it.execucao_id && onVerExecucao && (
                <Button type="button" variant="outline" className={alvo} onClick={() => onVerExecucao(it.funcionario_id, it.execucao_id!)}>Ver execução</Button>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}
