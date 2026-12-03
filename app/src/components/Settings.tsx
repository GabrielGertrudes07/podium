import { useState, type FormEvent } from "react";
import type { DaemonConfig } from "@/lib/api";
import { Button } from "./ui";

/** Endereço e token do daemon. O token nunca é exibido depois de salvo (campo de senha). */
export function Settings({
  initial,
  message,
  onSave,
  embutido,
}: {
  initial: DaemonConfig | null;
  message?: string;
  onSave: (c: DaemonConfig) => void;
  /** Dentro de outra tela (Modo manual do "daemon fora do ar"): sem cartão próprio nem margem de topo. */
  embutido?: boolean;
}) {
  const [addr, setAddr] = useState(initial?.addr ?? "http://127.0.0.1:7420");
  const [token, setToken] = useState(initial?.token ?? "");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onSave({ addr: addr.trim(), token: token.trim() });
  };
  return (
    <form onSubmit={submit} className={embutido ? "flex flex-col gap-3" : "mx-auto mt-24 flex w-[420px] max-w-full flex-col gap-3 rounded-[28px] border border-border bg-card p-6"}>
      {!embutido && <h1 className="text-[15px] font-semibold">Conectar ao daemon</h1>}
      {message && <p role="alert" className="text-aviso-texto">{message}</p>}
      <label className="flex flex-col gap-1">
        <span className="text-muted-foreground">Endereço</span>
        <input value={addr} onChange={(e) => setAddr(e.target.value)} className="h-10 rounded-full border border-controle bg-background px-4" />
      </label>
      <label className="flex flex-col gap-1">
        <span className="text-muted-foreground">Token</span>
        <input type="password" value={token} onChange={(e) => setToken(e.target.value)} autoComplete="off" className="h-10 rounded-full border border-controle bg-background px-4" />
      </label>
      <Button variant="primary" type="submit" disabled={!addr || !token}>
        Conectar
      </Button>
    </form>
  );
}
