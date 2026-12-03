import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import type { ConfigItem, ConfigValor } from "@contrato/types";
import { foiAlterado, formatarValor, lerNumero, opcaoDe, quandoVale, temControle, textoPadrao } from "@/lib/configuracoes";
import { Interruptor, GrupoOpcoes } from "../SecaoPreferencia";
import { AnatomiaAjuste } from "./AnatomiaAjuste";
import type { EstadoGravacao } from "./useConfiguracoes";

/**
 * Um ajuste do catálogo desenhado pela anatomia 6.2. O controle sai do `tipo`; a gravação é inline:
 * interruptor e escolha gravam na hora; número e texto gravam ao sair do campo ou no Enter.
 */
export function AjusteCatalogo({
  item,
  atual,
  gravacao,
  erro,
  somenteLeitura,
  onGravar,
  extra,
}: {
  item: ConfigItem;
  atual: ConfigValor | undefined;
  gravacao?: EstadoGravacao;
  erro?: string;
  /** Daemon fora do ar: mostra o último valor, sem editar. */
  somenteLeitura?: boolean;
  onGravar: (chave: string, valor: unknown) => void;
  extra?: ReactNode;
}) {
  const valor = atual ? atual.valor : item.padrao;
  const origem = atual?.origem;
  const travadoAmbiente = origem === "ambiente";
  const desabilitado = !!somenteLeitura || travadoAmbiente || gravacao === "salvando";
  const alterado = foiAlterado(origem);
  const rid = `ajuste-${item.chave.replace(/[^a-z0-9]+/gi, "-")}`;
  const gravar = (v: unknown) => onGravar(item.chave, v);
  return (
    <AnatomiaAjuste
      id={item.chave}
      rotulo={item.rotulo}
      explicacao={item.explicacao}
      efeito={item.efeito}
      custo={item.custo}
      rodape={`${textoPadrao(item)} · ${quandoVale(item.aplica)}`}
      alterado={alterado}
      onPadrao={desabilitado ? undefined : () => gravar(null)}
      gravacao={gravacao}
      erro={erro}
      travado={travadoAmbiente ? `Definido pela variável ${item.ambiente || "de ambiente"} no serviço do Podium; remova-a para mudar aqui.` : undefined}
      extra={extra}
      avancado={item.nivel === "avancado"}
      controle={temControle(item) ? <Controle item={item} valor={valor} labelledBy={rid} desabilitado={desabilitado} erro={!!erro} onGravar={gravar} /> : <span className="text-[12px] text-muted-foreground">Na seção Orquestração</span>}
    />
  );
}

function Controle({ item, valor, labelledBy, desabilitado, erro, onGravar }: { item: ConfigItem; valor: unknown; labelledBy: string; desabilitado: boolean; erro: boolean; onGravar: (v: unknown) => void }) {
  switch (item.tipo) {
    case "bool":
      return <Interruptor marcado={valor === true} aria-labelledby={labelledBy} disabled={desabilitado} erro={erro} onClick={() => onGravar(valor !== true)} />;
    case "escolha":
      return <Escolha item={item} valor={String(valor ?? "")} labelledBy={labelledBy} desabilitado={desabilitado} onGravar={onGravar} />;
    case "lista":
      return <Lista item={item} valor={Array.isArray(valor) ? (valor as string[]) : []} labelledBy={labelledBy} desabilitado={desabilitado} onGravar={onGravar} />;
    case "inteiro":
    case "decimal":
    case "duracao":
      return <Numero item={item} valor={valor} labelledBy={labelledBy} desabilitado={desabilitado} erro={erro} onGravar={onGravar} />;
    case "texto_longo":
      return <Texto longo item={item} valor={String(valor ?? "")} labelledBy={labelledBy} desabilitado={desabilitado} erro={erro} onGravar={onGravar} />;
    default:
      return <Texto item={item} valor={String(valor ?? "")} labelledBy={labelledBy} desabilitado={desabilitado} erro={erro} onGravar={onGravar} />;
  }
}

function Escolha({ item, valor, labelledBy, desabilitado, onGravar }: { item: ConfigItem; valor: string; labelledBy: string; desabilitado: boolean; onGravar: (v: unknown) => void }) {
  const opcoes = item.opcoes ?? [];
  const explicacao = opcaoDe(item, valor)?.explicacao;
  return (
    <div className="flex w-[min(22rem,48vw)] flex-col items-end gap-1">
      <div aria-labelledby={labelledBy} className="w-full">
        <GrupoOpcoes rotulo={item.rotulo} opcoes={opcoes.map((o) => ({ id: o.id, rotulo: o.rotulo }))} valor={valor} desabilitado={desabilitado} onEscolher={(id) => id !== valor && onGravar(id)} />
      </div>
      {explicacao && <p className="w-full text-right text-[12px] text-muted-foreground">{explicacao}</p>}
    </div>
  );
}

