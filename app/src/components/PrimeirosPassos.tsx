import { useEffect, useState } from "react";
import type { AccountSuggestion, AwakeRepouso, SetupAction, SetupItem, SetupReport } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import type { SetupFase } from "@/hooks/useSetup";
import type { TelaVista } from "@/hooks/useTelaAcesa";
import { ehElectron } from "@/lib/ambiente";
import { cn } from "@/lib/cn";
import {
  OPCIONAIS,
  estadoDoOpcional,
  essenciaisPendentes,
  etapaDoItem,
  itensDoOpcional,
  lerPrefs,
  opcionaisPendentes,
  salvarPrefs,
  type Etapa,
  type EstadoOpcional,
  type Opcional,
  type Prefs,
} from "@/lib/setup";
import { parseCap } from "@/lib/budget";
import { Badge, Button } from "./ui";
import { ContasView } from "./ContasView";

const ESTADO_ROTULO: Record<SetupItem["estado"], string> = { ok: "ok", falta: "falta", negado: "negado pelo macOS", desconhecido: "não verificado" };
const ESTADO_ICONE: Record<SetupItem["estado"], string> = { ok: "✓", falta: "✗", negado: "⚠", desconhecido: "?" };
const ESTADO_COR: Record<SetupItem["estado"], string> = { ok: "text-run", falta: "text-err", negado: "text-err", desconhecido: "text-wait-text" };

const OPC_ROTULO: Record<EstadoOpcional, string> = { desligado: "desligado", pronto: "pronto", pendente: "falta verificar", negado: "negado pelo macOS" };

/** Estado nunca só por cor (DESIGN.md): ícone + texto + cor. */
function Selo({ estado }: { estado: SetupItem["estado"] }) {
  return (
    <Badge data-estado={estado} className={cn("flex-none", ESTADO_COR[estado])}>
      <span aria-hidden="true">{ESTADO_ICONE[estado]}</span>
      {ESTADO_ROTULO[estado]}
    </Badge>
  );
}

function abrirEndereco(url: string): Promise<boolean> {
  if (window.podium?.abrirAjuste) return window.podium.abrirAjuste(url).then((r) => r.ok);
  if (url.startsWith("https://")) {
    window.open(url, "_blank", "noopener,noreferrer"); // PWA/navegador: só páginas web, nunca Ajustes do Sistema
    return Promise.resolve(true);
  }
  return Promise.resolve(false);
}

function Acao({ acao }: { acao: SetupAction }) {
  const [msg, setMsg] = useState("");
  if (acao.tipo === "aba") return null; // "contas": a etapa 2 já está nesta tela
  if (acao.tipo === "comando") {
    return (
      <div className="mt-2 space-y-1">
        <p className="text-[12px] text-muted-foreground">Cole no Terminal:</p>
        <div className="flex flex-wrap items-center gap-2">
          <code className="select-all break-all rounded-xl border border-border bg-muted px-3 py-1.5 text-[12px]">{acao.valor}</code>
          <Button
            onClick={() => {
              void navigator.clipboard?.writeText(acao.valor).then(
                () => setMsg("Copiado."),
                () => setMsg("Não consegui copiar: selecione o texto."),
              );
            }}
          >
            Copiar
          </Button>
          <span role="status" className="text-[12px] text-muted-foreground">
            {msg}
          </span>
        </div>
      </div>
    );
  }
  if (!ehElectron() && !acao.valor.startsWith("https://")) return null;
  return (
    <div className="mt-2 flex items-center gap-2">
      <Button
        onClick={() =>
          void abrirEndereco(acao.valor).then((ok) => {
            if (!ok) setMsg("Não consegui abrir.");
          })
        }
      >
        {acao.rotulo}
      </Button>
      <span role="status" className="text-[12px] text-err">
        {msg}
      </span>
    </div>
  );
}

function LinhaItem({ item, cfg, aoCadastrar }: { item: SetupItem; cfg?: DaemonConfig; aoCadastrar?: () => Promise<void> }) {
  return (
    <li data-testid={`item-${item.id}`} className="rounded-2xl border border-border p-3">
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium">{item.titulo}</span>
        <Selo estado={item.estado} />
      </div>
      <p className="mt-1 text-muted-foreground">{item.mensagem}</p>
      {item.detalhe && <p className="mt-1 break-words text-[12px] text-muted-foreground">{item.detalhe}</p>}
      {item.estado !== "ok" && item.acao && <Acao acao={item.acao} />}
      {item.estado !== "ok" && cfg && aoCadastrar && item.sugestoes?.map((s) => <UsarConta key={s.provider + s.path} sug={s} cfg={cfg} aoCadastrar={aoCadastrar} />)}
    </li>
  );
}

