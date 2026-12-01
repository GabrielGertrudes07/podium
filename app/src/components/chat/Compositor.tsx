// Compositor do chat (plano 67B). Enter envia (Shift+Enter quebra linha); durante o turno o botão vira Parar (Esc também) e o
// que o dono digitar entra na fila, com cancelar. Colar ou arrastar imagem vira bloco de imagem de verdade; PDF e imagem
// grande passam pela cópia do daemon (/anexos); qualquer outro arquivo (plano 26) também, e vira chip com ícone, nome e tamanho.
// O "+" abre Upload (⌘U), Skills e Conectores (MenuMais). `/` abre os comandos; `@` completa pastas (o daemon só lista diretórios).
import { CLASSE_COLUNA, margemColuna } from "./ColunaChat";
import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent } from "react";
import type { AnexoSalvo, ChatAnexo, PedidoSalvo, PermissionModeRequest, Session, UpdateSessionRequest } from "@contrato/types";
import { cn } from "@/lib/cn";
import { rotuloModeloEsforco } from "@/lib/modelos";
import { ditadoNoApp, estadoDoDitado, gravar, mensagemDeEstado, type Gravacao } from "@/lib/voz";
import { PopoverCompositor } from "./PopoverCompositor";
import { ChipPermissoes, SeletorModelo } from "./SeletorModelo";
import { MAX_ANEXO } from "@/lib/anexo";
import { formatarTamanho, tipoDoArquivo, type TipoArquivo } from "@/lib/chat/menuMais";
import { MenuMais, type MenuMaisDados } from "./MenuMais";
import { caminhoDaMencao, comandosPara, IMAGENS_INLINE, lerComoBase64, MAX_IMAGEM_INLINE, mencaoNoCursor, prepararFotoCelular } from "@/lib/chat/compositor";
import { pedidosPara, textoDoPedido } from "@/lib/chat/pedidos";
import type { MensagemNaFila } from "@/hooks/useChat";
import { MiniaturaAmpliavel } from "./VisualizadorImagem";
import { EVENTO_SALVAR_RASCUNHOS } from "@/lib/versao";
import { apagarRascunho, gravarRascunho, guardarAnexosPendentes, iniciarEnvio, lerAnexosPendentes, lerRascunho, limparRascunhosVelhos, type AnexoPendente } from "@/lib/rascunho";

export interface CompositorHandle {
  /** Anexos soltos na área da sessão (AreaAnexo). Devolve o que deu certo e o que falhou, em português. */
  receberArquivos(arquivos: File[]): Promise<{ ok: number; erros: string[] }>;
  /** Acrescenta um texto ao rascunho, sem enviar (ex.: a linha "Credencial X salva em …", que não tem valor). */
  inserirTexto(texto: string): void;
}

interface Props {
  /** Plano 111: pedidos salvos (`/atalho` abre a lista; no celular viram chips acima do campo). */
  pedidos?: PedidoSalvo[];
  session: Pick<Session, "id" | "agent" | "model" | "effort" | "folder"> & Partial<Pick<Session, "permission_mode" | "pending_change">>;
  rodando: boolean;
  parando: boolean;
  fila: MensagemNaFila[];
  desabilitado?: string;
  onEnviar: (texto: string, anexos: ChatAnexo[]) => Promise<boolean>;
  onParar: () => void;
  /** Plano 92: para o turno; o daemon entrega a fila inteira, junta, no turno seguinte. */
  onPararEEnviarFila?: () => void | Promise<void>;
  onCancelarFila: (id: string) => void;
  /** Copia os bytes para a pasta de anexos do daemon e devolve o caminho. */
  copiar: (arquivo: File) => Promise<AnexoSalvo>;
  /** Pastas que combinam com o caminho (fscomplete). Opcional: sem isso o `@` não sugere. */
  completar?: (caminho: string) => Promise<{ name: string; path: string }[]>;
  /** Plano 67E: no celular o compositor fica fixo no pé com o safe-area, usa fonte de 16 px (o iOS não dá zoom), esconde a dica de teclado e ganha "Foto" (câmera) e "Imagem" (galeria). */
  celular?: boolean;
  /** Plano 88 (A): troca modelo/esforço da sessão (PATCH). Sem isso o seletor não aparece (só o texto). */
  onTrocarModelo?: (patch: UpdateSessionRequest) => Promise<void>;
  /** Plano 16: troca o modo de permissão (POST /permission-mode). Sem isso o chip fica só leitura. */
  onTrocarPermissao?: (modo: PermissionModeRequest["mode"]) => Promise<void>;
  /** Plano 22: avisa o daemon (só o fato, nunca o texto) que há texto não enviado no campo da sessão: com texto, a troca automática por contexto espera. */
  onRascunho?: (sessionId: string, temTexto: boolean) => void;
  /** Plano 26: skills e conectores do menu "+". Sem isso o menu só tem o upload. */
  menuMais?: MenuMaisDados;
  /**
   * Segredos no Podium: abre o cartão seguro de credencial (o valor nunca passa pelo compositor). Plano 41: o ChatView só passa isto
   * quando a sessão tem pedido de credencial pendente; sem isso o cadeado some.
   */
  onCredencial?: () => void;
  /** Plano 41: "Mandar credencial" no menu "+" (iniciativa do dono, sem pedido). Ausente: sem o item. */
  onMandarCredencial?: () => void;
}

