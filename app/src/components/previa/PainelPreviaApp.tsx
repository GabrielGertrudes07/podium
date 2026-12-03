// Plano 180: painel que mostra o app do worktree rodando (iframe da URL 127.0.0.1:porta). Ocupa o lugar do painel de artifacts da
// sessão; "Fechar" só esconde (o processo segue até Parar ou o fim da sessão). No Electron a origem é registrada ANTES do src,
// porque o processo principal nega navegação de subframe para qualquer origem que não conheça.
import { useEffect, useState } from "react";

interface Props {
  url: string;
  onFechar: () => void;
}

export function PainelPreviaApp({ url, onFechar }: Props) {
  const [pronto, setPronto] = useState(false);
  const [versao, setVersao] = useState(0);
  const [aviso, setAviso] = useState<string | null>(null);

  useEffect(() => {
    let vivo = true;
    setPronto(false);
    const reg = window.podium?.registrarPreviaApp;
    void (reg ? reg(url) : Promise.resolve({ ok: true as const })).then(
      (r) => {
        if (!vivo) return;
        if (r && "ok" in r && !r.ok) setAviso(r.erro);
        else setPronto(true);
      },
      () => vivo && setAviso("Não consegui liberar a prévia."),
    );
    return () => {
      vivo = false;
    };
  }, [url]);

  const copiar = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setAviso("Endereço copiado.");
    } catch {
      setAviso(`Endereço: ${url}`);
    }
  };

  const btn = "inline-flex min-h-[44px] items-center rounded-full border border-border px-3 hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[30px]";
  return (
    <aside aria-label="App rodando" data-testid="painel-previa-app" className="flex min-h-0 min-w-0 flex-1 flex-col bg-background">
      <div className="flex flex-none flex-wrap items-center gap-2 border-b border-border px-3 py-1.5 text-[12.5px]">
        <span className="min-w-0 flex-1 truncate font-medium" title={url}>App rodando · {url.replace(/^http:\/\//, "")}</span>
        <button type="button" onClick={() => setVersao((v) => v + 1)} className={btn}>Recarregar</button>
        <button type="button" onClick={() => void copiar()} className={btn}>Copiar endereço</button>
        <button type="button" onClick={onFechar} aria-label="Fechar prévia do app" className={btn}>Fechar</button>
      </div>
      {aviso && <p role="status" className="flex-none px-3 py-1 text-[12px] text-muted-foreground">{aviso}</p>}
      {pronto && (
        <iframe
          key={`${url}#${versao}`}
          title="App do worktree"
          src={url}
          sandbox="allow-scripts allow-same-origin allow-forms"
          className="min-h-0 w-full flex-1 border-0 bg-white"
        />
      )}
    </aside>
  );
}
