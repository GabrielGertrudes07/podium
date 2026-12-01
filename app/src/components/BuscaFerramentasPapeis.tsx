import { useEffect, useRef, useState } from "react";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { SecaoPreferencia } from "./SecaoPreferencia";

/** Papéis aceitos em `tool_search_papeis` (plano 60), na ordem da tela. */
export const PAPEIS_BUSCA: readonly { id: string; rotulo: string }[] = [
  { id: "revisora", rotulo: "Revisora de PR" },
  { id: "integradora", rotulo: "Integradora" },
  { id: "executora", rotulo: "Executora de plano" },
  { id: "comum", rotulo: "Sessão comum" },
  { id: "orquestradora", rotulo: "Orquestradora" },
  { id: "planejadora", rotulo: "Planejadora" },
  { id: "decisora", rotulo: "Decisora" },
];

export const EXPLICACAO_BUSCA = "Carrega as ferramentas sob demanda: ~15 mil tokens a menos por sessão. Desligue um papel se ele começar a errar ferramenta.";

/** "Busca de ferramentas (economia de tokens)" (plano 60): uma caixa por papel; vale no próximo lançamento, sem reiniciar o daemon. */
export function BuscaFerramentasPapeis({ cfg }: { cfg: DaemonConfig }) {
  const [papeis, setPapeis] = useState<string[] | null>(null);
  const [gravando, setGravando] = useState(false);
  const [indisponivel, setIndisponivel] = useState(false);
  const [erro, setErro] = useState("");
  const vivo = useRef(true);

  useEffect(() => {
    vivo.current = true;
    new Api(cfg)
      .getConsumo()
      .then((a) => {
        if (!vivo.current) return;
        if (Array.isArray(a.tool_search_papeis)) setPapeis(a.tool_search_papeis);
        else setIndisponivel(true); // daemon anterior ao plano 60
      })
      .catch((e) => vivo.current && setErro((e as Error).message || "Não consegui falar com o daemon."));
    return () => {
      vivo.current = false;
    };
  }, [cfg]);

  async function alternar(id: string, ligar: boolean) {
    if (!papeis) return;
    const novo = PAPEIS_BUSCA.map((p) => p.id).filter((p) => (p === id ? ligar : papeis.includes(p)));
    setGravando(true);
    try {
      const r = await new Api(cfg).setConsumo({ tool_search_papeis: novo });
      if (vivo.current) {
        setPapeis(r.tool_search_papeis);
        setErro("");
      }
    } catch (e) {
      if (vivo.current) setErro(e instanceof ApiError || e instanceof Error ? e.message : "Não consegui gravar.");
    } finally {
      if (vivo.current) setGravando(false);
    }
  }

  const estado = indisponivel ? "Indisponível" : papeis === null ? "Carregando…" : papeis.length === 0 ? "Desligada" : `Ligada em ${papeis.length} ${papeis.length === 1 ? "papel" : "papéis"}`;
  return (
    <SecaoPreferencia
      id="busca-ferramentas"
      titulo="Busca de ferramentas (economia de tokens)"
      explicacao={EXPLICACAO_BUSCA}
      estado={estado}
      detalhe={indisponivel ? "Esta versão do daemon ainda não tem esta chave: reinicie o podiumd quando não houver sessão viva." : erro || undefined}
    >
      {papeis && (
        <ul className="mt-2 space-y-1">
          {PAPEIS_BUSCA.map((p) => (
            <li key={p.id}>
              <label className="flex min-h-[28px] items-center gap-2 text-[12px]">
                <input type="checkbox" checked={papeis.includes(p.id)} disabled={gravando} onChange={(e) => void alternar(p.id, e.target.checked)} />
                {p.rotulo}
              </label>
            </li>
          ))}
        </ul>
      )}
    </SecaoPreferencia>
  );
}