type AnexoLocal = AnexoPendente; // previa: data URI da miniatura (só imagem inline)

let contador = 0;

export const Compositor = forwardRef<CompositorHandle, Props>(function Compositor({ pedidos = [], session, rodando, parando, fila, desabilitado, onEnviar, onParar, onPararEEnviarFila, onCancelarFila, copiar, completar, onTrocarModelo, onTrocarPermissao, onCredencial, onMandarCredencial, onRascunho, menuMais, celular = false }, ref) {
  const [texto, setTexto] = useState(() => lerRascunho(session.id));
  const [anexos, setAnexos] = useState<AnexoLocal[]>(() => lerAnexosPendentes(session.id));
  const [aviso, setAviso] = useState<string | null>(null);
  const [enviando, setEnviando] = useState(false);
  const [cursor, setCursor] = useState(0);
  const [indice, setIndice] = useState(0);
  const [pastas, setPastas] = useState<{ name: string; path: string }[]>([]);
  const area = useRef<HTMLTextAreaElement>(null);
  const camera = useRef<HTMLInputElement>(null);
  const galeria = useRef<HTMLInputElement>(null);
  const arquivo = useRef<HTMLInputElement>(null);
  const [arrastando, setArrastando] = useState(false);
  const [voz, setVoz] = useState<"parado" | "gravando" | "transcrevendo">("parado");
  const gravacao = useRef<Gravacao | null>(null);
  useEffect(() => () => gravacao.current?.cancelar(), []);

  // Plano 04: rascunho por sessão. Os refs guardam o que está na tela para o flush ao trocar de sessão ou desmontar.
  const textoRef = useRef(texto);
  const anexosRef = useRef(anexos);
  const idRef = useRef(session.id);
  const restaurou = useRef(false);
  textoRef.current = texto;
  anexosRef.current = anexos;
  useEffect(() => limparRascunhosVelhos(), []);
  useLayoutEffect(() => {
    const id = session.id;
    if (idRef.current !== id) {
      idRef.current = id;
      textoRef.current = lerRascunho(id);
      anexosRef.current = lerAnexosPendentes(id);
      setTexto(textoRef.current);
      setAnexos(anexosRef.current);
      setAviso(null);
      restaurou.current = true;
    } else if (texto !== "") {
      restaurou.current = true; // montagem com rascunho
    }
    return () => {
      // Sai a sessão `id` (troca ou desmontar): salva já o que está na tela, sem esperar o debounce.
      gravarRascunho(id, textoRef.current);
      guardarAnexosPendentes(id, anexosRef.current);
    };
  }, [session.id]); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => {
    if (!restaurou.current) return;
    restaurou.current = false;
    const a = area.current;
    if (a) a.setSelectionRange(texto.length, texto.length); // cursor no fim do rascunho restaurado
    setCursor(texto.length);
  }, [texto]);
  useEffect(() => {
    if (idRef.current !== session.id) return; // ainda mostra o texto da sessão anterior
    const t = setTimeout(() => gravarRascunho(session.id, texto), 300);
    return () => clearTimeout(t);
  }, [texto, session.id]);

  // Plano 77: "Atualizar agora" pede o salvamento imediato (o debounce de 300 ms ainda pode não ter gravado o último texto).
  useEffect(() => {
    const salvar = () => {
      gravarRascunho(idRef.current, textoRef.current);
      guardarAnexosPendentes(idRef.current, anexosRef.current);
    };
    window.addEventListener(EVENTO_SALVAR_RASCUNHOS, salvar);
    return () => window.removeEventListener(EVENTO_SALVAR_RASCUNHOS, salvar);
  }, []);

  // Plano 22: avisa o daemon que há texto não enviado (só o fato). O aviso vale 2 min lá: repete a cada 30 s enquanto houver texto, e
  // ao esvaziar, enviar, trocar de sessão ou fechar o chat avisa que acabou (a troca adiada roda).
  const temTexto = texto.trim() !== "";
  const onRascunhoRef = useRef(onRascunho);
  onRascunhoRef.current = onRascunho;
  useEffect(() => {
    if (!temTexto || !onRascunhoRef.current) return;
    const id = session.id;
    const avisar = (v: boolean) => onRascunhoRef.current?.(id, v);
    avisar(true);
    const t = setInterval(() => avisar(true), 30_000);
    return () => {
      clearInterval(t);
      avisar(false);
    };
  }, [temTexto, session.id]);

  const comandos = useMemo(() => comandosPara(texto), [texto]);
  const pedidosFiltrados = useMemo(() => pedidosPara(texto, pedidos), [texto, pedidos]);
  const mencao = useMemo(() => mencaoNoCursor(texto, cursor), [texto, cursor]);
  useEffect(() => {
    if (!mencao || !completar) {
      setPastas([]);
      return;
    }
    let vivo = true;
    const t = setTimeout(() => {
      completar(caminhoDaMencao(session.folder, mencao.caminho))
        .then((r) => vivo && setPastas(r.slice(0, 8)))
        .catch(() => vivo && setPastas([]));
    }, 150);
    return () => {
      vivo = false;
      clearTimeout(t);
    };
  }, [mencao, completar, session.folder]);
  const sugestoes = comandos.length > 0 || pedidosFiltrados.length > 0 ? [
    ...comandos.map((c) => ({ chave: c.nome, rotulo: `/${c.nome}`, detalhe: c.descricao, pedido: undefined as PedidoSalvo | undefined })),
    ...pedidosFiltrados.map((p) => ({ chave: `pedido:${p.atalho}`, rotulo: `/${p.atalho}`, detalhe: textoDoPedido(p), pedido: p as PedidoSalvo | undefined })),
  ] : pastas.map((p) => ({ chave: p.path, rotulo: p.name + "/", detalhe: p.path, pedido: undefined as PedidoSalvo | undefined }));

  useEffect(() => setIndice(0), [sugestoes.length]);
  useEffect(() => {
    const a = area.current;
    if (!a) return;
    a.style.height = "auto";
    a.style.height = `${Math.min(a.scrollHeight, 200)}px`;
  }, [texto]);

  const adicionar = async (arquivos: File[]) => {
    const erros: string[] = [];
    let ok = 0;
    for (let f of arquivos) {
      const nome = f.name || "imagem";
      try {
        if (celular) f = await prepararFotoCelular(f); // foto da câmera: reduz antes (o celular não copia arquivo para o Mac)
        if (IMAGENS_INLINE.has(f.type) && f.size <= MAX_IMAGEM_INLINE) {
          const data = await lerComoBase64(f);
          setAnexos((a) => [...a, { id: `a${++contador}`, nome, previa: `data:${f.type};base64,${data}`, anexo: { name: nome, media_type: f.type, data } }]);
          ok++;
        } else {
          // Qualquer tipo (plano 26): os bytes vão para a pasta de anexos do daemon e o agente lê pelo caminho.
          if (f.size > MAX_ANEXO) throw new Error(`tem ${formatarTamanho(f.size)} e passa de 20 MB, o limite de um anexo`);
          const r = await copiar(f);
          setAnexos((a) => [...a, { id: `a${++contador}`, nome, previa: null, tamanho: r.bytes ?? f.size, tipo: f.type, anexo: { name: r.name, path: r.path } }]);
          ok++;
        }
      } catch (e) {
        erros.push(`${nome}: ${e instanceof Error ? e.message : "não consegui anexar"}.`);
      }
    }
    if (erros.length) setAviso(erros.join(" "));
    return { ok, erros };
  };
  useImperativeHandle(ref, () => ({
    receberArquivos: adicionar,
    inserirTexto: (t: string) => {
      setTexto((atual) => (atual && !/\s$/.test(atual) ? `${atual} ${t}` : atual + t));
      area.current?.focus();
    },
  })); // eslint-disable-line react-hooks/exhaustive-deps

  // Plano 88 (G.1): ditado. Toca para gravar, toca de novo para parar; o texto entra na caixa SEM enviar.
  const alternarDitado = async () => {
    if (voz === "transcrevendo") return;
    if (voz === "gravando") {
      const g = gravacao.current;
      gravacao.current = null;
      if (!g) return;
      setVoz("transcrevendo");
      const r = await g.parar();
      setVoz("parado");
      if (r.ok) {
        setTexto((t) => (t && !/\s$/.test(t) ? `${t} ${r.texto}` : t + r.texto));
        area.current?.focus();
      } else {
        setAviso(r.erro);
      }
      return;
    }
    setAviso(null);
    const est = await estadoDoDitado();
    const problema = est ? mensagemDeEstado(est) : "";
    if (problema) {
      setAviso(problema);
      return;
    }
    try {
      gravacao.current = await gravar();
      setVoz("gravando");
    } catch (e) {
      setAviso(e instanceof Error ? e.message : "Não consegui abrir o microfone.");
    }
  };

  const vazio = texto.trim() === "" && anexos.length === 0;
  const enviar = async (): Promise<boolean> => {
    if (vazio || enviando || desabilitado) return false;
    setEnviando(true);
    setAviso(null);
    const enviado = texto;
    const idEnvio = session.id;
    const idsEnviados = new Set(anexos.map((a) => a.id));
    gravarRascunho(idEnvio, enviado); // o rascunho persiste com atraso (300 ms): sem isto o texto recém-digitado não estaria lá para comparar
    const encerrarEnvio = iniciarEnvio(idEnvio, enviado); // troca no meio do envio: o texto já entregue não volta como rascunho da nova
    let ok = false;
    try {
      ok = await onEnviar(texto.trim(), anexos.map((a) => a.anexo));
    } finally {
      encerrarEnvio(ok);
    }
    setEnviando(false);
    if (ok && idRef.current !== idEnvio) {
      // O dono trocou de sessão durante o envio: limpa o rascunho da sessão que enviou, sem tocar na que está na tela.
      if (lerRascunho(idEnvio) === enviado) apagarRascunho(idEnvio);
      guardarAnexosPendentes(idEnvio, lerAnexosPendentes(idEnvio).filter((a) => !idsEnviados.has(a.id)));
    } else if (ok) {
      // Só sai o que foi enviado: o que o dono digitou ou anexou enquanto o envio rodava fica.
      if (textoRef.current === enviado) apagarRascunho(idEnvio);
      setTexto((t) => (t === enviado ? "" : t));
      setAnexos((x) => x.filter((a) => !idsEnviados.has(a.id)));
      area.current?.focus();
    }
    return ok;
  };

  // Plano 08: com o turno rodando, o texto (se houver) entra na fila e a fila toda sai numa mensagem só, depois de parar o turno.
  const interromper = async () => {
    if (!rodando || !onPararEEnviarFila || desabilitado) return;
    if (!vazio) {
      if (!(await enviar())) return;
    } else if (fila.length === 0) return;
    await onPararEEnviarFila();
  };

  const escolher = (i: number) => {
    const s = sugestoes[i];
    if (!s) return;
    if (s.pedido) {
      setTexto(textoDoPedido(s.pedido));
    } else if (comandos.length > 0) {
      setTexto(`/${s.chave} `);
    } else if (mencao) {
      // O agente resolve @caminho a partir da pasta da sessão: dentro dela vai relativo; fora, absoluto.
      const base = session.folder.replace(/\/+$/, "") + "/";
      const rel = s.chave.startsWith(base) ? s.chave.slice(base.length) : s.chave;
      const novo = `${texto.slice(0, mencao.inicio)}@${rel}/${texto.slice(mencao.inicio + 1 + mencao.caminho.length)}`;
      setTexto(novo);
    }
    area.current?.focus();
  };

  const aoTeclar = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (sugestoes.length > 0) {
      if (e.key === "ArrowDown") { e.preventDefault(); setIndice((i) => (i + 1) % sugestoes.length); return; }
      if (e.key === "ArrowUp") { e.preventDefault(); setIndice((i) => (i - 1 + sugestoes.length) % sugestoes.length); return; }
      if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) { e.preventDefault(); escolher(indice); return; }
      if (e.key === "Escape") { e.preventDefault(); setTexto((t) => (comandos.length > 0 || pedidosFiltrados.length > 0 ? "" : t)); setPastas([]); return; }
    }
    if (e.key === "Escape" && rodando) {
      e.preventDefault();
      // Plano 92: com fila, Esc é "parar e enviar a fila" (o daemon entrega as mensagens juntas no turno seguinte); sem fila, só Parar.
      if (fila.length > 0 && onPararEEnviarFila) void onPararEEnviarFila();
      else onParar();
      return;
    }
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.shiftKey) {
      e.preventDefault();
      void interromper();
      return;
    }
    if (e.key === "Enter" && !e.shiftKey && !e.ctrlKey && !e.metaKey) {
      e.preventDefault();
      void enviar();
    }
  };

  const aoColar = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const arquivos = Array.from(e.clipboardData?.files ?? []);
    if (arquivos.length === 0) return;
    e.preventDefault();
    void adicionar(arquivos);
  };

  // Plano 88 (C): soltar arquivo na caixa anexa (stopPropagation: o AreaAnexo da tela também trata drop e anexaria em dobro).
  const temArquivo = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes("Files");
  const aoArrastar = (e: DragEvent) => {
    if (desabilitado || !temArquivo(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setArrastando(true);
  };
  const aoSoltar = (e: DragEvent) => {
    if (!temArquivo(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setArrastando(false);
    if (desabilitado) return;
    const arquivos = Array.from(e.dataTransfer?.files ?? []);
    if (arquivos.length) void adicionar(arquivos);
  };

  const escMenu = useRef<(() => boolean) | null>(null);
  const abrirSeletor = () => arquivo.current?.click();
  // ⌘U abre o seletor de arquivos (a tecla chega aqui pelo campo de texto ou por qualquer botão do compositor).
  const aoTeclarCompositor = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "u" && !desabilitado) {
      e.preventDefault();
      abrirSeletor();
    }
  };

  const pararMode = rodando && vazio;
  return (
    <div data-testid="compositor" data-celular={celular ? "true" : undefined} onKeyDown={aoTeclarCompositor} className={cn("flex-none", celular ? "border-t border-border bg-background pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-2" : "pb-4", margemColuna(celular))}>
      <div className={cn(CLASSE_COLUNA, "flex flex-col gap-2")}>
        {fila.length > 0 && (
          <ul data-testid="fila-chat" aria-label="Mensagens na fila" className="flex flex-col gap-1.5">
            {fila.map((m) => (
              <li key={m.id} className="flex items-center gap-2 rounded-[16px] border border-dashed border-border px-3 py-1.5 text-[13px] text-muted-foreground">
                <span className="flex-none rounded-full bg-muted px-2 text-[11px]">Na fila</span>
                <span className="min-w-0 flex-1 truncate">{m.texto || "(anexo)"}</span>
                <button type="button" onClick={() => onCancelarFila(m.id)} aria-label={`Cancelar a mensagem na fila: ${m.texto.slice(0, 40)}`} className="min-h-[44px] flex-none rounded-full px-3 text-[12px] hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]">
                  Cancelar
                </button>
              </li>
            ))}
            {rodando && onPararEEnviarFila && (
              <li className="flex justify-end">
                <button type="button" onClick={() => void onPararEEnviarFila()} disabled={parando} title="Para o turno agora; o daemon manda as mensagens da fila juntas, em ordem, no turno seguinte" className="min-h-[44px] rounded-full border border-border px-3 text-[12px] text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-50 md:min-h-[32px]">
                  {fila.length > 1 ? `Parar e enviar as ${fila.length}` : "Parar e enviar a fila"}
                </button>
              </li>
            )}
          </ul>
        )}
        {aviso && (
          <p role="alert" className="flex items-start gap-2 rounded-[14px] border border-wait/50 px-3 py-1.5 text-[12.5px] text-wait-text">
            <span className="min-w-0 flex-1">{aviso}</span>
            <button type="button" aria-label="Fechar aviso" onClick={() => setAviso(null)} className="flex-none px-1">×</button>
          </p>
        )}
        {celular && pedidos.length > 0 && (
          <div data-testid="chips-pedidos" className="-mx-1 mb-2 flex gap-2 overflow-x-auto px-1 pb-1">
            {pedidos.map((p) => (
              <button key={p.atalho} type="button" onClick={() => { setTexto(textoDoPedido(p)); area.current?.focus(); }} className="min-h-[44px] flex-none rounded-full border border-border bg-popover px-4 text-[13px]">
                /{p.atalho}
              </button>
            ))}
          </div>
        )}
        <div className="relative">
          {sugestoes.length > 0 && (
            <ul role="listbox" aria-label={comandos.length > 0 || pedidosFiltrados.length > 0 ? "Comandos" : "Pastas"} className="absolute bottom-full left-0 right-0 z-10 mb-2 max-h-[220px] overflow-y-auto rounded-[18px] border border-border bg-popover p-1 shadow-lg">
              {sugestoes.map((s, i) => (
                <li key={s.chave} role="presentation">
                  <button type="button" role="option" aria-selected={i === indice} tabIndex={-1} onMouseDown={(e) => e.preventDefault()} onClick={() => escolher(i)} className={cn("flex min-h-[44px] w-full items-baseline gap-2 rounded-[14px] px-3 py-1.5 text-left text-[13px] md:min-h-[32px]", i === indice && "bg-muted")}>
                    <span className="font-mono">{s.rotulo}</span>
                    <span className="min-w-0 truncate text-[12px] text-muted-foreground">{s.detalhe}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          <div
            data-testid="caixa-compositor"
            data-arrastando={arrastando ? "true" : undefined}
            onDragEnter={aoArrastar}
            onDragOver={aoArrastar}
            onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setArrastando(false); }}
            onDrop={aoSoltar}
            className={cn("rounded-[24px] border bg-popover py-2.5 pl-4 pr-2.5 transition-colors focus-within:border-primary [transition-duration:var(--dur-rapida)]", arrastando ? "border-primary border-dashed bg-primary/5" : "border-border")}
          >
            {arrastando && <p className="pb-1 text-[12.5px] text-primary" data-testid="soltar-aqui">Solte para anexar (qualquer arquivo, até 20 MB).</p>}
            {anexos.length > 0 && (
              <div className="flex flex-wrap gap-2 pb-2" data-testid="anexos-chat">
                {anexos.map((a) => (
                  <div key={a.id} data-testid="anexo-chip" className="relative h-16 min-w-16 rounded-[12px] border border-border bg-card">
                    {a.previa ? (
                      <MiniaturaAmpliavel imagens={[{ src: a.previa, alt: a.nome }]} indice={0} className="block h-full w-16 rounded-[11px]" imgClassName="h-full w-16 rounded-[11px] object-cover" />
                    ) : (
                      <span className="flex h-full max-w-[200px] items-center gap-2 px-3 text-[12px]" data-tipo={tipoDoArquivo(a.nome, a.tipo ?? "")}>
                        <IconeTipo tipo={tipoDoArquivo(a.nome, a.tipo ?? "")} />
                        <span className="min-w-0">
                          <span className="block truncate">{a.nome}</span>
                          {a.tamanho !== undefined && <span className="block text-[11px] text-muted-foreground">{formatarTamanho(a.tamanho)}</span>}
                        </span>
                      </span>
                    )}
                    <button type="button" aria-label={`Tirar o anexo ${a.nome}`} onClick={() => setAnexos((x) => x.filter((y) => y.id !== a.id))} className="absolute -right-3.5 -top-3.5 grid h-11 w-11 place-items-center md:-right-1.5 md:-top-1.5 md:h-6 md:w-6">
                      <span aria-hidden="true" className="grid h-5 w-5 place-items-center rounded-full bg-foreground text-[12px] leading-none text-background">×</span>
                    </button>
                  </div>
                ))}
              </div>
            )}
            <textarea
              ref={area}
              value={texto}
              disabled={!!desabilitado}
              onChange={(e) => { setTexto(e.target.value); setCursor(e.target.selectionStart); }}
              onSelect={(e) => setCursor(e.currentTarget.selectionStart)}
              onKeyDown={aoTeclar}
              onPaste={aoColar}
              rows={1}
              aria-label="Mensagem para a sessão"
              placeholder={desabilitado ?? (rodando ? `Escreva para entrar na fila… (Enter envia${onPararEEnviarFila ? ", ⌘Enter para e envia" : ""})` : "Peça algo para esta sessão… (Enter envia, Shift+Enter quebra a linha)")}
              className={cn("block max-h-[200px] min-h-[30px] w-full resize-none bg-transparent py-1 leading-[1.5] outline-none placeholder:text-muted-foreground disabled:opacity-60", celular ? "text-[16px]" : "text-[14.5px]")}
            />
            <div className="mt-1 flex items-center gap-1.5">
              {celular && (
                <>
                  <input ref={camera} type="file" accept="image/*" capture="environment" hidden data-testid="entrada-camera" onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ""; if (f.length) void adicionar(f); }} />
                  <input ref={galeria} type="file" accept="image/*" multiple hidden data-testid="entrada-galeria" onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ""; if (f.length) void adicionar(f); }} />
                  <button type="button" aria-label="Tirar foto" title="Tirar foto" disabled={!!desabilitado} onClick={() => camera.current?.click()} className="inline-flex h-11 w-11 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-40">
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-[18px] w-[18px]"><path d="M4 8h3l2-3h6l2 3h3v11H4z" /><circle cx="12" cy="13" r="3.5" /></svg>
                  </button>
                  <button type="button" aria-label="Anexar imagem da galeria" title="Anexar imagem da galeria" disabled={!!desabilitado} onClick={() => galeria.current?.click()} className="inline-flex h-11 w-11 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-40">
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-[18px] w-[18px]"><rect x="3" y="4" width="18" height="16" rx="2" /><circle cx="9" cy="10" r="1.6" /><path d="m21 16-5-5-9 9" /></svg>
                  </button>
                </>
              )}
              {/* Plano 26: "+" com Upload (⌘U), Skills e Conectores. No celular a folha de baixo faz o mesmo, ao lado de câmera e galeria. */}
              <input ref={arquivo} type="file" multiple hidden data-testid="entrada-arquivo" onChange={(e) => { const f = Array.from(e.target.files ?? []); e.target.value = ""; if (f.length) void adicionar(f); }} />
              <PopoverCompositor
                nome="Anexar"
                celular={celular}
                aoEsc={() => escMenu.current?.() ?? false}
                gatilho={({ aberto, alternar, id, ref: r }) => (
                  <button ref={r} type="button" onClick={alternar} disabled={!!desabilitado} aria-haspopup="dialog" aria-expanded={aberto} aria-controls={aberto ? id : undefined} aria-label="Anexar" title="Anexar arquivo, skills e conectores" data-testid="botao-anexar" className={cn("inline-flex flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-40", celular ? "h-11 w-11" : "h-8 w-8")}>
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true" className="h-[18px] w-[18px]"><path d="M12 5v14M5 12h14" /></svg>
                  </button>
                )}
              >
                {(fechar) => (
                  <MenuMais
                    celular={celular}
                    rodando={rodando}
                    dados={menuMais}
                    registrarEsc={(fn) => { escMenu.current = fn; }}
                    onUpload={() => { fechar(); abrirSeletor(); }}
                    onCredencial={onMandarCredencial ? () => { fechar(); onMandarCredencial(); } : undefined}
                    onSkill={(nome) => {
                      fechar();
                      setTexto((atual) => (atual && !/\s$/.test(atual) ? `${atual} /${nome} ` : `${atual}/${nome} `));
                      area.current?.focus();
                    }}
                  />
                )}
              </PopoverCompositor>
              {/* Segredos no Podium: cadeado = o agente pediu uma senha/chave (pedido pendente); leva ao cartão seguro. Sem pedido, fica no menu "+". */}
              {onCredencial && (
                <button type="button" onClick={onCredencial} disabled={!!desabilitado} aria-label="Mandar credencial pedida" title="O agente pediu uma senha ou chave: abre o cartão seguro (vai direto para ~/.config/credenciais, sem passar pelo chat)" data-testid="botao-credencial" className="inline-flex h-8 w-8 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-40">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-[17px] w-[17px]"><rect x="5" y="11" width="14" height="10" rx="2" /><path d="M8 11V7a4 4 0 0 1 8 0v4" /></svg>
                </button>
              )}
              {/* Plano 88 (G.1): microfone (ditado local). Só no app do Mac; vira "parar" enquanto grava. */}
              {!celular && ditadoNoApp() && (
                <button type="button" onClick={() => void alternarDitado()} disabled={!!desabilitado || voz === "transcrevendo"} aria-pressed={voz === "gravando"} aria-label={voz === "gravando" ? "Parar o ditado" : voz === "transcrevendo" ? "Transcrevendo…" : "Ditar por voz"} title={voz === "gravando" ? "Gravando: toque para parar e transcrever" : "Ditar por voz (o texto entra na caixa; nada é enviado)"} data-testid="botao-ditado" data-estado={voz} className={cn("inline-flex h-8 w-8 flex-none items-center justify-center rounded-full hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:opacity-60", voz === "gravando" ? "bg-err/15 text-err" : "text-muted-foreground hover:text-foreground")}>
                  {voz === "transcrevendo" ? (
                    <span aria-hidden="true" className="anim-spin inline-block h-3.5 w-3.5 rounded-full border-2 border-muted-foreground border-t-transparent" />
                  ) : (
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={cn("h-[17px] w-[17px]", voz === "gravando" && "animate-pulse")}><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3" /></svg>
                  )}
                </button>
              )}
              <span className="flex-1" />
              {pararMode ? (
                <button type="button" onClick={onParar} disabled={parando} title="Parar o turno (Esc)" className="inline-flex h-11 items-center justify-center gap-1.5 rounded-full bg-foreground px-4 text-[13px] font-medium text-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60 md:h-[34px] md:px-3.5">
                  <span aria-hidden="true" className="block h-3 w-3 rounded-[2px] bg-current" />
                  Parar
                </button>
              ) : (
                <button type="button" onClick={() => void enviar()} disabled={vazio || enviando || !!desabilitado} aria-label={rodando ? "Enviar para a fila" : "Enviar"} title={rodando ? "Entra na fila e sai quando o turno acabar" : "Enviar (Enter)"} className="inline-flex h-11 items-center justify-center gap-1.5 rounded-full bg-primary px-4 text-[13px] font-medium text-primary-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-40 md:h-[34px] md:px-3.5">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-[15px] w-[15px]"><path d="m5 12 7-7 7 7" /><path d="M12 19V5" /></svg>
                  Enviar
                </button>
              )}
            </div>
          </div>
        </div>
        {/* Plano 11: modelo/esforço e permissões saem da caixa e ficam nesta linha abaixo dela; a nota da IA fica à esquerda (só no desktop). */}
        <div className="flex items-center gap-1.5 px-1">
          {!celular && <p data-testid="aviso-ia" className="min-w-0 flex-1 text-center text-[11px] text-muted-foreground/80">O {session.agent === "codex" ? "Codex" : "Claude"} é uma IA e pode cometer erros.</p>}
          {onTrocarModelo ? (
            <SeletorModelo session={session} ocupado={rodando} onTrocar={onTrocarModelo} celular={celular} />
          ) : (
            <span data-testid="compositor-modelo" className="inline-flex h-8 min-w-0 items-center truncate px-2.5 text-[12px] text-muted-foreground">{rotuloModeloEsforco(session)}</span>
          )}
          {session.agent === "claude" && <ChipPermissoes modo={session.permission_mode} onTrocar={onTrocarPermissao} celular={celular} />}
        </div>
      </div>
    </div>
  );
});

