import { CLAUDE_COR, CLAUDE_PATH, OPENAI_PATH } from "@/lib/glifos";
import type { Agent } from "@contrato/types";

/** Ícone real do agente (Claude `#d97757`; OpenAI em `currentColor`). */
export function AgentIcon({ agent, className = "h-3.5 w-3.5" }: { agent: Agent; className?: string }) {
  const nome = agent === "codex" ? "Codex (OpenAI)" : "Claude Code (Anthropic)";
  return (
    <svg
      className={className}
      viewBox="0 0 24 24"
      fill={agent === "codex" ? "currentColor" : CLAUDE_COR}
      role="img"
      aria-label={nome}
    >
      <title>{nome}</title>
      <path d={agent === "codex" ? OPENAI_PATH : CLAUDE_PATH} />
    </svg>
  );
}
