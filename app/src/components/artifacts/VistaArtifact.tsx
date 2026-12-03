// Prévia de um artifact (plano 67d). HTML e SVG rodam em iframe isolado (sandbox sem same-origin + CSP no srcdoc); markdown usa o
// renderizador do chat (sem HTML cru, sem imagem remota); imagem vira <img> de data URI. O conteúdo vem do daemon, que já validou
// caminho, tamanho e tipo e embutiu os arquivos relativos.
import { useEffect, useMemo, useState } from "react";
import { Api, type ConteudoArtifact, type DaemonConfig } from "@/lib/api";
import { ehElectron } from "@/lib/ambiente";
import { montarSrcdoc, SANDBOX_ARTIFACT } from "@/lib/artifacts/srcdoc";
import { cn } from "@/lib/cn";
import { Codigo } from "@/components/chat/Codigo";
import { Markdown } from "@/components/chat/Markdown";
import { Button } from "@/components/ui";

/**
 * No app do Mac, a prévia HTML vem por um protocolo próprio (podium-previa://), com a CSP dela: um iframe `srcdoc` herda o CSP do
 * app (`script-src 'self'`) e perderia todo script. O token fica com o processo principal; a URL só diz sessão, id, caminho e versão.
 */
export function urlDaPrevia(sessionId: string, art: { id: string; path: string }, versao: number | undefined, recarga: number): string {
  const v = versao ? `&v=${versao}` : "";
  return `podium-previa://${sessionId}/${art.id}?path=${encodeURIComponent(art.path)}${v}&r=${recarga}`;
}

export interface ArtifactRef {
  id: string;
  path: string;
  title: string;
  type: "html" | "md" | "svg" | "image";
}

interface Props {
  cfg: DaemonConfig;
  sessionId: string;
  art: ArtifactRef;
  /** Versão a pedir ao daemon; ausente = o arquivo como está agora. */
  versao?: number;
  /** Muda quando há versão nova (refaz a busca de quem acompanha a última). */
  chave?: number;
  modo: "inline" | "painel" | "miniatura";
  visao?: "previa" | "codigo";
  /** Só na miniatura: o conteúdo não pôde ser carregado; quem chamou cai no cartão simples. */
  aoErro?: () => void;
}

type Carga = { estado: "carregando" } | { estado: "erro"; msg: string } | { estado: "ok"; c: ConteudoArtifact };

