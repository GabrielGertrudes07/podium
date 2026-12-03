import { useEffect, useRef, useState } from "react";
import type { Account, Session } from "@contrato/types";
import type { DaemonConfig } from "@/lib/api";
import { useAccounts } from "@/hooks/useAccounts";
import { contaCurta } from "@/lib/accounts";
import { destinosDeConta, modoDeMover } from "@/lib/acoesSessao";
import { cn } from "@/lib/cn";
import { setasNoGrupo } from "@/lib/radios";
import { CotaDaConta } from "./CotaDaConta";
import { Modal } from "./Modal";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  session: Session;
  /** Mostra o erro da última tentativa dentro do diálogo (a sessão não mudou). */
  erro: string;
  enviando: boolean;
  /** Executoras vivas da sessão (plano 57): seguem vivas durante a troca. */
  executoras?: number;
  onConfirmar: (conta: Account) => void;
  onCancelar: () => void;
}

const ROTULO_BOTAO = { retomar: "Retomar", "encerrar-e-retomar": "Encerrar e retomar", "interromper-e-mover": "Interromper e mover", mover: "Mover" } as const;
const ROTULO_ENVIANDO = { retomar: "Retomando…", "encerrar-e-retomar": "Encerrando e retomando…", "interromper-e-mover": "Interrompendo…", mover: "Movendo…" } as const;

/**
 * Mover para outra conta (plano 38, item C). Encerrada: retoma na conta escolhida. Viva e parada: o app encerra e retoma na outra
 * conta (a mesma conversa, pelo --resume). Trabalhando (plano 52): o daemon interrompe o turno, espera parar, troca de conta e
 * manda a mensagem de retomada; aqui só se avisa e se confirma. O uso real das contas aparece para a escolha; a conta atual e as de outro provedor
 * ficam desabilitadas, com o motivo escrito. Nenhuma é sugerida: o dono escolhe.
 */
export function MoverContaDialog({ cfg, session, erro, enviando, executoras = 0, onConfirmar, onCancelar }: Props) {
  const { items, state, message, reload } = useAccounts(cfg, true);
  const [escolhida, setEscolhida] = useState("");
  const caixa = useRef<HTMLDivElement>(null);
  const modo = modoDeMover(session, executoras);
  const destinos = destinosDeConta(session, items);
  const conta = items.find((c) => c.id === escolhida);
  const agora = new Date();
  const alvo = conta ? contaCurta(conta.id) || conta.name : "";

  useEffect(() => {
    // as contas chegaram: o foco vai para a primeira que serve, se o dono ainda não mexeu em nada
    if (state !== "ok") return;
    const c = caixa.current;
    if (!c || (document.activeElement && document.activeElement !== c && c.contains(document.activeElement))) return;
    c.querySelector<HTMLElement>('[role="radio"]:not([disabled])')?.focus();
  }, [state]);

  return (
    <Modal
      tamanho="md"
      caixaRef={caixa}
      titulo="Mover para outra conta"
      descricao={`«${session.title}» está na conta ${contaCurta(session.account) || session.account}.`}
      bloqueado={enviando}
      onClose={onCancelar}
      aviso={escolhida === "" ? "Para continuar, escolha a conta." : undefined}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="primary" disabled={!conta} carregando={enviando} onClick={() => conta && onConfirmar(conta)}>
          {enviando ? ROTULO_ENVIANDO[modo] : conta ? `${ROTULO_BOTAO[modo]} ${modo === "interromper-e-mover" ? "para" : "em"} ${alvo}` : ROTULO_BOTAO[modo]}
        </Button>
      }
    >
      {modo === "encerrar-e-retomar" && (
        <p className="mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          O agente está parado. Vou encerrar a sessão agora e retomar a mesma conversa na outra conta, na mesma pasta.
        </p>
      )}
      {modo === "mover" && executoras === 0 && (
        <p data-testid="aviso-executora-sozinha" className="mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          Só esta executora troca de conta e volta com a mesma conversa. A orquestradora e as outras executoras não são afetadas.
        </p>
      )}
      {modo === "mover" && executoras > 0 && (
        <p data-testid="aviso-executoras" className="mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          {executoras === 1 ? "A executora segue viva" : `As ${executoras} executoras seguem vivas`}: só a orquestradora troca de conta e volta com a mesma conversa e as ferramentas de orquestradora.
        </p>
      )}
      {modo === "interromper-e-mover" && (
        <p data-testid="aviso-interromper" className="mb-2 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
          {conta
            ? `Ela vai ser interrompida, trocar para ${alvo} e continuar de onde parou.`
            : "Ela está trabalhando: vai ser interrompida, trocar para a conta escolhida e continuar de onde parou."}
        </p>
      )}
      {erro && (
        <p role="alert" className="mb-2 text-err">
          {erro}
        </p>
      )}
      {state === "carregando" && <p role="status" className="text-muted-foreground">Consultando as contas…</p>}
      {state === "erro" && (
        <p role="alert" className="text-err">
          {message} <Button variant="ghost" onClick={() => void reload()}>Tentar de novo</Button>
        </p>
      )}
      <div role="radiogroup" aria-label="Conta de destino" onKeyDown={setasNoGrupo} className="flex flex-col gap-1.5">
        {destinos.map(({ conta: a, motivo }) => {
          const on = escolhida === a.id;
          return (
            <button
              key={a.id}
              type="button"
              role="radio"
              aria-checked={on}
              disabled={motivo !== "" || enviando}
              aria-describedby={motivo ? `mover-motivo-${a.id}` : undefined}
              onClick={() => setEscolhida(a.id)}
              className={cn(
                "flex min-h-9 flex-col items-start gap-0.5 rounded-2xl border px-3 py-1.5 text-left",
                on ? "border-foreground/50 bg-muted" : "border-border hover:bg-muted/60",
                motivo !== "" && "opacity-60",
              )}
            >
              <span className="font-medium">
                {a.name} <span className="text-[11px] font-normal text-muted-foreground">({a.provider})</span>
              </span>
              <CotaDaConta a={a} agora={agora} />
              {motivo && (
                <span id={`mover-motivo-${a.id}`} className="text-[11px] text-muted-foreground">
                  {motivo}
                </span>
              )}
            </button>
          );
        })}
      </div>
    </Modal>
  );
}
