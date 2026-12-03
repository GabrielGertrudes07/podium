// Markdown do assistente (plano 67B): GFM (tabelas, listas de tarefas), sem HTML cru e com link inerte (o texto é do agente,
// então não navega nem abre janela; o endereço fica no title e dá para copiar). Código vai para o componente com realce.
import { createContext, memo, useContext, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Codigo } from "./Codigo";
import { Diagrama } from "./Diagrama";

// Offset onde termina o bloco ainda aberto durante o streaming (-1: nenhum). Bloco mermaid aberto fica como código até fechar.
const AbertoAte = createContext(-1);

function Bloco({ texto, linguagem, fim, streaming }: { texto: string; linguagem: string; fim: number; streaming: boolean }) {
  const abertoAte = useContext(AbertoAte);
  if (linguagem === "mermaid" && !(abertoAte >= 0 && fim >= abertoAte)) return <Diagrama codigo={texto} />;
  return <Codigo codigo={texto} linguagem={linguagem} realcarAgora={!streaming} />;
}

// Cerca de abertura sem fechamento: número ímpar de linhas de cerca.
function fimDoBlocoAberto(texto: string): number {
  const n = (texto.match(/^ {0,3}(```|~~~)/gm) ?? []).length;
  return n % 2 === 1 ? texto.trimEnd().length : -1;
}

function textoDe(n: ReactNode): string {
  if (typeof n === "string") return n;
  if (Array.isArray(n)) return n.map(textoDe).join("");
  return "";
}

function componentes(streaming: boolean, semImagem = false): Components {
  return {
    // Prévia de artifact (plano 67d): imagem remota ou relativa não carrega (rastreador, caminho do app): fica só o texto alternativo.
    ...(semImagem ? { img: ({ alt }: { alt?: string }) => <span className="text-muted-foreground">[imagem{alt ? `: ${alt}` : ""}]</span> } : {}),
    a: ({ href, children }) => (
      <span title={href} className="cursor-text text-foreground underline decoration-foreground/40 underline-offset-2">
        {children}
      </span>
    ),
    // Bloco cercado vira <pre><code class="language-x">; o <pre> some para o Codigo desenhar o dele.
    pre: ({ children }) => <>{children}</>,
    code: ({ className, children, node }) => {
      const m = /language-([\w+-]+)/.exec(className ?? "");
      const texto = textoDe(children).replace(/\n$/, "");
      if (!m && !texto.includes("\n")) return <code>{children}</code>;
      return <Bloco texto={texto} linguagem={m?.[1] ?? ""} fim={node?.position?.end.offset ?? 0} streaming={streaming} />;
    },
    table: ({ children }) => (
      <div className="cx-tabela-wrap">
        <table>{children}</table>
      </div>
    ),
  };
}

// Duas instâncias estáveis: componentes novos a cada render faziam o React remontar todo bloco de código a cada pedaço de streaming.
const COMP_STREAMING = componentes(true);
const COMP_FINAL = componentes(false);
const COMP_SEM_IMAGEM = componentes(false, true);

export const Markdown = memo(function Markdown({ texto, streaming = false, semImagem = false }: { texto: string; streaming?: boolean; semImagem?: boolean }) {
  return (
    <div className="cx-md">
      <AbertoAte.Provider value={streaming ? fimDoBlocoAberto(texto) : -1}>
        <ReactMarkdown remarkPlugins={[remarkGfm]} components={semImagem ? COMP_SEM_IMAGEM : streaming ? COMP_STREAMING : COMP_FINAL}>
          {texto}
        </ReactMarkdown>
      </AbertoAte.Provider>
    </div>
  );
});
