import { useCallback, useEffect, useRef, useState } from "react";
import type { Account, Agent, Effort, Session } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { MedidorEsforco, IconeAlerta } from "@/components/chat/IconesMenu";
import { ajustarEsforco, descricaoModelo, ESFORCO_AVISO, ESFORCO_ROTULO, esforcosDoModelo, modeloPadrao, modelosDoAgente, rotuloModelo, useCatalogoModelos } from "@/lib/modelos";
import { useAccounts } from "@/hooks/useAccounts";
import { AGENTE_ROTULO, PROVEDOR_DO_AGENTE } from "@/lib/accounts";
import { AREA_PADRAO } from "@/lib/sessions";
import { caminhoValido } from "@/lib/pastas";
import { contaPreEscolhida, ehPastaPessoal, pastasRecentes } from "@/lib/novaSessao";
import { etapaDoErroDeLancamento } from "@/lib/setup";
import { setasNoGrupo } from "@/lib/radios";
import { cn } from "@/lib/cn";
import { AgentIcon } from "./AgentIcon";
import { CotaDaConta } from "./CotaDaConta";
import { PastaProjeto } from "./PastaProjeto";
import { Modal } from "./Modal";
import { Button } from "./ui";

/** Orçamento digitado (US$, aceita vírgula): número > 0 e <= 100000, ou null se vazio/inválido. */
export function orcamentoValido(txt: string): number | null {
  const n = Number(txt.trim().replace(",", "."));
  return txt.trim() !== "" && Number.isFinite(n) && n > 0 && n <= 100_000 ? n : null;
}

const PASSOS = ["Conta", "Agente e opções", "Pasta do projeto"] as const;
type Passo = 1 | 2 | 3;

/** Plano 13: escolhas de uma sessão existente para pré-preencher o diálogo (sem conversa, título, orçamento, papel nem parent). */
export interface InicialNovaSessao {
  account: string;
  agent: Agent;
  model: string;
  effort: Effort;
  folder: string;
  modo: "chat" | "terminal";
}

interface Props {
  inicial?: InicialNovaSessao;
  /** Plano 238: sessões já conhecidas; delas saem as pastas recentes e a conta pré-escolhida. */
  sessoes?: Session[];
  cfg: DaemonConfig;
  onClose: () => void;
  onCreated: (s: Session) => void;
  /** Sem conta (ou sem conta do agente desejado): leva o dono à aba Contas, onde se cadastra. */
  onIrParaContas?: () => void;
  /** Plano 56: erro de ambiente (agente não encontrado, 424) leva aos Primeiros passos, na etapa certa. */
  onAbrirPassos?: () => void;
  /** Injetável nos testes (minutos de cache). */
  now?: () => Date;
}

