import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ConfigCatalogo, ConfigConflito, ConfigErros, ConfigImpacto, ConfigValor, ConfigValores } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { formatarValor } from "@/lib/configuracoes";

export type EstadoGravacao = "salvando" | "salvo";

export interface Conflito {
  chave: string;
  /** O que a pessoa tentou gravar (null = voltar ao padrão). */
  meu: unknown;
  /** O valor que outro dispositivo gravou. */
  atual: ConfigValor | undefined;
  /** Versão atual da instalação, para regravar com "Manter o meu". */
  versao: number;
  valores: Record<string, ConfigValor>;
}

export interface Desfazer {
  lote: string;
  texto: string;
}

export type FaseConfig = "carregando" | "ok" | "fora_do_ar";

const SALVO_MS = 2000;
export const DESFAZER_MS = 8000;

/**
 * Estado da tela de Configurações (desenho das Configurações): catálogo (uma vez), valores efetivos do escopo,
 * gravação inline por chave, erro por campo, conflito 409 e o "Desfazer" de 8 s. Não há botão Salvar global.
 */
export function useConfiguracoes(cfg: DaemonConfig, projeto: string) {
  const api = useMemo(() => new Api(cfg), [cfg]);
  const [catalogo, setCatalogo] = useState<ConfigCatalogo | null>(null);
  const [dados, setDados] = useState<ConfigValores | null>(null);
  const [fase, setFase] = useState<FaseConfig>("carregando");
  const [estados, setEstados] = useState<Record<string, EstadoGravacao>>({});
  const [erros, setErros] = useState<Record<string, string>>({});
  const [conflito, setConflito] = useState<Conflito | null>(null);
  const [desfazer, setDesfazer] = useState<Desfazer | null>(null);
  const [impacto, setImpacto] = useState<ConfigImpacto | null>(null);
  const vivo = useRef(true);
  const timers = useRef<number[]>([]);
  const versao = useRef(0);

  useEffect(() => {
    vivo.current = true;
    const t = timers.current;
    return () => {
      vivo.current = false;
      t.forEach((x) => window.clearTimeout(x));
    };
  }, []);

  const recarregar = useCallback(async () => {
    try {
      const [c, v] = await Promise.all([api.getConfigCatalogo(), api.getConfig(projeto || undefined)]);
      if (!vivo.current) return;
      setCatalogo(c);
      setDados(v);
      versao.current = v.versao;
      setFase("ok");
    } catch {
      if (vivo.current) setFase("fora_do_ar");
    }
  }, [api, projeto]);

  useEffect(() => {
    setFase((f) => (f === "ok" ? f : "carregando"));
    void recarregar();
  }, [recarregar]);

  const marcar = useCallback((chave: string, e: EstadoGravacao | null) => {
    setEstados((m) => {
      const n = { ...m };
      if (e) n[chave] = e;
      else delete n[chave];
      return n;
    });
  }, []);

  const textoDesfazer = useCallback(
    (chave: string, antes: unknown, depois: unknown) => {
      const it = catalogo?.itens.find((i) => i.chave === chave);
      if (!it) return chave;
      return `${it.rotulo}: ${formatarValor(it, antes)} → ${formatarValor(it, depois)}`;
    },
    [catalogo],
  );

  /** Grava uma chave (null volta ao padrão). Devolve true se gravou. */
  const gravar = useCallback(
    async (chave: string, valor: unknown, forcarVersao?: number): Promise<boolean> => {
      const antes = dados?.valores[chave]?.valor ?? catalogo?.itens.find((i) => i.chave === chave)?.padrao;
      marcar(chave, "salvando");
      setErros((m) => {
        const n = { ...m };
        delete n[chave];
        return n;
      });
      // `projeto` só vale para chave que aceita escopo de projeto; as só-instalação recusariam o PATCH.
      const aceitaProjeto = !!catalogo?.itens.find((i) => i.chave === chave)?.escopos.includes("projeto");
      try {
        const r = await api.patchConfig({ versao: forcarVersao ?? versao.current, projeto: (aceitaProjeto && projeto) || undefined, valores: { [chave]: valor } });
        if (!vivo.current) return true;
        versao.current = r.versao;
        setDados((d) => (d ? { ...d, versao: r.versao, valores: { ...d.valores, ...r.valores } } : d));
        setImpacto(r.impacto);
        setConflito(null);
        marcar(chave, "salvo");
        timers.current.push(window.setTimeout(() => vivo.current && marcar(chave, null), SALVO_MS));
        if (r.lote) {
          const depois = r.valores[chave]?.valor ?? valor;
          setDesfazer({ lote: r.lote, texto: textoDesfazer(chave, antes, depois) });
          timers.current.push(window.setTimeout(() => vivo.current && setDesfazer((d) => (d?.lote === r.lote ? null : d)), DESFAZER_MS));
        }
        return true;
      } catch (e) {
        if (!vivo.current) return false;
        marcar(chave, null);
        if (e instanceof ApiError && e.status === 409 && e.code === "versao_desatualizada") {
          const c = e.corpo as ConfigConflito | undefined;
          setConflito({ chave, meu: valor, atual: c?.valores?.[chave], versao: c?.versao ?? versao.current, valores: c?.valores ?? {} });
          return false;
        }
        if (e instanceof ApiError && e.status === 400) {
          const c = e.corpo as ConfigErros | undefined;
          setErros((m) => ({ ...m, [chave]: c?.erros?.[chave] ?? e.message }));
          return false;
        }
        if (e instanceof ApiError && e.status === 409) {
          setErros((m) => ({ ...m, [chave]: e.message }));
          return false;
        }
        setErros((m) => ({ ...m, [chave]: "Não salvou: o daemon não respondeu." }));
        return false;
      }
    },
    [api, catalogo, dados, marcar, projeto, textoDesfazer],
  );

  /** "Usar o novo": descarta o que a pessoa digitou e adota os valores de outro dispositivo. */
  const usarONovo = useCallback(() => {
    if (conflito) {
      versao.current = conflito.versao;
      setDados((d) => (d ? { ...d, versao: conflito.versao, valores: { ...d.valores, ...conflito.valores } } : d));
    }
    setConflito(null);
  }, [conflito]);

  /** "Manter o meu": regrava o valor da pessoa já com a versão atual. */
  const manterOMeu = useCallback(async () => {
    if (!conflito) return;
    const c = conflito;
    versao.current = c.versao;
    await gravar(c.chave, c.meu, c.versao);
  }, [conflito, gravar]);

  const desfazerUltimo = useCallback(async () => {
    if (!desfazer) return;
    const { lote } = desfazer;
    setDesfazer(null);
    try {
      const r = await api.desfazerConfig(lote);
      if (!vivo.current) return;
      versao.current = r.versao;
      setDados((d) => (d ? { ...d, versao: r.versao, valores: { ...d.valores, ...r.valores } } : d));
    } catch (e) {
      if (!vivo.current) return;
      setErros((m) => ({ ...m, "": e instanceof ApiError ? e.message : "Não consegui desfazer: o daemon não respondeu." }));
    }
  }, [api, desfazer]);

  return { api, catalogo, dados, fase, estados, erros, conflito, desfazer, impacto, gravar, usarONovo, manterOMeu, desfazerUltimo, recarregar, fecharDesfazer: () => setDesfazer(null) };
}

export type Configuracoes = ReturnType<typeof useConfiguracoes>;
