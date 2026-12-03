import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type Ref } from "react";
import type { FsCompleteResult } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { caminhoValido, completarTab, entrarEm, querOcultas, separar } from "@/lib/pastas";
import { cn } from "@/lib/cn";
import { Button } from "./ui";

interface Props {
  cfg: DaemonConfig;
  value: string;
  onChange: (v: string) => void;
  /** Enter com uma pasta (digitada ou destacada na lista): recebe o caminho; `nova` = não existe e será criada. */
  onConfirmar: (caminho: string, nova: boolean) => void;
  inputRef?: Ref<HTMLInputElement>;
  desabilitado?: boolean;
}

const ESPERA_MS = 120;

function mensagem(e: unknown): string {
  const err = e as ApiError;
  if (err.status === 403) return "Só é possível escolher pastas dentro da sua pasta pessoal.";
  if (err.status === 400) return "Comece o caminho por ~ (sua pasta pessoal) ou por /.";
  return "Não consegui consultar as pastas agora. Digite o caminho completo e tente de novo.";
}

/** Pasta que está sendo navegada (sem a barra final): "~/Projetos/po" → "~/Projetos"; "~" → "~". */
export function pastaAtual(v: string): string {
  if (!caminhoValido(v)) return "~";
  if (v === "~") return "~";
  const base = separar(v).base.replace(/\/+$/, "");
  return base === "" ? "/" : base;
}

/** Trechos clicáveis do caminho: "~/Projetos/app" → [~, Projetos, app], cada um com o caminho até ele (com barra final). */
export function trechos(pasta: string): { nome: string; caminho: string }[] {
  if (pasta === "/") return [{ nome: "/", caminho: "/" }];
  const partes = pasta.split("/");
  const out: { nome: string; caminho: string }[] = [];
  let acc = "";
  partes.forEach((p, i) => {
    if (i === 0) {
      acc = p === "" ? "" : p; // "" = caminho absoluto (começa por /)
      out.push({ nome: p === "" ? "/" : p, caminho: (p === "" ? "" : p) + "/" });
      return;
    }
    if (p === "") return;
    acc = `${acc}/${p}`;
    out.push({ nome: p, caminho: `${acc}/` });
  });
  return out;
}

/** Nome de pasta nova aceito: sem barra, sem "." ou "..", sem começar por espaço. Devolve a mensagem do problema ou "". */
export function problemaNoNome(nome: string): string {
  const n = nome.trim();
  if (n === "") return "Digite um nome para a pasta.";
  if (n.includes("/")) return "O nome não pode ter barra (/).";
  if (n === "." || n === "..") return "Escolha outro nome.";
  return "";
}

function IconePasta({ className, aberta }: { className?: string; aberta?: boolean }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" className={className}>
      {aberta ? (
        <path d="M2.5 15.5V5a1.5 1.5 0 0 1 1.5-1.5h3.6l1.8 2h5.1A1.5 1.5 0 0 1 16 7v1.5M2.5 15.5l2.2-6a1.5 1.5 0 0 1 1.4-1h10.6a1 1 0 0 1 .95 1.3l-1.9 5.7H2.5Z" />
      ) : (
        <path d="M2.5 5a1.5 1.5 0 0 1 1.5-1.5h3.6l1.8 2h6.6A1.5 1.5 0 0 1 17.5 7v8A1.5 1.5 0 0 1 16 16.5H4A1.5 1.5 0 0 1 2.5 15V5Z" />
      )}
    </svg>
  );
}

function IconeMais({ className }: { className?: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 20 20" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" className={className}>
      <path d="M10 4.5v11M4.5 10h11" />
    </svg>
  );
}

/**
 * Escolha da pasta do projeto: navegador de pastas (trilha clicável, subir, lista de subpastas, "Nova pasta")
 * sobre o campo com autocompletar de terminal (Tab completa, ↑/↓ escolhem, Enter abre, Esc fecha a lista).
 * A pasta nova não é criada na hora: o daemon cria ao abrir a sessão (create_folder), sem rota nova.
 */
