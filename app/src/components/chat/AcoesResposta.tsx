// Plano 86 (I): barra de ações embaixo de cada resposta do assistente: Copiar, Ouvir, Gostei, Não gostei, Tentar de novo e a
// hora relativa. "Gostei/Não gostei" é marca LOCAL (localStorage, por id da mensagem): nada sai do dispositivo, não há envio.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { alternarMarca, horaAoLado, horaExata, horaRelativa, marcaDe, textoParaFala, type Marca } from "@/lib/chat/respostaAcoes";

/** Plano 111: "Enviar para…". `listar` devolve as sessões que podem receber; `enviar` repassa o trecho e diz se entrou na fila. */
export interface EnviarPara {
  listar: () => Promise<{ id: string; title: string }[]>;
  enviar: (destinoId: string, trecho: string) => Promise<{ queued: boolean }>;
}

const BASE =
  "inline-flex h-11 w-11 items-center justify-center rounded-full text-muted-foreground/80 hover:bg-superficie-3 md:h-8 md:w-8 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary disabled:cursor-not-allowed disabled:opacity-40 md:h-7 md:w-7";

function Icone({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  );
}

function Botao({ nome, onClick, pressionado, desabilitado, children }: { nome: string; onClick: () => void; pressionado?: boolean; desabilitado?: boolean; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={nome}
      title={nome}
      aria-pressed={pressionado}
      disabled={desabilitado}
      onClick={onClick}
      className={cn(BASE, pressionado && "bg-muted text-foreground")}
    >
      {children}
    </button>
  );
}

/** Um único relógio de 1 min para todas as barras da conversa (centenas de respostas não criam centenas de timers). */
const ouvintes = new Set<() => void>();
let relogio: ReturnType<typeof setInterval> | null = null;
function useAgora(): Date {
  const [agora, setAgora] = useState(() => new Date());
  useEffect(() => {
    const f = () => setAgora(new Date());
    ouvintes.add(f);
    relogio ??= setInterval(() => ouvintes.forEach((o) => o()), 60_000); // "agora" vira "há 1 min" sozinho
    return () => {
      ouvintes.delete(f);
      if (ouvintes.size === 0 && relogio) {
        clearInterval(relogio);
        relogio = null;
      }
    };
  }, []);
  return agora;
}

interface Props {
  /** Id estável da mensagem (sessão + chave da entrada): a marca Gostei/Não gostei fica guardada por ele. */
  id: string;
  /** Markdown da resposta: é o que Copiar leva e o que Ouvir lê. */
  texto: string;
  ts: string;
  /** Só a última resposta: sempre visível e com "Tentar de novo". As outras mostram a barra ao passar o mouse (no celular, sempre). */
  ultima: boolean;
  /** Reenvia a última mensagem do dono como turno novo. Ausente: não há o que reenviar e o botão não aparece. */
  onTentarDeNovo?: () => void;
  enviarPara?: EnviarPara;
  /** Há turno em andamento: Tentar de novo fica desabilitado. */
  rodando: boolean;
}

