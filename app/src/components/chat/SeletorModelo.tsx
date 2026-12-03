// Plano 11 (sobre o 88): seletor de modelo enxuto, como o do app do Claude, na linha ABAIXO da caixa do compositor.
// O botão mostra ícone do agente + "Opus 5.5 · Médio". O menu tem: o modelo atual (com ✓), "Esforço" (nível atual + submenu com só os nomes,
// cabeçalho curto, "Recomendado" no Médio e aviso no máximo) e "Mais modelos" (submenu com os demais, só pelo nome). Desktop: submenu ao lado;
// celular: navegação dentro da mesma folha, com "Voltar". A troca vale da PRÓXIMA mensagem (PATCH; o daemon reinicia com --resume).
// Com o turno rodando tudo fica só leitura (o daemon também recusa com 409). O modo de permissão NÃO é desta peça: é o ChipPermissoes (plano 16: mostra o modo real e troca).
import { useRef, useState, type KeyboardEvent } from "react";
import type { Effort, PermissionModeRequest, Session, UpdateSessionRequest } from "@contrato/types";
import { AgentIcon } from "@/components/AgentIcon";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/cn";
import { ajustarEsforco, descricaoModelo, ESFORCO_AVISO, ESFORCO_ROTULO, esforcosDoModelo, modeloPorId, modelosDoAgente, useCatalogoModelos } from "@/lib/modelos";
import { estiloModo, IconeAlerta, IconeCheck, IconeModo, IconeRelogio, MedidorEsforco, SeloRecomendado } from "./IconesMenu";
import { PopoverCompositor } from "./PopoverCompositor";
import { useLadoSubmenu } from "@/hooks/useFlutuante";
import { alturaDoSubmenu, areaVisivel } from "@/lib/flutuante";

const CABECALHO_ESFORCO = "Mais esforço = respostas mais completas, mas mais tempo e mais uso dos limites.";

function mensagemDoErro(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 409) return "O agente está trabalhando. Espere o turno terminar para trocar.";
    return e.message;
  }
  return e instanceof Error ? e.message : "Não consegui trocar agora.";
}

type Vista = "principal" | "esforco" | "modelos";

interface Props {
  session: Pick<Session, "agent" | "model" | "effort"> & Partial<Pick<Session, "pending_change">>;
  /** Turno em andamento (plano 103): o modelo troca na hora (set_model); o esforço fica agendado até a próxima parada. */
  ocupado: boolean;
  /** Manda o PATCH; quem chama atualiza a sessão (o daemon também emite session.updated). */
  onTrocar: (patch: UpdateSessionRequest) => Promise<void>;
  celular?: boolean;
}

const LARGURA_SUBMENU = 260;

const item = "flex min-h-[44px] w-full items-center gap-2 rounded-[14px] px-3 py-2 text-left text-[13.5px] text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-60 md:min-h-[36px]";

/** Setas cima/baixo, Home/End andam entre os itens do grupo. */
function aoTeclarLista(e: KeyboardEvent<HTMLElement>) {
  const mover = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : e.key === "Home" ? "ini" : e.key === "End" ? "fim" : 0;
  if (!mover) return;
  const itens = Array.from(e.currentTarget.querySelectorAll<HTMLElement>('[role^="menuitem"]:not(:disabled)'));
  if (!itens.length) return;
  e.preventDefault();
  const i = itens.indexOf(document.activeElement as HTMLElement);
  const alvo = mover === "ini" ? 0 : mover === "fim" ? itens.length - 1 : (i + mover + itens.length) % itens.length;
  itens[alvo]?.focus();
}

