import { useCallback, useEffect, useRef, useState } from "react";
import type { ConfigArquivo, ConfigDiferenca, ConfigHistorico, ConfigImportResultado, ConfigLote } from "@contrato/types";
import { ApiError, type Api } from "@/lib/api";
import { Button } from "../ui";
import { CartaoAjuste } from "./Pecas";

const FORMATO = new Intl.DateTimeFormat("pt-BR", { dateStyle: "short", timeStyle: "short", timeZone: "America/Sao_Paulo" });

function dizer(v: unknown): string {
  if (v === null || v === undefined) return "padrão";
  if (typeof v === "string") return v === "" ? "vazio" : v.length > 60 ? v.slice(0, 57) + "…" : v;
  if (typeof v === "boolean") return v ? "ligado" : "desligado";
  return JSON.stringify(v);
}

const ORIGEM: Record<string, string> = { tela: "Pela tela", import: "Importação", predefinicao: "Predefinição", migracao: "Migração", desfazer: "Desfazer" };

/** Lista "antes → depois" com o rótulo do catálogo; usada na diferença do import e no histórico. */
export function ListaDiferencas({ itens, rotuloLista }: { itens: Pick<ConfigDiferenca, "chave" | "rotulo" | "antes" | "depois">[]; rotuloLista: string }) {
  return (
    <ul aria-label={rotuloLista} className="space-y-1 text-[12px]">
      {itens.map((d, i) => (
        <li key={`${d.chave}-${i}`} className="rounded-xl bg-background/60 px-3 py-1.5">
          <span className="font-medium">{d.rotulo || d.chave}</span>: <span className="text-muted-foreground">{dizer(d.antes)}</span> <span aria-hidden="true">→</span>
          <span className="sr-only"> para </span> <span>{dizer(d.depois)}</span>
        </li>
      ))}
    </ul>
  );
}

