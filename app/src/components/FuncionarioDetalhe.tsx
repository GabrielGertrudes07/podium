import { useEffect, useRef, useState } from "react";
import type { Funcionario, FuncionarioCaderno, FuncionarioEntrada, FuncionarioExecucao, FuncionarioExecucoes } from "@contrato/types";
import type { Api } from "@/lib/api";
import { cn } from "@/lib/cn";
import { cronHumano } from "@/lib/cron-humano";
import { formatUsd } from "@/lib/format";
import { erroDeExecutar, quandoSP, ROTULO_ESTADO_FUNC } from "@/lib/funcionarios";
import { Badge, Button } from "./ui";
import { Modal } from "./Modal";
import { FuncionarioHistorico } from "./FuncionarioHistorico";

export type FuncionariosApi = Pick<
  Api,
  | "execucoesFuncionario"
  | "execucaoFuncionario"
  | "executarFuncionario"
  | "estadoFuncionario"
  | "editarFuncionario"
  | "esquecerEstadoFuncionario"
  | "cadernoFuncionario"
  | "notasFuncionario"
  | "conversarFuncionario"
>;

export type { FuncionarioExecucoes };

interface Props {
  f: Funcionario;
  api: FuncionariosApi;
  tick: number;
  celular?: boolean;
  onVoltar: () => void;
  onAtualizado: (f: Funcionario) => void;
  onReload: () => void;
  onOpenSession?: (id: string) => void;
}

const PROXIMA_FATIA = "chega na próxima fatia";
const CAMPO = "w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[13px] disabled:opacity-50";

export function FuncionarioDetalhe({ f, api, tick, celular, onVoltar, onAtualizado, onReload, onOpenSession }: Props) {
  const [msg, setMsg] = useState("");
  const [esquecendo, setEsquecendo] = useState(false);
  const [aposentando, setAposentando] = useState(false);
  const chave = useRef(crypto.randomUUID());
  const ligado = f.estado === "ativo";

  async function executar(teste: boolean) {
    setMsg("");
    try {
      await api.executarFuncionario(f.id, chave.current, teste);
      chave.current = crypto.randomUUID();
      onReload();
      setMsg(teste ? "Teste iniciado." : "Execução iniciada.");
    } catch (e) {
      setMsg(erroDeExecutar(e));
    }
  }
  async function alternar() {
    setMsg("");
    try {
      onAtualizado(await api.estadoFuncionario(f.id, ligado ? "pausado" : "ativo"));
    } catch (e) {
      setMsg((e as Error).message || "Não consegui mudar o estado.");
    }
  }

  return (
    <section aria-label={`Funcionário ${f.nome}`} className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">
      <header className="flex flex-wrap items-center gap-2">
        <Button variant="ghost" onClick={onVoltar} aria-label="Voltar para a lista">← Funcionários</Button>
        <h2 className="text-[16px] font-semibold">{f.nome}</h2>
        <Badge>{ROTULO_ESTADO_FUNC[f.estado]}</Badge>
        <span className="flex-1" />
        {(f.estado === "ativo" || f.estado === "pausado") && (
          <Button onClick={() => void alternar()}>{ligado ? "Pausar" : "Ativar"}</Button>
        )}
        {f.estado !== "aposentado" && <Button variant="primary" onClick={() => void executar(false)}>Executar agora</Button>}
        {!celular && f.estado !== "aposentado" && <Button onClick={() => void executar(true)}>Testar</Button>}
      </header>
      {msg && <p role="status" className="text-[12px] text-muted-foreground">{msg}</p>}
      {f.motivo_pausa && <p className="rounded-xl border border-wait/60 p-2 text-[12px] text-wait-text">Pausado: {f.motivo_pausa}</p>}

      {celular ? <Resumo f={f} /> : <Formulario f={f} api={api} onAtualizado={onAtualizado} />}

      {!celular && f.estado !== "aposentado" && (
        <Caderno f={f} api={api} tick={tick} onEsquecer={() => setEsquecendo(true)} />
      )}
      {celular && <Caderno f={f} api={api} tick={tick} somenteLeitura />}

      <FuncionarioHistorico f={f} api={api} tick={tick} celular={celular} onOpenSession={onOpenSession} />

      {!celular && f.estado !== "aposentado" && (
        <div className="border-t border-border pt-3">
          <Button variant="danger" onClick={() => setAposentando(true)}>Aposentar</Button>
        </div>
      )}
      {esquecendo && <EsquecerDialog f={f} api={api} onClose={() => setEsquecendo(false)} />}
      {aposentando && <AposentarDialog f={f} api={api} onClose={() => setAposentando(false)} onFeito={(n) => { onAtualizado(n); setAposentando(false); onVoltar(); }} />}
    </section>
  );
}

