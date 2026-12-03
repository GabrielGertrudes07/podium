import { useCallback, useEffect, useRef, useState } from "react";
import type { FuncionarioInbox } from "@contrato/types";
import type { Api } from "@/lib/api";

export type InboxCarga = "carregando" | "ok" | "erro";
const POLL_MS = 30_000;

/** Plano 155: inbox de agentes. Carrega ao abrir, recarrega a cada 30 s e após decidir; `pendentes` alimenta o selo da aba. */
export function useInboxAgentes(api: Pick<Api, "inboxAgentes">) {
  const [inbox, setInbox] = useState<FuncionarioInbox>({ itens: [], pendentes: 0 });
  const [carga, setCarga] = useState<InboxCarga>("carregando");
  const [message, setMessage] = useState("");
  const vivo = useRef(true);

  const reload = useCallback(async () => {
    try {
      const r = await api.inboxAgentes();
      if (!vivo.current) return;
      setInbox({ itens: r.itens ?? [], pendentes: r.pendentes ?? 0 });
      setCarga("ok");
    } catch (e) {
      if (!vivo.current) return;
      setMessage((e as Error).message || "Não consegui carregar a inbox dos agentes.");
      setCarga("erro");
    }
  }, [api]);

  useEffect(() => {
    vivo.current = true;
    void reload();
    const t = setInterval(() => void reload(), POLL_MS);
    return () => {
      vivo.current = false;
      clearInterval(t);
    };
  }, [reload]);

  return { itens: inbox.itens, pendentes: inbox.pendentes, carga, message, reload };
}
