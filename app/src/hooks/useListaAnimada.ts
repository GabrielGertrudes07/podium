import { useEffect, useRef, useState } from "react";
import { duracaoSaida, reduceMotion } from "@/lib/motion";

export type EstadoItem = "normal" | "entra" | "sai";
export interface ItemAnimado<T> {
  item: T;
  estado: EstadoItem;
}

/** Folga além da duração da saída: se o timer atrasar, o item some mesmo assim (sem item fantasma). */
const FOLGA_MS = 60;

/**
 * Lista com entrada e saída animadas (plano 25, itens A e E). Item novo (depois da primeira carga) vem como "entra";
 * item que sumiu da lista continua no mesmo lugar como "sai" e é removido por timer, nunca por evento de animação
 * (timer é o que garante a remoção). Com movimento reduzido a lista é a própria entrada, sem estado nenhum.
 * Quem renderiza deve tornar o item "sai" inerte (inert + aria-hidden): ele não recebe foco nem clique.
 */
export function useListaAnimada<T>(itens: readonly T[], id: (t: T) => string): ItemAnimado<T>[] {
  const idRef = useRef(id);
  idRef.current = id;
  const anterior = useRef<T[]>([...itens]);
  const iniciou = useRef(false);
  const [saindo, setSaindo] = useState<Map<string, { item: T; indice: number }>>(new Map());
  const [novos, setNovos] = useState<Set<string>>(new Set());
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());

  // Derivado durante o render: a decisão sai no mesmo commit em que o item sumiu (sem piscar sem a saída).
  const reduzido = reduceMotion();
  const idsAgora = new Set(itens.map((i) => idRef.current(i)));
  const idsAntes = anterior.current.map((i) => idRef.current(i));
  const sumiram = reduzido ? [] : anterior.current.map((item, indice) => ({ item, indice })).filter(({ item }) => !idsAgora.has(idRef.current(item)) && !saindo.has(idRef.current(item)));
  const entraram = reduzido || !iniciou.current || anterior.current.length === 0 ? [] : itens.filter((i) => !idsAntes.includes(idRef.current(i)) && !novos.has(idRef.current(i))).map((i) => idRef.current(i));

  useEffect(() => {
    iniciou.current = true;
    anterior.current = [...itens];
    if (sumiram.length) {
      setSaindo((m) => {
        const n = new Map(m);
        for (const s of sumiram) n.set(idRef.current(s.item), s);
        return n;
      });
      for (const s of sumiram) {
        const k = idRef.current(s.item);
        timers.current.set(
          k,
          setTimeout(() => {
            timers.current.delete(k);
            setSaindo((m) => {
              if (!m.has(k)) return m;
              const n = new Map(m);
              n.delete(k);
              return n;
            });
          }, duracaoSaida() + FOLGA_MS),
        );
      }
    }
    if (entraram.length) {
      setNovos((s) => new Set([...s, ...entraram]));
      for (const k of entraram) {
        const t = setTimeout(() => {
          timers.current.delete(`+${k}`);
          setNovos((s) => {
            const n = new Set(s);
            n.delete(k);
            return n;
          });
        }, duracaoSaida() + FOLGA_MS);
        timers.current.set(`+${k}`, t);
      }
    }
    // Voltou durante a saída: cancela o timer e deixa de ser fantasma.
    for (const k of [...timers.current.keys()]) {
      if (!k.startsWith("+") && idsAgora.has(k)) {
        clearTimeout(timers.current.get(k));
        timers.current.delete(k);
        setSaindo((m) => {
          if (!m.has(k)) return m;
          const n = new Map(m);
          n.delete(k);
          return n;
        });
      }
    }
  });

  useEffect(() => {
    const t = timers.current;
    return () => {
      for (const x of t.values()) clearTimeout(x);
      t.clear();
    };
  }, []);

  if (reduzido) return itens.map((item) => ({ item, estado: "normal" as const }));
  const saida: ItemAnimado<T>[] = itens.map((item) => ({ item, estado: novos.has(idRef.current(item)) || entraram.includes(idRef.current(item)) ? ("entra" as const) : ("normal" as const) }));
  // Fantasmas voltam ao índice de antes (limitado ao tamanho atual), em ordem crescente para os índices não se atropelarem.
  const fantasmas = [...saindo.values(), ...sumiram.filter((s) => !saindo.has(idRef.current(s.item)))].filter((s) => !idsAgora.has(idRef.current(s.item))).sort((a, b) => a.indice - b.indice);
  for (const f of fantasmas) saida.splice(Math.min(f.indice, saida.length), 0, { item: f.item, estado: "sai" });
  return saida;
}