/** Plano 197: conta já logada neste Mac, cadastrada com um clique (só referência à pasta; nada é copiado). */
function UsarConta({ sug, cfg, aoCadastrar }: { sug: AccountSuggestion; cfg: DaemonConfig; aoCadastrar: () => Promise<void> }) {
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const padrao = sug.path === "~/.claude" || sug.path === "~/.codex";
  async function usar() {
    setEnviando(true);
    setErro("");
    try {
      await new Api(cfg).createAccount({ name: sug.name, provider: sug.provider === "openai" ? "codex" : "claude", ...(padrao ? {} : { dir: sug.path }) });
      await aoCadastrar();
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 0 ? "Não consegui falar com o daemon. Tente de novo." : err.message);
    } finally {
      setEnviando(false);
    }
  }
  return (
    <div data-testid={`detectada-${sug.provider}`} className="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-border pt-2">
      <span className="text-[12px] text-muted-foreground">
        {sug.name} · <code>{sug.path}</code>
      </span>
      <Button variant="primary" carregando={enviando} onClick={() => void usar()}>
        Usar esta conta
      </Button>
      {erro && (
        <p role="alert" className="w-full text-err">
          {erro}
        </p>
      )}
    </div>
  );
}

function Cartao({ numero, titulo, ok, children, id }: { numero: number; titulo: string; ok: boolean; children: React.ReactNode; id: string }) {
  return (
    <section aria-labelledby={`${id}-t`} data-testid={`etapa-${id}`} className="rounded-[28px] border border-border bg-card p-5">
      <h2 id={`${id}-t`} className="mb-3 flex items-center gap-2 text-[14px] font-semibold">
        <span className={cn("grid h-6 w-6 place-items-center rounded-full border border-border text-[12px]", ok && "bg-run text-primary-foreground")} aria-hidden="true">
          {ok ? "✓" : numero}
        </span>
        {numero}. {titulo}
        <span className="sr-only">{ok ? " (pronto)" : " (falta)"}</span>
      </h2>
      {children}
    </section>
  );
}

export interface PrimeirosPassosProps {
  cfg: DaemonConfig;
  relatorio: SetupReport | null;
  fase: SetupFase;
  mensagem: string;
  lendo: boolean;
  reler: (opts?: { keychain?: boolean; pasta?: string }) => Promise<void>;
  /** Teto diário em uso (null = sem teto) e como gravar; o mesmo estado do Dashboard. */
  cap: number | null;
  onCap: (text: string) => void;
  tela: TelaVista;
  onTela: (ligar: boolean) => void;
  /** Concluir (só com o essencial ok): fecha a tela. */
  onConcluir: () => void;
  etapaInicial?: Etapa;
}

/**
 * Primeiros passos (plano 56). Obrigatória (sem "Pular") enquanto faltar o essencial: daemon no ar, um agente achado e uma conta
 * logada. Os opcionais têm chave: desligado não exige nada; ligado exige a verificação antes de "Concluir" (ou se desliga a chave).
 */
