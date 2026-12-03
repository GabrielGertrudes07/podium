// Painel de artifacts (plano 67d): fica à direita da conversa (no lugar da coluna Executoras), com abas, Prévia|Código, versões,
// copiar caminho e abrir no navegador (só no app instalado). Expande para mais largura e fecha; fechado, só reabre por clique num chip.
import { FaixaRolavel } from "../FaixaRolavel";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { useAjustePopover } from "@/hooks/useFlutuante";
import { ehElectron } from "@/lib/ambiente";
import { paginaParaNavegador } from "@/lib/artifacts/srcdoc";
import { baixarArquivo, blobDoConteudo, nomeDoDownload } from "@/lib/artifacts/baixar";
import { versaoMostrada } from "@/lib/artifacts/registro";
import type { DaemonConfig } from "@/lib/api";
import { Api } from "@/lib/api";
import { useArtifacts } from "./ArtifactsProvider";
import { VistaArtifact } from "./VistaArtifact";
import { PainelPreviaApp } from "@/components/previa/PainelPreviaApp";

const LARGURA_ESTREITA = 460;

/** Nome longo cortado no MEIO ("plano-pr…-brasil.md"), para a extensão e o fim continuarem visíveis. */
export function nomeNoMeio(nome: string, max = 28): string {
  if (nome.length <= max) return nome;
  const fim = Math.ceil((max - 1) * 0.45);
  return `${nome.slice(0, max - 1 - fim)}…${nome.slice(nome.length - fim)}`;
}

