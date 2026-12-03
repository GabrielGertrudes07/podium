import { useEffect, useRef, useState } from "react";
import type { Account, AccountSuggestion } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { cn } from "@/lib/cn";
import { setasNoGrupo } from "@/lib/radios";
import { Modal } from "./Modal";
import { Button } from "./ui";

type Agente = "claude" | "codex";
type Pasta = "own" | "default" | "custom";

const AGENTE: Record<Agente, { rotulo: string; provedor: "anthropic" | "openai"; padrao: string }> = {
  claude: { rotulo: "Claude Code", provedor: "anthropic", padrao: "~/.claude" },
  codex: { rotulo: "Codex", provedor: "openai", padrao: "~/.codex" },
};

const campo = "h-9 w-full rounded-full border border-border bg-muted px-4 text-foreground placeholder:text-muted-foreground";
const pilula = (on: boolean) =>
  cn(
    "inline-flex min-h-9 items-center gap-1.5 rounded-full border px-3 text-[13px] font-medium",
    on ? "border-foreground/50 bg-muted text-foreground" : "border-border text-muted-foreground hover:bg-muted",
  );

interface Props {
  cfg: DaemonConfig;
  /** Contas já cadastradas: a pasta padrão de um agente só serve a uma conta. */
  contas: Account[];
  onCriada: (a: Account) => void;
  onCancelar: () => void;
}

/**
 * Adicionar conta (plano 53). Três jeitos de dar pasta à conta: própria do Podium (conta nova, login separado), a pasta padrão
 * do agente (a que o terminal já usa) ou outra pasta existente. Nada é cadastrado sozinho: as pastas detectadas neste Mac só
 * preenchem o formulário. O login vem depois, pelo botão "Fazer login" do cartão.
 */