export function AcoesResposta({ id, texto, ts, ultima, onTentarDeNovo, enviarPara, rodando }: Props) {
  const [seletor, setSeletor] = useState<{ id: string; title: string }[] | null>(null);
  const [aviso, setAviso] = useState("");
  const [marca, setMarca] = useState<Marca | null>(() => marcaDe(id));
  const [copiado, setCopiado] = useState(false);
  const [falando, setFalando] = useState(false);
  const agora = useAgora();
  const minhaFala = useRef<SpeechSynthesisUtterance | null>(null);
  const fala = typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance !== "undefined";

  useEffect(() => setMarca(marcaDe(id)), [id]);
  useEffect(() => {
    if (!copiado) return;
    const t = setTimeout(() => setCopiado(false), 1800);
    return () => clearTimeout(t);
  }, [copiado]);
  useEffect(
    () => () => {
      // Só ao desmontar, e só se a fala em curso é desta resposta: ouvir a B não pode calar a B quando a A termina.
      const u = minhaFala.current;
      if (u && typeof window !== "undefined" && "speechSynthesis" in window && window.speechSynthesis.speaking) window.speechSynthesis.cancel();
    },
    [],
  );

  async function copiar() {
    try {
      await navigator.clipboard.writeText(texto);
      setCopiado(true);
    } catch {
      setCopiado(false); // sem permissão do navegador: o botão só não confirma
    }
  }

  function ouvir() {
    if (!fala) return;
    if (falando) {
      minhaFala.current = null;
      window.speechSynthesis.cancel();
      setFalando(false);
      return;
    }
    const u = new SpeechSynthesisUtterance(textoParaFala(texto));
    u.lang = "pt-BR";
    const acabou = () => {
      if (minhaFala.current === u) {
        minhaFala.current = null;
        setFalando(false);
      }
    };
    u.onend = acabou;
    u.onerror = acabou;
    minhaFala.current = u;
    window.speechSynthesis.cancel();
    window.speechSynthesis.speak(u);
    setFalando(true);
  }

  async function abrirSeletor() {
    if (seletor) return setSeletor(null);
    setAviso("");
    try {
      setSeletor(await enviarPara!.listar());
    } catch {
      setAviso("Não consegui listar as sessões.");
    }
  }

  async function repassar(destino: { id: string; title: string }) {
    setSeletor(null);
    try {
      const r = await enviarPara!.enviar(destino.id, texto);
      setAviso(r.queued ? `Entrou na fila de ${destino.title}.` : `Enviado para ${destino.title}.`);
    } catch {
      setAviso(`Não consegui enviar para ${destino.title}.`);
    }
  }

  const relativa = horaRelativa(ts, agora);
  return (
    <div
      data-testid="acoes-resposta"
      data-ultima={ultima ? "true" : "false"}
      className={cn("-ml-2 flex flex-wrap items-center gap-0.5 transition-opacity focus-within:opacity-100", ultima ? "opacity-100" : "opacity-100 md:opacity-0 md:group-hover/resposta:opacity-100")}
    >
      <Botao nome={copiado ? "Copiado" : "Copiar"} onClick={() => void copiar()}>
        {copiado ? (
          <Icone>
            <path d="M5 12.5l4.5 4.5L19 7.5" />
          </Icone>
        ) : (
          <Icone>
            <rect x="9" y="9" width="11" height="11" rx="2.5" />
            <path d="M5 15V6.5A2.5 2.5 0 0 1 7.5 4H15" />
          </Icone>
        )}
      </Botao>
      {fala && (
        <Botao nome={falando ? "Parar" : "Ouvir"} onClick={ouvir} pressionado={falando}>
          {falando ? (
            <Icone>
              <rect x="6.5" y="6.5" width="11" height="11" rx="2" fill="currentColor" />
            </Icone>
          ) : (
            <Icone>
              <path d="M4 10v4h3.5l4.5 3.5v-11L7.5 10H4z" />
              <path d="M15.5 9.5a4 4 0 0 1 0 5M18 7a7.5 7.5 0 0 1 0 10" />
            </Icone>
          )}
        </Botao>
      )}
      <Botao nome="Gostei" pressionado={marca === "gostei"} onClick={() => setMarca(alternarMarca(id, "gostei"))}>
        <Icone>
          <path d="M7 10.5v9H4.5v-9H7zM7 10.5l3.5-6.5c1.5 0 2.5 1.2 2.2 2.7L12.2 9H18a2 2 0 0 1 2 2.4l-1.2 6.5a2 2 0 0 1-2 1.6H7" />
        </Icone>
      </Botao>
      <Botao nome="Não gostei" pressionado={marca === "nao"} onClick={() => setMarca(alternarMarca(id, "nao"))}>
        <Icone>
          <path d="M7 13.5v-9H4.5v9H7zM7 13.5l3.5 6.5c1.5 0 2.5-1.2 2.2-2.7L12.2 15H18a2 2 0 0 0 2-2.4l-1.2-6.5a2 2 0 0 0-2-1.6H7" />
        </Icone>
      </Botao>
      {enviarPara && (
        <Botao nome="Enviar para…" pressionado={seletor !== null} onClick={() => void abrirSeletor()}>
          <Icone>
            <path d="M4 12l16-7-6 15-2.5-6L4 12z" />
          </Icone>
        </Botao>
      )}
      {ultima && onTentarDeNovo && (
        <Botao nome="Tentar de novo" desabilitado={rodando} onClick={onTentarDeNovo}>
          <Icone>
            <path d="M4.5 12a7.5 7.5 0 0 1 13-5.1L19.5 9M19.5 4.5V9H15M19.5 12a7.5 7.5 0 0 1-13 5.1L4.5 15M4.5 19.5V15H9" />
          </Icone>
        </Botao>
      )}
      {relativa && (
        <time data-testid="hora-resposta" dateTime={ts} title={horaExata(ts)} className="ml-1.5 text-[11.5px] text-muted-foreground">
          {relativa} · {horaAoLado(ts, agora)}
        </time>
      )}
    {seletor && (
        <ul role="listbox" aria-label="Enviar para a sessão" className="basis-full rounded-[14px] border border-border bg-popover p-1 shadow-lg">
          {seletor.length === 0 && <li className="px-3 py-2 text-[12.5px] text-muted-foreground">Nenhuma outra sessão viva.</li>}
          {seletor.map((d) => (
            <li key={d.id} role="presentation">
              <button type="button" role="option" aria-selected={false} onClick={() => void repassar(d)} className="flex min-h-[44px] w-full items-center rounded-[10px] px-3 text-left text-[13px] hover:bg-muted md:min-h-[32px]">
                {d.title}
              </button>
            </li>
          ))}
        </ul>
      )}
      {aviso && <p role="status" className="basis-full px-2 text-[12px] text-muted-foreground">{aviso}</p>}
    </div>
  );
}