export function SeletorModelo({ session, ocupado, onTrocar, celular = false }: Props) {
  const catalogo = useCatalogoModelos();
  const [trocando, setTrocando] = useState(false);
  const [erro, setErro] = useState<string | null>(null);
  const [aviso, setAviso] = useState<string | null>(null); // "Esforço ajustado…" depois de trocar para um modelo que não aceita o esforço atual
  const [vista, setVista] = useState<Vista>("principal");
  const vistaRef = useRef<Vista>("principal");
  const irPara = (v: Vista) => {
    vistaRef.current = v;
    setVista(v);
  };
  const menuRef = useRef<HTMLDivElement>(null);
  // Plano 274: o submenu flutua ao lado só se couber na janela (esquerda primeiro, depois direita); senão empilha dentro do painel, com "Voltar".
  const lado = useLadoSubmenu(!celular && vista !== "principal", menuRef, LARGURA_SUBMENU, "esquerda");
  const empilhado = celular || lado === "empilhado";
  const info = modeloPorId(session.model);
  const nomeModelo = info?.label ?? session.model;
  const nomeEsforco = ESFORCO_ROTULO[session.effort as Effort] ?? "";
  const modelos = modelosDoAgente(catalogo, session.agent);
  const outros = modelos.filter((m) => m.id !== session.model);

  const agendado = session.pending_change?.effort && session.pending_change.effort !== session.effort ? (session.pending_change.effort as Effort) : null;
  const esforcos = esforcosDoModelo(session.model);
  // Trocar de modelo: se o novo não aceita o esforço atual, vai junto o maior aceito ≤ atual, com aviso de uma linha.
  const trocarModelo = (m: { id: string; label: string }, fechar: () => void) => {
    const { effort, ajustado } = ajustarEsforco(session.effort as Effort, esforcosDoModelo(m.id));
    if (!ajustado) return void trocar({ model: m.id }, fechar);
    void trocar({ model: m.id, effort }, fechar, `Esforço ajustado para ${ESFORCO_ROTULO[effort]}: ${m.label} não aceita ${ESFORCO_ROTULO[session.effort as Effort] ?? session.effort}.`);
  };

  const trocar = async (patch: UpdateSessionRequest, fechar: () => void, avisoAoTrocar?: string) => {
    if (trocando) return;
    setErro(null);
    setTrocando(true);
    try {
      await onTrocar(patch);
      irPara("principal");
      if (avisoAoTrocar) setAviso(avisoAoTrocar); // o menu fica aberto para o aviso ser lido
      else fechar();
    } catch (e) {
      setErro(mensagemDoErro(e));
    } finally {
      setTrocando(false);
    }
  };

  const chevron = (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-3.5 w-3.5 flex-none opacity-60">
      <path d="m9 6 6 6-6 6" />
    </svg>
  );
  const check = <IconeCheck className="h-4 w-4 text-run" />;

  const submenuEsforco = (fechar: () => void) => (
    <div role="menu" aria-label="Esforço" data-testid="submenu-esforco" onKeyDown={aoTeclarLista}>
      <p className="px-3 pb-1.5 pt-1 text-[11.5px] text-muted-foreground">{CABECALHO_ESFORCO}</p>
      {esforcos.map((n) => (
        <button key={n} type="button" role="menuitemradio" aria-checked={n === session.effort} disabled={trocando} onClick={() => (n === session.effort ? fechar() : void trocar({ effort: n }, fechar))} className={item}>
          <MedidorEsforco nivel={n} />
          <span className="min-w-0 flex-1">
            {ESFORCO_ROTULO[n]}
            {n === "medium" && <SeloRecomendado />}
            {ESFORCO_AVISO[n] && (
              <span className="ml-1.5 inline-flex items-center gap-1 text-[11.5px] text-aviso-texto">
                <IconeAlerta className="h-3 w-3" />
                {ESFORCO_AVISO[n]}
              </span>
            )}
          </span>
          {n === session.effort && check}
        </button>
      ))}
    </div>
  );

  const submenuModelos = (fechar: () => void) => (
    <div role="menu" aria-label="Mais modelos" data-testid="submenu-modelos" onKeyDown={aoTeclarLista}>
      {outros.map((m) => (
        <button key={m.id} type="button" role="menuitemradio" aria-checked={false} disabled={trocando} onClick={() => trocarModelo(m, fechar)} className={item}>
          <AgentIcon agent={m.agent} className="h-4 w-4 flex-none" />
          <span className="min-w-0 flex-1">
            <span className="block">{m.label}</span>
            {descricaoModelo(m.id) && <span className="block text-[11.5px] text-muted-foreground">{descricaoModelo(m.id)}</span>}
          </span>
        </button>
      ))}
    </div>
  );

  const voltar = (
    <button type="button" onClick={() => irPara("principal")} className={cn(item, "text-muted-foreground")} data-testid="voltar-menu">
      <span aria-hidden="true">‹</span> Voltar
    </button>
  );

  return (
    <PopoverCompositor
      nome="Modelo e esforço"
      celular={celular}
      aDireita
      aoEsc={() => {
        if (vistaRef.current === "principal") return false;
        irPara("principal");
        return true;
      }}
      gatilho={({ aberto, alternar, id, ref }) => (
        <button
          ref={ref}
          type="button"
          onClick={() => {
            if (!aberto) {
              irPara("principal");
              setAviso(null);
            }
            alternar();
          }}
          aria-haspopup="menu"
          aria-expanded={aberto}
          aria-controls={aberto ? id : undefined}
          aria-label={`Modelo e esforço: ${nomeModelo}${nomeEsforco ? `, ${nomeEsforco}` : ""}. Trocar`}
          title={`Trocar modelo e esforço (${session.model} · ${session.effort}). Vale a partir da próxima mensagem.`}
          data-testid="compositor-modelo"
          className="inline-flex h-11 min-w-0 items-center gap-1.5 rounded-full px-2.5 text-[12.5px] text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8"
        >
          <AgentIcon agent={session.agent} className="h-3.5 w-3.5 flex-none" />
          <span className="truncate text-foreground/90">{nomeModelo}</span>
          {nomeEsforco && (
            <span className="inline-flex flex-none items-center gap-1">
              <MedidorEsforco nivel={session.effort as Effort} className="scale-90" />
              <span>· {nomeEsforco}</span>
              {agendado && <span className="text-aviso-texto">→ {ESFORCO_ROTULO[agendado]} agendado</span>}
            </span>
          )}
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={cn("h-3 w-3 flex-none opacity-60", aberto && "rotate-180")}>
            <path d="m6 15 6-6 6 6" />
          </svg>
        </button>
      )}
    >
      {(fechar) => (
        <div ref={menuRef} data-testid="menu-modelo" className="relative">
          {aviso && <p role="status" data-testid="aviso-esforco" className="px-3 pb-1.5 pt-1 text-[11.5px] text-muted-foreground">{aviso}</p>}
          {ocupado && (
            <p className="mx-1 mb-1.5 flex items-start gap-1.5 rounded-[12px] bg-aviso px-2.5 py-1.5 text-[11.5px] text-aviso-texto">
              <IconeRelogio className="mt-px h-3.5 w-3.5" />
              <span>O agente está trabalhando: o modelo troca na hora e o esforço vale a partir da próxima parada.</span>
            </p>
          )}
          {agendado && (
            <p data-testid="esforco-agendado" role="status" className="mx-1 mb-1.5 rounded-[12px] bg-muted px-2.5 py-1.5 text-[11.5px] text-muted-foreground">
              Esforço agendado: {ESFORCO_ROTULO[agendado]} (vale quando o turno parar)
            </p>
          )}
          {empilhado && vista !== "principal" ? (
            <>
              {voltar}
              {vista === "esforco" ? submenuEsforco(fechar) : submenuModelos(fechar)}
            </>
          ) : (
            <div role="menu" aria-label="Modelo" onKeyDown={aoTeclarLista}>
              {modelos.length === 0 && <p className="px-3 py-2 text-[12.5px] text-muted-foreground">A lista de modelos ainda não chegou do daemon.</p>}
              <button type="button" role="menuitemradio" aria-checked="true" onClick={fechar} className={item} data-testid="modelo-atual">
                <AgentIcon agent={session.agent} className="h-4 w-4 flex-none" />
                <span className="min-w-0 flex-1">
                  <span className="block">{nomeModelo}</span>
                  {descricaoModelo(session.model) && <span className="block text-[11.5px] text-muted-foreground">{descricaoModelo(session.model)}</span>}
                </span>
                {check}
              </button>
              <button
                type="button"
                role="menuitem"
                aria-haspopup="menu"
                aria-expanded={vista === "esforco"}
                onClick={() => irPara("esforco")}
                onKeyDown={(e) => { if (e.key === "ArrowRight") { e.preventDefault(); irPara("esforco"); } }}
                className={item}
                data-testid="item-esforco"
              >
                <MedidorEsforco nivel={session.effort as Effort} />
                <span className="min-w-0 flex-1">Esforço</span>
                <span className="text-[12.5px] text-muted-foreground">{nomeEsforco}</span>
                {chevron}
              </button>
              {outros.length > 0 && (
                <button
                  type="button"
                  role="menuitem"
                  aria-haspopup="menu"
                  aria-expanded={vista === "modelos"}
                  onClick={() => irPara("modelos")}
                  onKeyDown={(e) => { if (e.key === "ArrowRight") { e.preventDefault(); irPara("modelos"); } }}
                  className={item}
                  data-testid="item-mais-modelos"
                >
                  <span className="min-w-0 flex-1 pl-6">Mais modelos</span>
                  {chevron}
                </button>
              )}
              {!empilhado && vista !== "principal" && (
                <div
                  data-testid="submenu-flutuante"
                  style={{ maxHeight: menuRef.current ? alturaDoSubmenu(menuRef.current.getBoundingClientRect().bottom, 384, areaVisivel(menuRef.current).top) : 384 }}
                  className={cn("absolute bottom-0 max-h-[min(70vh,24rem)] w-[260px] overflow-y-auto rounded-[18px] border border-border bg-popover p-1.5 shadow-lg", lado === "direita" ? "left-full ml-2" : "right-full mr-2")}
                >
                  {vista === "esforco" ? submenuEsforco(fechar) : submenuModelos(fechar)}
                </div>
              )}
            </div>
          )}
          {erro && <p role="alert" data-testid="erro-modelo" className="px-3 pb-1 pt-1 text-[12px] text-err">{erro}</p>}
        </div>
      )}
    </PopoverCompositor>
  );
}