export function AdicionarContaDialog({ cfg, contas, onCriada, onCancelar }: Props) {
  const [agente, setAgente] = useState<Agente>("claude");
  const [nome, setNome] = useState("");
  const [pasta, setPasta] = useState<Pasta>("own");
  const [dir, setDir] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const [sugestoes, setSugestoes] = useState<AccountSuggestion[]>([]);
  const vivo = useRef(true);

  useEffect(() => {
    vivo.current = true;
    new Api(cfg)
      .listAccountSuggestions()
      .then((s) => vivo.current && setSugestoes(s))
      .catch(() => undefined); // sugestão é só atalho: sem ela o formulário funciona igual
    return () => {
      vivo.current = false;
    };
  }, [cfg]);

  const provedor = AGENTE[agente].provedor;
  const usaPadrao = contas.find((c) => c.provider === provedor && c.folder === "default");
  const disponiveis = sugestoes.filter((s) => !s.registered);

  function trocarAgente(a: Agente) {
    setAgente(a);
    if (pasta === "default" && contas.some((c) => c.provider === AGENTE[a].provedor && c.folder === "default")) setPasta("own");
  }

  function usarSugestao(s: AccountSuggestion) {
    setAgente(s.provider === "openai" ? "codex" : "claude");
    setNome(s.name);
    setPasta("default");
    setErro("");
  }

  const falta = nome.trim() === "" ? "Para continuar, dê um nome à conta." : pasta === "custom" && dir.trim() === "" ? "Para continuar, digite a pasta (começa por ~ ou /)." : "";

  async function criar() {
    if (falta || enviando) return;
    setEnviando(true);
    setErro("");
    try {
      const a = await new Api(cfg).createAccount({
        name: nome.trim(),
        provider: agente,
        ...(pasta === "own" ? { own_folder: true } : {}),
        ...(pasta === "custom" ? { dir: dir.trim() } : {}),
      });
      onCriada(a);
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 0 ? "Não consegui falar com o daemon. Tente de novo." : err.message);
      setEnviando(false);
    }
  }

  return (
    <Modal
      tamanho="md"
      titulo="Adicionar conta"
      descricao="Cada conta tem a própria pasta de login e de histórico do agente."
      bloqueado={enviando}
      onClose={onCancelar}
      aviso={falta || undefined}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onCancelar}>
          Cancelar
        </Button>
      }
      direita={
        <Button variant="primary" disabled={falta !== ""} carregando={enviando} onClick={() => void criar()}>
          {enviando ? "Adicionando…" : "Adicionar conta"}
        </Button>
      }
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          void criar();
        }}
      >
        {disponiveis.length > 0 && (
          <section aria-label="Detectadas neste Mac" className="rounded-2xl border border-border bg-muted/40 p-3">
            <h3 className="mb-1.5 text-[12px] text-muted-foreground">Detectadas neste Mac (ainda não cadastradas)</h3>
            <ul className="flex flex-col gap-1.5">
              {disponiveis.map((s) => (
                <li key={s.path} className="flex items-center justify-between gap-2">
                  <span className="min-w-0 truncate">
                    {s.name} <span className="text-[11px] text-muted-foreground">{s.path}</span>{" "}
                    <span className="text-[11px] text-muted-foreground">· {s.login === "logged_in" ? "logado" : "login não verificado"}</span>
                  </span>
                  <Button variant="outline" onClick={() => usarSugestao(s)}>
                    Usar {s.name}
                  </Button>
                </li>
              ))}
            </ul>
          </section>
        )}

        <fieldset>
          <legend className="mb-1 text-[12px] text-muted-foreground">Agente</legend>
          <div role="radiogroup" aria-label="Agente da conta" onKeyDown={setasNoGrupo} className="flex flex-wrap gap-1.5">
            {(Object.keys(AGENTE) as Agente[]).map((a) => (
              <button key={a} type="button" role="radio" aria-checked={agente === a} onClick={() => trocarAgente(a)} className={pilula(agente === a)}>
                {AGENTE[a].rotulo}
              </button>
            ))}
          </div>
        </fieldset>

        <label className="block text-[12px] text-muted-foreground">
          Nome da conta
          <input value={nome} onChange={(e) => setNome(e.target.value)} maxLength={60} autoComplete="off" placeholder="ex.: Principal" className={cn(campo, "mt-1")} />
        </label>

        <fieldset>
          <legend className="mb-1 text-[12px] text-muted-foreground">Pasta do agente</legend>
          <div role="radiogroup" aria-label="Pasta do agente" onKeyDown={setasNoGrupo} className="flex flex-col gap-1.5">
            <button type="button" role="radio" aria-checked={pasta === "own"} onClick={() => setPasta("own")} className={cn(pilula(pasta === "own"), "h-auto flex-col items-start gap-0 py-1.5")}>
              <span>Pasta própria do Podium</span>
              <span className="text-[11px] font-normal text-muted-foreground">Conta nova, com login separado das outras.</span>
            </button>
            <button
              type="button"
              role="radio"
              aria-checked={pasta === "default"}
              disabled={!!usaPadrao}
              onClick={() => setPasta("default")}
              className={cn(pilula(pasta === "default"), "h-auto flex-col items-start gap-0 py-1.5", usaPadrao && "opacity-50")}
            >
              <span>Pasta padrão do {AGENTE[agente].rotulo} ({AGENTE[agente].padrao})</span>
              <span className="text-[11px] font-normal text-muted-foreground">
                {usaPadrao ? `Já usada pela conta ${usaPadrao.name}.` : "A que o terminal já usa, com o login que você já fez."}
              </span>
            </button>
            <button type="button" role="radio" aria-checked={pasta === "custom"} onClick={() => setPasta("custom")} className={cn(pilula(pasta === "custom"), "h-auto flex-col items-start gap-0 py-1.5")}>
              <span>Outra pasta</span>
              <span className="text-[11px] font-normal text-muted-foreground">Uma pasta que já existe (começa por ~ ou /).</span>
            </button>
          </div>
          {pasta === "custom" && (
            <label className="mt-2 block text-[12px] text-muted-foreground">
              Caminho da pasta
              <input value={dir} onChange={(e) => setDir(e.target.value)} autoComplete="off" spellCheck={false} placeholder="~/.claude-trabalho" className={cn(campo, "mt-1")} />
            </label>
          )}
        </fieldset>

        {erro && (
          <p role="alert" className="text-err">
            {erro}
          </p>
        )}
        <button type="submit" className="sr-only" tabIndex={-1} aria-hidden="true" />
      </form>
    </Modal>
  );
}