const svgCls = { viewBox: "0 0 24 24", width: 16, height: 16, fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round", "aria-hidden": true } as const;
const IconeOlho = () => (<svg {...svgCls}><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></svg>);
const IconeCodigo = () => (<svg {...svgCls}><path d="m8 7-5 5 5 5M16 7l5 5-5 5" /></svg>);
const IconeExpandir = ({ recolher }: { recolher: boolean }) => (<svg {...svgCls}>{recolher ? <path d="M9 4v5H4M15 4v5h5M9 20v-5H4M15 20v-5h5" /> : <path d="M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7" />}</svg>);
const IconeFechar = () => (<svg {...svgCls}><rect x="3" y="4" width="18" height="16" rx="2" /><path d="M15 4v16" /></svg>);

const btnIcone = "flex min-h-[44px] min-w-[44px] items-center justify-center rounded-full hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[30px] md:min-w-[30px]";

interface ItemMenu {
  rotulo: string;
  testid?: string;
  acao: () => void;
}

/** Menu suspenso simples (botão + itens role=menuitem); Esc e clique fora fecham. */
function Menu({ rotuloBotao, conteudo, itens, className, titulo }: { rotuloBotao: string; conteudo: ReactNode; itens: ItemMenu[]; className?: string; titulo?: string }) {
  const [aberto, setAberto] = useState(false);
  const raizMenu = useRef<HTMLDivElement>(null);
  const botaoMenu = useRef<HTMLButtonElement>(null);
  const painelMenu = useRef<HTMLDivElement>(null);
  const ajuste = useAjustePopover(aberto, painelMenu, botaoMenu, { alinhar: "fim", preferir: "abaixo" }); // plano 274: cabe na janela
  const id = useId();
  useEffect(() => {
    if (!aberto) return;
    const fora = (e: MouseEvent) => {
      if (raizMenu.current && !raizMenu.current.contains(e.target as Node)) setAberto(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setAberto(false);
    document.addEventListener("mousedown", fora);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", fora);
      document.removeEventListener("keydown", esc);
    };
  }, [aberto]);
  return (
    <div ref={raizMenu} className="relative">
      <button ref={botaoMenu} type="button" aria-label={rotuloBotao} title={titulo ?? rotuloBotao} aria-haspopup="menu" aria-expanded={aberto} aria-controls={aberto ? id : undefined} onClick={() => setAberto((v) => !v)} className={className}>
        {conteudo}
      </button>
      {aberto && (
        <div
          ref={painelMenu}
          id={id}
          role="menu"
          aria-label={rotuloBotao}
          style={{ maxHeight: Number.isFinite(ajuste.alturaMax) ? ajuste.alturaMax : undefined, transform: ajuste.dx ? `translateX(${ajuste.dx}px)` : undefined }}
          className={cn("absolute right-0 z-30 min-w-[190px] max-w-[calc(100vw-1rem)] overflow-y-auto rounded-xl border border-border bg-card p-1 shadow-lg", ajuste.vertical === "abaixo" ? "top-full mt-1" : "bottom-full mb-1")}
        >
          {itens.map((i) => (
            <button key={i.rotulo} type="button" role="menuitem" data-testid={i.testid} onClick={() => { setAberto(false); i.acao(); }} className="flex min-h-[44px] w-full items-center rounded-lg px-3 text-left text-[13px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">
              {i.rotulo}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

interface Props {
  cfg: DaemonConfig;
  sessionId: string;
  /** Plano 67E: dentro da folha em tela cheia do celular (sem Expandir; o texto da preferência fala de "folha"). */
  celular?: boolean;
}

export function PainelArtifact({ cfg, sessionId, celular = false }: Props) {
  const arts = useArtifacts();
  const painel = arts.painelDe(sessionId);
  const [visao, setVisao] = useState<"previa" | "codigo">("previa");
  const [aviso, setAviso] = useState<string | null>(null);
  const [estreito, setEstreito] = useState(false);
  const raiz = useRef<HTMLElement>(null);
  // O <aside> só existe com o painel aberto e uma versão ativa: observa quando isso muda, não a cada render.
  const visivel = painel.aberto && !!painel.ativa && !!arts.registroDe(sessionId, painel.ativa);
  useEffect(() => {
    const el = raiz.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver((es) => setEstreito((es[0]?.contentRect.width ?? 999) < LARGURA_ESTREITA));
    ro.observe(el);
    return () => ro.disconnect();
  }, [visivel]);
  const reg = painel.ativa ? arts.registroDe(sessionId, painel.ativa) : undefined;
  if (painel.aberto && painel.previaApp) return <PainelPreviaApp url={painel.previaApp} onFechar={() => arts.abrirPreviaApp(sessionId, null)} />; // plano 180
  if (!painel.aberto || !reg) return null;
  const versao = versaoMostrada(reg, painel);
  const ultima = reg.versoes[reg.versoes.length - 1];
  const podeCodigo = reg.type !== "image";

  const copiarConteudo = async () => {
    setAviso(null);
    try {
      if (reg.type === "image") return await copiar();
      const c = await new Api(cfg).artifact(sessionId, reg, versao === ultima ? undefined : versao);
      await navigator.clipboard.writeText(c.tipo === "image" ? reg.path : c.texto);
      setAviso("Conteúdo copiado.");
    } catch {
      setAviso("Não consegui copiar o conteúdo.");
    }
  };

  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(reg.path);
      setAviso("Caminho copiado.");
    } catch {
      setAviso("Não consegui copiar; o caminho está no título da aba.");
    }
  };

  const baixar = async () => {
    setAviso(null);
    try {
      const c = await new Api(cfg).artifact(sessionId, reg, versao === ultima ? undefined : versao);
      baixarArquivo(nomeDoDownload(reg.title, c.tipo), blobDoConteudo(c));
    } catch (e) {
      setAviso(e instanceof Error ? e.message : "Não consegui baixar.");
    }
  };

  const todos = Object.values(arts.estado.registros[sessionId] ?? {});

  const abrirNoNavegador = async () => {
    setAviso(null);
    try {
      const c = await new Api(cfg).artifact(sessionId, reg, versao === ultima ? undefined : versao);
      if (c.tipo !== "html" && c.tipo !== "svg") return;
      const r = await window.podium?.abrirArtifact?.(reg.title, paginaParaNavegador(c.tipo, c.texto, reg.title));
      if (r && !r.ok) setAviso(r.erro);
    } catch (e) {
      setAviso(e instanceof Error ? e.message : "Não consegui abrir no navegador.");
    }
  };

  const navegavel = ehElectron() && (reg.type === "html" || reg.type === "svg");
  const itensCopiar: ItemMenu[] = [
    { rotulo: "Copiar conteúdo", testid: "artifact-copiar-conteudo", acao: () => void copiarConteudo() },
    { rotulo: "Baixar", testid: "artifact-baixar", acao: () => void baixar() },
    { rotulo: "Copiar caminho", testid: "artifact-copiar-caminho", acao: () => void copiar() },
  ];
  // Painel estreito: o que não cabe vai para o menu "⋯". O celular (folha) não tem Preferências por perto: a chave fica aqui.
  const itensMais: ItemMenu[] = [
    ...(estreito ? [...itensCopiar, ...(celular ? [] : [{ rotulo: painel.expandido ? "Recolher painel" : "Expandir painel", acao: () => arts.expandir(sessionId) }])] : []),
    ...(navegavel ? [{ rotulo: "Abrir no navegador", testid: "artifact-navegador", acao: () => void abrirNoNavegador() }] : []),
    ...(celular ? [{ rotulo: `${arts.abrirSozinho ? "Desligar" : "Ligar"}: abrir a folha sozinha na primeira prévia grande`, acao: () => arts.definirAbrirSozinho(!arts.abrirSozinho) }] : []),
  ];

  return (
    <aside ref={raiz} aria-label="Prévia" data-testid="painel-artifact" data-estreito={estreito ? "true" : "false"} data-expandido={painel.expandido ? "true" : "false"} className="flex min-h-0 min-w-0 flex-1 flex-col bg-background">
      {painel.abas.length > 1 && (
        <FaixaRolavel role="tablist" aria-label="Artifacts abertos" externoClassName="flex-none border-b border-border" className="scroll-x flex items-center gap-1 px-2 pt-1.5">
          {painel.abas.map((id) => {
            const r = arts.registroDe(sessionId, id);
            if (!r) return null;
            const ativa = id === painel.ativa;
            return (
              <div key={id} className={cn("flex min-w-0 max-w-[200px] items-center rounded-t-[10px] border border-b-0 text-[12.5px]", ativa ? "border-border bg-card" : "border-transparent text-muted-foreground")}>
                <button type="button" role="tab" aria-selected={ativa} title={r.path} onClick={() => arts.ativar(sessionId, id)} className="min-h-[44px] min-w-0 flex-1 truncate px-2.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[30px]">
                  {nomeNoMeio(r.title, 24)}
                </button>
                <button type="button" aria-label={`Fechar ${r.title}`} onClick={() => arts.fecharAba(sessionId, id)} className="min-h-[44px] flex-none px-1.5 hover:text-foreground md:min-h-[30px]">×</button>
              </div>
            );
          })}
        </FaixaRolavel>
      )}
      <header className="flex flex-none items-center gap-1.5 border-b border-border px-3 py-1.5 text-[12.5px]">
        <span aria-hidden="true">{reg.type === "image" || reg.type === "svg" ? "🖼️" : "📄"}</span>
        <span data-testid="artifact-nome" title={`${reg.title}\n${reg.path}`} className="min-w-0 flex-1 truncate font-medium">{nomeNoMeio(reg.title, estreito ? 18 : 30)}</span>
        {reg.versoes.length > 1 && (
          <select
            data-testid="artifact-versao"
            aria-label="Versão"
            title="Versão"
            value={versao}
            onChange={(e) => arts.fixarVersao(sessionId, reg.id, Number(e.target.value) === ultima ? null : Number(e.target.value))}
            className="min-h-[44px] rounded-full border border-border bg-background px-2 text-[12px] text-muted-foreground md:min-h-[28px]"
          >
            {[...reg.versoes].reverse().map((v) => (
              <option key={v} value={v}>{v === ultima ? `v${v} (atual)` : `v${v}`}</option>
            ))}
          </select>
        )}
        {podeCodigo && (
          <div role="group" aria-label="Visão" className="flex flex-none overflow-hidden rounded-full border border-border">
            {(["previa", "codigo"] as const).map((v) => (
              <button key={v} type="button" aria-pressed={visao === v} aria-label={v === "previa" ? "Prévia" : "Código"} title={v === "previa" ? "Prévia" : "Código"} onClick={() => setVisao(v)} className={cn("flex min-h-[44px] min-w-[44px] items-center justify-center md:min-h-[28px] md:min-w-[34px]", visao === v ? "bg-muted text-foreground" : "text-muted-foreground")}>
                {v === "previa" ? <IconeOlho /> : <IconeCodigo />}
              </button>
            ))}
          </div>
        )}
        {!estreito && (
          <Menu rotuloBotao="Copiar, baixar ou copiar caminho" titulo="Copiar" conteudo={<>Copiar <span aria-hidden="true">▾</span></>} itens={itensCopiar} className="min-h-[44px] rounded-full border border-border px-3 hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[28px]" />
        )}
        {!estreito && !celular && (
          <button type="button" aria-label={painel.expandido ? "Recolher painel" : "Expandir painel"} title={painel.expandido ? "Recolher painel" : "Expandir painel"} aria-pressed={painel.expandido} onClick={() => arts.expandir(sessionId)} className={btnIcone}>
            <IconeExpandir recolher={painel.expandido} />
          </button>
        )}
        {itensMais.length > 0 && <Menu rotuloBotao="Mais ações" conteudo={<span aria-hidden="true">⋯</span>} itens={itensMais} className={btnIcone} />}
        {!celular && (
          <button type="button" aria-label="Fechar painel" title="Fechar painel" data-testid="painel-artifact-fechar" onClick={() => arts.fechar(sessionId)} className={btnIcone}>
            <IconeFechar />
          </button>
        )}
      </header>
      {todos.length > 1 && (
        <label className="flex flex-none items-center gap-1.5 border-b border-border px-3 py-1 text-[12.5px] text-muted-foreground">
          Artifacts
          <select
            data-testid="artifact-lista"
            aria-label="Artifacts desta sessão"
            value={reg.id}
            onChange={(e) => arts.abrir(sessionId, e.target.value)}
            className="min-h-[44px] min-w-0 max-w-[220px] rounded-[10px] border border-border bg-background px-2 text-foreground md:min-h-[28px]"
          >
            {todos.map((r) => (
              <option key={r.id} value={r.id}>{r.title}</option>
            ))}
          </select>
        </label>
      )}
      {aviso && <p role="status" className="flex-none px-3 py-1 text-[12px] text-muted-foreground">{aviso}</p>}
      <VistaArtifact cfg={cfg} sessionId={sessionId} art={reg} versao={versao === ultima ? undefined : versao} chave={ultima} modo="painel" visao={podeCodigo ? visao : "previa"} />
    </aside>
  );
}
