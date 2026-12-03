import { useState } from "react";
import type { DaemonConfig } from "@/lib/api";
import { Button } from "./ui";
import { Settings } from "./Settings";

export const COMANDO_LIGAR = "launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.podium.podiumd.plist";

/**
 * Daemon fora do ar (plano 56): em vez de pedir endereço e token, mostra como ligar o `podiumd`. O formulário de endereço
 * e token continua disponível, escondido em "Modo manual (avançado)" (para daemon em outra porta ou outra máquina).
 */
export function DaemonForaDoAr({ cfg, message, onTentar, onSave }: { cfg: DaemonConfig | null; message?: string; onTentar: () => void; onSave: (c: DaemonConfig) => void }) {
  const [copiado, setCopiado] = useState("");
  return (
    <main data-testid="daemon-fora-do-ar" className="mx-auto mt-16 flex w-[560px] max-w-full flex-col gap-4 rounded-[28px] border border-border bg-card p-6">
      <h1 className="text-[16px] font-semibold">O Podium não encontrou o daemon</h1>
      <p className="text-muted-foreground">
        O daemon (<code>podiumd</code>) é o processo que cuida das sessões. Ele não está respondendo
        {cfg ? ` em ${cfg.addr}` : " neste Mac"}.
      </p>
      {message && (
        <p role="alert" className="text-aviso-texto">
          {message}
        </p>
      )}
      <ol className="list-decimal space-y-3 pl-5">
        <li>
          Ligue o daemon: cole no Terminal
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <code className="select-all break-all rounded-xl border border-border bg-muted px-3 py-1.5 text-[12px]">{COMANDO_LIGAR}</code>
            <Button
              onClick={() =>
                void navigator.clipboard?.writeText(COMANDO_LIGAR).then(
                  () => setCopiado("Copiado."),
                  () => setCopiado("Não consegui copiar: selecione o texto."),
                )
              }
            >
              Copiar
            </Button>
            <span role="status" className="text-[12px] text-muted-foreground">
              {copiado}
            </span>
          </div>
        </li>
        <li>
          Nunca instalou? Rode o instalador de novo: <code>scripts/instalar.sh</code>, na pasta do repositório do Podium.
        </li>
      </ol>
      <div>
        <Button variant="primary" onClick={onTentar}>
          Tentar de novo
        </Button>
      </div>
      <details className="rounded-2xl border border-border p-3">
        <summary className="cursor-pointer font-medium">Modo manual (avançado)</summary>
        <div className="mt-2">
          <Settings initial={cfg} onSave={onSave} embutido />
        </div>
      </details>
    </main>
  );
}