function Resumo({ f }: { f: Funcionario }) {
  const linhas: [string, string][] = [
    ["Papel", f.papel ?? "—"],
    ["Agenda", cronHumano(f.agenda_cron)],
    ["Próxima execução", f.estado === "ativo" ? quandoSP(f.proxima_execucao) || "—" : "—"],
    ["Teto por execução", f.teto_execucao_usd > 0 ? formatUsd(f.teto_execucao_usd) : "sem teto"],
    ["Teto do mês", f.teto_mes_usd > 0 ? formatUsd(f.teto_mes_usd) : "sem teto"],
  ];
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-[13px]">
      {linhas.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted-foreground">{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function Rotulo({ texto, children, dica }: { texto: string; children: React.ReactNode; dica?: string }) {
  return (
    <label className="flex flex-col gap-1 text-[12px] text-muted-foreground">
      <span>
        {texto}
        {dica && <em className="ml-1 not-italic text-muted-foreground/80">({dica})</em>}
      </span>
      {children}
    </label>
  );
}

function Formulario({ f, api, onAtualizado }: { f: Funcionario; api: FuncionariosApi; onAtualizado: (f: Funcionario) => void }) {
  const [v, setV] = useState({
    nome: f.nome,
    papel: f.papel ?? "",
    comando_coleta: f.comando_coleta ?? "",
    pasta: f.pasta ?? "",
    agenda_cron: f.agenda_cron ?? "",
    prazo_s: String(f.prazo_s),
    teto_execucao_usd: String(f.teto_execucao_usd),
    teto_dia_usd: String(f.teto_dia_usd),
    teto_mes_usd: String(f.teto_mes_usd),
  });
  const [salvando, setSalvando] = useState(false);
  const [msg, setMsg] = useState("");
  const set = (k: keyof typeof v) => (e: { target: { value: string } }) => setV((x) => ({ ...x, [k]: e.target.value }));
  const desativado = f.estado === "aposentado";
  const num = (s: string) => Number(s.replace(",", "."));

  async function salvar() {
    setSalvando(true);
    setMsg("");
    const corpo: FuncionarioEntrada = {};
    if (v.nome !== f.nome) corpo.nome = v.nome;
    if (v.papel !== (f.papel ?? "")) corpo.papel = v.papel;
    if (v.comando_coleta !== (f.comando_coleta ?? "")) corpo.comando_coleta = v.comando_coleta;
    if (v.pasta !== (f.pasta ?? "")) corpo.pasta = v.pasta;
    if (v.agenda_cron !== (f.agenda_cron ?? "")) corpo.agenda_cron = v.agenda_cron;
    if (num(v.prazo_s) !== f.prazo_s) corpo.prazo_s = num(v.prazo_s);
    if (num(v.teto_execucao_usd) !== f.teto_execucao_usd) corpo.teto_execucao_usd = num(v.teto_execucao_usd);
    if (num(v.teto_dia_usd) !== f.teto_dia_usd) corpo.teto_dia_usd = num(v.teto_dia_usd);
    if (num(v.teto_mes_usd) !== f.teto_mes_usd) corpo.teto_mes_usd = num(v.teto_mes_usd);
    try {
      onAtualizado(await api.editarFuncionario(f.id, corpo));
      setMsg("Salvo. Vale a partir da próxima execução.");
    } catch (e) {
      setMsg((e as Error).message || "Não consegui salvar.");
    } finally {
      setSalvando(false);
    }
  }

  return (
    <form
      aria-label="Configuração"
      onSubmit={(e) => {
        e.preventDefault();
        void salvar();
      }}
      className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-3"
    >
      <p className="text-[12px] text-muted-foreground">Tipo: script. Mudanças valem a partir da próxima execução.</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <Rotulo texto="Nome"><input className={CAMPO} value={v.nome} onChange={set("nome")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Papel"><input className={CAMPO} value={v.papel} onChange={set("papel")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Comando de coleta"><input className={CAMPO} value={v.comando_coleta} onChange={set("comando_coleta")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Pasta de trabalho"><input className={CAMPO} value={v.pasta} onChange={set("pasta")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Agenda (cron)" dica={cronHumano(v.agenda_cron)}><input className={CAMPO} value={v.agenda_cron} onChange={set("agenda_cron")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Prazo (segundos)"><input className={CAMPO} inputMode="numeric" value={v.prazo_s} onChange={set("prazo_s")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Teto por execução (US$)"><input className={CAMPO} inputMode="decimal" value={v.teto_execucao_usd} onChange={set("teto_execucao_usd")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Teto por dia (US$)"><input className={CAMPO} inputMode="decimal" value={v.teto_dia_usd} onChange={set("teto_dia_usd")} disabled={desativado} /></Rotulo>
        <Rotulo texto="Teto por mês (US$)"><input className={CAMPO} inputMode="decimal" value={v.teto_mes_usd} onChange={set("teto_mes_usd")} disabled={desativado} /></Rotulo>
      </div>
      <fieldset className="grid gap-3 sm:grid-cols-2" aria-label="Campos de analista e leitor">
        <Rotulo texto="Instruções" dica={PROXIMA_FATIA}><textarea className={CAMPO} rows={2} disabled value={f.instrucoes ?? ""} readOnly /></Rotulo>
        <Rotulo texto="Modelo" dica={PROXIMA_FATIA}><input className={CAMPO} disabled value={f.modelo ?? ""} readOnly /></Rotulo>
        <Rotulo texto="Esforço" dica={PROXIMA_FATIA}><input className={CAMPO} disabled value={f.esforco ?? ""} readOnly /></Rotulo>
        <Rotulo texto="Conta" dica={PROXIMA_FATIA}><input className={CAMPO} disabled value={f.conta ?? ""} readOnly /></Rotulo>
        <Rotulo texto="Perfil de leitura" dica={PROXIMA_FATIA}><input className={CAMPO} disabled value={f.perfil_leitura ?? ""} readOnly /></Rotulo>
        <Rotulo texto="Pastas de leitura" dica={PROXIMA_FATIA}><input className={CAMPO} disabled value={(f.pastas_leitura ?? []).join(", ")} readOnly /></Rotulo>
      </fieldset>
      <div className="flex items-center gap-2">
        <Button type="submit" variant="primary" carregando={salvando} disabled={desativado}>Salvar</Button>
        {msg && <span role="status" className="text-[12px] text-muted-foreground">{msg}</span>}
      </div>
    </form>
  );
}

function Caderno({ f, api, tick, onEsquecer, somenteLeitura }: { f: Funcionario; api: FuncionariosApi; tick: number; onEsquecer?: () => void; somenteLeitura?: boolean }) {
  const [c, setC] = useState<FuncionarioCaderno | null>(null);
  const [notas, setNotas] = useState("");
  const [msg, setMsg] = useState("");
  useEffect(() => {
    let vivo = true;
    api.cadernoFuncionario(f.id).then((r) => {
      if (!vivo) return;
      setC(r);
      setNotas(r.notas);
    }).catch(() => undefined);
    return () => {
      vivo = false;
    };
  }, [api, f.id, tick]);
  async function salvar() {
    try {
      await api.notasFuncionario(f.id, notas);
      setMsg("Notas salvas.");
    } catch (e) {
      setMsg((e as Error).message || "Não consegui salvar as notas.");
    }
  }
  const ORIGEM = { execucao: "execução", conversa: "conversa", dono: "você" } as const;
  return (
    <section aria-label="Caderno" className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-3">
      <h3 className="font-semibold">Caderno</h3>
      {!somenteLeitura && (
        <>
          <Rotulo texto="Notas (até 2 KB; o funcionário as lê a cada execução)">
            <textarea className={CAMPO} rows={3} maxLength={2048} value={notas} onChange={(e) => setNotas(e.target.value)} />
          </Rotulo>
          <div className="flex flex-wrap items-center gap-2">
            <Button onClick={() => void salvar()}>Salvar notas</Button>
            <Button onClick={onEsquecer}>Esquecer estado</Button>
            {c?.cursor && <span className="text-[12px] text-muted-foreground">cursor: {c.cursor}</span>}
            {msg && <span role="status" className="text-[12px] text-muted-foreground">{msg}</span>}
          </div>
        </>
      )}
      {somenteLeitura && c?.notas && <p className="whitespace-pre-wrap text-[13px]">{c.notas}</p>}
      {c && c.itens.length === 0 && <p className="text-[12px] text-muted-foreground">Nada anotado ainda.</p>}
      <ul className="flex flex-col gap-1.5">
        {(c?.itens ?? []).map((i) => (
          <li key={i.id} className={cn("rounded-lg border border-border/60 px-2 py-1 text-[13px]")}>
            <span className="text-[11px] text-muted-foreground">{ORIGEM[i.origem]} · {quandoSP(i.criado_em)}</span>
            <p className="whitespace-pre-wrap">{i.texto}</p>
          </li>
        ))}
      </ul>
    </section>
  );
}

function EsquecerDialog({ f, api, onClose }: { f: Funcionario; api: FuncionariosApi; onClose: () => void }) {
  const [erro, setErro] = useState("");
  return (
    <Modal
      titulo="Esquecer o estado?"
      descricao={`${f.nome} volta a começar do zero na próxima execução. Caderno, notas e histórico ficam.`}
      tamanho="sm"
      icone="perigo"
      destrutivo
      onClose={onClose}
      aviso={erro && <span className="text-err">{erro}</span>}
      esquerda={<Button onClick={onClose}>Cancelar</Button>}
      direita={
        <Button
          variant="danger"
          onClick={() => {
            api.esquecerEstadoFuncionario(f.id).then(onClose).catch((e: Error) => setErro(e.message || "Não consegui esquecer o estado."));
          }}
        >
          Esquecer estado
        </Button>
      }
    >
      <p>O cursor (até onde o funcionário já leu) será apagado.</p>
    </Modal>
  );
}

function AposentarDialog({ f, api, onClose, onFeito }: { f: Funcionario; api: FuncionariosApi; onClose: () => void; onFeito: (f: Funcionario) => void }) {
  const [nome, setNome] = useState("");
  const [erro, setErro] = useState("");
  const confere = nome.trim() === f.nome;
  return (
    <Modal
      titulo={`Aposentar ${f.nome}?`}
      descricao="Definitivo: ele nunca mais roda e não se edita. O histórico fica."
      tamanho="sm"
      icone="perigo"
      destrutivo
      onClose={onClose}
      aviso={erro && <span className="text-err">{erro}</span>}
      esquerda={<Button onClick={onClose}>Cancelar</Button>}
      direita={
        <Button
          variant="danger"
          disabled={!confere}
          onClick={() => {
            api.estadoFuncionario(f.id, "aposentado").then(onFeito).catch((e: Error) => setErro(e.message || "Não consegui aposentar."));
          }}
        >
          Aposentar
        </Button>
      }
    >
      <Rotulo texto={`Digite “${f.nome}” para confirmar`}>
        <input className={CAMPO} value={nome} onChange={(e) => setNome(e.target.value)} autoComplete="off" />
      </Rotulo>
    </Modal>
  );
}

export type { FuncionarioExecucao };
