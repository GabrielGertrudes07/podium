import { useEffect, useState } from "react";
import type { Account, Agent, QuotaWindow } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { useAccounts } from "@/hooks/useAccounts";
import { clampPct, faixaUso, motivoDaCota, resetEmSP, semData, semJanelaAtiva, type FaixaUso } from "@/lib/accounts";
import { cn } from "@/lib/cn";
import { Badge, Button } from "@/components/ui";
import { Carregando, Skeleton } from "@/components/Skeleton";
import { AgentIcon } from "./AgentIcon";
import { AdicionarContaDialog } from "./AdicionarContaDialog";
import { LoginContaDialog } from "./LoginContaDialog";
import { RenomearContaDialog } from "./RenomearContaDialog";
import { RemoverContaDialog } from "./RemoverContaDialog";
import { Interruptor } from "./SecaoPreferencia";

/** Com a aba aberta, o uso é consultado de novo a cada 30 s. */
export const CONTAS_REFRESH_MS = 30_000;

const FAIXA_TXT: Record<FaixaUso, string> = { normal: "normal", atencao: "atenção", critico: "crítico" };
const FAIXA_COR: Record<FaixaUso, string> = { normal: "bg-run", atencao: "bg-wait", critico: "bg-err" };
const FAIXA_TEXTO: Record<FaixaUso, string> = { normal: "text-foreground", atencao: "text-wait-text", critico: "text-err" };

