// Segredos no Podium: o cartão seguro para o dono mandar senha/chave ao Claude. O valor só existe no estado deste formulário
// enquanto o dono digita: vai direto ao daemon (POST /v1/credenciais, token do app), que grava em ~/.config/credenciais; depois do
// envio (deu certo ou não) o estado é limpo. Nunca vai a rascunho, localStorage, URL, mensagem do chat, evento ou log; o que fica
// na tela é só "Credencial X salva em <caminho>". Serviço e motivo vêm do agente: são texto puro (o React escapa).
import { useEffect, useRef, useState, type FormEvent } from "react";
import type { CredencialPedido, QueueItem, SalvarCredencialRequest, SalvarCredencialResponse } from "@contrato/types";
import { cn } from "@/lib/cn";
import { Api, type DaemonConfig } from "@/lib/api";
import { lerPedido, linhaSalva, MAX_VARIAVEIS, problemaDoFormulario } from "@/lib/credencial";
import { CartaoDecisao, mensagemDeErro } from "./CartaoDecisao";

type Salvar = (req: SalvarCredencialRequest) => Promise<SalvarCredencialResponse>;

const BOTAO = "inline-flex min-h-[44px] items-center justify-center rounded-full px-4 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50 md:min-h-[34px]";
const PRIMARIO = cn(BOTAO, "bg-primary text-primary-foreground");
const SECUNDARIO = cn(BOTAO, "border border-border hover:bg-muted");
const CAMPO = "block min-h-[44px] w-full rounded-[12px] border border-border bg-background px-3 font-mono text-[13px] md:min-h-[34px]";

// Atributos que pedem aos gerenciadores de senha (navegador, 1Password, LastPass) para não guardar nem sugerir.
const SEM_GERENCIADOR = { autoComplete: "off", autoCorrect: "off", autoCapitalize: "off", spellCheck: false, "data-1p-ignore": "true", "data-lpignore": "true", "data-form-type": "other" } as const;

interface Linha {
  id: string;
  nome: string;
}

let seq = 0;
const novaLinha = (nome = ""): Linha => ({ id: `v${++seq}`, nome });

/**
 * O formulário. Com `pedido`, serviço e variáveis são os do agente (fixos); sem, o dono escolhe (cadeado do compositor).
 * `salvar` recebe o valor e o devolve só ao daemon; `onSalvo` recebe a resposta (caminho e nomes, nunca valor).
 */
