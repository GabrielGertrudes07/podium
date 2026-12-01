import type { Account, QueueItem, Session } from "@contrato/types";

let n = 0;
export function sess(p: Partial<Session> = {}): Session {
  n++;
  return {
    id: `0192f000-0000-7000-8000-${String(n).padStart(12, "0")}`,
    title: `Sessão ${n}`,
    subtitle: "sub",
    area: "trabalho",
    agent: "claude",
    model: "claude-opus-5-5",
    effort: "high",
    permission_mode: "",
    account: "trabalho",
    folder: "/tmp",
    status: "ativa",
    orchestrator: false,
    parent_id: null,
    orphan: false,
    context_tokens: 0,
    cost_usd: 0,
    created_at: `2026-11-28T10:00:${String(n % 60).padStart(2, "0")}Z`,
    updated_at: `2026-11-28T11:00:${String(n % 60).padStart(2, "0")}Z`,
    ended_at: null,
    ...p,
  };
}

/** WebSocket falso controlável pelo teste. */
export class FakeWS {
  static instances: FakeWS[] = [];
  static reset() {
    FakeWS.instances = [];
  }
  readyState = 0;
  binaryType = "blob";
  sent: (string | Uint8Array)[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(
    public url: string,
    public protocols?: string | string[],
  ) {
    FakeWS.instances.push(this);
  }
  send(d: string | Uint8Array) {
    this.sent.push(d);
  }
  close() {
    this.readyState = 3;
    this.onclose?.();
  }
  // ---- controle do teste
  open() {
    this.readyState = 1;
    this.onopen?.();
  }
  recv(d: string | Uint8Array) {
    this.onmessage?.({ data: typeof d === "string" ? d : d.buffer.slice(d.byteOffset, d.byteOffset + d.byteLength) });
  }
  drop() {
    this.readyState = 3;
    this.onclose?.();
  }
}
export const asWS = FakeWS as unknown as typeof WebSocket;

export function conta(p: Partial<Account> = {}): Account {
  return {
    id: "principal",
    name: "principal",
    provider: "anthropic",
    window_5h: { used_pct: 24, resets_at: "2026-11-28T18:00:00Z" },
    window_7d: { used_pct: 63, resets_at: "2026-12-01T12:00:00Z" },
    quota_status: "ok",
    updated_at: "2026-11-28T14:00:00Z",
    login: "logged_in",
    folder: "default",
    live_sessions: 0,
    ...p,
  };
}

let q = 0;
export function pedido(p: Partial<QueueItem> = {}): QueueItem {
  q++;
  return {
    id: `0192f100-0000-7000-8000-${String(q).padStart(12, "0")}`,
    session_id: "0192f000-0000-7000-8000-000000000001",
    kind: "aprovacao",
    command: `echo ${q}`,
    risk: "baixo",
    preview: "",
    status: "pendente",
    reason: "",
    created_at: `2026-11-28T12:00:${String(q % 60).padStart(2, "0")}Z`,
    expires_at: null,
    decided_at: null,
    ...p,
  };
}