/** Plano 16: modos que o dono pode escolher (verificados no claude 2.1.332 via control_request set_permission_mode), do mais restrito ao mais solto. */
export const MODOS_PERMISSAO: { id: PermissionModeRequest["mode"]; rotulo: string; ajuda: string }[] = [
  { id: "default", rotulo: "Padrão", ajuda: "Pede a sua decisão antes de cada ferramenta que muda algo." },
  { id: "acceptEdits", rotulo: "Aceitar edições", ajuda: "Edita arquivos sem perguntar; o resto ainda pede." },
  { id: "plan", rotulo: "Plano", ajuda: "Só planeja e lê; não altera nada até você aprovar o plano." },
  { id: "auto", rotulo: "Auto", ajuda: "O claude decide sozinho o que é seguro e pergunta o resto." },
  { id: "bypassPermissions", rotulo: "Bypass", ajuda: "Age sem perguntar nada." },
];

export function rotuloModoPermissao(modo?: string): string {
  if (!modo) return "Permissões";
  if (modo === "manual") return "Padrão";
  if (modo === "dontAsk") return "Não perguntar";
  return MODOS_PERMISSAO.find((m) => m.id === modo)?.rotulo ?? modo;
}

function mensagemErroPermissao(e: unknown): string {
  if (e instanceof ApiError) return e.status === 409 ? "Só sessões de chat que estão rodando aceitam trocar o modo." : e.message;
  return e instanceof Error ? e.message : "Não consegui trocar o modo agora.";
}