export function FormCredencial({ pedido, salvar, onSalvo, onRecusar, onCancelar, grande }: { pedido?: { id: string; servico: string; variaveis: string[] }; salvar: Salvar; onSalvo: (r: SalvarCredencialResponse, servico: string) => void; onRecusar?: () => Promise<void>; onCancelar?: () => void; grande?: boolean }) {
  const [servico, setServico] = useState(pedido?.servico ?? "");
  const [linhas, setLinhas] = useState<Linha[]>(() => (pedido ? pedido.variaveis.map((n) => ({ id: n, nome: n })) : [novaLinha()]));
  const [valores, setValores] = useState<Record<string, string>>({});
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  const enviando = useRef(false); // bloqueia o 2º clique antes mesmo de o React redesenhar

  async function enviar(e: FormEvent) {
    e.preventDefault(); // nada de envio nativo do formulário (URL, histórico do navegador)
    if (enviando.current) return;
    const nomes = linhas.map((l) => l.nome.trim());
    const porNome: Record<string, string> = {};
    linhas.forEach((l, i) => (porNome[nomes[i]] = valores[l.id] ?? ""));
    const problema = problemaDoFormulario(servico.trim(), nomes, porNome);
    if (problema) {
      setErro(problema);
      return;
    }
    enviando.current = true;
    setOcupado(true);
    setErro("");
    try {
      const r = await salvar({ servico: servico.trim(), variaveis: porNome, ...(pedido ? { pedido: pedido.id } : {}) });
      onSalvo(r, servico.trim());
    } catch (err) {
      setErro(`${mensagemDeErro(err)} Por segurança o valor foi apagado do formulário: digite de novo.`);
    } finally {
      for (const k of Object.keys(porNome)) delete porNome[k];
      setValores({}); // o estado React não guarda o valor depois do envio, deu certo ou não
      enviando.current = false;
      setOcupado(false);
    }
  }

  async function recusar() {
    if (!onRecusar || enviando.current) return;
    enviando.current = true;
    setOcupado(true);
    setErro("");
    setValores({});
    try {
      await onRecusar();
    } catch (err) {
      setErro(mensagemDeErro(err));
    } finally {
      enviando.current = false;
      setOcupado(false);
    }
  }

  const alvo = grande ? "min-h-[48px]" : "";
  return (
    <form onSubmit={(e) => void enviar(e)} data-testid="form-credencial" autoComplete="off" noValidate className="flex flex-col gap-2">
      {!pedido && (
        <label className="flex flex-col gap-1 text-[12.5px] text-muted-foreground">
          Serviço (vira ~/.config/credenciais/<em>serviço</em>.env)
          <input type="text" value={servico} onChange={(e) => setServico(e.target.value.toLowerCase())} placeholder="loja" maxLength={64} disabled={ocupado} aria-label="Serviço" data-testid="credencial-servico" className={cn(CAMPO, "text-foreground")} {...SEM_GERENCIADOR} />
        </label>
      )}
      {linhas.map((l) => (
        <div key={l.id} className="flex flex-col gap-1">
          {pedido ? (
            <span className="font-mono text-[12.5px] text-muted-foreground">{l.nome}</span>
          ) : (
            <div className="flex items-center gap-2">
              <input type="text" value={l.nome} onChange={(e) => setLinhas((ls) => ls.map((x) => (x.id === l.id ? { ...x, nome: e.target.value.toUpperCase() } : x)))} placeholder="NOME_DA_VARIAVEL" maxLength={64} disabled={ocupado} aria-label="Nome da variável" data-testid="credencial-nome" className={CAMPO} {...SEM_GERENCIADOR} />
              {linhas.length > 1 && (
                <button type="button" aria-label={`Tirar a variável ${l.nome || "sem nome"}`} disabled={ocupado} onClick={() => { setLinhas((ls) => ls.filter((x) => x.id !== l.id)); setValores((v) => { const n = { ...v }; delete n[l.id]; return n; }); }} className="flex h-11 w-11 flex-none items-center justify-center rounded-full text-muted-foreground hover:bg-muted md:h-8 md:w-8">
                  ×
                </button>
              )}
            </div>
          )}
          <input type="password" value={valores[l.id] ?? ""} onChange={(e) => setValores((v) => ({ ...v, [l.id]: e.target.value }))} disabled={ocupado} aria-label={`Valor de ${l.nome || "a variável"}`} data-testid="credencial-valor" className={cn(CAMPO, alvo)} {...SEM_GERENCIADOR} />
        </div>
      ))}
      {!pedido && linhas.length < MAX_VARIAVEIS && (
        <button type="button" disabled={ocupado} onClick={() => setLinhas((ls) => [...ls, novaLinha()])} className="self-start text-[12.5px] text-muted-foreground underline">
          + outra variável
        </button>
      )}
      <p className="text-[12px] text-muted-foreground">O valor vai direto para o arquivo (pasta 700, arquivo 600). Não aparece no chat, no histórico nem nos logs.</p>
      <div className="flex flex-wrap gap-2">
        <button type="submit" disabled={ocupado} className={cn(PRIMARIO, alvo)}>
          {ocupado ? "Salvando…" : "Salvar"}
        </button>
        {onRecusar && (
          <button type="button" disabled={ocupado} onClick={() => void recusar()} className={cn(SECUNDARIO, alvo)}>
            Recusar
          </button>
        )}
        {onCancelar && (
          <button type="button" disabled={ocupado} onClick={() => { setValores({}); onCancelar(); }} className={cn(SECUNDARIO, alvo)}>
            Cancelar
          </button>
        )}
      </div>
      {erro && (
        <p role="alert" data-testid="credencial-erro" className="text-[12.5px] text-err">
          {erro}
        </p>
      )}
    </form>
  );
}

/** A linha que fica depois de salvar (sem valor). */
export function LinhaCredencialSalva({ texto }: { texto: string }) {
  return (
    <p data-testid="credencial-salva" className="flex items-center gap-2 text-[13px] text-muted-foreground">
      <span aria-hidden="true" className="text-run">✓</span>
      {texto}
    </p>
  );
}

