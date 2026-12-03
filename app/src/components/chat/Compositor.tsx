// Compositor do chat (plano 67B). Enter envia (Shift+Enter quebra linha); durante o turno o botão vira Parar (Esc também) e o
// que o dono digitar entra na fila, com cancelar. Colar ou arrastar imagem vira bloco de imagem de verdade; PDF e imagem
// grande passam pela cópia do daemon (/anexos); qualquer outro arquivo (plano 26) também, e vira chip com ícone, nome e tamanho.
// O "+" abre Upload (⌘U), Skills e Conectores (MenuMais). `/` abre os comandos; `@` completa pastas (o daemon só lista diretórios).
import { FaixaRolavel } from "../FaixaRolavel";
import { CLASSE_COLUNA, margemColuna } from "./ColunaChat";
import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent } from "react";
import type { Agora, AnexoSalvo, ChatAnexo, PedidoSalvo, PermissionModeRequest, Session, UpdateSessionRequest } from "@contrato/types";
import { cn } from "@/lib/cn";
import { CAIXA_MODAL, FUNDO_MODAL } from "@/components/Modal";
import { rotuloModeloEsforco } from "@/lib/modelos";
import { PopoverCompositor } from "./PopoverCompositor";
import { ChipPermissoes, SeletorModelo } from "./SeletorModelo";
import { MAX_ANEXO } from "@/lib/anexo";
import { formatarTamanho, tipoDoArquivo, type TipoArquivo } from "@/lib/chat/menuMais";
import { MenuMais, type MenuMaisDados } from "./MenuMais";
import { caminhoDaMencao, comandosPara, IMAGENS_INLINE, lerComoBase64, MAX_IMAGEM_INLINE, mencaoNoCursor, prepararFotoCelular } from "@/lib/chat/compositor";
import { pedidosPara, textoDoPedido } from "@/lib/chat/pedidos";
import type { MensagemNaFila } from "@/hooks/useChat";
import { MarcarPrint } from "../MarcarPrint";
import { MiniaturaAmpliavel } from "./VisualizadorImagem";
import { CartaoAgora } from "./CartaoAgora";
import { ChipsResposta } from "./ChipsResposta";
import { ehPerguntaDeAndamento } from "@/lib/chat/andamento";
import type { Chip } from "@/lib/chat/chips";
import { motivoSemConexao, useConexao } from "@/lib/conexao";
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
  /** Plano 177: busca o cartão "Agora" (só a orquestradora passa). Pergunta de andamento ("iai?") mostra o cartão antes de gastar um turno; nunca bloqueia o envio. */
  agora?: () => Promise<Agora>;
  /** Plano 177: respostas rápidas escolhidas por regra (ChatView). Só aparecem com o campo vazio. */
  chips?: Chip[];
  /** Plano 239: há um cartão de pergunta aberto. `pergunta` só vem com UMA pergunta (texto livre sem ambiguidade); `responder` fecha o cartão com o texto. */
  perguntaPendente?: { pergunta?: string; responder: (texto: string) => Promise<void> };
}

type AnexoLocal = AnexoPendente; // previa: data URI da miniatura (só imagem inline)

let contador = 0;

