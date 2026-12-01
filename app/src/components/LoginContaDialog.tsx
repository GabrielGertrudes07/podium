import { useEffect, useRef, useState } from "react";
import type { Account, AccountLoginFlow } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { cn } from "@/lib/cn";
import { Modal } from "./Modal";
import { Button } from "./ui";

/** Com o login aberto, o estado é consultado a cada 2 s (o fim vem do processo do agente no daemon). */
export const LOGIN_POLL_MS = 2_000;

interface Props {
  cfg: DaemonConfig;
  conta: Account;
  /** Login terminou bem: a tela de contas fecha a janela, avisa e recarrega. */
  onConcluido: (a: Account) => void;
  onFechar: () => void;
  pollMs?: number;
}

function erroDe(e: unknown): string {
  const err = e as ApiError;
  if (err.status === 0) return "Não consegui falar com o daemon. Tente de novo.";
  if (err.status === 404 || err.status === 405)
    return "Este daemon ainda não faz o login pela tela (versão anterior ao plano 72). Reinicie o podiumd quando não houver sessão viva, ou faça o login pelo Terminal.";
  return err.message;
}

/**
 * Login da conta pela tela (plano 72). O daemon roda o login oficial do agente (`claude auth login` ou `codex login`) na pasta da conta, que
 * abre o navegador deste Mac. No Claude, o navegador mostra um código no fim: a pessoa cola aqui. No Codex, o login termina sozinho no
 * navegador. O Podium não vê nem guarda a senha nem o token; o código colado vai direto ao agente.
 */
export function LoginContaDialog({ cfg, conta, onConcluido, onFechar, pollMs = LOGIN_POLL_MS }: Props) {
  const [fluxo, setFluxo] = useState<AccountLoginFlow | null>(null);
  const [erro, setErro] = useState("");
  const [codigo, setCodigo] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [copiado, setCopiado] = useState(false);
  const [tentativa, setTentativa] = useState(0); // "Tentar de novo" começa outro login pelo mesmo efeito
  const concluiu = useRef(false);
  const api = useRef(new Api(cfg)).current;
  const codex = conta.provider === "openai";

  // Começa (ou reaproveita) o login ao abrir; depois acompanha até terminar.
  useEffect(() => {
    let ativo = true;
    let t: ReturnType<typeof setTimeout> | undefined;
    const seguir = (f: AccountLoginFlow) => {
      if (!ativo) return;
      setFluxo(f);
      if (f.state === "ok" && !concluiu.current) {
        concluiu.current = true;
        onConcluido(conta);
        return;
      }
      if (f.state === "waiting") t = setTimeout(() => void ler(), pollMs);
    };
    const ler = async () => {
      try {
        seguir(await api.getAccountLogin(conta.id));
      } catch (e) {
        if (!ativo) return;
        setErro(erroDe(e));
        t = setTimeout(() => void ler(), pollMs * 2); // daemon sumiu um instante: continua tentando
      }
    };
    setFluxo(null);
    setErro("");
    concluiu.current = false;
    void (async () => {
      try {
        seguir(await api.startAccountLogin(conta.id));
      } catch (e) {
        if (ativo) setErro(erroDe(e));
      }
    })();
    return () => {
      ativo = false;
      if (t) clearTimeout(t);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conta.id, tentativa]);

  const esperando = fluxo?.state === "waiting";
  const terminouMal = fluxo?.state === "failed" || fluxo?.state === "canceled";

  async function cancelar() {
    if (esperando) {
      try {
        await api.cancelAccountLogin(conta.id);
      } catch {
        /* fechar não pode travar: o login some sozinho no prazo */
      }
    }
    onFechar();
  }

  async function enviar() {
    const c = codigo.trim();
    if (!c || enviando) return;
    setEnviando(true);
    setErro("");
    try {
      const f = await api.sendAccountLoginCode(conta.id, c);
      setFluxo(f);
      setCodigo("");
      if (f.state === "ok" && !concluiu.current) {
        concluiu.current = true;
        onConcluido(conta);
      }
    } catch (e) {
      setErro(erroDe(e));
    } finally {
      setEnviando(false);
    }
  }

  async function copiar() {
    if (!fluxo?.url) return;
    try {
      await navigator.clipboard.writeText(fluxo.url);
      setCopiado(true);
    } catch {
      setCopiado(false);
    }
  }

  return (
    <Modal
      tamanho="md"
      titulo={`Fazer login: ${conta.name}`}
      descricao={
        codex
          ? "O Codex abriu o navegador deste Mac. Entre na sua conta lá; esta janela fecha sozinha quando o login terminar."
          : "O Claude abriu o navegador deste Mac. Entre na sua conta lá e, no fim, copie o código que o navegador mostra e cole aqui."
      }
      onClose={() => void cancelar()}
      esquerda={
        <Button variant="ghost" onClick={() => void cancelar()}>
          {terminouMal ? "Fechar" : "Cancelar"}
        </Button>
      }
      direita={
        terminouMal ? (
          <Button variant="primary" onClick={() => setTentativa((n) => n + 1)}>
            Tentar de novo
          </Button>
        ) : !codex ? (
          <Button variant="primary" disabled={!esperando || codigo.trim() === ""} carregando={enviando} onClick={() => void enviar()}>
            {enviando ? "Enviando…" : "Enviar código"}
          </Button>
        ) : null
      }
    >
      <div className="space-y-3" data-testid="login-conta">
        {!fluxo && !erro && <p className="text-muted-foreground">Abrindo o login no navegador…</p>}
        {fluxo?.url && esperando && (
          <div className="space-y-1">
            <p className="text-[12px] text-muted-foreground">O navegador não abriu? Copie o link e abra no navegador deste Mac:</p>
            <div className="flex items-center gap-2">
              <code data-testid="login-url" className="min-w-0 flex-1 select-all truncate rounded-full bg-muted px-3 py-1.5 text-[11px]" title={fluxo.url}>
                {fluxo.url}
              </code>
              <Button onClick={() => void copiar()} className="flex-none">
                {copiado ? "Copiado" : "Copiar link"}
              </Button>
            </div>
          </div>
        )}
        {esperando && !fluxo?.url && <p className="text-muted-foreground">Esperando o navegador abrir…</p>}
        {!codex && esperando && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void enviar();
            }}
          >
            <label className="block text-[12px] text-muted-foreground">
              Código mostrado no navegador
              <input
                autoFocus
                value={codigo}
                onChange={(e) => setCodigo(e.target.value)}
                maxLength={1024}
                autoComplete="off"
                spellCheck={false}
                className={cn("mt-1 h-9 w-full rounded-full border border-border bg-muted px-4 font-mono text-foreground")}
              />
            </label>
          </form>
        )}
        {fluxo?.state === "failed" && (
          <p role="alert" className="text-err">
            O login não terminou{fluxo.message ? `: ${fluxo.message}` : "."} Use «Tentar de novo» para abrir o navegador outra vez.
          </p>
        )}
        {fluxo?.state === "canceled" && <p className="text-muted-foreground">Login cancelado.</p>}
        {erro && (
          <p role="alert" className="text-err">
            {erro}
          </p>
        )}
        <p className="text-[11px] text-muted-foreground">
          Quem faz o login é o próprio {codex ? "Codex" : "Claude Code"} instalado neste Mac; o Podium não vê sua senha nem guarda o token.
        </p>
      </div>
    </Modal>
  );
}