/** Corpo do pedido do agente: serviço, variáveis e motivo (texto), mais o formulário. Usado no chat e na fila. */
export function PedidoDeCredencial({ item, salvar, onDecidido, recusar, grande, onSalva }: { item: QueueItem; salvar?: Salvar; onDecidido: (it: QueueItem) => void; onSalva?: (texto: string) => void; recusar: (id: string) => Promise<QueueItem>; grande?: boolean }) {
  const p: CredencialPedido | null = lerPedido(item);
  const [salva, setSalva] = useState("");
  if (salva) return <LinhaCredencialSalva texto={salva} />;
  const onRecusar = async () => onDecidido(await recusar(item.id));
  if (!p) {
    return (
      <div className="flex flex-col gap-2">
        <p className="text-[13px] text-muted-foreground">O pedido veio num formato que o app não entende; só dá para recusar.</p>
        <button type="button" onClick={() => void onRecusar().catch(() => undefined)} className={cn(SECUNDARIO, "self-start")}>
          Recusar
        </button>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-2">
      {p.motivo && (
        <p data-testid="credencial-motivo" className="whitespace-pre-wrap break-words text-[13px]">
          {p.motivo}
        </p>
      )}
      <p className="text-[12.5px] text-muted-foreground">
        Grava em <code className="font-mono">~/.config/credenciais/{p.servico}.env</code>: {p.variaveis.join(", ")}. As outras variáveis do arquivo ficam como estão.
      </p>
      {salvar ? (
        <FormCredencial
          pedido={{ id: item.id, servico: p.servico, variaveis: p.variaveis }}
          salvar={salvar}
          grande={grande}
          onRecusar={onRecusar}
          onSalvo={(r, servico) => {
            const texto = linhaSalva(servico, r.caminho, r.variaveis) + (r.aviso ? ` Aviso: ${r.aviso}` : "");
            setSalva(texto);
            onSalva?.(texto);
            onDecidido({ ...item, status: (r.pedido_status as QueueItem["status"]) || "aprovado", reason: "dono", decided_at: new Date().toISOString() });
          }}
        />
      ) : (
        <>
          <p className="text-[12.5px] text-muted-foreground">O valor só se digita no app do Mac. Daqui dá para recusar.</p>
          <button type="button" onClick={() => void onRecusar().catch(() => undefined)} className={cn(SECUNDARIO, "self-start", grande && "min-h-[48px]")}>
            Recusar
          </button>
        </>
      )}
    </div>
  );
}

/** Pedidos de credencial pendentes desta sessão, no rodapé do chat (mesmo item da fila "Precisa de você"). */
export function CredencialNoChat({ cfg, itens, onDecidido, celular }: { cfg: DaemonConfig; itens: QueueItem[]; onDecidido: (item: QueueItem) => void; celular?: boolean }) {
  // Plano 79: salvo o pedido, o cartão "Precisa de você" sai; fica só a linha "salva em" (sem valor) por alguns segundos e some.
  const [salvos, setSalvos] = useState<{ id: string; texto: string }[]>([]);
  useEffect(() => {
    if (salvos.length === 0) return;
    const t = setTimeout(() => setSalvos([]), SEGUNDOS_DA_LINHA * 1000);
    return () => clearTimeout(t);
  }, [salvos]);
  const abertos = itens.filter((i) => !salvos.some((s) => s.id === i.id));
  if (abertos.length === 0 && salvos.length === 0) return null;
  const api = new Api(cfg);
  return (
    <div data-testid="credencial-no-chat" className="flex flex-col gap-2">
      {salvos.map((s) => (
        <LinhaCredencialSalva key={s.id} texto={s.texto} />
      ))}
      {abertos.map((it) => {
        const p = lerPedido(it);
        return (
          <CartaoDecisao key={it.id} testid="credencial-pendente" titulo={p ? `Pede a credencial ${p.servico}` : "Pede uma credencial"} rotulo="Pedido de credencial">
            <PedidoDeCredencial
              item={it}
              grande={celular}
              salvar={celular ? undefined : (req) => api.salvarCredencial(req)}
              recusar={(id) => api.decideQueue(id, "negar")}
              onSalva={(texto) => setSalvos((v) => [...v.filter((x) => x.id !== it.id), { id: it.id, texto }])}
              onDecidido={onDecidido}
            />
          </CartaoDecisao>
        );
      })}
    </div>
  );
}

const SEGUNDOS_DA_LINHA = 5;

/** Cadeado do compositor: o dono manda uma credencial sem o agente ter pedido. Ao salvar, só a linha sem valor vai ao rascunho. */
export function PainelCredencial({ cfg, onSalvo, onFechar }: { cfg: DaemonConfig; onSalvo: (linha: string) => void; onFechar: () => void }) {
  const api = new Api(cfg);
  return (
    <section data-testid="painel-credencial" aria-label="Mandar uma credencial" className="mx-5 mb-2 rounded-[22px] border border-border bg-popover px-4 py-3.5">
      <h3 className="mb-2 text-[15px] font-semibold leading-snug">Mandar uma credencial ao agente</h3>
      <FormCredencial salvar={(req) => api.salvarCredencial(req)} onCancelar={onFechar} onSalvo={(r, servico) => onSalvo(linhaSalva(servico, r.caminho, r.variaveis))} />
    </section>
  );
}
