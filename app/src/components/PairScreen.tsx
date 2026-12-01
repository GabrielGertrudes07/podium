import { useRef, useState } from "react";
import { ApiError, parear, type DaemonConfig } from "@/lib/api";
import { saveConfig } from "@/lib/config";
import { Button } from "./ui";

/** O código do pareamento é 128 bits em hexa (32 caracteres). */
export const CODIGO_FORMA = /^[0-9a-f]{32}$/;

/** Código no fragmento do link (`/pair#<código>`): o fragmento nunca vai ao servidor nem a log de proxy. */
export function codigoDoLink(hash: string): string {
  return hash.replace(/^#/, "").trim().toLowerCase();
}

export function mensagemDoErro(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 410) return "Este código já foi usado ou venceu (vale 5 minutos). No app do Mac, em Dispositivos, gere um novo.";
    if (e.status === 429) return "Tentativas demais. Espere um minuto e tente de novo.";
    if (e.code === "network" || e.status === 0) return "Não consegui falar com o Mac. Confira se o Tailscale está ligado neste celular e tente de novo.";
    if (e.status === 421) return "Este endereço não está liberado no Mac (PODIUM_ALLOWED_HOSTS). Veja docs/REMOTO.md.";
    return e.message;
  }
  return "Não consegui parear. Tente de novo.";
}

type Fase = "pronto" | "pareando" | "ok";

/**
 * Tela do link de pareamento. O dono confirma com um toque (o link aberto por prévia ou por varredura não gasta o código)
 * e o token do dispositivo fica só neste navegador (localStorage), nunca na URL.
 */
export function PairScreen({ origem = location.origin, onPareado }: { origem?: string; onPareado: (cfg: DaemonConfig) => void }) {
  const inicial = useRef(codigoDoLink(location.hash));
  const [codigo, setCodigo] = useState(CODIGO_FORMA.test(inicial.current) ? inicial.current : ""); // fragmento torto não vira texto do campo
  const [fase, setFase] = useState<Fase>("pronto");
  const [erro, setErro] = useState("");
  const [cfg, setCfg] = useState<DaemonConfig | null>(null);
  // Tira o código da barra de endereço e do histórico assim que a tela carrega.
  const limpou = useRef(false);
  if (!limpou.current) {
    limpou.current = true;
    try {
      history.replaceState(null, "", location.pathname + location.search);
    } catch {
      /* ambiente sem History */
    }
  }
  const valido = CODIGO_FORMA.test(codigo);

  async function confirmar() {
    if (!valido || fase !== "pronto") return;
    setFase("pareando");
    setErro("");
    try {
      const r = await parear(origem, codigo);
      const nova = { addr: origem, token: r.token };
      await saveConfig(nova);
      setCfg(nova);
      setCodigo("");
      setFase("ok");
    } catch (e) {
      setErro(mensagemDoErro(e));
      setFase("pronto");
    }
  }

  return (
    <main className="mx-auto flex min-h-full w-full max-w-[420px] flex-col justify-center gap-4 p-4">
      <div className="flex flex-col gap-3 rounded-[28px] border border-border bg-card p-6">
        <span className="grid h-10 w-10 place-items-center rounded-2xl bg-primary text-primary-foreground" aria-hidden="true">
          P
        </span>
        {fase === "ok" ? (
          <>
            <h1 className="text-[17px] font-semibold" role="status">
              Dispositivo pareado
            </h1>
            <p className="text-muted-foreground">Este celular já pode ver suas sessões, aprovar pedidos e mandar mensagens. Para revogar o acesso, use Dispositivos no app do Mac.</p>
            <Button variant="primary" className="min-h-[48px]" onClick={() => cfg && onPareado(cfg)}>
              Abrir o Podium
            </Button>
          </>
        ) : (
          <>
            <h1 className="text-[17px] font-semibold">Parear este celular</h1>
            {valido ? (
              <p className="text-muted-foreground">Toque para ligar este aparelho ao Podium do seu Mac. O código vale uma vez.</p>
            ) : (
              <>
                <p className="text-muted-foreground">
                  {inicial.current ? "O link está incompleto." : "Abra o link ou leia o QR que o app do Mac mostra em Dispositivos."} Se preferir, cole o código aqui.
                </p>
                <label className="flex flex-col gap-1">
                  <span className="text-muted-foreground">Código de pareamento</span>
                  <input
                    value={codigo}
                    onChange={(e) => setCodigo(e.target.value.trim().toLowerCase())}
                    inputMode="text"
                    autoCapitalize="off"
                    autoCorrect="off"
                    spellCheck={false}
                    autoComplete="off"
                    maxLength={64}
                    className="h-12 rounded-full border border-border bg-muted px-4 font-mono"
                  />
                </label>
              </>
            )}
            {erro && (
              <p role="alert" className="rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
                {erro}
              </p>
            )}
            <Button variant="primary" className="min-h-[48px]" disabled={!valido} carregando={fase === "pareando"} onClick={() => void confirmar()}>
              {fase === "pareando" ? "Pareando…" : "Parear este dispositivo"}
            </Button>
          </>
        )}
      </div>
    </main>
  );
}

/** Cliente web aberto de fora do Mac, sem pareamento: não há token para pedir ao dono, só o caminho certo. */
export function NaoPareado() {
  return (
    <main className="mx-auto flex min-h-full w-full max-w-[420px] flex-col justify-center gap-4 p-4">
      <div className="flex flex-col gap-3 rounded-[28px] border border-border bg-card p-6">
        <h1 className="text-[17px] font-semibold">Este aparelho ainda não está pareado</h1>
        <p className="text-muted-foreground">No app do Podium no Mac, abra Dispositivos, crie um dispositivo e abra o link (ou leia o QR) neste celular.</p>
      </div>
    </main>
  );
}
