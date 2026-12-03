// Plano 199: acima do chat da sessão nova, o histórico da(s) sessão(ões) que ela continua, com o divisor "Trocou de sessão" no ponto da
// troca. Só leitura e sob demanda: a cadeia vem pequena (GET /anteriores) e a conversa de cada anterior só é lida quando o dono pede.
// Nada disto vai ao agente: o app só pinta o que o daemon devolve por GET /conversation.
import { useCallback, useEffect, useState } from "react";
import type { Agent, SessionAnterior } from "@contrato/types";
import { Api, type DaemonConfig } from "@/lib/api";
import { aplicarVarios, ESTADO_VAZIO, type Entrada } from "@/lib/chat/estado";
import { DivisorTrocaSessao } from "./DivisorTrocaSessao";
import { ListaSomenteLeitura } from "./Mensagens";

const PAGINA = 200;
const botao = "mx-auto min-h-[44px] rounded-full border border-border px-4 text-[12.5px] text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]";

function Segmento({ api, item, agent }: { api: Api; item: SessionAnterior; agent: Agent }) {
  const [entradas, setEntradas] = useState<Entrada[]>([]);
  const [antes, setAntes] = useState<string | null>(null);
  const [estado, setEstado] = useState<"carregando" | "ok" | "indisponivel">(item.disponivel ? "carregando" : "indisponivel");
  const [carregandoMais, setCarregandoMais] = useState(false);

  useEffect(() => {
    if (!item.disponivel) return;
    let vivo = true;
    api.getConversation(item.id, { limit: PAGINA }).then(
      (h) => {
        if (!vivo) return;
        setEntradas(aplicarVarios(ESTADO_VAZIO, h.events).entradas);
        setAntes(h.before ?? null);
        setEstado("ok");
      },
      () => vivo && setEstado("indisponivel"), // sem transcrição (apagada, outra máquina…): o divisor fica, o histórico não
    );
    return () => {
      vivo = false;
    };
  }, [api, item.id, item.disponivel]);

  const maisAntigas = useCallback(async () => {
    if (!antes || carregandoMais) return;
    setCarregandoMais(true);
    try {
      const h = await api.getConversation(item.id, { before: antes, limit: PAGINA });
      const vistas = new Set(entradas.map((e) => e.seq));
      setEntradas([...aplicarVarios(ESTADO_VAZIO, h.events).entradas.filter((e) => !vistas.has(e.seq)), ...entradas]);
      setAntes(h.before ?? null);
    } catch {
      setAntes(null);
    } finally {
      setCarregandoMais(false);
    }
  }, [api, item.id, antes, carregandoMais, entradas]);

  if (estado === "indisponivel") {
    return (
      <p data-testid="historico-indisponivel" role="status" className="rounded-[14px] border border-border px-3 py-2 text-center text-[12.5px] text-muted-foreground">
        Histórico indisponível: a conversa de “{item.title || "sessão anterior"}” não pôde ser lida.
      </p>
    );
  }
  if (estado === "carregando") return <p role="status" className="py-4 text-center text-[13px] text-muted-foreground">Carregando a conversa anterior…</p>;
  return (
    <div data-testid="historico-anterior" data-sessao={item.id} className="flex flex-col gap-3 opacity-80">
      {antes && (
        <button type="button" onClick={() => void maisAntigas()} disabled={carregandoMais} className={botao}>
          {carregandoMais ? "Carregando…" : "Carregar mensagens anteriores"}
        </button>
      )}
      {entradas.length === 0 && <p className="py-4 text-center text-[13px] text-muted-foreground">Essa sessão não tem mensagens.</p>}
      <ListaSomenteLeitura entradas={entradas} agent={agent} sessaoId={`anterior:${item.id}`} />
    </div>
  );
}

/**
 * `sessionId` é a sessão aberta. Só consulta a cadeia quando ela nasceu de outra (`renovada` = Session.renewed_from). Falha ao buscar a
 * cadeia não quebra o chat: some o histórico, a conversa atual segue normal.
 */
export function HistoricoAnterior({ cfg, sessionId, agent, renovadaDe }: { cfg: DaemonConfig; sessionId: string; agent: Agent; renovadaDe?: string | null }) {
  const [api] = useState(() => new Api(cfg));
  const [cadeia, setCadeia] = useState<SessionAnterior[]>([]);
  const [abertas, setAbertas] = useState(0); // quantas das anteriores (da mais próxima para trás) já estão abertas

  useEffect(() => {
    setCadeia([]);
    setAbertas(0);
    if (!renovadaDe) return;
    let vivo = true;
    api.getAnteriores(sessionId).then((c) => vivo && setCadeia(c), () => {});
    return () => {
      vivo = false;
    };
  }, [api, sessionId, renovadaDe]);

  const n = cadeia.length;
  if (n === 0) return null;
  const proxima = n - 1 - abertas; // índice da próxima a abrir (-1 = todas abertas)
  const primeiraVisivel = Math.max(0, proxima);
  return (
    <div data-testid="historico-sessoes-anteriores" className="flex flex-col gap-3">
      {proxima >= 0 && (
        <button type="button" data-testid="historico-abrir" onClick={() => setAbertas((a) => a + 1)} className={botao}>
          {abertas === 0 ? "Ver a conversa da sessão anterior" : "Ver a conversa da sessão ainda anterior"}
        </button>
      )}
      {cadeia.slice(primeiraVisivel).map((item, k) => {
        const i = primeiraVisivel + k;
        const aberta = i >= n - abertas;
        return (
          <div key={item.id} className="flex flex-col gap-3">
            {aberta && <Segmento api={api} item={item} agent={agent} />}
            <DivisorTrocaSessao item={item} />
          </div>
        );
      })}
    </div>
  );
}