export function PastaProjeto({ cfg, value, onChange, onConfirmar, inputRef, desabilitado }: Props) {
  const api = useMemo(() => new Api(cfg), [cfg.addr, cfg.token]);
  const [res, setRes] = useState<(FsCompleteResult & { para: string }) | null>(null);
  const [ativo, setAtivo] = useState(-1);
  const [aberto, setAberto] = useState(true);
  const [erro, setErro] = useState("");
  const [criando, setCriando] = useState(false);
  const [nomeNovo, setNomeNovo] = useState("");
  const [erroNome, setErroNome] = useState("");
  const seq = useRef(0);
  const campo = useRef<HTMLInputElement | null>(null);

  /** Consulta o daemon; respostas atrasadas (de um texto que já mudou) são descartadas. */
  async function consultar(v: string): Promise<FsCompleteResult | null> {
    const n = ++seq.current;
    try {
      const r = await api.completePath(v, querOcultas(v));
      if (n === seq.current) {
        setRes({ ...r, para: v });
        setErro("");
      }
      return r;
    } catch (e) {
      if (n === seq.current) {
        setRes(null);
        setErro(mensagem(e));
      }
      return null;
    }
  }

  useEffect(() => {
    setAtivo(-1);
    if (!caminhoValido(value)) {
      seq.current++;
      setRes(null);
      setErro(value.trim() === "" ? "" : mensagem({ status: 400 }));
      return;
    }
    const t = setTimeout(() => void consultar(value), ESPERA_MS);
    return () => clearTimeout(t);
  }, [value]);

  const itens = res?.items ?? [];
  const limpo = value.trim().replace(/\/+$/, "");
  const respondido = res !== null && res.para === value;
  /** O daemon respondeu para o texto atual e a pasta não existe: Enter abre criando (create_folder). */
  const nova = respondido && !res.valid && erro === "" && caminhoValido(value) && limpo !== "" && limpo !== "~";
  const listaVisivel = aberto && itens.length > 0;
  const pasta = pastaAtual(value);
  const trilha = trechos(pasta);
  const podeSubir = trilha.length > 1;

  /** Resposta que vale para o texto atual; se a última ainda é de outro texto, consulta de novo. */
  async function atual(): Promise<FsCompleteResult | null> {
    if (res && res.para === value) return res;
    return caminhoValido(value) ? consultar(value) : null;
  }

  function irPara(caminho: string) {
    onChange(caminho);
    setAberto(true);
    setCriando(false);
    campo.current?.focus();
  }

  function criarPasta() {
    const p = problemaNoNome(nomeNovo);
    if (p) {
      setErroNome(p);
      return;
    }
    const base = pasta === "/" ? "/" : `${pasta}/`;
    irPara(entrarEm(base, nomeNovo.trim()));
    setNomeNovo("");
    setErroNome("");
  }

  async function aoTab(e: KeyboardEvent<HTMLInputElement>) {
    if (e.shiftKey || itens.length === 0 || !caminhoValido(value)) return; // sem sugestão: o Tab segue o foco normal
    e.preventDefault();
    const r = await atual();
    if (!r || r.items.length === 0) return;
    if (ativo >= 0 && r.items[ativo]) {
      onChange(entrarEm(value, r.items[ativo].name));
      return;
    }
    const novo = completarTab(value, r.items);
    if (novo !== null) {
      onChange(novo);
      setAberto(true);
    } else {
      setAberto(true);
      setAtivo(0); // sem prefixo maior em comum: mostra a lista e destaca a primeira; o próximo Tab entra nela
    }
  }

  async function aoEnter(e: KeyboardEvent<HTMLInputElement>) {
    e.preventDefault();
    if (listaVisivel && ativo >= 0 && itens[ativo]) {
      onConfirmar(itens[ativo].path, false);
      return;
    }
    const r = await atual();
    if (r?.valid) {
      onConfirmar(r.resolved, false);
    } else if (r && value.trim() !== "" && caminhoValido(value)) {
      onConfirmar(limpo, true); // pasta nova: o dono já viu "será criada em …" antes de apertar Enter
    }
  }

  function aoTecla(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    switch (e.key) {
      case "Tab":
        void aoTab(e);
        break;
      case "Enter":
        void aoEnter(e);
        break;
      case "ArrowDown":
      case "ArrowUp": {
        if (itens.length === 0) return;
        e.preventDefault();
        if (!aberto) {
          setAberto(true);
          return;
        }
        const d = e.key === "ArrowDown" ? 1 : -1;
        setAtivo((i) => (i < 0 ? (d === 1 ? 0 : itens.length - 1) : (i + d + itens.length) % itens.length));
        break;
      }
      case "Escape":
        if (listaVisivel) {
          e.preventDefault(); // fecha só a lista; um segundo Esc (com a lista fechada) fecha o diálogo
          setAberto(false);
          setAtivo(-1);
        }
        break;
    }
  }

  function aoTeclaNome(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Enter") {
      e.preventDefault();
      criarPasta();
    } else if (e.key === "Escape") {
      e.preventDefault(); // fecha só o campo do nome, não o diálogo
      setCriando(false);
      setErroNome("");
      campo.current?.focus();
    }
  }

  function ligarRef(el: HTMLInputElement | null) {
    campo.current = el;
    if (typeof inputRef === "function") inputRef(el);
    else if (inputRef) (inputRef as { current: HTMLInputElement | null }).current = el;
  }

  const idLista = "ns-pasta-lista";
  const botaoBarra =
    "inline-flex h-8 flex-none items-center justify-center gap-1.5 rounded-full text-[12px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:pointer-events-none disabled:opacity-40";

  return (
    <div className="relative">
      <div className="overflow-hidden rounded-2xl border border-border bg-background/40">
        {/* Barra: subir, trilha clicável e Nova pasta */}
        <div className="flex items-center gap-1 px-1.5 pt-1.5">
          <button
            type="button"
            aria-label="Subir uma pasta"
            title="Subir uma pasta"
            disabled={!podeSubir || desabilitado}
            onClick={() => irPara(trilha[trilha.length - 2].caminho)}
            className={cn(botaoBarra, "w-8")}
          >
            <svg aria-hidden="true" viewBox="0 0 20 20" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
              <path d="M12.5 15 7.5 10l5-5" />
            </svg>
          </button>
          <nav aria-label="Caminho" className="flex min-w-0 flex-1 items-center overflow-hidden text-[12px]">
            <ol className="flex min-w-0 items-center">
              {trilha.map((t, i) => {
                const ultimo = i === trilha.length - 1;
                return (
                  <li key={t.caminho} className={cn("flex min-w-0 items-center", !ultimo && "flex-none")}>
                    {i > 0 && t.nome !== "/" && trilha[i - 1].nome !== "/" && (
                      <span aria-hidden="true" className="px-0.5 text-muted-foreground/50">/</span>
                    )}
                    <button
                      type="button"
                      disabled={desabilitado}
                      aria-current={ultimo ? "location" : undefined}
                      onClick={() => irPara(t.caminho)}
                      className={cn(
                        "truncate rounded-md px-1.5 py-1 transition-colors hover:bg-muted",
                        ultimo ? "font-medium text-foreground" : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {t.nome === "~" ? "Início" : t.nome}
                    </button>
                  </li>
                );
              })}
            </ol>
          </nav>
          <button
            type="button"
            disabled={desabilitado}
            aria-expanded={criando}
            onClick={() => {
              setCriando((v) => !v);
              setErroNome("");
            }}
            className={cn(botaoBarra, "px-3", criando && "bg-muted text-foreground")}
          >
            <IconeMais />
            Nova pasta
          </button>
        </div>

        {/* Campo do caminho (autocompletar de terminal) */}
        <div className="px-1.5 pb-1.5 pt-1">
          <input
            ref={ligarRef}
            id="ns-pasta"
            role="combobox"
            aria-expanded={listaVisivel}
            aria-controls={idLista}
            aria-autocomplete="list"
            aria-activedescendant={listaVisivel && ativo >= 0 ? `ns-pasta-op-${ativo}` : undefined}
            aria-describedby="ns-pasta-dica"
            aria-invalid={erro !== "" || undefined}
            autoComplete="off"
            spellCheck={false}
            disabled={desabilitado}
            value={value}
            onChange={(e) => {
              onChange(e.target.value);
              setAberto(true);
            }}
            onClick={() => setAberto(true)}
            onKeyDown={aoTecla}
            placeholder="~/Projetos/meu-projeto"
            className="h-9 w-full rounded-xl bg-muted/70 px-3 font-mono text-[12.5px] text-foreground outline-none placeholder:text-muted-foreground focus-visible:outline-2 focus-visible:outline-ring"
          />
        </div>

        {criando && (
          <div className="anim-entra border-t border-border/70 px-1.5 py-1.5">
            <div className="flex items-center gap-2 rounded-xl bg-muted px-2.5 py-1">
              <IconePasta className="flex-none text-foreground" />
              <input
                autoFocus
                aria-label="Nome da pasta nova"
                value={nomeNovo}
                onChange={(e) => {
                  setNomeNovo(e.target.value);
                  setErroNome("");
                }}
                onKeyDown={aoTeclaNome}
                placeholder="nome-da-pasta"
                spellCheck={false}
                autoComplete="off"
                className="h-8 min-w-0 flex-1 bg-transparent text-[13px] text-foreground outline-none placeholder:text-muted-foreground"
              />
              <button type="button" onClick={criarPasta} className="h-7 flex-none rounded-full bg-primary px-3 text-[12px] font-medium text-primary-foreground hover:opacity-90">
                Criar
              </button>
            </div>
            {erroNome ? (
              <p role="alert" className="px-2.5 pt-1 text-[11px] text-err">{erroNome}</p>
            ) : (
              <p className="px-2.5 pt-1 text-[11px] text-muted-foreground">
                Dentro de <span className="font-mono">{pasta}</span>. Ela é criada quando a sessão abrir.
              </p>
            )}
          </div>
        )}

        {/* Subpastas */}
        <ul
          id={idLista}
          role="listbox"
          aria-label="Pastas sugeridas"
          hidden={!listaVisivel}
          className="scroll max-h-56 border-t border-border/70 p-1.5"
        >
          {itens.map((it, i) => (
            <li
              key={it.path}
              id={`ns-pasta-op-${i}`}
              role="option"
              aria-selected={i === ativo}
              // mouseDown (não click): o campo não perde o foco ao escolher com o mouse
              onMouseDown={(e) => {
                e.preventDefault();
                onChange(entrarEm(value, it.name));
                setAberto(true);
              }}
              className={cn(
                "group flex cursor-pointer items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-[13px] transition-colors",
                i === ativo ? "bg-muted text-foreground" : "text-foreground/85 hover:bg-muted",
              )}
            >
              <IconePasta className={cn("flex-none", i === ativo ? "text-foreground" : "text-muted-foreground group-hover:text-foreground")} />
              <span className="min-w-0 flex-1 truncate">
                {it.name}
                <span className="text-muted-foreground/40">/</span>
              </span>
              <span aria-hidden="true" className="flex-none text-muted-foreground/0 transition-colors group-hover:text-muted-foreground">›</span>
            </li>
          ))}
          {res?.truncated && <li role="presentation" className="px-2.5 py-1 text-[11px] text-muted-foreground">Há mais pastas: digite mais letras para filtrar.</li>}
        </ul>

        {!listaVisivel && respondido && res.valid && itens.length === 0 && (
          <p className="border-t border-border/70 px-4 py-4 text-center text-[12px] text-muted-foreground">Nenhuma subpasta aqui.</p>
        )}
        {!listaVisivel && !aberto && itens.length > 0 && (
          <button type="button" onClick={() => setAberto(true)} className="w-full border-t border-border/70 px-4 py-2 text-[12px] text-muted-foreground hover:bg-muted hover:text-foreground">
            Mostrar pastas
          </button>
        )}
      </div>

      {nova ? (
        <div data-testid="pasta-nova" className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1.5 border border-run/40 px-3 py-2">
          <p role="status" className="min-w-0 flex-1 text-[12px] text-run">
            Essa pasta não existe. Será criada em <span className="break-all font-mono">{limpo}</span>
          </p>
          <Button variant="outline" disabled={desabilitado} onClick={() => onConfirmar(limpo, true)} className="min-h-9 flex-none gap-1.5 rounded-none">
            <IconeMais className="flex-none" />
            Criar pasta {limpo.split("/").filter(Boolean).pop() ?? limpo}
          </Button>
        </div>
      ) : (
        respondido &&
        res.valid && (
          <p className="mt-2 flex items-center gap-1.5 text-[12px] text-muted-foreground">
            <IconePasta aberta className="flex-none text-foreground" />
            <span className="min-w-0 truncate">
              A sessão abre em <span className="font-mono text-foreground">{limpo === "" ? value : limpo}</span>
            </span>
          </p>
        )
      )}
      {erro && <p role="alert" className="mt-2 text-[12px] text-err">{erro}</p>}
      <p id="ns-pasta-dica" className="mt-1.5 text-[11px] text-muted-foreground/80">
        Clique numa pasta para entrar · Tab completa · ↑ ↓ escolhem · Enter abre a sessão aqui · Esc fecha a lista
      </p>
    </div>
  );
}
