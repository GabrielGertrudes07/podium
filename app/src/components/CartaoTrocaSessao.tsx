import { useEffect, useState } from "react";
import type { Decision, QueueItem, RotationInfo } from "@contrato/types";
import { cn } from "@/lib/cn";
import { formatTokens } from "@/lib/format";
import { botaoAprovarTroca, pedidoDaTroca, tipoDeTroca } from "@/lib/troca";
import { Button } from "./ui";

interface Props {
  item: QueueItem;
  /** Nome da sessão cheia, para o cartão dizer de quem é o pedido. */
  sessao: string;
  /** Tokens de contexto da sessão agora (vem da sessão; "" no cartão se não souber). */
  tokens?: number;
  ocupado: boolean;
  onDecidir: (decision: Decision) => void;
  /** Lê o resumo gravado (ESTADO) só quando o dono abre a seção recolhível. */
  carregaResumo?: (sessionId: string) => Promise<RotationInfo>;
  /** Alvo de toque maior (celular). */
  grande?: boolean;
}

/**
 * A sessão chegou ao teto do contexto e compactar já não adianta: o daemon pergunta se abre uma sessão nova com o resumo
 * (continuar_sessao) ou se troca a orquestradora (trocar_orquestradora). É o MESMO item da Fila: decidir aqui ou lá fecha nos dois.
 * Aprovar não é só um "ok": a sessão nova abre e esta sai da lista, então o botão diz isso. Depois deixa tudo como está.
 */
export function CartaoTrocaSessao({ item, sessao, tokens, ocupado, onDecidir, carregaResumo, grande }: Props) {
  const tipo = tipoDeTroca(item);
  const alvo = grande ? "min-h-[44px]" : "";
  const [aberto, setAberto] = useState(false);
  const [resumo, setResumo] = useState<{ estado: "carregando" } | { estado: "ok"; info: RotationInfo } | { estado: "erro" }>({ estado: "carregando" });
  useEffect(() => {
    if (!aberto || !carregaResumo || resumo.estado === "ok") return;
    let vivo = true;
    setResumo({ estado: "carregando" });
    carregaResumo(item.session_id).then(
      (info) => vivo && setResumo({ estado: "ok", info }),
      () => vivo && setResumo({ estado: "erro" }),
    );
    return () => {
      vivo = false;
    };
  }, [aberto, carregaResumo, item.session_id]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!tipo) return null;
  const orquestradora = tipo === "trocar_orquestradora";
  return (
    <div data-testid="cartao-troca-sessao" role="group" aria-label={`Troca de sessão: ${sessao}`} className="flex flex-col gap-2">
      <p className="text-[13px]">
        O contexto de <span className="font-medium">{sessao}</span> chegou ao limite
        {tokens ? <span data-testid="troca-tokens"> ({formatTokens(tokens)} tokens)</span> : null} e compactar já não adianta.
      </p>
      <p className="text-[13px]">
        <span className="text-muted-foreground">Sugestão: </span>
        {orquestradora ? "abrir uma orquestradora nova a partir do resumo e passar para ela as executoras vivas e os esforços." : "abrir uma sessão nova com este resumo, na mesma pasta, modelo e conta."}
      </p>
      <p className="text-[12px] text-muted-foreground">
        {/* texto puro: o React escapa, nada vira HTML nem comando */}
        <span data-testid="pedido-troca" className="whitespace-pre-wrap break-words">
          {pedidoDaTroca(item)}
        </span>
      </p>
      <details data-testid="troca-resumo" onToggle={(e) => setAberto((e.currentTarget as HTMLDetailsElement).open)} className="rounded-xl border border-border px-3 py-2 text-[12.5px]">
        <summary className={cn("cursor-pointer select-none font-medium", grande && "min-h-[44px] py-2")}>Ver o resumo que a sessão nova recebe</summary>
        <div className="mt-2 flex flex-col gap-1.5 text-muted-foreground">
          {resumo.estado === "carregando" && <p>Carregando o resumo…</p>}
          {resumo.estado === "erro" && <p role="alert" className="text-err">Não consegui ler o resumo agora. Você ainda pode aprovar: ele já está gravado na pasta da sessão.</p>}
          {resumo.estado === "ok" && (
            <>
              <p>
                Arquivo de estado: <span data-testid="troca-arquivo" className="break-all font-mono">{resumo.info.handover_path}</span>
                {resumo.info.handover_exists ? ` (${formatTokens(resumo.info.handover_bytes)} bytes)` : " (ainda não gravado)"}
              </p>
              {resumo.info.resume_prompt && (
                <pre data-testid="troca-prompt" className="max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted p-2 font-sans text-[12px] text-foreground">
                  {resumo.info.resume_prompt}
                </pre>
              )}
            </>
          )}
        </div>
      </details>
      <div className={cn("flex flex-wrap items-center gap-2", grande && "grid grid-cols-2")}>
        <Button variant="primary" className={alvo} disabled={ocupado} onClick={() => onDecidir("aprovar")}>
          {botaoAprovarTroca(tipo)}
        </Button>
        <Button className={alvo} disabled={ocupado} onClick={() => onDecidir("negar")}>
          Depois
        </Button>
      </div>
      <p className="text-[11px] text-muted-foreground">
        {orquestradora
          ? "“Trocar agora” abre a nova e encerra esta; as executoras e os esforços passam para a nova. “Depois” deixa tudo como está e o daemon pergunta de novo quando o contexto subir mais 25 mil tokens."
          : "“Abrir sessão nova” abre a nova e encerra esta (você é levado para a nova). “Depois” deixa esta sessão parada como está; o daemon só pergunta de novo quando o contexto cair e voltar a encher."}
      </p>
    </div>
  );
}