export function NewSessionDialog({ inicial, sessoes, cfg, onClose, onCreated, onIrParaContas, onAbrirPassos, now = () => new Date() }: Props) {
  const { items, state, message, reload } = useAccounts(cfg, true);
  const [passo, setPasso] = useState<Passo>(1);
  const [account, setAccount] = useState(inicial?.account ?? "");
  const [avisoInicial, setAvisoInicial] = useState("");
  const inicialAplicada = useRef(false);
  const [focarAbrir, setFocarAbrir] = useState(false);
  const [agent, setAgent] = useState<Agent>(inicial?.agent ?? "claude"); // Claude Code é sempre o padrão; conta OpenAI troca para Codex
  const catalogo = useCatalogoModelos(); // plano 59A: a lista de modelos vem do daemon, não do app
  const [modeloEscolhido, setModelo] = useState(inicial?.model ?? ""); // "" = o primeiro do agente
  const modelos = modelosDoAgente(catalogo, agent);
  const semCatalogo = modelos.length === 0; // daemon antigo/ainda sem lista: o dono digita o modelo (o app não guarda lista própria)
  const [emChat, setEmChat] = useState(() => (inicial ? inicial.modo === "chat" : true)); // plano 67C: chat é o padrão (só Claude): marcado = o corpo NÃO leva `mode` e o daemon escolhe (cai para terminal se o claude não fala o protocolo, em vez de 424); a escolha fica para a próxima vez
  const model = semCatalogo ? modeloEscolhido.trim() : (modelos.find((m) => m.id === modeloEscolhido)?.id ?? modeloPadrao(modelos, agent, emChat)); // plano 87: Sonnet no chat
  const [orcamento, setOrcamento] = useState(""); // US$ opcional; vazio = sem orçamento
  const [esforcoEscolhido, setEffort] = useState<Effort>(inicial?.effort ?? "medium");
  // Plano 14: só valem os esforços do modelo; se o modelo não aceita o escolhido, vale o maior aceito abaixo (a escolha do dono fica guardada).
  const esforcosAceitos = esforcosDoModelo(model);
  const { effort, ajustado: esforcoAjustado } = ajustarEsforco(esforcoEscolhido, esforcosAceitos);
  const [title, setTitle] = useState("");
  const [folder, setFolder] = useState(inicial?.folder || ""); // plano 238: nunca "~" como padrão silencioso
  const [confirmaHome, setConfirmaHome] = useState(false);
  const recentes = pastasRecentes(sessoes ?? []);
  const preAplicada = useRef(false);
  const [comoOrquestradora, setComoOrquestradora] = useState(false); // plano 71: nasce orquestradora, sem pedido de permissão
  const [usarWorktree, setUsarWorktree] = useState(false); // desmarcada: worktree só quando o dono pede
  const [leveEscolhida, setLeveEscolhida] = useState<boolean | null>(null); // plano 87: null = o padrão (ligada no chat, salvo orquestradora; no terminal nasce desligada)
  const [maisOpcoes, setMaisOpcoes] = useState(false); // worktree e título ficam recolhidos
  const conversaLeve = agent === "claude" && (leveEscolhida ?? (emChat && !comoOrquestradora)); // Codex não tem o modo enxuto
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const [erroAmbiente, setErroAmbiente] = useState(""); // o texto do erro que é de ambiente (some junto quando o erro muda)
  // Uma chave por abertura do diálogo: duplo clique ou nova tentativa não cria duas sessões.
  const chave = useRef(crypto.randomUUID());
  // Erro de rede: a requisição pode ter chegado ao daemon, então a retentativa usa a mesma chave. Erro definitivo
  // (400/429/…) ou corpo diferente: o dono pode ter mudado conta ou pasta e a mesma chave daria 409; vai chave nova.
  const ultimoCorpo = useRef("");
  const agora = now();

  const enviandoRef = useRef(false);
  enviandoRef.current = enviando;
  const passoRef = useRef<Passo>(1);
  passoRef.current = passo;
  const caixa = useRef<HTMLDivElement>(null);

  /** Foca o primeiro controle do passo atual (ou a própria caixa enquanto as contas carregam). */
  const focarInicio = useCallback((soSeSemFoco: boolean) => {
    const c = caixa.current;
    if (!c) return;
    const ae = document.activeElement;
    if (soSeSemFoco && ae && ae !== c && c.contains(ae)) return;
    const p = passoRef.current;
    const alvo = c.querySelector<HTMLElement>(`[data-passo="${p}"] [role="radio"]:not([disabled]), [data-passo="${p}"] [role="combobox"], [data-passo="${p}"] select:not([disabled]), [data-passo="${p}"] input:not([disabled])`);
    (alvo ?? c).focus();
  }, []);

  // Esc, foco preso e foco devolvido: Modal/useDialog (que respeita a tecla já tratada pelo autocompletar da pasta).

  useEffect(() => {
    // Plano 13: vindo de uma sessão existente, o foco vai ao botão de criar (Enter abre).
    const abrir = focarAbrir && passo === 3 ? caixa.current?.querySelector<HTMLElement>("[data-abrir]:not([disabled])") : null;
    if (abrir) abrir.focus();
    else focarInicio(false);
  }, [passo, focarInicio, focarAbrir]);
  useEffect(() => {
    if (state === "ok") focarInicio(true); // as contas chegaram: o foco vai para a primeira, se o dono ainda não mexeu em nada
  }, [state, focarInicio]);

  // Plano 13: com as contas carregadas, confere a origem. Tudo válido: vai direto à revisão (último passo);
  // conta que não existe mais: limpa a escolha e fica no passo 1 com aviso.
  useEffect(() => {
    if (!inicial || state !== "ok" || inicialAplicada.current) return;
    inicialAplicada.current = true;
    const c = items.find((x) => x.id === inicial.account);
    if (!c) {
      setAccount("");
      setAvisoInicial("A conta da sessão de origem não existe mais. Escolha outra conta.");
      return;
    }
    const ag: Agent = c.provider === PROVEDOR_DO_AGENTE.codex ? "codex" : "claude";
    if (ag !== inicial.agent) {
      setAvisoInicial("O agente da sessão de origem não combina com a conta. Confira as opções.");
      escolherConta(c);
      setPasso(2);
      return;
    }
    setPasso(3); // a pasta inválida é apontada pelo próprio passo 3 (botão desabilitado com a explicação)
    setFocarAbrir(true);
  }, [inicial, state, items]); // eslint-disable-line react-hooks/exhaustive-deps

  // Plano 238: sem origem, pré-seleciona a conta; com uma conta só, pula o passo 1.
  useEffect(() => {
    if (inicial || !sessoes || state !== "ok" || preAplicada.current || items.length === 0) return;
    preAplicada.current = true;
    const id = contaPreEscolhida(items, sessoes ?? []);
    const c = items.find((x) => x.id === id);
    if (!c) return;
    escolherConta(c);
    if (items.length === 1) setPasso(2);
  }, [inicial, state, items]); // eslint-disable-line react-hooks/exhaustive-deps

  const contaEscolhida = items.find((c) => c.id === account);
  const faltaOrcamento = orcamento.trim() !== "" && orcamentoValido(orcamento) === null ? "O orçamento deve ser um valor em dólares maior que 0 (ou deixe vazio)." : "";
  const faltasPasso: Record<Passo, string> = {
    1: account ? "" : "Para continuar, escolha a conta.",
    2: !model ? "Para continuar, digite o modelo (o daemon ainda não enviou a lista; reiniciar o podiumd a traz)." : faltaOrcamento,
    3: faltaOrcamento || (caminhoValido(folder) && folder.trim() !== "" ? "" : "Para abrir, digite a pasta do projeto (começa por ~ ou /)."),
  };
  const falta = faltasPasso[passo];

  function escolherConta(a: Account) {
    setAccount(a.id);
    // O agente segue o provedor da conta: OpenAI => Codex, Anthropic => Claude Code (que é o padrão).
    const ag: Agent = a.provider === PROVEDOR_DO_AGENTE.codex ? "codex" : "claude";
    if (ag !== agent) {
      setAgent(ag);
      setModelo("");
    }
  }

  /** Plano 238: "~" inteiro só abre depois de o dono confirmar. */
  function pedirCriar(caminho: string, nova = false) {
    if (ehPastaPessoal(caminho) && !confirmaHome) {
      setConfirmaHome(true);
      return;
    }
    void criar(caminho, nova);
  }

  async function criar(caminho: string, nova = false) {
    if (enviandoRef.current || !account) return;
    setEnviando(true);
    setErro("");
    const usd = orcamentoValido(orcamento);
    const corpo = { title: title.trim(), area: AREA_PADRAO, agent, model, effort, account, folder: caminho, orchestrator: comoOrquestradora, parent_id: null, worktree: usarWorktree, ...(agent === "claude" && !emChat ? { mode: "terminal" as const } : {}), ...(conversaLeve ? { lean: true, skills: false } : {}), ...(nova ? { create_folder: true } : {}), ...(usd !== null ? { budget_usd: usd } : {}) };
    const json = JSON.stringify(corpo);
    if (ultimoCorpo.current !== json) chave.current = crypto.randomUUID();
    ultimoCorpo.current = json;
    try {
      const s = await new Api(cfg).createSession(corpo, chave.current);
      onCreated(s);
    } catch (e) {
      const err = e as ApiError;
      if (err.status !== 0) chave.current = crypto.randomUUID();
      if (etapaDoErroDeLancamento(err)) setErroAmbiente(err.message);
      setErro(
        err.status === 429
          ? `${err.message} Volte e escolha outra conta, ou espere a cota renovar.`
          : err.status === 0
            ? "Não consegui falar com o daemon. Tente de novo."
            : err.message,
      );
      setEnviando(false);
    }
  }

  /** Botão "Abrir sessão": confere no daemon que a pasta existe (e já vem expandida, sem ~) antes de criar. */
  async function abrirPeloBotao() {
    if (falta || enviando) return;
    setErro("");
    if (ehPastaPessoal(folder) && !confirmaHome) {
      setConfirmaHome(true);
      return;
    }
    try {
      const r = await new Api(cfg).completePath(folder);
      if (r.valid) void criar(r.resolved);
      else void criar(folder.trim().replace(/\/+$/, ""), true); // pasta nova: criada pelo daemon (a etapa já mostrou o aviso)
    } catch (e) {
      const err = e as ApiError;
      setErro(err.status === 403 ? "Só é possível escolher pastas dentro da sua pasta pessoal." : err.status === 0 ? "Não consegui falar com o daemon. Tente de novo." : err.message);
    }
  }

  function avancar() {
    if (falta || passo === 3) return;
    setErro("");
    setAvisoInicial("");
    setPasso((passo + 1) as Passo);
  }
  function voltar() {
    if (passo === 1 || enviando) return;
    setErro("");
    setPasso((passo - 1) as Passo);
  }

  const campo = "h-9 w-full rounded-full border border-border bg-muted px-4 text-foreground placeholder:text-muted-foreground";
  return (
    <Modal
      tamanho="md"
      caixaRef={caixa}
      bloqueado={enviando}
      titulo="Nova sessão"
      onClose={onClose}
      aviso={falta ? <span id="ns-faltas">{falta}</span> : undefined}
      esquerda={
        <Button variant="ghost" disabled={enviando} onClick={onClose}>
          Cancelar
        </Button>
      }
      direita={
        <>
          {passo > 1 && (
            <Button variant="outline" disabled={enviando} onClick={voltar}>
              Voltar
            </Button>
          )}
          {passo < 3 ? (
            <Button variant="primary" disabled={falta !== ""} aria-describedby={falta ? "ns-faltas" : undefined} onClick={avancar}>
              Continuar
            </Button>
          ) : (
            <Button variant="primary" data-abrir disabled={falta !== "" || enviando} aria-describedby={falta ? "ns-faltas" : undefined} onClick={() => void abrirPeloBotao()}>
              {enviando ? "Abrindo…" : "Abrir sessão"}
            </Button>
          )}
        </>
      }
    >
      <ol aria-label="Passos" className="mb-3 flex items-center gap-3 text-[11px]">
        {PASSOS.map((nome, i) => {
          const atual = passo === i + 1;
          return (
            <li key={nome} aria-current={atual ? "step" : undefined} className={cn("flex items-center gap-1.5", atual ? "font-semibold text-foreground" : "text-muted-foreground")}>
              <span aria-hidden="true" className={cn("h-1.5 rounded-full", atual ? "w-4 bg-primary" : i + 1 < passo ? "w-1.5 bg-primary/60" : "w-1.5 bg-border")} />
              {atual ? `${i + 1}. ${nome}` : <span className="sr-only">{`${i + 1}. ${nome}`}</span>}
            </li>
          );
        })}
      </ol>

      {/* o fieldset tem min-inline-size: min-content por padrão: sem min-w-0 o texto com truncate alarga o diálogo (rolagem horizontal) */}
      {passo === 1 && (
        <fieldset data-passo="1" className="min-w-0">
          <legend className="mb-1 max-w-full whitespace-normal break-words text-[12px] text-muted-foreground">Com qual conta você quer trabalhar? Passe o mouse no uso para ver as janelas e a renovação.</legend>
          {state === "carregando" && <p role="status" className="text-muted-foreground">Consultando as contas…</p>}
          {state === "erro" && (
            <p role="alert" className="text-err">
              {message} <Button variant="ghost" onClick={() => void reload()}>Tentar de novo</Button>
            </p>
          )}
          {state === "ok" && items.length === 0 && (
            <p className="text-muted-foreground">
              Nenhuma conta cadastrada.{" "}
              {onIrParaContas ? (
                <Button
                  variant="ghost"
                  className="underline"
                  onClick={() => {
                    onClose();
                    onIrParaContas();
                  }}
                >
                  Cadastre uma na aba Contas
                </Button>
              ) : (
                <>Cadastre uma na aba Contas.</>
              )}
            </p>
          )}
          <div role="radiogroup" aria-label="Conta" onKeyDown={setasNoGrupo} className="flex flex-col gap-1">
            {(Object.keys(AGENTE_ROTULO) as Agent[]).map((ag) => {
              const doGrupo = items.filter((a) => a.provider === PROVEDOR_DO_AGENTE[ag]);
              if (doGrupo.length === 0) return null;
              return (
                <div key={ag} role="presentation" data-grupo={ag} className="flex flex-col gap-1">
                  <div data-testid={`ns-grupo-${ag}`} className="mt-1 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground first:mt-0">
                    <AgentIcon agent={ag} />
                    {AGENTE_ROTULO[ag]}
                  </div>
                  {doGrupo.map((a) => {
                    const on = account === a.id;
                    return (
                      <button
                        key={a.id}
                        type="button"
                        role="radio"
                        aria-checked={on}
                        onClick={() => escolherConta(a)}
                        className={cn(
                          "flex min-h-9 flex-col items-start gap-0.5 rounded-xl border px-3 py-2 text-left",
                          on ? "border-foreground/50 bg-muted" : "border-border hover:bg-muted/60",
                        )}
                      >
                        <CotaDaConta
                          a={a}
                          agora={agora}
                          resumo
                          rotulo={
                            <>
                              <span aria-hidden="true" data-testid="conta-radio" className={cn("flex h-3.5 w-3.5 flex-none items-center justify-center rounded-full border", on ? "border-primary" : "border-muted-foreground/60")}>
                                {on && <span className="h-2 w-2 rounded-full bg-primary" />}
                              </span>
                              <span className="truncate font-medium">{a.name}</span>
                            </>
                          }
                        />
                      </button>
                    );
                  })}
                </div>
              );
            })}
          </div>
        </fieldset>
      )}

      {passo === 2 && (
        <div data-passo="2">
          <div className="grid grid-cols-2 gap-x-3 gap-y-2.5">
            <label className="text-[12px] text-muted-foreground">
              Modelo
              {semCatalogo ? (
                <input value={modeloEscolhido} onChange={(e) => setModelo(e.target.value)} placeholder="ex.: claude-opus-5-5" autoCapitalize="none" spellCheck={false} className={cn(campo, "mt-1")} />
              ) : (
                <select value={model} onChange={(e) => setModelo(e.target.value)} className={cn(campo, "mt-1")}>
                  {modelos.map((m) => <option key={m.id} value={m.id}>{m.label ?? m.id}</option>)}
                </select>
              )}
            </label>

            <label className="text-[12px] text-muted-foreground">
              Esforço
              <select value={effort} onChange={(e) => setEffort(e.target.value as Effort)} className={cn(campo, "mt-1")}>
                {esforcosAceitos.map((x) => <option key={x} value={x}>{ESFORCO_ROTULO[x]}{ESFORCO_AVISO[x] ? ` (${ESFORCO_AVISO[x]})` : ""}</option>)}
              </select>
            </label>
          </div>
          {esforcoAjustado && <p role="status" data-testid="ns-aviso-esforco" className="mt-1.5 text-[11px] text-muted-foreground">Esforço ajustado para {ESFORCO_ROTULO[effort]}: este modelo não aceita {ESFORCO_ROTULO[esforcoEscolhido]}.</p>}
          <p className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11.5px] text-muted-foreground">
            {model && (
              <span className="inline-flex items-center gap-1.5">
                <AgentIcon agent={agent} className="h-3.5 w-3.5" />
                {descricaoModelo(model) ?? model}
              </span>
            )}
            <span className="inline-flex items-center gap-1.5">
              <MedidorEsforco nivel={effort} />
              {ESFORCO_ROTULO[effort]}
            </span>
            {ESFORCO_AVISO[effort] && (
              <span className="inline-flex items-center gap-1 text-aviso-texto">
                <IconeAlerta className="h-3 w-3" />
                {ESFORCO_AVISO[effort]}
              </span>
            )}
          </p>
          <p data-testid="ns-dica-esforco" className="mt-1.5 text-[11px] text-muted-foreground">
            Esforço maior pensa mais antes de responder: resolve coisas mais difíceis, mas demora e custa mais. Na dúvida, deixe como está.
          </p>
          {contaEscolhida && (
            <p className="mt-1.5 text-[11px] text-muted-foreground">
              <AgentIcon agent={agent} className="mr-1 inline h-3.5 w-3.5 align-text-bottom" /><span data-testid="ns-agente">{AGENTE_ROTULO[agent]}</span> é o agente da conta {contaEscolhida.name} ({contaEscolhida.provider}). Para outro agente, volte e escolha outra conta.
            </p>
          )}

          {agent === "claude" && (
            <div className="mt-3 flex items-start gap-2 rounded-2xl bg-superficie-3 px-3 py-2">
              <input id="ns-leve" type="checkbox" checked={conversaLeve} onChange={(e) => setLeveEscolhida(e.target.checked)} className="mt-0.5 h-4 w-4" />
              <label htmlFor="ns-leve" className="text-[12px]">
                <span className="font-medium text-foreground">Conversa leve: sem skills e conectores, mais barata</span>
                <span className="block text-muted-foreground">Cada resposta carrega cerca de um terço menos de contexto fixo (as skills e os conectores ficam de fora da conversa). Desmarque se a conversa precisa das suas skills ou dos conectores (Drive, Docs…).</span>
              </label>
            </div>
          )}

          <button
            type="button"
            aria-expanded={maisOpcoes}
            aria-controls="ns-mais"
            onClick={() => setMaisOpcoes((v) => !v)}
            className="mt-3 inline-flex min-h-9 items-center gap-1.5 rounded-full px-2 text-[12px] text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <span aria-hidden="true" className={cn("inline-block transition-transform motion-reduce:transition-none", maisOpcoes && "rotate-90")}>›</span>
            Mais opções
            {(comoOrquestradora || usarWorktree || (!emChat && agent === "claude") || title.trim() !== "" || orcamento.trim() !== "") && !maisOpcoes && <span className="text-[11px] text-foreground">· em uso</span>}
          </button>
          {maisOpcoes && (
            <div id="ns-mais" className="mt-1 flex flex-col gap-2.5">
              <div className="flex items-start gap-2 rounded-2xl bg-superficie-3 px-3 py-2">
                <input id="ns-orquestradora" type="checkbox" checked={comoOrquestradora} onChange={(e) => setComoOrquestradora(e.target.checked)} className="mt-0.5 h-4 w-4" />
                <label htmlFor="ns-orquestradora" className="text-[12px]">
                  <span className="font-medium text-foreground">Criar como orquestradora</span>
                  <span className="block text-muted-foreground">Planeja e delega o trabalho a executoras, sem executar. Nasce já orquestradora, sem pedir permissão depois.</span>
                </label>
              </div>
              {agent === "claude" && (
                <div className="flex items-start gap-2 rounded-2xl bg-superficie-3 px-3 py-2">
                  <input id="ns-chat" type="checkbox" checked={!emChat} onChange={(e) => setEmChat(!e.target.checked)} className="mt-0.5 h-4 w-4" />
                  <label htmlFor="ns-chat" className="text-[12px]">
                    <span className="font-medium text-foreground">Abrir como terminal</span>
                    <span className="block text-muted-foreground">Por padrão a sessão abre como chat (mensagens, ferramentas e diffs). Marque para abrir direto no terminal.</span>
                  </label>
                </div>
              )}
              <div className="flex items-start gap-2 rounded-2xl bg-superficie-3 px-3 py-2">
                <input id="ns-worktree" type="checkbox" checked={usarWorktree} onChange={(e) => setUsarWorktree(e.target.checked)} className="mt-0.5 h-4 w-4" />
                <label htmlFor="ns-worktree" className="text-[12px]">
                  <span className="font-medium text-foreground">Usar worktree</span>
                  <span className="block text-muted-foreground">
                    Cópia isolada do repositório (<code>.claude/worktrees/…</code>, branch <code>podium/…</code> a partir de origin/main), sem mexer na pasta principal. Exige repositório git.
                  </span>
                </label>
              </div>
              <label className="block text-[12px] text-muted-foreground">
                Título (opcional)
                <input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      avancar();
                    }
                  }}
                  className={cn(campo, "mt-1")}
                />
              </label>
              <label className="block text-[12px] text-muted-foreground">
                Orçamento em US$ (opcional)
                <input
                  value={orcamento}
                  onChange={(e) => setOrcamento(e.target.value)}
                  inputMode="decimal"
                  placeholder="ex.: 5"
                  aria-describedby="ns-orcamento-dica"
                  className={cn(campo, "mt-1")}
                />
                <span id="ns-orcamento-dica" className="mt-1 block text-[11px]">
                  Aos 80% o daemon avisa; aos 100% manda a sessão registrar o estado e parar no fim do turno, sem matá-la.
                </span>
              </label>
            </div>
          )}
        </div>
      )}

      {passo === 3 && (
        <div data-passo="3">
          <p data-testid="ns-resumo" className="mb-2 truncate text-[12px] text-muted-foreground">
            {contaEscolhida?.name} · {AGENTE_ROTULO[agent]} · {rotuloModelo(model)}
          </p>
          <label htmlFor="ns-pasta" className="mb-1 block text-[12px] text-muted-foreground">Pasta do projeto</label>
          {recentes.length > 0 && (
            <div data-testid="ns-recentes" className="mb-2 flex flex-wrap items-center gap-1.5">
              <span className="text-[11px] text-muted-foreground">Recentes:</span>
              {recentes.map((r) => (
                <button
                  key={r}
                  type="button"
                  title={r}
                  disabled={enviando}
                  onClick={() => {
                    setFolder(r);
                    setConfirmaHome(false);
                  }}
                  className="max-w-[16rem] truncate rounded-full border border-border px-2.5 py-1 text-[12px] hover:bg-muted"
                >
                  {r.split("/").filter(Boolean).pop() ?? r}
                </button>
              ))}
            </div>
          )}
          <PastaProjeto cfg={cfg} value={folder} onChange={(v) => { setFolder(v); setConfirmaHome(false); }} onConfirmar={(c, nova) => pedirCriar(c, nova)} desabilitado={enviando} />
        </div>
      )}

      {confirmaHome && passo === 3 && (
        <div role="alertdialog" aria-label="Confirmar pasta pessoal" className="mt-3 rounded-2xl border border-aviso-borda bg-aviso px-3 py-2">
          <p>O agente verá todos os seus arquivos (a pasta pessoal inteira). Abrir a sessão em ~ mesmo assim?</p>
          <div className="mt-2 flex gap-2">
            <Button variant="outline" disabled={enviando} onClick={() => void abrirPeloBotao()}>
              Abrir em ~ mesmo assim
            </Button>
            <Button variant="ghost" disabled={enviando} onClick={() => setConfirmaHome(false)}>
              Escolher outra pasta
            </Button>
          </div>
        </div>
      )}

      {avisoInicial && !erro && <p role="status" className="mt-3 text-[12px] text-muted-foreground">{avisoInicial}</p>}

      {erro && (
        <div role="alert" className="mt-3 rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
          <p>{erro}</p>
          {onAbrirPassos && erro === erroAmbiente && (
            <Button
              className="mt-2"
              onClick={() => {
                onClose();
                onAbrirPassos();
              }}
            >
              Abrir Primeiros passos
            </Button>
          )}
        </div>
      )}
    </Modal>
  );
}