/** Seção Dados: exportar, importar com a tela de diferença e histórico com desfazer (desenho das Configurações). */
export function SecaoDados({ api, versao, desabilitado, onMudou }: { api: Api; versao: number; desabilitado: boolean; onMudou: () => void }) {
  const [caminhos, setCaminhos] = useState(false);
  const [msg, setMsg] = useState("");
  const [arquivo, setArquivo] = useState<ConfigArquivo | null>(null);
  const [sim, setSim] = useState<ConfigImportResultado | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [hist, setHist] = useState<ConfigHistorico | null>(null);
  const [erroHist, setErroHist] = useState("");
  const entrada = useRef<HTMLInputElement>(null);

  const lerHistorico = useCallback(async () => {
    try {
      setHist(await api.getConfigHistorico(50));
    } catch {
      setErroHist("Não consegui ler o histórico: o daemon não respondeu.");
    }
  }, [api]);
  useEffect(() => {
    if (!desabilitado) void lerHistorico();
  }, [lerHistorico, desabilitado, versao]);

  const exportar = async () => {
    setMsg("");
    try {
      const a = await api.exportarConfig(caminhos);
      const url = URL.createObjectURL(new Blob([JSON.stringify(a, null, 2)], { type: "application/json" }));
      const link = document.createElement("a");
      link.href = url;
      link.download = "podium-config.json";
      link.click();
      URL.revokeObjectURL(url);
      setMsg(`Exportei ${Object.keys(a.instalacao).length} ajustes${a.omitidos?.length ? `; ${a.omitidos.length} ficaram de fora (pareciam conter senha).` : "."} Nenhuma senha, token ou conta vai no arquivo.`);
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : "Não consegui exportar: o daemon não respondeu.");
    }
  };

  const escolher = async (f: File | undefined) => {
    setMsg("");
    setSim(null);
    setArquivo(null);
    if (!f) return;
    let parsed: ConfigArquivo;
    try {
      parsed = JSON.parse(await f.text()) as ConfigArquivo;
    } catch {
      return setMsg("Este arquivo não é um JSON válido.");
    }
    if (parsed.formato !== "podium-config") return setMsg("Este arquivo não é uma configuração do Podium (formato diferente de “podium-config”).");
    setOcupado(true);
    try {
      setSim(await api.importarConfig(parsed, "simular"));
      setArquivo(parsed);
    } catch (e) {
      setMsg(e instanceof ApiError ? e.message : "Não consegui conferir o arquivo: o daemon não respondeu.");
    } finally {
      setOcupado(false);
    }
  };

  const aplicar = async () => {
    if (!arquivo || !sim) return;
    setOcupado(true);
    try {
      const r = await api.importarConfig({ ...arquivo, versao }, "aplicar");
      setMsg(`Importei ${r.diferencas.length} ajustes. Dá para desfazer pelo histórico abaixo.`);
      setSim(null);
      setArquivo(null);
      if (entrada.current) entrada.current.value = "";
      onMudou();
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setMsg("A configuração mudou em outro dispositivo enquanto você conferia. Escolha o arquivo de novo.");
      else setMsg(e instanceof ApiError ? e.message : "Não consegui importar: o daemon não respondeu.");
      setSim(null);
    } finally {
      setOcupado(false);
    }
  };

  const desfazer = async (l: ConfigLote) => {
    setErroHist("");
    try {
      await api.desfazerConfig(l.lote);
      onMudou();
    } catch (e) {
      setErroHist(e instanceof ApiError ? e.message : "Não consegui desfazer: o daemon não respondeu.");
    }
  };

  const invalidos = sim ? Object.entries(sim.invalidos ?? {}) : [];
  const n = sim?.diferencas.length ?? 0;
  return (
    <div className="mb-3 space-y-3">
      <CartaoAjuste id="dados-exportar" dataAjuste="dados:exportar" titulo="Exportar configuração" explicacao="Salva os seus ajustes num arquivo (podium-config.json) para levar a outro computador ou guardar.">
        <p className="mt-1 text-[12px] text-muted-foreground">
          <b className="font-medium text-foreground">Nunca sai:</b> senhas, tokens, dispositivos, contas, histórico e estado de sessão.
        </p>
        <label className="mt-2 flex min-h-[32px] items-center gap-2 text-[12px]">
          <input type="checkbox" checked={caminhos} onChange={(e) => setCaminhos(e.target.checked)} className="h-4 w-4 accent-[hsl(var(--primary))]" />
          Incluir caminhos desta máquina (pastas de projetos e de credenciais)
        </label>
        <Button className="mt-2" disabled={desabilitado} onClick={() => void exportar()}>
          Exportar
        </Button>
      </CartaoAjuste>

      <CartaoAjuste id="dados-importar" dataAjuste="dados:importar" titulo="Importar configuração" explicacao="Você vê a diferença antes de aplicar. Se algum valor for inválido, nada é importado.">
        <input ref={entrada} type="file" accept="application/json,.json" aria-label="Arquivo de configuração" disabled={desabilitado || ocupado} onChange={(e) => void escolher(e.target.files?.[0])} className="mt-2 block text-[12px] file:mr-3 file:cursor-pointer file:rounded-full file:border file:border-controle file:bg-background file:px-4 file:py-1.5 file:text-[12px] file:font-medium file:text-foreground" />
        {sim && (
          <div className="mt-3 space-y-3" data-testid="import-diferenca">
            <div>
              <h4 className="text-[12px] font-semibold">Vai mudar ({n})</h4>
              {n === 0 ? <p className="text-[12px] text-muted-foreground">Nada muda: o arquivo tem os mesmos valores de hoje.</p> : <ListaDiferencas itens={sim.diferencas} rotuloLista="Vai mudar" />}
            </div>
            {sim.ignorados.length > 0 && (
              <div>
                <h4 className="text-[12px] font-semibold">Ignorado ({sim.ignorados.length})</h4>
                <ul className="space-y-1 text-[12px] text-muted-foreground">
                  {sim.ignorados.map((i) => (
                    <li key={i.chave}>
                      {i.chave}: {i.motivo}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {invalidos.length > 0 && (
              <div role="alert">
                <h4 className="text-[12px] font-semibold text-err">Precisa de atenção ({invalidos.length})</h4>
                <ul className="space-y-1 text-[12px] text-err">
                  {invalidos.map(([k, m]) => (
                    <li key={k}>
                      {k}: {m}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {sim.avisos?.map((a) => (
              <p key={a} className="text-[12px] text-aviso-texto">
                {a}
              </p>
            ))}
            <Button variant="primary" disabled={invalidos.length > 0 || n === 0 || ocupado} onClick={() => void aplicar()}>
              {n === 1 ? "Importar 1 ajuste" : `Importar ${n} ajustes`}
            </Button>
          </div>
        )}
        {msg && (
          <p role="status" className="mt-2 text-[12px]">
            {msg}
          </p>
        )}
      </CartaoAjuste>

      <CartaoAjuste id="dados-historico" dataAjuste="dados:historico" titulo="Histórico de mudanças" explicacao="Cada mudança fica guardada. Desfazer grava o inverso como uma mudança nova.">
        {erroHist && (
          <p role="alert" className="mt-2 text-[12px] text-err">
            {erroHist}
          </p>
        )}
        {hist && hist.lotes.length === 0 && <p className="mt-2 text-[12px] text-muted-foreground">Nenhuma mudança ainda. Quando você alterar um ajuste, ele aparece aqui.</p>}
        <ul className="mt-2 space-y-2">
          {hist?.lotes.map((l) => (
            <li key={l.lote} className="rounded-xl border border-border bg-background/60 px-3 py-2">
              <div className="flex items-center gap-2 text-[12px]">
                <span className="font-medium">{FORMATO.format(new Date(l.em))}</span>
                <span className="text-muted-foreground">{ORIGEM[l.origem] ?? l.origem}</span>
                <span className="flex-1" />
                {l.desfazivel && (
                  <Button disabled={desabilitado} onClick={() => void desfazer(l)}>
                    Desfazer
                  </Button>
                )}
              </div>
              <ListaDiferencas itens={l.mudancas} rotuloLista={`Mudanças de ${FORMATO.format(new Date(l.em))}`} />
            </li>
          ))}
        </ul>
      </CartaoAjuste>
    </div>
  );
}
