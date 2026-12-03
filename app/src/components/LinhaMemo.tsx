import { memo, type ReactNode } from "react";

interface Props {
  /** Tudo o que a linha mostra ou usa; só um valor diferente (Object.is) renderiza de novo. */
  deps: readonly unknown[];
  render: () => ReactNode;
}

/** Plano 247: linha de lista que ignora a identidade de `render` e renderiza só quando `deps` muda. */
export const LinhaMemo = memo(
  function LinhaMemo({ render }: Props) {
    return <>{render()}</>;
  },
  (a, b) => a.deps.length === b.deps.length && a.deps.every((v, i) => Object.is(v, b.deps[i])),
);
