// Painel de artifacts (plano 67d): fica à direita da conversa (no lugar da coluna Executoras), com abas, Prévia|Código, versões,
// copiar caminho e abrir no navegador (só no app instalado). Expande para mais largura e fecha; fechado, só reabre por clique num chip.
import { useState } from "react";
import { cn } from "@/lib/cn";
import { ehElectron } from "@/lib/ambiente";
import { paginaParaNavegador } from "@/lib/artifacts/srcdoc";
import { baixarArquivo, blobDoConteudo, nomeDoDownload } from "@/lib/artifacts/baixar";
import { versaoMostrada } from "@/lib/artifacts/registro";
import type { DaemonConfig } from "@/lib/api";
import { Api } from "@/lib/api";
import { useArtifacts } from "./ArtifactsProvider";
import { VistaArtifact } from "./VistaArtifact";

interface Props {
  cfg: DaemonConfig;
  sessionId: string;
  /** Plano 67E: dentro da folha em tela cheia do celular (sem Expandir; o texto da preferência fala de "folha"). */
  celular?: boolean;
}

export function PainelArtifact({ cfg, sessionId, celular = false }: Props) {
  const arts = useArtifacts();
  const painel = arts.painelDe(sessionId);
  const [visao, setVisao] = useState<"previa" | "codigo">("previa");
  const [aviso, setAviso] = useState<string | null>(null);
  const reg = painel.ativa ? arts.registroDe(sessionId, painel.ativa) : undefined;
  if (!painel.aberto || !reg) return null;
  const versao = versaoMostrada(reg, painel);
  const ultima = reg.versoes[reg.versoes.length - 1];
  const podeCodigo = reg.type !== "image";

  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(reg.path);
      setAviso("Caminho copiado.");
    } catch {
      setAviso("Não consegui copiar; o caminho está no título da aba.");
    }
  };

  const baixar = async () => {
    setAviso(null);
    try {
      const c = await new Api(cfg).artifact(sessionId, reg, versao === ultima ? undefined : versao);
      baixarArquivo(nomeDoDownload(reg.title, c.tipo), blobDoConteudo(c));
    } catch (e) {
      setAviso(e instanceof Error ? e.message : "Não consegui baixar.");
    }
  };

  const todos = Object.values(arts.estado.registros[sessionId] ?? {});

  const abrirNoNavegador = async () => {
    setAviso(null);
    try {
      const c = await new Api(cfg).artifact(sessionId, reg, versao === ultima ? undefined : versao);
      if (c.tipo !== "html" && c.tipo !== "svg") return;
      const r = await window.podium?.abrirArtifact?.(reg.title, paginaParaNavegador(c.tipo, c.texto, reg.title));
      if (r && !r.ok) setAviso(r.erro);
    } catch (e) {
      setAviso(e instanceof Error ? e.message : "Não consegui abrir no navegador.");
    }
  };

  return (
    <aside aria-label="Prévia" data-testid="painel-artifact" data-expandido={painel.expandido ? "true" : "false"} className="flex min-h-0 min-w-0 flex-1 flex-col bg-background">
      <div role="tablist" aria-label="Artifacts abertos" className="flex flex-none items-center gap-1 overflow-x-auto border-b border-border px-2 pt-1.5">
        {painel.abas.map((id) => {
          const r = arts.registroDe(sessionId, id);
          if (!r) return null;
          const ativa = id === painel.ativa;
          return (
            <div key={id} className={cn("flex min-w-0 max-w-[200px] items-center rounded-t-[10px] border border-b-0 text-[12.5px]", ativa ? "border-border bg-card" : "border-transparent text-muted-foreground")}>
              <button type="button" role="tab" aria-selected={ativa} title={r.path} onClick={() => arts.ativar(sessionId, id)} className="min-h-[44px] min-w-0 flex-1 truncate px-2.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[30px]">
                {r.title}
              </button>
              <button type="button" aria-label={`Fechar ${r.title}`} onClick={() => arts.fecharAba(sessionId, id)} className="min-h-[44px] flex-none px-1.5 hover:text-foreground md:min-h-[30px]">×</button>
            </div>
          );
        })}
      </div>
      <div className="flex flex-none flex-wrap items-center gap-2 border-b border-border px-3 py-1.5 text-[12.5px]">
        {podeCodigo && (
          <div role="group" aria-label="Visão" className="flex overflow-hidden rounded-full border border-border">
            {(["previa", "codigo"] as const).map((v) => (
              <button key={v} type="button" aria-pressed={visao === v} onClick={() => setVisao(v)} className={cn("min-h-[44px] px-3 md:min-h-[28px]", visao === v ? "bg-muted font-medium" : "text-muted-foreground")}>
                {v === "previa" ? "Prévia" : "Código"}
              </button>
            ))}
          </div>
        )}
        {reg.versoes.length > 1 && (
          <label className="flex items-center gap-1.5 text-muted-foreground">
            Versão
            <select
              data-testid="artifact-versao"
              value={versao}
              onChange={(e) => arts.fixarVersao(sessionId, reg.id, Number(e.target.value) === ultima ? null : Number(e.target.value))}
              className="min-h-[44px] rounded-[10px] border border-border bg-background px-2 text-foreground md:min-h-[28px]"
            >
              {[...reg.versoes].reverse().map((v) => (
                <option key={v} value={v}>{v === ultima ? `v${v} (atual)` : `v${v}`}</option>
              ))}
            </select>
          </label>
        )}
        {todos.length > 1 && (
          <label className="flex items-center gap-1.5 text-muted-foreground">
            Artifacts
            <select
              data-testid="artifact-lista"
              aria-label="Artifacts desta sessão"
              value={reg.id}
              onChange={(e) => arts.abrir(sessionId, e.target.value)}
              className="min-h-[44px] max-w-[180px] rounded-[10px] border border-border bg-background px-2 text-foreground md:min-h-[28px]"
            >
              {todos.map((r) => (
                <option key={r.id} value={r.id}>{r.title}</option>
              ))}
            </select>
          </label>
        )}
        <span className="flex-1" />
        <button type="button" data-testid="artifact-baixar" onClick={() => void baixar()} className="min-h-[44px] rounded-full px-2.5 hover:bg-muted md:min-h-[28px]">Baixar</button>
        <button type="button" onClick={() => void copiar()} className="min-h-[44px] rounded-full px-2.5 hover:bg-muted md:min-h-[28px]">Copiar caminho</button>
        {ehElectron() && (reg.type === "html" || reg.type === "svg") && (
          <button type="button" data-testid="artifact-navegador" onClick={() => void abrirNoNavegador()} className="min-h-[44px] rounded-full px-2.5 hover:bg-muted md:min-h-[28px]">Abrir no navegador</button>
        )}
        {!celular && <button type="button" aria-label={painel.expandido ? "Recolher painel" : "Expandir painel"} aria-pressed={painel.expandido} onClick={() => arts.expandir(sessionId)} className="min-h-[44px] rounded-full px-2.5 hover:bg-muted md:min-h-[28px]">
          {painel.expandido ? "Recolher" : "Expandir"}
        </button>}
        {!celular && <button type="button" aria-label="Fechar painel" data-testid="painel-artifact-fechar" onClick={() => arts.fechar(sessionId)} className="min-h-[44px] rounded-full px-2.5 hover:bg-muted md:min-h-[28px]">Fechar</button>}
      </div>
      {aviso && <p role="status" className="flex-none px-3 py-1 text-[12px] text-muted-foreground">{aviso}</p>}
      <VistaArtifact cfg={cfg} sessionId={sessionId} art={reg} versao={versao === ultima ? undefined : versao} chave={ultima} modo="painel" visao={podeCodigo ? visao : "previa"} />
      <label className="flex min-h-[44px] flex-none items-center gap-2 border-t border-border px-3 py-1.5 text-[12px] text-muted-foreground md:min-h-0">
        <input type="checkbox" checked={arts.abrirSozinho} onChange={(e) => arts.definirAbrirSozinho(e.target.checked)} />
        {celular ? "Abrir a folha sozinha na primeira prévia grande de cada sessão" : "Abrir o painel sozinho na primeira prévia grande de cada sessão"}
      </label>
    </aside>
  );
}