const ROTULO_TIPO: Record<TipoArquivo, string> = { imagem: "Imagem", pdf: "PDF", compactado: "Arquivo compactado", planilha: "Planilha", codigo: "Código", texto: "Texto", arquivo: "Arquivo" };

/** Ícone do chip de anexo que não é imagem: muda pelo tipo (o nome e o tamanho ficam ao lado). */
function IconeTipo({ tipo }: { tipo: TipoArquivo }) {
  const corpo: Record<TipoArquivo, React.ReactNode> = {
    imagem: <><rect x="3" y="4" width="18" height="16" rx="2" /><circle cx="9" cy="10" r="1.6" /><path d="m21 16-5-5-9 9" /></>,
    pdf: <><path d="M6 3h9l4 4v14H6z" /><path d="M15 3v4h4M9 14h6M9 17h4" /></>,
    compactado: <><path d="M6 3h12v18H6z" /><path d="M12 3v3M12 8v2M12 12v2" /><rect x="10.5" y="15" width="3" height="3" rx="0.5" /></>,
    planilha: <><rect x="4" y="4" width="16" height="16" rx="2" /><path d="M4 10h16M4 15h16M10 4v16" /></>,
    codigo: <><path d="m8 8-4 4 4 4M16 8l4 4-4 4M13.5 6l-3 12" /></>,
    texto: <><path d="M6 3h9l4 4v14H6z" /><path d="M15 3v4h4M9 12h6M9 15h6M9 18h4" /></>,
    arquivo: <><path d="M6 3h9l4 4v14H6z" /><path d="M15 3v4h4" /></>,
  };
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" role="img" aria-label={ROTULO_TIPO[tipo]} className="h-5 w-5 flex-none text-muted-foreground">
      {corpo[tipo]}
    </svg>
  );
}