/** Plano 16: chip do modo de permissão REAL da sessão (vem do stream do claude em `permission_mode`). Com `onTrocar` abre um menu para trocar;
 *  voltar a um modo mais restrito é imediato, LIGAR o bypass pede confirmação. Sem `onTrocar` (terminal) fica só leitura. */
export function ChipPermissoes({ modo, onTrocar, celular = false }: { modo?: string; onTrocar?: (modo: PermissionModeRequest["mode"]) => Promise<void>; celular?: boolean }) {
  const [erro, setErro] = useState<string | null>(null);
  const [confirmando, setConfirmando] = useState(false);
  const [trocando, setTrocando] = useState(false);
  const rotulo = rotuloModoPermissao(modo);
  const escolher = async (novo: PermissionModeRequest["mode"], fechar: () => void) => {
    if (trocando) return;
    setErro(null);
    setTrocando(true);
    try {
      await onTrocar?.(novo);
      setConfirmando(false);
      fechar();
    } catch (e) {
      setErro(mensagemErroPermissao(e));
    } finally {
      setTrocando(false);
    }
  };
  return (
    <PopoverCompositor
      nome="Permissões"
      celular={celular}
      aDireita
      aoEsc={() => {
        if (!confirmando) return false;
        setConfirmando(false);
        return true;
      }}
      gatilho={({ aberto, alternar, id, ref }) => (
        <button
          ref={ref}
          type="button"
          onClick={() => {
            setErro(null);
            setConfirmando(false);
            alternar();
          }}
          aria-haspopup={onTrocar ? "menu" : "dialog"}
          aria-expanded={aberto}
          aria-controls={aberto ? id : undefined}
          aria-label={`Permissões: ${rotulo}`}
          title={onTrocar ? "Modo de permissão desta sessão; clique para trocar." : "Modo de permissão desta sessão (só leitura)."}
          data-testid="chip-permissoes"
          className={cn(
            "inline-flex h-11 items-center gap-1.5 rounded-full px-2.5 text-[12.5px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:h-8",
            estiloModo(modo).texto,
          )}
        >
          <IconeModo modo={modo} className="h-3.5 w-3.5" />
          {rotulo}
        </button>
      )}
    >
      {(fechar) =>
        !onTrocar ? (
          <p data-testid="explicacao-permissoes" className="px-3 py-2 text-[12.5px] text-muted-foreground">
            Modo de permissão desta sessão: {rotulo}. Em sessão de terminal o modo se troca dentro do agente (Shift+Tab).
          </p>
        ) : confirmando ? (
          <div data-testid="confirmar-bypass" role="alertdialog" aria-label="Ligar o bypass" className="w-[260px] p-3">
            <p className="flex items-center gap-1.5 text-[13.5px] font-medium text-err"><IconeAlerta className="h-4 w-4" />Ligar o bypass?</p>
            <p className="mt-1 text-[12.5px] text-muted-foreground">O agente vai agir sem perguntar: edita, apaga e roda comandos sem pedir a sua decisão.</p>
            <div className="mt-3 flex justify-end gap-2">
              <button type="button" onClick={() => setConfirmando(false)} className="h-9 rounded-full px-3 text-[13px] text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary">Cancelar</button>
              <button type="button" disabled={trocando} onClick={() => void escolher("bypassPermissions", fechar)} className="h-9 rounded-full bg-foreground px-3 text-[13px] font-medium text-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-60">Ligar bypass</button>
            </div>
            {erro && <p role="alert" data-testid="erro-permissoes" className="pt-2 text-[12px] text-err">{erro}</p>}
          </div>
        ) : (
          <div data-testid="menu-permissoes" role="menu" aria-label="Modo de permissão" onKeyDown={aoTeclarLista} className="w-[280px] p-1.5">
            {MODOS_PERMISSAO.map((m) => (
              <button
                key={m.id}
                type="button"
                role="menuitemradio"
                aria-checked={modo === m.id}
                disabled={trocando}
                onClick={() => (m.id === "bypassPermissions" && modo !== m.id ? setConfirmando(true) : modo === m.id ? fechar() : void escolher(m.id, fechar))}
                className={cn(item, modo === m.id && estiloModo(m.id).fundo)}
              >
                <span className={cn("flex h-7 w-7 flex-none items-center justify-center rounded-full", estiloModo(m.id).fundo, estiloModo(m.id).texto)}>
                  <IconeModo modo={m.id} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className={cn("block", m.id === "bypassPermissions" && "text-err")}>{m.rotulo}</span>
                  <span className="block text-[11.5px] text-muted-foreground">{m.ajuda}</span>
                </span>
                {modo === m.id && <IconeCheck className={cn("h-4 w-4", estiloModo(m.id).texto)} />}
              </button>
            ))}
            {erro && <p role="alert" data-testid="erro-permissoes" className="px-3 pb-1 pt-1 text-[12px] text-err">{erro}</p>}
          </div>
        )
      }
    </PopoverCompositor>
  );
}
