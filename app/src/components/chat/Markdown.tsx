// Markdown do assistente (plano 67B): GFM (tabelas, listas de tarefas), sem HTML cru e com link inerte (o texto é do agente,
// então não navega nem abre janela; o endereço fica no title e dá para copiar). Código vai para o componente com realce.
import { memo, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Codigo } from "./Codigo";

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
      <span title={href} className="cursor-text text-primary underline decoration-primary/40 underline-offset-2">
        {children}
      </span>
    ),
    // Bloco cercado vira <pre><code class="language-x">; o <pre> some para o Codigo desenhar o dele.
    pre: ({ children }) => <>{children}</>,
    code: ({ className, children }) => {
      const m = /language-([\w+-]+)/.exec(className ?? "");
      const texto = textoDe(children).replace(/\n$/, "");
      if (!m && !texto.includes("\n")) return <code>{children}</code>;
      return <Codigo codigo={texto} linguagem={m?.[1] ?? ""} realcarAgora={!streaming} />;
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
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={semImagem ? COMP_SEM_IMAGEM : streaming ? COMP_STREAMING : COMP_FINAL}>
        {texto}
      </ReactMarkdown>
    </div>
  );
});