function Janela({ rotulo, w, semJanela }: { rotulo: string; w: QuotaWindow; semJanela: boolean }) {
  // Sem horário de reinício: nada de barra vazia ou cheia enganosa. Conta com leitura = "sem janela ativa"; sem leitura = "sem dado".
  if (semData(w.resets_at)) {
    return (
      <div data-testid={`janela-${rotulo}`} className="space-y-1">
        <div className="flex justify-between text-[12px]">
          <span className="font-medium">{rotulo}</span>
          <span className="text-muted-foreground">{semJanela ? "sem janela ativa" : "sem dado"}</span>
        </div>
        <div className="h-2 rounded-full border border-dashed border-border" aria-hidden="true" />
      </div>
    );
  }
  const pct = clampPct(w.used_pct);
  const faixa = faixaUso(w.used_pct);
  const normal = faixa === "normal";
  return (
    <div data-testid={`janela-${rotulo}`} data-faixa={faixa} className="space-y-1">
      <div className="flex justify-between text-[12px]">
        <span className="font-medium">{rotulo}</span>
        <span className={cn("tabular-nums font-medium", FAIXA_TEXTO[faixa])}>{normal ? `${pct}%` : `${pct}% · ${FAIXA_TXT[faixa]}`}</span>
      </div>
      <div
        role="progressbar"
        aria-label={`Uso em ${rotulo}`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        aria-valuetext={normal ? `${pct}%` : `${pct}%, ${FAIXA_TXT[faixa]}`}
        className="h-2 overflow-hidden rounded-full bg-muted"
      >
        <div className={cn("h-full rounded-full", FAIXA_COR[faixa])} style={{ width: `${pct}%` }} />
      </div>
      <div className="text-[11px] text-muted-foreground">renova {resetEmSP(w.resets_at)}</div>
    </div>
  );
}

const PASTA_TXT: Record<Account["folder"], string> = {
  default: "Pasta padrão do agente",
  own: "Pasta própria do Podium",
  custom: "Outra pasta",
};

/** "Sem login" (nunca logou nessa pasta) é diferente de "sem leitura" (cota sem dado): cada um com o seu texto. */
function SeloLogin({ login }: { login: Account["login"] }) {
  if (login === "logged_in") return <Badge data-testid="login">Com login</Badge>;
  if (login === "logged_out") return <Badge data-testid="login" className="border-aviso-borda bg-aviso text-aviso-texto">Sem login</Badge>;
  return <Badge data-testid="login" title="Não deu para ler o estado do login (ex.: Keychain bloqueado)">Login não verificado</Badge>;
}

interface CartaoProps {
  a: Account;
  agora: Date;
  onLogin: (a: Account) => void;
  onRenomear: (a: Account) => void;
  onRemover: (a: Account) => void;
  onAutomacao: (a: Account, naoUsar: boolean) => void;
}

function Cartao({ a, agora, onLogin, onRenomear, onRemover, onAutomacao }: CartaoProps) {
  const bloqueada = a.live_sessions > 0;
  const motivo = motivoDaCota(a, agora);
  const loginPrincipal = a.login === "logged_out" || !!motivo?.pedeLogin;
  const idVivas = `vivas-${a.id}`;
  return (
    <li className="flex h-full flex-col gap-3 rounded-2xl bg-superficie-2 p-4" aria-label={`Conta ${a.name}`}>
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate text-[14px] font-semibold" title={a.name}>
          {a.name}
        </span>
        <div className="flex flex-none items-center gap-1.5">
          {a.login !== "logged_in" && <SeloLogin login={a.login} />}
          {bloqueada && (
            <Badge id={idVivas} data-testid="sessoes-vivas">
              {a.live_sessions === 1 ? "1 sessão viva" : `${a.live_sessions} sessões vivas`}
            </Badge>
          )}
        </div>
      </div>
      <Janela rotulo="5 h" w={a.window_5h} semJanela={semJanelaAtiva(a, a.window_5h)} />
      <Janela rotulo="7 d" w={a.window_7d} semJanela={semJanelaAtiva(a, a.window_7d)} />
      {motivo && (
        <p data-testid="motivo-cota" title={motivo.texto} className={cn("line-clamp-2 text-[11px]", motivo.pedeLogin ? "text-aviso-texto" : "text-muted-foreground")}>
          {motivo.texto}
        </p>
      )}
      <div className="flex items-start justify-between gap-3 text-[12px]" data-testid="troca-auto">
        <div className="min-w-0">
          <p id={`troca-${a.id}`} className="font-medium">
            Receber sessões de outra conta sem cota: {a.no_automation ? "não" : "sim"}
          </p>
          <p className="mt-0.5 text-[11px] leading-snug text-muted-foreground">
            Quando a cota de uma conta acaba, o Podium move a sessão para uma conta livre (abaixo de 90%). Desligue para esta conta nunca ser escolhida.
          </p>
        </div>
        <Interruptor marcado={!a.no_automation} aria-labelledby={`troca-${a.id}`} onClick={() => onAutomacao(a, !a.no_automation)} />
      </div>
      <details data-testid="detalhes-conta" className="text-[12px]">
        <summary className="cursor-pointer select-none text-[11px] font-medium text-muted-foreground hover:text-foreground">Detalhes</summary>
        <dl className="mt-1.5 space-y-1">
          <div className="flex items-center gap-2">
            <dt className="w-12 flex-none text-muted-foreground">Login</dt>
            <dd className="m-0">{a.login === "logged_in" ? <SeloLogin login={a.login} /> : "Precisa de atenção: veja o aviso acima."}</dd>
          </div>
          <div className="flex items-center gap-2">
            <dt className="w-12 flex-none text-muted-foreground">Pasta</dt>
            <dd className="m-0">{PASTA_TXT[a.folder]}</dd>
          </div>
        </dl>
      </details>
      <div className="mt-auto flex items-center justify-between gap-1.5 pt-3">
        <div className="flex items-center gap-1.5">
          <Button variant={loginPrincipal ? "primary" : "ghost"} onClick={() => onLogin(a)} className="min-h-[32px] max-sm:min-h-[44px]">
            {/* Já logada e sem pedido de login: "Entrar de novo". Quando o aviso da cota manda usar «Fazer login», o botão tem o mesmo nome. */}
            {a.login === "logged_in" && !loginPrincipal ? "Entrar de novo" : "Fazer login"}
          </Button>
          <Button variant="ghost" onClick={() => onRenomear(a)} className="min-h-[32px] max-sm:min-h-[44px]">
            Renomear
          </Button>
        </div>
        <Button
          variant="ghost"
          disabled={bloqueada}
          aria-describedby={bloqueada ? idVivas : undefined}
          title={bloqueada ? "Encerre as sessões vivas antes de remover" : undefined}
          onClick={() => onRemover(a)}
          className={cn("min-h-[32px] max-sm:min-h-[44px]", !bloqueada && "text-err")}
        >
          Remover
        </Button>
      </div>
    </li>
  );
}

const SECOES: { provider: Account["provider"]; agent: Agent; rotulo: string }[] = [
  { provider: "anthropic", agent: "claude", rotulo: "Claude Code" },
  { provider: "openai", agent: "codex", rotulo: "Codex" },
];

type Aberto =
  | { tipo: "adicionar" }
  | { tipo: "renomear"; conta: Account }
  | { tipo: "remover"; conta: Account }
  | { tipo: "login"; conta: Account }
  | null;

interface Props {
  cfg: DaemonConfig;
  /** Plano 240: chamada na hora em que o cadastro muda (adicionar, login, renomear), para quem mostra o diagnóstico recarregar. */
  aoMudar?: () => void;
  /** Contas lidas, a cada leitura (o checklist de Primeiros passos usa para saber se há conta Codex). */
  aoCarregar?: (contas: Account[]) => void;
}

/**
 * Aba "Contas" (plano 53): cadastro (adicionar, renomear, remover) e uso de cada conta nas janelas de 5 h e 7 d. As mudanças valem
 * na hora, sem reiniciar o daemon: o cache de contas é renovado e o "Nova sessão" já enxerga a lista nova.
 */
export function ContasView({ cfg, aoMudar, aoCarregar }: Props) {
  const { items, state, message, reload } = useAccounts(cfg, true);
  const [modal, setModal] = useState<Aberto>(null);
  const [aviso, setAviso] = useState("");
  const [agora, setAgora] = useState(() => new Date());
  // Com o Podium renovando o login de alguma conta, relê mais cedo (a renovação leva segundos).
  const renovando = items.some((a) => a.quota_reason === "renewing_login");
  useEffect(() => {
    const t = setInterval(() => {
      setAgora(new Date());
      reload();
    }, renovando ? 5_000 : CONTAS_REFRESH_MS);
    return () => clearInterval(t);
  }, [reload, renovando]);

  useEffect(() => {
    if (state === "ok") aoCarregar?.(items);
  }, [items, state, aoCarregar]);

  function fechar(mensagem: string) {
    setModal(null);
    setAviso(mensagem);
    reload();
    aoMudar?.();
  }

  const corpo =
    state === "erro" ? (
      <div role="alert" className="flex items-center gap-3 p-2 text-err">
        <span>{message}</span>
        <Button onClick={reload} className="min-h-[44px]">
          Tentar de novo
        </Button>
      </div>
    ) : state === "carregando" ? (
      <Carregando ativo rotulo="Carregando contas…" className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(260px,1fr))]">
        {[0, 1, 2].map((i) => (
          <div key={i} className="rounded-2xl bg-superficie-2 p-4">
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="mt-3 h-3 w-full" />
            <Skeleton className="mt-2 h-3 w-full" />
            <Skeleton className="mt-3 h-8 w-24 rounded-full" />
          </div>
        ))}
      </Carregando>
    ) : items.length === 0 ? (
      <div className="space-y-3 p-2">
        <p className="text-muted-foreground">Nenhuma conta cadastrada. Adicione a primeira para abrir sessões.</p>
        <Button variant="primary" onClick={() => setModal({ tipo: "adicionar" })}>
          Adicionar conta
        </Button>
      </div>
    ) : (
      <div className="space-y-5">
        {SECOES.map(({ provider, agent, rotulo }) => {
          const doProvedor = items.filter((a) => a.provider === provider);
          if (doProvedor.length === 0) return null;
          return (
            <section key={provider} aria-label={rotulo}>
              <h3 className="mb-2 flex items-center gap-1.5 text-[12px] font-medium text-muted-foreground">
                <AgentIcon agent={agent} />
                {rotulo}
              </h3>
              <ul className="grid items-stretch gap-3 [grid-template-columns:repeat(auto-fill,minmax(260px,1fr))]">
                {doProvedor.map((a) => (
                  <Cartao
                    key={a.id}
                    a={a}
                    agora={agora}
                    onLogin={(c) => {
                      setAviso("");
                      setModal({ tipo: "login", conta: c });
                    }}
                    onAutomacao={(c, naoUsar) => {
                      setAviso("");
                      new Api(cfg)
                        .setNoAutomation(c.id, naoUsar)
                        .then(reload)
                        .catch((e: unknown) => setAviso(`Não consegui salvar a escolha de ${c.name}: ${e instanceof Error ? e.message : "erro"}`));
                    }}
                    onRenomear={(c) => setModal({ tipo: "renomear", conta: c })}
                    onRemover={(c) => setModal({ tipo: "remover", conta: c })}
                  />
                ))}
              </ul>
            </section>
          );
        })}
      </div>
    );

  return (
    <div className="scroll min-h-0 flex-1">
      <div className="mb-3 flex items-center justify-between gap-2">
        <h2 className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Contas</h2>
        {items.length > 0 && (
          <Button variant="primary" onClick={() => setModal({ tipo: "adicionar" })} className="max-sm:min-h-[44px]">
            Adicionar conta
          </Button>
        )}
      </div>
      {aviso && (
        <p role="status" className="mb-3 rounded-2xl bg-superficie-2 px-3 py-2">
          {aviso}
        </p>
      )}
      {corpo}
      {modal?.tipo === "adicionar" && (
        <AdicionarContaDialog
          cfg={cfg}
          contas={items}
          onCriada={(a) => fechar(
              a.login === "logged_in"
                ? `Conta ${a.name} adicionada.`
                : `Conta ${a.name} adicionada. Falta o login: use «Fazer login» no cartão dela.`,
            )}
          onCancelar={() => setModal(null)}
        />
      )}
      {modal?.tipo === "login" && (
        <LoginContaDialog cfg={cfg} conta={modal.conta} onConcluido={(a) => fechar(`Login de ${a.name} feito.`)} onFechar={() => {
          setModal(null);
          reload();
          aoMudar?.();
        }} />
      )}
      {modal?.tipo === "renomear" && (
        <RenomearContaDialog cfg={cfg} conta={modal.conta} onRenomeada={(a) => fechar(`Conta renomeada para ${a.name}.`)} onCancelar={() => setModal(null)} />
      )}
      {modal?.tipo === "remover" && (
        <RemoverContaDialog cfg={cfg} conta={modal.conta} onRemovida={(a) => fechar(`Conta ${a.name} removida.`)} onCancelar={() => setModal(null)} />
      )}
    </div>
  );
}
