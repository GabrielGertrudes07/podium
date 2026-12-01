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
  modo: "inline" | "painel";
  visao?: "previa" | "codigo";
}

type Carga = { estado: "carregando" } | { estado: "erro"; msg: string } | { estado: "ok"; c: ConteudoArtifact };

export function VistaArtifact({ cfg, sessionId, art, versao, chave, modo, visao = "previa" }: Props) {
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
        <p data-testid="artifact-omitidos" className="px-3 py-1.5 text-[12px] text-wait-text">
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
        <div data-testid="artifact-md" className={cn("min-h-0 overflow-auto px-4 py-3 text-[14px] leading-[1.6]", dentro ? "flex-1" : "max-h-[360px]")}>
          <Markdown texto={c.texto} semImagem />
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
