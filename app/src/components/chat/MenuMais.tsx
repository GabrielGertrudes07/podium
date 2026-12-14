// Plano 26: conteúdo do menu "+" do compositor, no estilo do app Claude. Upload (⌘U), Skills › e Conectores ›.
// Desktop: o submenu abre ao lado do item (clique, hover ou →), do lado que couber na janela; sem espaço (plano 274) ele empilha como no celular. Celular: a folha troca de tela, com "Voltar" (alvos de 44 px).
// Teclado: ↑/↓ andam pelos itens, Enter/Espaço ativam, → abre o submenu, ← e Esc voltam. Esc fecha o menu só depois de fechar o submenu.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type Dispatch, type KeyboardEvent, type ReactNode, type SetStateAction } from "react";
import type { AutenticarConectorResponse, ConectorNovoRequest, ConectorNovoResponse, ConectorSessao, LigarConectorResponse, SkillItem } from "@contrato/types";
import { cn } from "@/lib/cn";
import { useLadoSubmenu } from "@/hooks/useFlutuante";
import { alturaDoSubmenu, areaVisivel, type LadoSubmenu } from "@/lib/flutuante";
import { conectoresComProblema, montarPedidoConector, type RascunhoConector } from "@/lib/chat/menuMais";
import { IconeCadeado } from "./IconesMenu";
import { ConectorIcone } from "@/components/ConectorIcone";

/** O que o menu precisa do daemon; o ChatView liga cada função na API da sessão. */
export interface MenuMaisDados {
  carregarSkills: () => Promise<SkillItem[]>;
  carregarConectores: () => Promise<ConectorSessao[]>;
  ligarConector: (id: string, ligado: boolean) => Promise<LigarConectorResponse>;
  autenticarConector: (id: string) => Promise<AutenticarConectorResponse>;
  /** Cadastra um servidor MCP novo (e liga nesta sessão). Ausente = sem o formulário "Adicionar conector". */
  adicionarConector?: (pedido: ConectorNovoRequest) => Promise<ConectorNovoResponse>;
  /** Tira um servidor do usuário ou do projeto da configuração do Claude Code. Ausente = sem o botão Remover. */
  removerConector?: (id: string) => Promise<void>;
  /** Plano 43: ícone do conector (data URL) ou null quando não há; ausente = só a inicial do serviço. */
  carregarIcone?: (id: string) => Promise<string | null>;
  /** Abre a URL de login no navegador; false = não consegui abrir. */
  abrirLogin: (url: string) => Promise<boolean>;
}

interface Props {
  celular: boolean;
  /** A sessão está no meio de um turno: ligar/desligar só vale na próxima resposta. */
  rodando: boolean;
  dados?: MenuMaisDados;
  onUpload: () => void;
  onSkill: (nome: string) => void;
  /** Plano 41: "Mandar credencial" por iniciativa do dono (o cadeado do compositor só aparece com pedido pendente). Ausente: sem o item. */
  onCredencial?: () => void;
  /** Registra o tratamento do Esc: devolve true quando fechou um submenu (o painel não fecha). */
  registrarEsc: (fn: (() => boolean) | null) => void;
}

type Sub = null | "skills" | "conectores";
type Carga<T> = { estado: "carregando" } | { estado: "erro" } | { estado: "ok"; itens: T[] };
type Nota = { tipo: "ok" | "erro"; texto: string };
type Login = { passo: "abrindo" } | { passo: "aguardando"; instrucao: string };

