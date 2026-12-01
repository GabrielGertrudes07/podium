// Como um artifact aparece NA conversa (plano 67d): pequeno = cartão com a prévia inline (iframe isolado, imagem, markdown);
// grande, ou que já foi ao painel = chip que abre o painel; versão nova de um já mostrado = linha "atualizado (vN)".
// Nada aqui muda de altura depois de pronto (a conversa não pula): o cartão tem altura fixa e rola por dentro.
import type { ChatArtifactEvent } from "@contrato/types";
import { formaNaConversa } from "@/lib/artifacts/registro";
import { useArtifacts, useSessaoDoChat } from "./ArtifactsProvider";
import { VistaArtifact } from "./VistaArtifact";

const ROTULO: Record<ChatArtifactEvent["type"], string> = { html: "Página", md: "Documento", svg: "Imagem vetorial", image: "Imagem" };

interface Props {
  ev: ChatArtifactEvent;
  /** Primeira vez que este artifact aparece na conversa (os seguintes viram "atualização" ou chip). */
  primeiraVez: boolean;
}

export function BlocoArtifact({ ev, primeiraVez }: Props) {
  const arts = useArtifacts();
  const sessao = useSessaoDoChat();
  const reg = sessao ? arts.registroDe(sessao.sessionId, ev.id) : undefined;
  const forma = formaNaConversa(reg, ev, primeiraVez);
  const abrir = sessao ? () => arts.abrir(sessao.sessionId, ev.id, ev.version) : undefined;

  if (forma === "cartao" && sessao) {
    return (
      <figure data-testid="artifact-cartao" className="overflow-hidden rounded-[16px] border border-border">
        <figcaption className="flex items-center gap-2 border-b border-border px-3 py-1.5 text-[12.5px]">
          <span className="min-w-0 flex-1 truncate font-medium">{ev.title}</span>
          <span className="text-muted-foreground">{ROTULO[ev.type]} · v{ev.version}</span>
          <button type="button" onClick={abrir} className="min-h-[44px] rounded-full px-3 text-primary hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[28px]">
            Abrir no painel
          </button>
        </figcaption>
        <VistaArtifact cfg={sessao.cfg} sessionId={sessao.sessionId} art={ev} versao={ev.version} modo="inline" />
      </figure>
    );
  }

  const texto = forma === "atualizacao" ? `${ev.title} atualizado · v${ev.version}` : `${ev.title} · v${ev.version}`;
  const conteudo = (
    <>
      <span aria-hidden="true">{ev.type === "image" || ev.type === "svg" ? "🖼️" : "📄"}</span>
      <span className="min-w-0 flex-1 truncate font-medium">{texto}</span>
      {abrir && <span className="text-primary">Abrir no painel</span>}
    </>
  );
  const cls = "flex w-full items-center gap-2 rounded-[16px] border border-border px-3 py-2 text-left text-[13px]";
  return abrir ? (
    <button type="button" data-testid="artifact-chip" onClick={abrir} className={`${cls} min-h-[44px] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[36px]`}>
      {conteudo}
    </button>
  ) : (
    <p data-testid="artifact-chip" className={cls}>{conteudo}</p>
  );
}