export function PrimeirosPassos(p: PrimeirosPassosProps) {
  const { relatorio, cap } = p;
  const [prefs, setPrefs] = useState<Prefs>(() => lerPrefs());
  const [pastaTxt, setPastaTxt] = useState(prefs.pasta);
  const [capTxt, setCapTxt] = useState(cap === null ? "" : String(cap).replace(".", ","));
  const [capErro, setCapErro] = useState(false);
  const [testando, setTestando] = useState("");
  const [repousoErro, setRepousoErro] = useState("");
  useEffect(() => {
    // Veio de um erro de lançamento: leva a vista para a etapa certa.
    if (!p.etapaInicial) return;
    document.querySelector(`[data-testid="etapa-${p.etapaInicial === "opcionais" ? "opcionais" : p.etapaInicial}"]`)?.scrollIntoView?.({ block: "start" });
  }, [p.etapaInicial]);

  const mudar = (f: (x: Prefs) => Prefs) =>
    setPrefs((x) => {
      const n = f(x);
      salvarPrefs(n);
      return n;
    });

  const pendentesEssenciais = relatorio ? essenciaisPendentes(relatorio) : [];
  const essencialOk = !!relatorio && relatorio.essencial_ok;
  // Repouso automático (plano 217): o estado real é o ajuste do daemon (padrão ligado), não a preferência local.
  const [repouso, setRepouso] = useState<AwakeRepouso | null>(null);
  useEffect(() => {
    let vivo = true;
    void new Api(p.cfg)
      .getRepouso()
      .then((r) => vivo && setRepouso(r))
      .catch(() => {});
    return () => {
      vivo = false;
    };
  }, [p.cfg]);
  const ligado = (op: Opcional) => (op.id === "repouso" ? !!repouso?.ligado : op.id === "tela" ? p.tela.fase === "ligada" || p.tela.fase === "ligando" || !!prefs.ligados.tela : !!prefs.ligados[op.id]);
  const ligadoEfetivo = (op: Opcional) => (op.id === "teto" ? !!prefs.ligados.teto || cap !== null : ligado(op));
  const [temContaCodex, setTemContaCodex] = useState(false);
  const ctx = { cap };
  const pend = opcionaisPendentes(ligadoEfetivo, relatorio, prefs, ctx);
  // Sem diagnóstico (daemon anterior à rota, token sem acesso a ela, rede): não há o que bloquear, e a tela precisa ter saída.
  const semDiagnostico = p.fase !== "ok" && p.fase !== "carregando";
  const podeConcluir = (essencialOk || semDiagnostico) && pend.length === 0;

  const itens = relatorio?.items ?? [];
  const doAgente = itens.filter((i) => etapaDoItem(i.id) === "agente");
  const agenteOk = !!relatorio && itens.filter((i) => i.id === "agente").every((i) => i.estado === "ok") && itens.some((i) => i.id === "agente");
  const contaOk = itens.some((i) => i.id === "conta" && i.estado === "ok");

  async function testar(id: string, opts: { keychain?: boolean; pasta?: string }) {
    setTestando(id);
    try {
      await p.reler(opts);
    } finally {
      setTestando("");
    }
  }

  function alternar(op: Opcional, on: boolean) {
    mudar((x) => ({ ...x, ligados: { ...x.ligados, [op.id]: on }, confirmados: on ? x.confirmados : { ...x.confirmados, [op.id]: false } }));
    if (op.id === "tela") p.onTela(on);
    if (op.id === "repouso") {
      const api = new Api(p.cfg);
      setRepousoErro("");
      void api
        .getConfig()
        .then((c) => api.patchConfig({ versao: c.versao, valores: { "sistema.repouso_automatico": on } }))
        .then(() => api.getRepouso())
        .then(setRepouso)
        .catch((e) => {
          // Plano 276: a chave não mudou; diz por quê (em 409 a configuração mudou em outro lugar: relê o estado).
          setRepousoErro(e instanceof ApiError && e.status === 409 ? "A configuração mudou em outro lugar. Reli o estado: tente de novo." : `Não consegui mudar “Manter o Mac acordado”. ${(e as Error).message || "Não consegui falar com o daemon."}`);
          void api.getRepouso().then(setRepouso).catch(() => {});
        });
    }
    if (op.id === "teto" && !on) {
      p.onCap(""); // desligar o teto = sem teto
      setCapTxt("");
    }
  }

  return (
    <main data-testid="primeiros-passos" aria-labelledby="pp-titulo" className="scroll mx-auto flex h-full w-full max-w-[860px] flex-col gap-4 px-4 py-6">
      <header>
        <h1 id="pp-titulo" className="text-[18px] font-semibold">
          Primeiros passos
        </h1>
        <p className="mt-1 text-muted-foreground">
          {essencialOk
            ? "O essencial está pronto. Os opcionais abaixo ligam funções extras; cada um só vale depois de verificado."
            : "Faltam algumas coisas para o Podium abrir sessões. Resolva as marcadas abaixo: esta tela some sozinha quando o essencial estiver pronto."}
        </p>
        {p.fase === "fora_do_ar" && (
          <p role="alert" className="mt-2 text-err">
            Não consegui ler o diagnóstico: {p.mensagem}
          </p>
        )}
        {!essencialOk && pendentesEssenciais.length > 0 && (
          <p data-testid="faltam" className="mt-2 text-[12px] text-muted-foreground">
            Faltam: {pendentesEssenciais.map((i) => i.titulo).join(" · ")}
          </p>
        )}
      </header>

      <Cartao id="agente" numero={1} titulo="Um agente instalado" ok={agenteOk}>
        {!relatorio ? (
          <p className="text-muted-foreground">
            {semDiagnostico ? "Este daemon não oferece o diagnóstico (versão anterior ao plano 56). Reinicie o podiumd quando não houver sessão viva." : "Verificando…"}
          </p>
        ) : (
          <ul className="space-y-2">
            {doAgente.map((i) => (
              <LinhaItem key={i.id} item={i} />
            ))}
          </ul>
        )}
        <div className="mt-3">
          <Button onClick={() => void p.reler()} carregando={p.lendo}>
            Verificar de novo
          </Button>
        </div>
      </Cartao>

      <Cartao id="contas" numero={2} titulo="Uma conta logada" ok={contaOk}>
        <div className="flex max-h-[420px] min-h-[160px] flex-col">
          <ContasView cfg={p.cfg} aoMudar={() => void p.reler()} aoCarregar={(cs) => setTemContaCodex(cs.some((a) => a.provider === "openai"))} />
        </div>
        {relatorio && itens.filter((i) => i.id === "conta").map((i) => <ul key={i.id} className="mt-3"><LinhaItem item={i} cfg={p.cfg} aoCadastrar={() => p.reler()} /></ul>)}
      </Cartao>

      <Cartao id="opcionais" numero={3} titulo="Opcionais" ok={essencialOk && pend.length === 0}>
        <ul className="space-y-3">
          {OPCIONAIS.map((op) => {
            const on = ligadoEfetivo(op);
            const estado = estadoDoOpcional(op, on, relatorio, prefs, ctx);
            const vistos = itensDoOpcional(op, relatorio);
            return (
              <li key={op.id} data-testid={`opc-${op.id}`} data-estado={estado} className="rounded-2xl border border-border p-3">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <div className="font-medium">{op.titulo}</div>
                    <div className="text-muted-foreground">{op.descricao}</div>
                  </div>
                  <div className="flex flex-none items-center gap-2">
                    <Badge className={cn(estado === "pronto" && "text-run", (estado === "negado") && "text-err", estado === "pendente" && "text-wait-text")}>
                      <span aria-hidden="true">{estado === "pronto" ? "✓" : estado === "negado" ? "⚠" : estado === "pendente" ? "?" : "–"}</span>
                      {OPC_ROTULO[estado]}
                    </Badge>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={on}
                      aria-label={`Ligar: ${op.titulo}`}
                      onClick={() => alternar(op, !on)}
                      className={cn("relative h-6 w-11 flex-none rounded-full border border-border transition-colors motion-reduce:transition-none", on ? "bg-primary" : "bg-muted")}
                    >
                      <span aria-hidden="true" className={cn("absolute top-0.5 h-[18px] w-[18px] rounded-full bg-card shadow transition-all motion-reduce:transition-none", on ? "left-[22px]" : "left-0.5")} />
                    </button>
                  </div>
                </div>
                {!on && op.id === "codex" && temContaCodex && relatorio?.items.some((i) => i.id === "codex" && i.estado === "ok") && (
                  <div data-testid="codex-desligado" className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
                    <p className="text-[12px] text-muted-foreground">
                      “Desligado” quer dizer que o Podium ainda não oferece o Codex ao abrir sessões. Você já tem o Codex instalado e uma conta Codex: ligue para usar.
                    </p>
                    <Button variant="primary" onClick={() => alternar(op, true)}>
                      Ligar
                    </Button>
                  </div>
                )}
                {on && (
                  <div className="mt-3 space-y-2 border-t border-border pt-3">
                    <p className="text-[12px] text-muted-foreground">{op.requisito}</p>
                    {vistos.length > 0 && (
                      <ul className="space-y-2">
                        {vistos.map((i) => (
                          <LinhaItem key={i.id} item={i} />
                        ))}
                      </ul>
                    )}
                    {op.id === "cota" && (
                      <Button carregando={testando === "keychain"} onClick={() => void testar("keychain", { keychain: true })}>
                        Testar acesso
                      </Button>
                    )}
                    {op.id === "pastas" && (
                      <form
                        className="flex flex-wrap items-center gap-2"
                        onSubmit={(e) => {
                          e.preventDefault();
                          const pasta = pastaTxt.trim();
                          mudar((x) => ({ ...x, pasta }));
                          void testar("pasta", pasta ? { pasta } : {});
                        }}
                      >
                        <label htmlFor="pp-pasta" className="text-muted-foreground">
                          Pasta a testar
                        </label>
                        <input
                          id="pp-pasta"
                          value={pastaTxt}
                          onChange={(e) => setPastaTxt(e.target.value)}
                          placeholder="~/Documents"
                          className="h-9 w-64 rounded-full border border-border bg-muted px-4"
                        />
                        <Button type="submit" carregando={testando === "pasta"}>
                          Testar acesso
                        </Button>
                      </form>
                    )}
                    {(op.id === "prs" || op.id === "codex") && (
                      <Button carregando={p.lendo} onClick={() => void p.reler()}>
                        Verificar de novo
                      </Button>
                    )}
                    {op.verificacao.tipo === "manual" && (
                      <label className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={!!prefs.confirmados[op.id]}
                          onChange={(e) => mudar((x) => ({ ...x, confirmados: { ...x.confirmados, [op.id]: e.target.checked } }))}
                        />
                        Já configurei o Tailscale e o pareamento
                      </label>
                    )}
                    {op.id === "repouso" && repouso && (
                      <p data-testid="repouso-estado">{!repouso.ligado ? "Desligado." : repouso.rodando ? `Rodando agora (${repouso.ativas} ${repouso.ativas === 1 ? "agente" : "agentes"} trabalhando).` : "Ligado; parado agora porque ninguém está trabalhando."}</p>
                    )}
                    {op.id === "repouso" && repousoErro && (
                      <p role="alert" data-testid="repouso-erro" className="text-err">
                        {repousoErro}
                      </p>
                    )}
                    {op.id === "repouso" && repouso?.erro && (
                      <p role="alert" className="text-err">
                        {repouso.erro}
                      </p>
                    )}
                    {op.id === "tela" && p.tela.fase === "erro" && (
                      <p role="alert" className="text-err">
                        {p.tela.erro}
                      </p>
                    )}
                    {op.id === "teto" && (
                      <form
                        className="flex flex-wrap items-center gap-2"
                        onSubmit={(e) => {
                          e.preventDefault();
                          const r = parseCap(capTxt);
                          if (!r.ok || r.value === null) {
                            setCapErro(true);
                            return;
                          }
                          setCapErro(false);
                          p.onCap(capTxt);
                        }}
                      >
                        <label htmlFor="pp-teto" className="text-muted-foreground">
                          Teto diário (US$)
                        </label>
                        <input
                          id="pp-teto"
                          inputMode="decimal"
                          value={capTxt}
                          onChange={(e) => {
                            setCapTxt(e.target.value);
                            setCapErro(false);
                          }}
                          aria-invalid={capErro || undefined}
                          className="h-9 w-28 rounded-full border border-border bg-muted px-4 tabular-nums"
                        />
                        <Button type="submit">Salvar teto</Button>
                        {capErro && (
                          <span role="alert" className="text-err">
                            Digite um número maior que zero ou desligue o teto.
                          </span>
                        )}
                      </form>
                    )}
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      </Cartao>

      <footer className="flex flex-wrap items-center justify-between gap-3 pb-6">
        <p role="status" data-testid="rodape-status" className="text-[12px] text-muted-foreground">
          {semDiagnostico && pend.length === 0
            ? "Sem diagnóstico não dá para conferir o essencial; você pode fechar esta tela."
            : !essencialOk && !semDiagnostico
            ? "Enquanto faltar o essencial, o Podium não abre sessões."
            : pend.length > 0
              ? `Falta verificar: ${pend.map((o) => o.titulo).join(", ")}. Verifique ou desligue a chave.`
              : "Tudo certo."}
        </p>
        <Button variant="primary" disabled={!podeConcluir} onClick={p.onConcluir}>
          Concluir
        </Button>
      </footer>
    </main>
  );
}