export const Compositor = forwardRef<CompositorHandle, Props>(function Compositor({ pedidos = [], session, rodando, parando, fila, desabilitado, perguntaPendente, onEnviar, onParar, onPararEEnviarFila, copiar, completar, onTrocarModelo, onTrocarPermissao, onCredencial, onMandarCredencial, onRascunho, menuMais, celular = false, agora, chips = [] }, ref) {
  const conexao = useConexao();
  const [texto, setTexto] = useState(() => lerRascunho(session.id));
  const [anexos, setAnexos] = useState<AnexoLocal[]>(() => lerAnexosPendentes(session.id));
  const [marcando, setMarcando] = useState<AnexoLocal | null>(null);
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

  // Plano 179: a imagem marcada (marcas nos pixels; >1,5 MB já reduzida pelo mesmo caminho do #269) troca a original.
  const aplicarMarcas = async (alvo: AnexoLocal, arq: File, legenda: string) => {
    try {
      if (arq.size > MAX_IMAGEM_INLINE) throw new Error("a imagem marcada passa de 5 MB");
      const data = await lerComoBase64(arq);
      setAnexos((l) => l.map((a) => (a.id === alvo.id ? { ...a, previa: `data:${arq.type};base64,${data}`, legenda, anexo: { name: arq.name, media_type: arq.type, data } } : a)));
      setMarcando(null);
    } catch (e) {
      setAviso(`Não consegui aplicar as marcas: ${e instanceof Error ? e.message : "erro desconhecido"}.`);
      setMarcando(null);
    }
  };

  const adicionar = async (arquivos: File[]) => {
    const erros: string[] = [];
    let ok = 0;
    for (let f of arquivos) {
      let nome = f.name || "imagem";
      try {
        if (celular) f = await prepararFotoCelular(f); // foto da câmera: reduz antes (o celular não copia arquivo para o Mac)
        // Plano 170: imagem que não cabe no bloco inline (5 MB; o daemon recusa acima de 8 MB) é reduzida em vez de virar cartão sem miniatura e sem ser vista pelo agente.
        else if (IMAGENS_INLINE.has(f.type) && f.size > MAX_IMAGEM_INLINE) f = await prepararFotoCelular(f, MAX_IMAGEM_INLINE);
        if (f.name && f.name !== nome && f.type === "image/jpeg") nome = f.name; // a extensão acompanha o formato novo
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

  const vazio = texto.trim() === "" && anexos.length === 0;
  // Plano 177: cartão "Agora". `cartao` guarda o texto que o abriu: Enter de novo com o mesmo texto envia; editar o texto fecha.
  const [cartao, setCartao] = useState<{ agora: Agora; texto: string } | null>(null);
  useEffect(() => setCartao((c) => (c && c.texto !== texto.trim() ? null : c)), [texto]);
  useEffect(() => setCartao(null), [session.id]);
  const enviar = async (forcar = false): Promise<boolean> => {
    if (vazio || enviando || desabilitado || conexao.semConexao) return false; // sem conexão o texto fica no campo (rascunho editável)
    const t = texto.trim();
    if (agora && !forcar && !rodando && anexos.length === 0 && !(cartao && cartao.texto === t) && ehPerguntaDeAndamento(t)) {
      setEnviando(true);
      try {
        const a = await agora();
        if (a.filhas.length > 0) {
          setCartao({ agora: a, texto: t });
          return false;
        }
      } catch {
        // sem o cartão a pergunta segue como mensagem normal: o cartão é atalho, nunca depende do daemon
      } finally {
        setEnviando(false);
      }
    }
    setEnviando(true);
    setAviso(null);
    const enviado = texto;
    const idEnvio = session.id;
    const idsEnviados = new Set(anexos.map((a) => a.id));
    gravarRascunho(idEnvio, enviado); // o rascunho persiste com atraso (300 ms): sem isto o texto recém-digitado não estaria lá para comparar
    const encerrarEnvio = iniciarEnvio(idEnvio, enviado); // troca no meio do envio: o texto já entregue não volta como rascunho da nova
    let ok = false;
    try {
      ok = await onEnviar([texto.trim(), ...anexos.map((a) => a.legenda).filter(Boolean)].join("\n\n"), anexos.map((a) => a.anexo));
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

  const [respondendo, setRespondendo] = useState(false);
  const [erroResposta, setErroResposta] = useState("");
  const responderCartao = async () => {
    if (!perguntaPendente?.pergunta || texto.trim() === "" || respondendo || desabilitado) return;
    const enviado = texto;
    setRespondendo(true);
    setErroResposta("");
    try {
      await perguntaPendente.responder(enviado.trim());
      apagarRascunho(session.id);
      setTexto((t) => (t === enviado ? "" : t));
    } catch {
      setErroResposta("Não consegui responder a pergunta. Tente de novo ou responda no cartão.");
    } finally {
      setRespondendo(false);
    }
  };
  const irAoCartao = () => {
    const c = document.querySelector('[data-testid="ask-aberto"]');
    (c as HTMLElement | null)?.scrollIntoView?.({ block: "center", behavior: "smooth" });
    (c as HTMLElement | null)?.focus?.();
  };
  const pararMode = rodando && vazio;
  return (
    <div data-testid="compositor" data-celular={celular ? "true" : undefined} onKeyDown={aoTeclarCompositor} className={cn("flex-none", celular ? "bg-superficie-1 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-2" : "pb-3", margemColuna(celular))}>
      <div className={cn(CLASSE_COLUNA, "flex flex-col gap-2")}>
        {perguntaPendente && (
          <div data-testid="aviso-pergunta" role="status" className="flex flex-wrap items-center gap-2 rounded-[14px] border border-aviso-borda px-3 py-1.5 text-[12.5px] text-aviso-texto">
            <span className="min-w-0 flex-1">
              Há uma pergunta aberta acima: responda ali.{" "}
              <button type="button" onClick={irAoCartao} className="min-h-[44px] underline md:min-h-0">Ir para a pergunta</button>
            </span>
            {perguntaPendente.pergunta && texto.trim() !== "" && (
              <button type="button" disabled={respondendo || !!desabilitado} onClick={() => void responderCartao()} className="min-h-[44px] flex-none rounded-full border border-border px-3 hover:bg-muted md:min-h-[32px]">
                Enviar como resposta
              </button>
            )}
            {erroResposta && <span role="alert" className="basis-full text-err">{erroResposta}</span>}
          </div>
        )}
        {aviso && (
          <p role="alert" className="flex items-start gap-2 rounded-[14px] border border-aviso-borda px-3 py-1.5 text-[12.5px] text-aviso-texto">
            <span className="min-w-0 flex-1">{aviso}</span>
            <button type="button" aria-label="Fechar aviso" onClick={() => setAviso(null)} className="flex-none px-1">×</button>
          </p>
        )}
        {celular && pedidos.length > 0 && (
          <FaixaRolavel externoClassName="mb-2" className="scroll-x px-1 pb-1"><div data-testid="chips-pedidos" className="flex flex-none gap-2">
            {pedidos.map((p) => (
              <button key={p.atalho} type="button" onClick={() => { setTexto(textoDoPedido(p)); area.current?.focus(); }} className="min-h-[44px] flex-none rounded-full border border-border bg-popover px-4 text-[13px]">
                /{p.atalho}
              </button>
            ))}
          </div></FaixaRolavel>
        )}
        {cartao && (
          <CartaoAgora
            agora={cartao.agora}
            onFechar={() => setCartao(null)}
            onPerguntar={() => { setCartao(null); void enviar(true); }}
          />
        )}
        {!cartao && texto === "" && anexos.length === 0 && !desabilitado && chips.length > 0 && (
          <ChipsResposta
            chips={chips}
            onEnviar={(frase) => void onEnviar(frase, [])}
            onEditar={(frase) => { setTexto(frase); area.current?.focus(); }}
            className={celular ? "-mx-1 flex-nowrap overflow-x-auto px-1 pb-1" : undefined}
          />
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
            className={cn("rounded-[24px] border bg-superficie-2 py-2 pl-4 pr-2.5 transition-colors focus-within:border-primary [transition-duration:var(--dur-rapida)]", arrastando ? "border-primary border-dashed bg-primary/5" : "border-transparent")}
          >
            {arrastando && <p className="pb-1 text-[12.5px] text-foreground" data-testid="soltar-aqui">Solte para anexar (qualquer arquivo, até 20 MB).</p>}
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
                    {a.previa && (
                      <button type="button" data-testid="anexo-marcar" aria-label={`Marcar o print ${a.nome}`} onClick={() => setMarcando(a)} title="Marcar" className="absolute bottom-0.5 left-0.5 flex min-h-[44px] min-w-[44px] items-center justify-center rounded bg-foreground/80 text-background md:min-h-[24px] md:min-w-[24px] md:bottom-1 md:left-1">
                        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" data-icone="lapis">
                          <path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z" />
                          <path d="m15 5 4 4" />
                        </svg>
                      </button>
                    )}
                    <button type="button" aria-label={`Tirar o anexo ${a.nome}`} onClick={() => setAnexos((x) => x.filter((y) => y.id !== a.id))} className="absolute -right-3.5 -top-3.5 grid h-11 w-11 place-items-center md:-right-1.5 md:-top-1.5 md:h-6 md:w-6">
                      <span aria-hidden="true" className="grid h-5 w-5 place-items-center rounded-full bg-foreground text-[12px] leading-none text-background">×</span>
                    </button>
                  </div>
                ))}
              </div>
            )}
            {marcando?.previa && (
              <div role="dialog" aria-modal="true" aria-label="Marcar o print" className={cn("fixed inset-0 z-50 flex items-center justify-center p-4", FUNDO_MODAL)}>
                <div className={cn("rounded-[22px] p-5", CAIXA_MODAL)}>
                  <MarcarPrint key={marcando.id} src={marcando.previa} nome={marcando.nome} onCancelar={() => setMarcando(null)} onAplicar={(f, l) => void aplicarMarcas(marcando, f, l)} />
                </div>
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
              className={cn("block max-h-[200px] min-h-[30px] w-full resize-none bg-transparent py-1 leading-[1.5] outline-none placeholder:text-muted-foreground disabled:opacity-60", "text-[16px]")}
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
              <span className="flex-1" />
              {pararMode ? (
                <button type="button" onClick={onParar} disabled={parando} title="Parar o turno (Esc)" className="inline-flex h-11 items-center justify-center gap-1.5 rounded-full bg-foreground px-4 text-[14px] font-medium text-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60 md:h-[34px] md:px-3.5">
                  <span aria-hidden="true" className="block h-3 w-3 rounded-[2px] bg-current" />
                  Parar
                </button>
              ) : (
                <button type="button" onClick={() => void enviar()} disabled={vazio || enviando || !!desabilitado || conexao.semConexao} aria-label={rodando ? "Enviar para a fila" : "Enviar"} title={motivoSemConexao(conexao) ?? (rodando ? "Entra na fila e sai quando o turno acabar" : "Enviar (Enter)")} className="inline-flex h-11 items-center justify-center gap-1.5 rounded-full bg-primary px-4 text-[14px] font-medium text-primary-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-40 md:h-[34px] md:px-3.5">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className="h-[15px] w-[15px]"><path d="m5 12 7-7 7 7" /><path d="M12 19V5" /></svg>
                  Enviar
                </button>
              )}
            </div>
          </div>
        </div>
        {/* Plano 11: modelo/esforço e permissões saem da caixa e ficam nesta linha abaixo dela; a nota da IA fica à esquerda (só no desktop). */}
        <div className="flex items-center gap-1.5 px-1">
          {!celular && <p data-testid="aviso-ia" className="min-w-0 flex-1 text-center text-[12px] text-muted-foreground">O {session.agent === "codex" ? "Codex" : "Claude"} é uma IA e pode cometer erros.</p>}
          {onTrocarModelo ? (
            <SeletorModelo session={session} ocupado={rodando} onTrocar={onTrocarModelo} celular={celular} />
          ) : (
            <span data-testid="compositor-modelo" className="inline-flex h-8 min-w-0 items-center truncate px-2.5 text-[13px] text-muted-foreground">{rotuloModeloEsforco(session)}</span>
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