const traco = { fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round", strokeLinejoin: "round" } as const;
const Icone = ({ children, className = "h-[18px] w-[18px]" }: { children: ReactNode; className?: string }) => (
  <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false" className={cn("flex-none", className)} {...traco}>
    {children}
  </svg>
);
const IconeClipe = () => (
  <Icone>
    <path d="m21 11-8.5 8.5a5 5 0 0 1-7-7L14 4a3.5 3.5 0 0 1 5 5l-8.6 8.6a2 2 0 0 1-3-3L15 7" />
  </Icone>
);
const IconeSkill = () => (
  <Icone>
    <path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z" />
    <path d="M19 16l.7 1.8L21.5 18.5l-1.8.7L19 21l-.7-1.8-1.8-.7 1.8-.7z" />
  </Icone>
);
const IconeConector = () => (
  <Icone>
    <path d="M9 2v6M15 2v6" />
    <path d="M6 8h12v4a6 6 0 0 1-12 0z" />
    <path d="M12 18v4" />
  </Icone>
);
const Seta = () => (
  <Icone className="h-4 w-4 text-muted-foreground">
    <path d="m9 6 6 6-6 6" />
  </Icone>
);
const Alerta = ({ className = "h-4 w-4" }: { className?: string }) => (
  <Icone className={className}>
    <path d="M12 3 2 20h20z" />
    <path d="M12 10v4M12 17.5v.01" />
  </Icone>
);

const LINHA = "flex w-full items-center gap-2.5 rounded-[14px] px-3 text-left text-[13.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary min-h-[44px] md:min-h-[40px]";

/** Coluna fixa do ícone: todos os itens alinham o rótulo no mesmo recuo, com ícone de 18 px. */
const Coluna = ({ children }: { children: ReactNode }) => (
  <span className="flex h-5 w-5 flex-none items-center justify-center [&>svg]:h-[18px] [&>svg]:w-[18px]">{children}</span>
);

/** Todos os itens focáveis da lista (data-nav) em volta do elemento atual. */
function itensDaLista(el: Element | null): HTMLElement[] {
  const lista = el?.closest("[data-lista]");
  return lista ? Array.from(lista.querySelectorAll<HTMLElement>("[data-nav]:not([disabled])")) : [];
}

export function MenuMais({ celular, rodando, dados, onUpload, onSkill, onCredencial, registrarEsc }: Props) {
  const [sub, setSub] = useState<Sub>(null);
  const [skills, setSkills] = useState<Carga<SkillItem>>({ estado: "carregando" });
  const [conectores, setConectores] = useState<Carga<ConectorSessao>>({ estado: "carregando" });
  const raiz = useRef<HTMLDivElement>(null);
  const focarSub = useRef(false);

  // As funções de `dados` podem mudar de identidade a cada render do compositor: lê pelo ref e carrega só ao abrir.
  const dadosRef = useRef(dados);
  dadosRef.current = dados;
  const buscarSkills = useCallback(() => {
    const carregar = dadosRef.current?.carregarSkills;
    if (!carregar) return () => {};
    let vivo = true;
    setSkills({ estado: "carregando" });
    carregar().then((itens) => vivo && setSkills({ estado: "ok", itens }), () => vivo && setSkills({ estado: "erro" }));
    return () => {
      vivo = false;
    };
  }, []);
  const buscarConectores = useCallback((silencioso = false) => {
    const carregar = dadosRef.current?.carregarConectores;
    if (!carregar) return () => {};
    let vivo = true;
    if (!silencioso) setConectores({ estado: "carregando" });
    carregar().then((itens) => vivo && setConectores({ estado: "ok", itens }), () => vivo && setConectores({ estado: "erro" }));
    return () => {
      vivo = false;
    };
  }, []);
  // O menu só existe aberto: cada abertura relê as duas listas (o estado dos conectores muda fora daqui).
  useEffect(() => buscarSkills(), [buscarSkills]);
  useEffect(() => buscarConectores(), [buscarConectores]);

  const primeiro = () => raiz.current?.querySelector<HTMLElement>("[data-nav]")?.focus();
  useEffect(() => {
    primeiro();
  }, []);

  // Depois de abrir um submenu pelo teclado, o foco vai ao primeiro item dele; ao voltar, ao item pai.
  useEffect(() => {
    if (sub && focarSub.current) {
      const primeiroDoSub = raiz.current?.querySelector<HTMLElement>("[data-sub] [data-nav]");
      if (primeiroDoSub) {
        focarSub.current = false;
        primeiroDoSub.focus();
      }
    }
  }, [sub, skills.estado, conectores.estado]);
  const fecharSub = useCallback((): boolean => {
    if (!sub) return false;
    const pai = sub;
    setSub(null);
    requestAnimationFrame(() => raiz.current?.querySelector<HTMLElement>(`[data-pai="${pai}"]`)?.focus());
    return true;
  }, [sub]);
  useEffect(() => {
    registrarEsc(fecharSub);
    return () => registrarEsc(null);
  }, [fecharSub, registrarEsc]);

  const aoTeclar = (e: KeyboardEvent<HTMLDivElement>) => {
    const alvo = e.target as HTMLElement;
    if (alvo.matches("input, textarea, select")) return; // no formulário "Adicionar conector" as setas andam no texto
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const itens = itensDaLista(alvo);
      if (itens.length === 0) return;
      e.preventDefault();
      const i = itens.indexOf(alvo.closest("[data-nav]") as HTMLElement);
      const prox = e.key === "ArrowDown" ? (i + 1) % itens.length : (i - 1 + itens.length) % itens.length;
      itens[prox]?.focus();
    } else if (e.key === "ArrowRight" && alvo.dataset.pai) {
      e.preventDefault();
      focarSub.current = true;
      setSub(alvo.dataset.pai as Sub);
    } else if (e.key === "ArrowLeft" && sub) {
      e.preventDefault();
      fecharSub();
    }
  };

  const lado = useLadoSubmenu(!celular && sub !== null, raiz, LARGURA_SUBMENU, "direita");
  const empilhado = celular || lado === "empilhado";
  const problemas = conectores.estado === "ok" ? conectoresComProblema(conectores.itens) : 0;

  const abrirSub = (qual: Sub, hover = false) => {
    if (hover && celular) return;
    setSub(qual);
  };

  const itemPai = (qual: "skills" | "conectores", icone: ReactNode, rotulo: string, extra?: ReactNode) => (
    <button
      type="button"
      role="menuitem"
      data-nav
      data-pai={qual}
      data-testid={`menu-${qual}`}
      aria-haspopup="menu"
      aria-expanded={sub === qual}
      onClick={() => {
        if (sub === qual) {
          raiz.current?.querySelector<HTMLElement>("[data-sub] [data-nav]")?.focus(); // já aberto (pelo mouse): só leva o foco
          return;
        }
        focarSub.current = true;
        abrirSub(qual);
      }}
      onMouseEnter={() => abrirSub(qual, true)}
      className={cn(LINHA, sub === qual && "bg-muted")}
    >
      <Coluna>{icone}</Coluna>
      <span className="min-w-0 flex-1">{rotulo}</span>
      {extra}
      <Seta />
    </button>
  );

  // Celular: o submenu ocupa a folha toda, com "Voltar".
  if (empilhado && sub) {
    return (
      <div ref={raiz} data-testid="menu-anexo" onKeyDown={aoTeclar}>
        <button type="button" data-testid="menu-voltar" onClick={() => void fecharSub()} className={cn(LINHA, "mb-1 font-medium")} aria-label="Voltar ao menu">
          <Icone className="h-4 w-4"><path d="m15 6-6 6 6 6" /></Icone>
          {sub === "skills" ? "Skills" : "Conectores"}
        </button>
        <div data-sub data-testid={`submenu-${sub}`}>
          {sub === "skills" ? (
            <PainelSkills carga={skills} celular onEscolher={onSkill} onTentar={buscarSkills} />
          ) : (
            <PainelConectores carga={conectores} setCarga={setConectores} celular rodando={rodando} dados={dados!} onTentar={() => buscarConectores()} onRecarregar={() => buscarConectores(true)} />
          )}
        </div>
      </div>
    );
  }

  return (
    <div ref={raiz} data-testid="menu-anexo" role="menu" aria-label="Anexar e ferramentas" onKeyDown={aoTeclar}>
      <div data-lista>
        <button type="button" role="menuitem" data-nav data-testid="menu-upload" onClick={onUpload} onMouseEnter={() => setSub(null)} className={LINHA}>
          <Coluna><IconeClipe /></Coluna>
          <span className="min-w-0 flex-1 py-1.5">
            <span className="block">Fazer upload ou adicionar arquivo…</span>
            <span className="block text-[11.5px] leading-snug text-muted-foreground">Arraste para cá ou cole com ⌘V. Até 20 MB por arquivo.</span>
          </span>
          {!celular && <kbd className="flex-none font-sans text-[12px] text-muted-foreground">⌘U</kbd>}
        </button>
        {onCredencial && (
          <button type="button" role="menuitem" data-nav data-testid="menu-credencial" onClick={onCredencial} onMouseEnter={() => setSub(null)} className={LINHA}>
            <Coluna><IconeCadeado /></Coluna>
            <span className="min-w-0 flex-1 py-1.5">
              <span className="block">Mandar credencial…</span>
              <span className="block text-[11.5px] leading-snug text-muted-foreground">Senha ou chave vão direto para ~/.config/credenciais, sem passar pelo chat</span>
            </span>
          </button>
        )}
        {dados && (
          <>
            <div role="separator" className="my-1 h-px bg-border" />
            <div className="relative">
              {itemPai("skills", <IconeSkill />, "Skills")}
              {!empilhado && sub === "skills" && (
                <Flutuante lado={lado}>
                  <PainelSkills carga={skills} celular={false} onEscolher={onSkill} onTentar={buscarSkills} />
                </Flutuante>
              )}
            </div>
            <div className="relative">
              {itemPai(
                "conectores",
                <IconeConector />,
                "Conectores",
                problemas > 0 && (
                  <span data-testid="conectores-problema" aria-label={`${problemas} ${problemas === 1 ? "conector com problema" : "conectores com problema"}`} className="inline-flex flex-none items-center gap-1 text-[12px] font-medium text-aviso-texto">
                    <Alerta className="h-3.5 w-3.5" />
                    {problemas}
                  </span>
                ),
              )}
              {!empilhado && sub === "conectores" && (
                <Flutuante lado={lado}>
                  <PainelConectores carga={conectores} setCarga={setConectores} celular={false} rodando={rodando} dados={dados} onTentar={() => buscarConectores()} onRecarregar={() => buscarConectores(true)} />
                </Flutuante>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}

const LARGURA_SUBMENU = 300;

/** Submenu ao lado do item pai (desktop), do lado que couber e com altura que não passa do topo da janela. */
function Flutuante({ children, lado }: { children: ReactNode; lado: LadoSubmenu }) {
  const el = useRef<HTMLDivElement>(null);
  const [altura, setAltura] = useState(360);
  useLayoutEffect(() => {
    const base = el.current?.parentElement?.getBoundingClientRect().bottom;
    if (el.current && base !== undefined && base > 0) setAltura(alturaDoSubmenu(base, 360, areaVisivel(el.current).top));
  }, []);
  return (
    <div ref={el} data-sub role="menu" style={{ maxHeight: altura }} className={cn("absolute bottom-0 z-10 w-[300px] overflow-y-auto rounded-[18px] border border-border bg-popover p-1.5 shadow-lg", lado === "esquerda" ? "right-full mr-1.5" : "left-full ml-1.5")}>
      {children}
    </div>
  );
}

function Estado({ children, erro = false }: { children: ReactNode; erro?: boolean }) {
  return (
    <p role={erro ? "alert" : "status"} className={cn("px-3 py-2 text-[12.5px]", erro ? "text-err" : "text-muted-foreground")}>
      {children}
    </p>
  );
}

function PainelSkills({ carga, celular, onEscolher, onTentar }: { carga: Carga<SkillItem>; celular: boolean; onEscolher: (nome: string) => void; onTentar: () => void }) {
  const [ajuda, setAjuda] = useState(false);
  return (
    <div data-lista aria-busy={carga.estado === "carregando"}>
      {carga.estado === "carregando" && <Estado>Carregando skills…</Estado>}
      {carga.estado === "erro" && (
        <>
          <Estado erro>Não consegui carregar as skills.</Estado>
          <button type="button" role="menuitem" data-nav onClick={onTentar} className={LINHA}>Tentar de novo</button>
        </>
      )}
      {carga.estado === "ok" && carga.itens.length === 0 && <Estado>Nenhuma skill encontrada</Estado>}
      {carga.estado === "ok" &&
        carga.itens.map((s) => (
          <button key={`${s.origem}:${s.nome}`} type="button" role="menuitem" data-nav title={s.descricao} onClick={() => onEscolher(s.nome)} className={cn(LINHA, celular && "items-start py-2")}>
            <span className="mt-px text-muted-foreground"><IconeSkill /></span>
            <span className="min-w-0 flex-1">
              <span className="block truncate">{s.nome}</span>
              {celular && s.descricao && <span className="line-clamp-2 text-[12px] text-muted-foreground">{s.descricao}</span>}
            </span>
          </button>
        ))}
      <div role="separator" className="my-1 h-px bg-border" />
      <button type="button" role="menuitem" data-nav aria-expanded={ajuda} onClick={() => setAjuda((v) => !v)} className={LINHA}>
        Gerenciar skills
      </button>
      {ajuda && <p className="px-3 pb-1.5 text-[12px] text-muted-foreground">As suas ficam em ~/.claude/skills; as do projeto, em .claude/skills dentro da pasta da sessão. Crie ou apague a pasta da skill por lá; a lista se atualiza na próxima vez que abrir este menu.</p>}
    </div>
  );
}

function PainelConectores({
  carga,
  setCarga,
  celular,
  rodando,
  dados,
  onTentar,
  onRecarregar,
}: {
  carga: Carga<ConectorSessao>;
  setCarga: Dispatch<SetStateAction<Carga<ConectorSessao>>>;
  celular: boolean;
  rodando: boolean;
  dados: MenuMaisDados;
  onTentar: () => void;
  onRecarregar: () => void;
}) {
  const [ocupados, setOcupados] = useState<Record<string, boolean>>({});
  const [notas, setNotas] = useState<Record<string, Nota | undefined>>({});
  const [logins, setLogins] = useState<Record<string, Login | undefined>>({});
  const [ajuda, setAjuda] = useState(false);
  const [novo, setNovo] = useState(false);
  const [aviso, setAviso] = useState<Nota | null>(null);
  const [confirmarRemover, setConfirmarRemover] = useState<string | null>(null);
  const itens = carga.estado === "ok" ? carga.itens : [];
  const marcar = (id: string, ligado: boolean) =>
    setCarga((atual) => (atual.estado === "ok" ? { estado: "ok", itens: atual.itens.map((c) => (c.id === id ? { ...c, ligado } : c)) } : atual));

  // Interruptor otimista: vira na hora; se o PUT falhar, volta ao estado anterior e diz por quê.
  const alternar = async (c: ConectorSessao) => {
    if (ocupados[c.id]) return;
    const novo = !c.ligado;
    marcar(c.id, novo);
    setOcupados((o) => ({ ...o, [c.id]: true }));
    setNotas((n) => ({ ...n, [c.id]: undefined }));
    try {
      const r = await dados.ligarConector(c.id, novo);
      if (r.aplica_em === "proximo_turno") setNotas((n) => ({ ...n, [c.id]: { tipo: "ok", texto: "Vale a partir da próxima resposta." } }));
    } catch {
      marcar(c.id, c.ligado);
      setNotas((n) => ({ ...n, [c.id]: { tipo: "erro", texto: `Não consegui ${novo ? "ligar" : "desligar"} ${c.nome}. Tente de novo.` } }));
    } finally {
      setOcupados((o) => ({ ...o, [c.id]: false }));
    }
  };

  const entrar = async (c: ConectorSessao) => {
    setLogins((l) => ({ ...l, [c.id]: { passo: "abrindo" } }));
    setNotas((n) => ({ ...n, [c.id]: undefined }));
    try {
      const r = await dados.autenticarConector(c.id);
      if (r.url && !(await dados.abrirLogin(r.url))) {
        setNotas((n) => ({ ...n, [c.id]: { tipo: "erro", texto: "Não consegui abrir o navegador. Tente de novo." } }));
      }
      setLogins((l) => ({ ...l, [c.id]: { passo: "aguardando", instrucao: r.instrucao } }));
    } catch {
      setLogins((l) => ({ ...l, [c.id]: undefined }));
      setNotas((n) => ({ ...n, [c.id]: { tipo: "erro", texto: `Não consegui iniciar o login de ${c.nome}. Tente de novo.` } }));
    }
  };
  const remover = async (c: ConectorSessao) => {
    if (!dados.removerConector) return;
    setConfirmarRemover(null);
    setOcupados((o) => ({ ...o, [c.id]: true }));
    setNotas((n) => ({ ...n, [c.id]: undefined }));
    try {
      await dados.removerConector(c.id);
      setCarga((atual) => (atual.estado === "ok" ? { estado: "ok", itens: atual.itens.filter((x) => x.id !== c.id) } : atual));
      setAviso({ tipo: "ok", texto: `${c.nome} foi removido.` });
    } catch (e) {
      setNotas((n) => ({ ...n, [c.id]: { tipo: "erro", texto: e instanceof Error && e.message ? e.message : `Não consegui remover ${c.nome}.` } }));
    } finally {
      setOcupados((o) => ({ ...o, [c.id]: false }));
    }
  };
  const adicionado = (nome: string, r: ConectorNovoResponse) => {
    setNovo(false);
    const quando = r.aplica_em === "proximo_turno" ? " Vale a partir da próxima resposta." : "";
    setAviso(r.ligado ? { tipo: "ok", texto: `${nome} foi adicionado e ligado nesta sessão.${quando}` } : { tipo: "ok", texto: r.aviso || `${nome} foi adicionado.` });
    onRecarregar();
  };

  const jaEntrei = (c: ConectorSessao) => {
    setLogins((l) => ({ ...l, [c.id]: undefined }));
    onRecarregar();
  };

  return (
    <div data-lista aria-busy={carga.estado === "carregando"}>
      {carga.estado === "carregando" && <Estado>Carregando conectores…</Estado>}
      {carga.estado === "erro" && (
        <>
          <Estado erro>Não consegui carregar os conectores.</Estado>
          <button type="button" role="menuitem" data-nav onClick={onTentar} className={LINHA}>Tentar de novo</button>
        </>
      )}
      {carga.estado === "ok" && itens.length === 0 && <Estado>Nenhum conector na sua conta</Estado>}
      {rodando && itens.length > 0 && <p className="px-3 pb-1 text-[11.5px] text-muted-foreground">A sessão está respondendo: a mudança vale a partir da próxima resposta.</p>}
      {itens.map((c) => {
        const login = logins[c.id];
        const nota = notas[c.id];
        const semLogin = c.estado === "precisa_login";
        const problema = c.estado !== "ok";
        return (
          <div key={c.id} data-testid={`conector-${c.id}`} data-estado={c.estado} className="rounded-[14px] px-3 py-1.5 hover:bg-muted/60">
            <div className="flex min-h-[36px] items-center gap-2.5 md:min-h-[32px]">
              <ConectorIcone id={c.id} nome={c.nome} carregar={dados.carregarIcone} />
              <span className="min-w-0 flex-1 truncate text-[13.5px]">{c.nome}</span>
              {problema && <span className="flex-none text-aviso-texto" title={c.aviso}><Alerta /><span className="sr-only">{semLogin ? "Precisa entrar" : "Com problema"}</span></span>}
              {dados.removerConector && (c.origem === "usuario" || c.origem === "projeto") && (
                <button
                  type="button"
                  data-nav
                  aria-label={`Remover ${c.nome}`}
                  title="Remover da configuração"
                  disabled={ocupados[c.id]}
                  onClick={() => setConfirmarRemover((v) => (v === c.id ? null : c.id))}
                  className={cn("flex flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50", celular ? "h-11 w-11" : "h-7 w-7")}
                >
                  <Icone className="h-[15px] w-[15px]"><path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" /></Icone>
                </button>
              )}
              <button
                type="button"
                role="switch"
                data-nav
                aria-checked={c.ligado}
                aria-label={c.nome}
                disabled={ocupados[c.id] || (semLogin && !c.ligado)}
                onClick={() => void alternar(c)}
                className={cn("relative flex-none rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50", celular ? "h-11 w-14" : "h-8 w-11")}
              >
                <span aria-hidden="true" className={cn("absolute left-1/2 top-1/2 block h-5 w-9 -translate-x-1/2 -translate-y-1/2 rounded-full transition-colors", c.ligado ? "bg-primary" : "bg-border")}>
                  <span className={cn("absolute top-0.5 h-4 w-4 rounded-full bg-background transition-all", c.ligado ? "left-[18px]" : "left-0.5")} />
                </span>
              </button>
            </div>
            {problema && c.aviso && <p className="pb-1 pl-[34px] text-[12px] text-aviso-texto">{c.aviso}</p>}
            {confirmarRemover === c.id && (
              <div className="pb-1 pl-[34px]">
                <p className="pb-1 text-[12px] text-muted-foreground">Remover {c.nome} da configuração do Claude Code? Some de todas as sessões desta conta.</p>
                <div className="flex gap-1.5">
                  <button type="button" data-nav onClick={() => void remover(c)} className="min-h-[44px] rounded-full bg-err px-3 text-[12.5px] text-white hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">Remover</button>
                  <button type="button" data-nav onClick={() => setConfirmarRemover(null)} className="min-h-[44px] rounded-full border border-border px-3 text-[12.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">Cancelar</button>
                </div>
              </div>
            )}
            {semLogin && !login && (
              <div className="pb-1 pl-[34px]">
                <button type="button" data-nav onClick={() => void entrar(c)} className="min-h-[44px] rounded-full border border-border px-3 text-[12.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">
                  Entrar
                </button>
              </div>
            )}
            {login?.passo === "abrindo" && <p role="status" className="pb-1 pl-[34px] text-[12px] text-muted-foreground">Abrindo o login…</p>}
            {login?.passo === "aguardando" && (
              <div className="pb-1 pl-[34px]">
                <p className="pb-1 text-[12px] text-muted-foreground">{login.instrucao}</p>
                <button type="button" data-nav onClick={() => jaEntrei(c)} className="min-h-[44px] rounded-full border border-border px-3 text-[12.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">
                  Já entrei
                </button>
              </div>
            )}
            {nota && <p role={nota.tipo === "erro" ? "alert" : "status"} className={cn("pb-1 pl-[34px] text-[12px]", nota.tipo === "erro" ? "text-err" : "text-muted-foreground")}>{nota.texto}</p>}
          </div>
        );
      })}
      {aviso && <p role={aviso.tipo === "erro" ? "alert" : "status"} className={cn("px-3 py-1 text-[12px]", aviso.tipo === "erro" ? "text-err" : "text-muted-foreground")}>{aviso.texto}</p>}
      <div role="separator" className="my-1 h-px bg-border" />
      {dados.adicionarConector && !novo && (
        <button type="button" role="menuitem" data-nav onClick={() => { setNovo(true); setAviso(null); }} className={LINHA}>
          <Icone className="h-[16px] w-[16px]"><path d="M12 5v14M5 12h14" /></Icone>
          Adicionar conector
        </button>
      )}
      {dados.adicionarConector && novo && <FormNovoConector celular={celular} adicionar={dados.adicionarConector} onPronto={adicionado} onCancelar={() => setNovo(false)} />}
      <button type="button" role="menuitem" data-nav aria-expanded={ajuda} onClick={() => setAjuda((v) => !v)} className={LINHA}>
        Gerenciar conectores
      </button>
      {ajuda && <p className="px-3 pb-1.5 text-[12px] text-muted-foreground">Os conectores vêm da sua conta do Claude (claude.ai › Conectores), dos seus servidores MCP e do .mcp.json do projeto. Todos começam desligados em cada sessão. Os que você adiciona aqui entram na configuração do Claude Code da conta desta sessão; os do claude.ai e de plugins se gerenciam na origem.</p>}
    </div>
  );
}

const CAMPO = "w-full rounded-[10px] border border-border bg-background px-2.5 py-1.5 text-[13px] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary";
const ROTULO = "block pb-0.5 text-[11.5px] text-muted-foreground";

/** Formulário "Adicionar conector": cadastra um servidor MCP na configuração do Claude Code e liga nesta sessão. */
function FormNovoConector({
  celular,
  adicionar,
  onPronto,
  onCancelar,
}: {
  celular: boolean;
  adicionar: (pedido: ConectorNovoRequest) => Promise<ConectorNovoResponse>;
  onPronto: (nome: string, r: ConectorNovoResponse) => void;
  onCancelar: () => void;
}) {
  const [r, setR] = useState<RascunhoConector>({ nome: "", tipo: "http", escopo: "usuario", alvo: "", credenciais: "" });
  const [erro, setErro] = useState<string | null>(null);
  const [enviando, setEnviando] = useState(false);
  const primeiro = useRef<HTMLInputElement>(null);
  useEffect(() => primeiro.current?.focus(), []);
  const muda = <K extends keyof RascunhoConector>(k: K, v: RascunhoConector[K]) => setR((x) => ({ ...x, [k]: v }));
  const remoto = r.tipo !== "stdio";
  const alto = celular ? "min-h-[44px]" : "min-h-[32px]";

  const enviar = async () => {
    const m = montarPedidoConector(r);
    if (!m.ok) {
      setErro(m.erro);
      return;
    }
    setErro(null);
    setEnviando(true);
    try {
      onPronto(m.pedido.nome, await adicionar(m.pedido));
    } catch (e) {
      setErro(e instanceof Error && e.message ? e.message : "Não consegui adicionar o conector. Tente de novo.");
    } finally {
      setEnviando(false);
    }
  };

  return (
    <form
      data-testid="form-novo-conector"
      className="space-y-2 px-3 pb-2 pt-1"
      onSubmit={(e) => {
        e.preventDefault();
        void enviar();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onCancelar();
        }
      }}
    >
      <p className="text-[12.5px] font-medium">Adicionar conector</p>
      <label className="block">
        <span className={ROTULO}>Nome</span>
        <input ref={primeiro} className={CAMPO} value={r.nome} onChange={(e) => muda("nome", e.target.value)} placeholder="ex.: sentry" autoComplete="off" spellCheck={false} />
      </label>
      <label className="block">
        <span className={ROTULO}>Tipo</span>
        <select className={CAMPO} value={r.tipo} onChange={(e) => muda("tipo", e.target.value as RascunhoConector["tipo"])}>
          <option value="http">Remoto (HTTP)</option>
          <option value="sse">Remoto (SSE)</option>
          <option value="stdio">Programa local (stdio)</option>
        </select>
      </label>
      <label className="block">
        <span className={ROTULO}>{remoto ? "Endereço (URL)" : "Comando"}</span>
        <input className={CAMPO} value={r.alvo} onChange={(e) => muda("alvo", e.target.value)} placeholder={remoto ? "https://mcp.exemplo.com/mcp" : "npx -y @empresa/servidor-mcp"} autoComplete="off" spellCheck={false} />
      </label>
      <label className="block">
        <span className={ROTULO}>{remoto ? "Headers (opcional, um por linha: Nome: valor)" : "Variáveis de ambiente (opcional, uma por linha: NOME=valor)"}</span>
        <textarea className={cn(CAMPO, "min-h-[52px] resize-y font-mono text-[12px]")} value={r.credenciais} onChange={(e) => muda("credenciais", e.target.value)} placeholder={remoto ? "Authorization: Bearer …" : "API_KEY=…"} autoComplete="off" spellCheck={false} />
      </label>
      <label className="block">
        <span className={ROTULO}>Onde guardar</span>
        <select className={CAMPO} value={r.escopo} onChange={(e) => muda("escopo", e.target.value as RascunhoConector["escopo"])}>
          <option value="usuario">Todas as pastas (minha conta)</option>
          <option value="local">Só a pasta desta sessão</option>
          <option value="projeto">Projeto (.mcp.json, sem credenciais)</option>
        </select>
      </label>
      {!remoto && <p className="text-[11.5px] text-muted-foreground">Programa local roda no seu computador com as suas permissões: só adicione o que você confia.</p>}
      {erro && <p role="alert" className="text-[12px] text-err">{erro}</p>}
      {enviando && <p role="status" className="text-[12px] text-muted-foreground">Adicionando e conectando… (pode levar uns 15 s)</p>}
      <div className="flex gap-1.5">
        <button type="submit" data-nav disabled={enviando} className={cn("rounded-full bg-primary px-3 text-[12.5px] text-primary-foreground hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50", alto)}>
          Adicionar
        </button>
        <button type="button" data-nav disabled={enviando} onClick={onCancelar} className={cn("rounded-full border border-border px-3 text-[12.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50", alto)}>
          Cancelar
        </button>
      </div>
    </form>
  );
}
