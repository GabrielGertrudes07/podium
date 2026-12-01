import type { ModelInfo } from "@contrato/types";

/** Catálogo de exemplo, escrito à mão como o daemon o devolve (GET /v1/models): Claude com 200 mil, Codex sem janela nem preço. */
export const CATALOGO_TESTE: ModelInfo[] = [
  { id: "claude-opus-5-5", agent: "claude", label: "Opus 5.5", context_window: 200_000, has_price: true },
  { id: "claude-sonnet-5-5", agent: "claude", label: "Sonnet 5.5", context_window: 200_000, has_price: true },
  { id: "claude-haiku-5-5", agent: "claude", label: "Haiku 5.5", context_window: 200_000, has_price: true },
  { id: "gpt-6.2-astra", agent: "codex", label: "GPT 6.2 Astra", context_window: 0, has_price: false },
];