export function VistaArtifact({ cfg, sessionId, art, versao, chave, modo, visao = "previa", aoErro }: Props) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const [carga, setCarga] = useState<Carga>({ estado: "carregando" });
  const [tentativa, setTentativa] = useState(0);

  useEffect(() => {
    let vivo = true;
    setCarga({ estado: "carregando" });
    api.artifact(sessionId, art, versao).then(
      (c) => vivo && setCarga({ estado: "ok", c }),
      (e: unknown) => vivo && setCarga({ estado: "erro", msg: e instanceof Error ? e.message : "Não consegui abrir a prévia." }),
    );
    return () => {
      vivo = false;
    };
  }, [api, sessionId, art, versao, chave, tentativa]);

  const erroCarga = carga.estado === "erro";
  useEffect(() => {
    if (modo === "miniatura" && erroCarga) aoErro?.();
  }, [modo, erroCarga, aoErro]);

  if (modo === "miniatura") return <Miniatura carga={carga} art={art} sessionId={sessionId} versao={versao} chave={chave} />;
  const dentro = modo === "painel";
  const nativo = ehElectron();
  if (carga.estado === "carregando") return <p role="status" data-testid="artifact-carregando" className="p-4 text-[13px] text-muted-foreground">Abrindo a prévia…</p>;
  if (carga.estado === "erro")
    return (
      <div role="alert" data-testid="artifact-erro" className="flex flex-col items-start gap-2 p-4 text-[13px]">
        <p className="text-err">{carga.msg}</p>
        <Button onClick={() => setTentativa((n) => n + 1)} className="min-h-[44px] md:min-h-[32px]">Tentar de novo</Button>
      </div>
    );
  const c = carga.c;
  return (
    <div className={cn("flex min-h-0 flex-col", dentro && "flex-1")}>
      {c.omitidos > 0 && (
        <p data-testid="artifact-omitidos" className="px-3 py-1.5 text-[12px] text-aviso-texto">
          {c.omitidos === 1 ? "1 arquivo da pasta não pôde ser embutido" : `${c.omitidos} arquivos da pasta não puderam ser embutidos`} (grande demais, fora da pasta da sessão ou tipo não permitido); a página pode aparecer incompleta.
        </p>
      )}
      {visao === "codigo" && c.tipo !== "image" ? (
        <div data-testid="artifact-codigo" className={cn("min-h-0 overflow-auto p-3", dentro && "flex-1")}>
          <Codigo codigo={c.texto} linguagem={c.tipo === "md" ? "markdown" : "xml"} />
        </div>
      ) : c.tipo === "image" ? (
        <div className={cn("grid place-items-center overflow-auto p-3", dentro ? "flex-1" : "max-h-[320px]")}>
          <img data-testid="artifact-imagem" alt={art.title} src={c.dataUrl} className={cn("max-w-full object-contain", dentro ? "max-h-full" : "max-h-[300px]")} />
        </div>
      ) : c.tipo === "md" ? (
        <div data-testid="artifact-md" className={cn("min-h-0 overflow-auto text-[14px] leading-[1.7]", dentro ? "flex-1 px-6 py-6 md:px-10" : "max-h-[360px] px-4 py-3")}>
          <div className={dentro ? "mx-auto max-w-[68ch]" : undefined}>
            <Markdown texto={c.texto} semImagem />
          </div>
        </div>
      ) : (
        <>
          {c.tipo === "html" && !nativo && (
            <p data-testid="artifact-estatica" className="px-3 py-1.5 text-[12px] text-muted-foreground">
              Prévia estática: os scripts da página só rodam no app do Mac.
            </p>
          )}
          <iframe
            data-testid="artifact-iframe"
            title={`Prévia de ${art.title}`}
            sandbox={SANDBOX_ARTIFACT}
            referrerPolicy="no-referrer"
            {...(c.tipo === "html" && nativo ? { src: urlDaPrevia(sessionId, art, versao, (chave ?? 0) * 100 + tentativa) } : { srcDoc: montarSrcdoc(c.tipo === "html" ? "html" : "svg", c.texto) })}
            className={cn("w-full border-0 bg-white", dentro ? "min-h-0 flex-1" : c.tipo === "svg" ? "h-[320px]" : "h-[360px]")}
          />
        </>
      )}
    </div>
  );
}

/** Altura do recorte da miniatura no cartão (plano 282). */
export const ALTURA_MINIATURA = 220;

/** Miniatura do cartão: mesmo documento, sandbox e CSP do painel, reduzida e sem interação; o clique é do cartão. */
function Miniatura({ carga, art, sessionId, versao, chave }: { carga: Carga; art: ArtifactRef; sessionId: string; versao?: number; chave?: number }) {
  if (carga.estado !== "ok") return <div data-testid="artifact-miniatura-vazia" className="h-full w-full" />;
  const c = carga.c;
  if (c.tipo === "image") return <img data-testid="artifact-imagem" alt="" aria-hidden="true" src={c.dataUrl} className="h-full w-full object-cover object-top" />;
  if (c.tipo === "md")
    return (
      <div data-testid="artifact-md" className="h-full overflow-hidden px-4 py-3 text-[13px] leading-[1.6]">
        <Markdown texto={c.texto} semImagem />
      </div>
    );
  const src = c.tipo === "html" && ehElectron() ? { src: urlDaPrevia(sessionId, art, versao, (chave ?? 0) * 100) } : { srcDoc: montarSrcdoc(c.tipo === "html" ? "html" : "svg", c.texto) };
  // Renderiza em 2x a largura e reduz a 50%: a página aparece inteira na largura, recortada só na altura.
  return (
    <iframe
      data-testid="artifact-iframe"
      title={`Prévia de ${art.title}`}
      tabIndex={-1}
      sandbox={SANDBOX_ARTIFACT}
      referrerPolicy="no-referrer"
      {...src}
      style={{ width: "200%", height: `${ALTURA_MINIATURA * 2}px`, transform: "scale(0.5)", transformOrigin: "top left" }}
      className="pointer-events-none block border-0 bg-white"
    />
  );
}
