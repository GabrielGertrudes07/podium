import { useCallback, useEffect, useRef, useState } from "react";
import type { Device, DevicePairing } from "@contrato/types";
import type { Api } from "@/lib/api";
import { estadoDoDispositivo, formataContagem, linkSoLocal, ordenaDispositivos, quando, ROTULO_ESTADO, segundosRestantes } from "@/lib/dispositivos";
import { Modal } from "./Modal";
import { QrCode } from "./QrCode";
import { Badge, Button } from "./ui";

type DispApi = Pick<Api, "listDevices" | "createDevice" | "revokeDevice">;

const POLL_MS = 3000;

/**
 * Configurações → Dispositivos (só na casca Electron): cria o link/QR de pareamento do celular, lista os aparelhos
 * com o último acesso e revoga. O código só aparece aqui, uma vez, e vale 5 minutos.
 */
export function DispositivosDialog({ api, onClose, agora = Date.now }: { api: DispApi; onClose: () => void; agora?: () => number }) {
  const [lista, setLista] = useState<Device[] | null>(null);
  const [erroLista, setErroLista] = useState("");
  const [nome, setNome] = useState("Celular");
  const [criando, setCriando] = useState(false);
  const [erroCriar, setErroCriar] = useState("");
  const [par, setPar] = useState<DevicePairing | null>(null);
  const [seg, setSeg] = useState(0);
  const [confirmando, setConfirmando] = useState<string | null>(null);
  const [revogando, setRevogando] = useState<string | null>(null);
  const [erroRevogar, setErroRevogar] = useState("");
  const [copiado, setCopiado] = useState(false);
  const vivo = useRef(true);

  const carregar = useCallback(async () => {
    try {
      const items = await api.listDevices();
      if (!vivo.current) return;
      setLista(items);
      setErroLista("");
    } catch (e) {
      if (!vivo.current) return;
      setErroLista((e as Error).message || "Não consegui carregar os dispositivos.");
    }
  }, [api]);

  useEffect(() => {
    vivo.current = true;
    void carregar();
    return () => {
      vivo.current = false;
    };
  }, [carregar]);

  // Contagem da validade do código; ao zerar, o QR some (código vencido não pareia).
  useEffect(() => {
    if (!par) return;
    const tick = () => setSeg(segundosRestantes(par.expires_at, agora()));
    tick();
    const t = setInterval(tick, 1000);
    return () => clearInterval(t);
  }, [par, agora]);

  // Enquanto há código no ar, a lista se atualiza para o dono ver o "Pareado" aparecer.
  useEffect(() => {
    if (!par || seg === 0) return;
    const t = setInterval(() => void carregar(), POLL_MS);
    return () => clearInterval(t);
  }, [par, seg === 0, carregar]);

  const pareado = par ? lista?.find((d) => d.id === par.device.id)?.paired_at : null;

  async function criar() {
    const n = nome.trim();
    if (!n || criando) return;
    setCriando(true);
    setErroCriar("");
    setCopiado(false);
    try {
      const r = await api.createDevice(n);
      setPar(r);
      void carregar();
    } catch (e) {
      setErroCriar((e as Error).message || "Não consegui criar o dispositivo.");
    } finally {
      setCriando(false);
    }
  }

  async function revogar(id: string) {
    setRevogando(id);
    setErroRevogar("");
    try {
      await api.revokeDevice(id);
      if (par?.device.id === id) setPar(null);
      setConfirmando(null);
      await carregar();
    } catch (e) {
      setErroRevogar((e as Error).message || "Não consegui revogar.");
    } finally {
      setRevogando(null);
    }
  }

  async function copiar() {
    if (!par) return;
    try {
      await navigator.clipboard.writeText(par.pair_url);
      setCopiado(true);
    } catch {
      setCopiado(false);
    }
  }

  const itens = lista ? ordenaDispositivos(lista) : [];
  return (
    <Modal
      titulo="Dispositivos"
      tamanho="lg"
      icone="info"
      descricao="Celulares que podem ver suas sessões e aprovar pedidos. Cada um tem o próprio acesso, que você revoga aqui."
      onClose={onClose}
      direita={
        <Button variant="ghost" onClick={onClose}>
          Fechar
        </Button>
      }
    >
      <div className="flex flex-col gap-4 pb-2">
        <section aria-label="Parear novo celular" className="flex flex-col gap-2 rounded-2xl border border-border p-3">
          <h3 className="font-semibold">Parear novo celular</h3>
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void criar();
            }}
          >
            <label className="flex min-w-[180px] flex-1 flex-col gap-1">
              <span className="text-muted-foreground">Nome do aparelho</span>
              <input value={nome} maxLength={80} onChange={(e) => setNome(e.target.value)} className="h-10 rounded-full border border-border bg-muted px-4" />
            </label>
            <Button variant="primary" type="submit" disabled={!nome.trim()} carregando={criando}>
              Gerar QR e link
            </Button>
          </form>
          {erroCriar && (
            <p role="alert" className="rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
              {erroCriar}
            </p>
          )}
          {par && (
            <div data-testid="pareamento" className="flex flex-col items-center gap-2 pt-1">
              {pareado ? (
                <p role="status" className="rounded-2xl border border-run/50 px-3 py-2 text-run">
                  “{par.device.name}” pareado.
                </p>
              ) : seg > 0 ? (
                <>
                  <QrCode texto={par.pair_url} rotulo={`QR de pareamento de ${par.device.name}`} />
                  <p data-testid="contagem" aria-live="off" className="font-medium">
                    Vale mais {formataContagem(seg)}
                  </p>
                  <div className="flex w-full items-center gap-2">
                    <input readOnly value={par.pair_url} aria-label="Link de pareamento" onFocus={(e) => e.currentTarget.select()} className="h-10 min-w-0 flex-1 rounded-full border border-border bg-muted px-4 font-mono text-[12px]" />
                    <Button onClick={() => void copiar()}>{copiado ? "Copiado" : "Copiar link"}</Button>
                  </div>
                  {linkSoLocal(par.pair_url) && (
                    <p role="alert" className="rounded-2xl border border-aviso-borda bg-aviso px-3 py-2 text-aviso-texto">
                      Este link usa o endereço do próprio Mac e não abre no celular. Configure PODIUM_PUBLIC_URL com o endereço do Tailscale (docs/REMOTO.md).
                    </p>
                  )}
                  <p className="text-center text-muted-foreground">Abra no celular (Chrome). O código vale uma vez; quem tiver o link pode parear até ele vencer.</p>
                </>
              ) : (
                <p role="status" className="rounded-2xl border border-border bg-muted px-3 py-2">
                  O código venceu. Gere outro para parear.
                </p>
              )}
            </div>
          )}
        </section>

        <section aria-label="Dispositivos pareados">
          <h3 className="mb-1 font-semibold">Aparelhos</h3>
          {erroRevogar && (
            <p role="alert" className="mb-2 rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
              {erroRevogar}
            </p>
          )}
          {lista === null && !erroLista && <p className="text-muted-foreground">Carregando…</p>}
          {erroLista && (
            <div role="alert" className="flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-3 py-2 text-err">
              <span className="flex-1">{erroLista}</span>
              <Button onClick={() => void carregar()}>Tentar de novo</Button>
            </div>
          )}
          {lista && itens.length === 0 && !erroLista && (
            <p data-testid="dispositivos-vazio" className="rounded-2xl border border-dashed border-border p-4 text-center text-muted-foreground">
              Nenhum celular pareado ainda.
            </p>
          )}
          <ul className="flex flex-col gap-2">
            {itens.map((d) => {
              const est = estadoDoDispositivo(d);
              return (
                <li key={d.id} aria-label={`${d.name}: ${ROTULO_ESTADO[est]}`} className="flex flex-col gap-2 rounded-2xl border border-border p-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="min-w-0 flex-1 break-words font-medium">{d.name}</span>
                    <Badge className={est === "pareado" ? "border-run/60 text-run" : est === "revogado" ? "border-err/60 text-err" : undefined}>{ROTULO_ESTADO[est]}</Badge>
                  </div>
                  <p className="text-[12px] text-muted-foreground">
                    Criado {quando(d.created_at)}
                    {est !== "aguardando" && <> · Último acesso {quando(d.last_seen_at)}</>}
                    {d.revoked_at && <> · Revogado {quando(d.revoked_at)}</>}
                  </p>
                  {est !== "revogado" &&
                    (confirmando === d.id ? (
                      <div className="flex flex-wrap items-center gap-2" role="group" aria-label={`Confirmar a revogação de ${d.name}`}>
                        <span className="flex-1">Revogar “{d.name}”? O aparelho perde o acesso agora.</span>
                        <Button onClick={() => setConfirmando(null)}>Cancelar</Button>
                        <Button variant="danger" carregando={revogando === d.id} onClick={() => void revogar(d.id)}>
                          Sim, revogar
                        </Button>
                      </div>
                    ) : (
                      <div>
                        <Button aria-label={`Revogar ${d.name}`} onClick={() => setConfirmando(d.id)}>
                          Revogar
                        </Button>
                      </div>
                    ))}
                </li>
              );
            })}
          </ul>
        </section>
      </div>
    </Modal>
  );
}
