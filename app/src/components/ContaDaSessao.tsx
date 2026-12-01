// Plano 88 (I): a conta em uso pela sessão (avatar + apelido do perfil por conta do 86). Igual nas listas de orquestradoras e de
// executoras e no cabeçalho da sessão aberta. Sessão sem conta registrada: "conta padrão" (a do agente nesta máquina), sem avatar.
import { Avatar } from "./Avatar";
import { perfilDe, usePerfis } from "@/lib/perfis";
import { cn } from "@/lib/cn";

export const ROTULO_CONTA_PADRAO = "conta padrão";

export function ContaDaSessao({ account, tamanho = 14, className, testid = "conta-sessao" }: { account?: string; tamanho?: number; className?: string; testid?: string }) {
  const perfis = usePerfis();
  if (!account) {
    return (
      <span data-testid={testid} data-conta="padrao" title="Esta sessão usa a conta padrão do agente neste Mac." className={cn("inline-flex min-w-0 items-center text-muted-foreground", className)}>
        {ROTULO_CONTA_PADRAO}
      </span>
    );
  }
  const perfil = perfilDe(perfis, account);
  const nome = perfil.nome || account;
  return (
    <span data-testid={testid} data-conta={account} title={`Conta em uso: ${nome}${perfil.nome && perfil.nome !== account ? ` (${account})` : ""}`} className={cn("inline-flex min-w-0 items-center gap-1 text-muted-foreground", className)}>
      <Avatar perfil={perfil} nome={account} tamanho={tamanho} />
      <span className="truncate">{nome}</span>
    </span>
  );
}