function Lista({ item, valor, labelledBy, desabilitado, onGravar }: { item: ConfigItem; valor: string[]; labelledBy: string; desabilitado: boolean; onGravar: (v: unknown) => void }) {
  return (
    <fieldset aria-labelledby={labelledBy} className="grid w-[min(20rem,44vw)] gap-1" disabled={desabilitado}>
      {(item.opcoes ?? []).map((o) => {
        const on = valor.includes(o.id);
        return (
          <label key={o.id} title={o.explicacao} className="flex min-h-[28px] items-center gap-2 text-[12px]">
            <input type="checkbox" checked={on} onChange={() => onGravar(on ? valor.filter((x) => x !== o.id) : [...valor, o.id])} className="h-4 w-4 accent-[hsl(var(--primary))]" />
            <span>{o.rotulo}</span>
          </label>
        );
      })}
    </fieldset>
  );
}

function Numero({ item, valor, labelledBy, desabilitado, erro, onGravar }: { item: ConfigItem; valor: unknown; labelledBy: string; desabilitado: boolean; erro: boolean; onGravar: (v: unknown) => void }) {
  const inicial = valor === null || valor === undefined ? "" : String(valor).replace(".", ",");
  const [texto, setTexto] = useState(inicial);
  const [local, setLocal] = useState("");
  const idDica = useId();
  const enviado = useRef(inicial); // o que já foi mandado: sair do campo não reenvia o mesmo texto (Enter sempre manda)
  // Um valor novo vindo de fora (voltar ao padrão, desfazer, outro dispositivo) substitui o campo.
  useEffect(() => {
    setTexto(inicial);
    setLocal("");
    enviado.current = inicial;
  }, [inicial]);
  const confirmar = (forcar = false) => {
    if (texto === inicial || (!forcar && texto === enviado.current)) return;
    const r = lerNumero(texto, item);
    if (!r.ok) return setLocal(r.erro);
    setLocal("");
    enviado.current = texto;
    onGravar(r.valor);
  };
  return (
    <div className="flex flex-col items-end gap-1">
      <div className="flex items-center gap-2">
        <input
          inputMode="decimal"
          aria-labelledby={labelledBy}
          aria-describedby={local ? idDica : undefined}
          aria-invalid={erro || !!local}
          disabled={desabilitado}
          value={texto}
          onChange={(e) => setTexto(e.target.value)}
          onBlur={() => confirmar()}
          onKeyDown={(e) => e.key === "Enter" && confirmar(true)}
          className={`h-10 w-28 rounded-full border bg-background px-4 text-right tabular-nums disabled:opacity-60 ${erro || local ? "border-err" : "border-controle"}`}
        />
        {item.unidade && <span className="text-[12px] text-muted-foreground">{item.unidade}</span>}
      </div>
      {local && (
        <p id={idDica} role="alert" className="text-[12px] text-err">
          {local}
        </p>
      )}
      {(item.min !== undefined || item.max !== undefined) && (
        <p className="text-[11px] text-muted-foreground">
          {item.min !== undefined && `Mín. ${formatarValor(item, item.min)}`}
          {item.min !== undefined && item.max !== undefined && " · "}
          {item.max !== undefined && `Máx. ${formatarValor(item, item.max)}`}
        </p>
      )}
    </div>
  );
}

function Texto({ item, valor, labelledBy, desabilitado, erro, longo, onGravar }: { item: ConfigItem; valor: string; labelledBy: string; desabilitado: boolean; erro: boolean; longo?: boolean; onGravar: (v: unknown) => void }) {
  const [texto, setTexto] = useState(valor);
  const enviado = useRef(valor);
  useEffect(() => {
    setTexto(valor);
    enviado.current = valor;
  }, [valor]);
  const confirmar = (forcar = false) => {
    if (texto === valor || (!forcar && texto === enviado.current)) return;
    enviado.current = texto;
    onGravar(texto);
  };
  const cls = `w-[min(24rem,48vw)] rounded-2xl border bg-background px-4 py-2 disabled:opacity-60 ${erro ? "border-err" : "border-controle"}`;
  return longo ? (
    <textarea aria-labelledby={labelledBy} rows={4} disabled={desabilitado} value={texto} onChange={(e) => setTexto(e.target.value)} onBlur={() => confirmar()} className={cls} />
  ) : (
    <input aria-labelledby={labelledBy} disabled={desabilitado} value={texto} placeholder={item.padrao ? undefined : "vazio"} onChange={(e) => setTexto(e.target.value)} onBlur={() => confirmar()} onKeyDown={(e) => e.key === "Enter" && confirmar(true)} className={`h-10 ${cls}`} />
  );
}
