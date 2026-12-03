import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { Account, Funcionario, FuncionarioTipo } from "@contrato/types";
import { ApiError, type Api } from "@/lib/api";
import { aparencia, type FuncionarioComAvatar } from "@/lib/avatares";
import { cn } from "@/lib/cn";
import {
  campoDoErro, corpoCriar, corpoEditar, EXPLICA_TIPO, formDe, formVazio, MAX_INSTRUCOES, ROTULO_TIPO, usaCampo, validarForm,
  type CampoForm, type ErrosForm, type FormFuncionario,
} from "@/lib/funcionarioForm";
import { ESFORCO_AVISO, ESFORCO_ROTULO, esforcosDoModelo, modelosDoAgente, modeloPadrao, useCatalogoModelos } from "@/lib/modelos";
import type { ModeloAgente } from "@/lib/agenteModelos";
import { Button } from "../ui";
import { GaleriaModelos } from "../agentes/GaleriaModelos";
import { Modal } from "../Modal";
import { AgendaCampo } from "./AgendaCampo";
import { AvatarFuncionario } from "./AvatarFuncionario";
import { Campo, CLASSE_CAMPO } from "./Campo";
import { GaleriaAvatar } from "./GaleriaAvatar";

export type FormApi = Pick<Api, "criarFuncionario" | "editarFuncionario" | "estadoFuncionario"> & Partial<Pick<Api, "listAccounts">>;

interface Props {
  api: FormApi;
  /** Ausente = criar. */
  f?: FuncionarioComAvatar;
  onClose: () => void;
  /** `aviso`: algo que deu certo pela metade (criou, mas não conseguiu ativar), para a tela mostrar. */
  onSalvo: (f: Funcionario, opcoes: { criado: boolean; aviso?: string }) => void;
  /** Abre já com o foco num campo ("Definir teto" do detalhe leva ao teto do mês). */
  focar?: "teto";
}

const TIPOS: FuncionarioTipo[] = ["script", "analista", "leitor"];
const ORDEM_CAMPOS: CampoForm[] = ["nome", "instrucoes", "comando_coleta", "pasta", "modelo", "perfil_leitura", "pastas_leitura", "agenda", "cron", "prazo_min", "teto_execucao_usd", "teto_dia_usd", "teto_mes_usd"];

/** Criar e editar agente (plano 132). Campos por tipo; validação local; o erro do daemon cai no campo certo e nada que a pessoa digitou se perde. */
export function FuncionarioForm({ api, f, onClose, onSalvo, focar }: Props) {
  const editando = !!f;
  const [v, setV] = useState<FormFuncionario>(() => (f ? formDe(f) : formVazio()));
  const [erros, setErros] = useState<ErrosForm>({});
  const [salvando, setSalvando] = useState(false);
  const [ativar, setAtivar] = useState(true);
  // Criar começa na galeria (plano 150): `undefined` = ainda escolhendo, `null` = em branco, objeto = partiu de um modelo.
  const [partida, setPartida] = useState<ModeloAgente | null | undefined>(f ? null : undefined);
  const [contas, setContas] = useState<Account[]>([]);
  const idForm = useId();
  const corpo = useRef<HTMLFormElement>(null);
  const catalogo = useCatalogoModelos();
  const modelos = useMemo(() => modelosDoAgente(catalogo, "claude").filter((m) => m.has_price), [catalogo]);

  useEffect(() => {
    if (focar !== "teto") return;
    const campo = corpo.current?.querySelector<HTMLInputElement>('[data-campo="teto_mes_usd"]');
    campo?.focus();
    campo?.scrollIntoView?.({ block: "center" });
  }, [focar]);

  useEffect(() => {
    let vivo = true;
    api.listAccounts?.().then((l) => vivo && setContas(l.filter((c) => c.provider === "anthropic"))).catch(() => undefined);
    return () => {
      vivo = false;
    };
  }, [api]);

  const set = (p: Partial<FormFuncionario>) => {
    setV((x) => ({ ...x, ...p }));
    const limpar = Object.keys(p).filter((k) => erros[k as CampoForm]);
    if (limpar.length || (erros.geral && !salvando)) setErros((e) => ({ ...e, ...Object.fromEntries(limpar.map((k) => [k, undefined])), geral: undefined, ...("agenda" in p || "avancado" in p ? { agenda: undefined, cron: undefined } : {}) }));
  };
  const texto = (k: keyof FormFuncionario) => ({ value: v[k] as string, onChange: (e: { target: { value: string } }) => set({ [k]: e.target.value } as Partial<FormFuncionario>) });

  function trocaTipo(tipo: FuncionarioTipo) {
    const p: Partial<FormFuncionario> = { tipo };
    if ((tipo === "analista" || tipo === "leitor") && !v.modelo && modelos.length) p.modelo = modeloPadrao(modelos, "claude", false);
    if (tipo !== "script" && !v.teto_execucao_usd.trim()) p.teto_execucao_usd = "0.25";
    set(p);
  }

  function escolheModelo(m: ModeloAgente | null) {
    setPartida(m);
    if (!m) return;
    const base = formVazio(m.campos.tipo, m.campos);
    if (base.tipo !== "script" && !base.modelo && modelos.length) base.modelo = modeloPadrao(modelos, "claude", false);
    setV(base);
    setAtivar(false); // modelo nasce em rascunho: só roda em teste até o dono ativar
  }

  function foca(campo: CampoForm | undefined) {
    const el = campo && corpo.current?.querySelector<HTMLElement>(`[aria-invalid="true"]`);
    el?.focus();
  }

  async function salvar() {
    const e = validarForm(v);
    if (Object.keys(e).length) {
      setErros(e);
      requestAnimationFrame(() => foca(ORDEM_CAMPOS.find((c) => e[c])));
      return;
    }
    setErros({});
    if (f) {
      const c = corpoEditar(f, v);
      if (Object.keys(c).length === 0) {
        setErros({ geral: "Nada mudou para salvar." });
        return;
      }
      setSalvando(true);
      try {
        onSalvo(await api.editarFuncionario(f.id, c), { criado: false });
      } catch (err) {
        falhou(err, "Não consegui salvar.");
      }
      return;
    }
    setSalvando(true);
    let novo: Funcionario;
    try {
      novo = await api.criarFuncionario(corpoCriar(v));
    } catch (err) {
      falhou(err, "Não consegui criar o agente.");
      return;
    }
    let aviso: string | undefined;
    if (ativar) {
      try {
        novo = await api.estadoFuncionario(novo.id, "ativo");
      } catch (err) {
        aviso = `Criado como rascunho, mas não consegui ativar: ${(err as Error).message || "erro desconhecido"}. Use Ativar no detalhe.`;
      }
    }
    onSalvo(novo, { criado: true, aviso });
  }

  function falhou(err: unknown, padrao: string) {
    setSalvando(false);
    const msg = (err as Error).message || padrao;
    const campo = err instanceof ApiError ? campoDoErro(err.code, msg) : "geral";
    setErros({ [campo]: msg, ...(campo === "geral" ? {} : { geral: "O daemon recusou um dos campos; veja o aviso em vermelho." }) });
    requestAnimationFrame(() => foca(campo));
  }

  const efetiva = aparencia({ id: f?.id ?? "novo", avatar: v.avatar, cor: v.cor });
  const esforcos = v.modelo ? esforcosDoModelo(v.modelo) : [];
  const bytesInstr = new TextEncoder().encode(v.instrucoes).length;
  const modeloAtualFora = v.modelo && !modelos.some((m) => m.id === v.modelo);
  const ia = v.tipo !== "script";

  if (partida === undefined)
    return (
      <Modal titulo="Novo agente" descricao="Comece por um modelo ou do zero." tamanho="lg" onClose={onClose} esquerda={<Button onClick={onClose}>Cancelar</Button>}>
        <GaleriaModelos onEscolher={escolheModelo} />
      </Modal>
    );

  return (
    <Modal
      titulo={editando ? `Editar ${f.nome}` : "Novo agente"}
      descricao={editando ? "Mudanças valem a partir da próxima execução." : "Roda sozinho na agenda que você definir e entrega o resultado aqui."}
      tamanho="lg"
      bloqueado={salvando}
      onClose={onClose}
      aviso={erros.geral && <span role="alert" className="text-err">{erros.geral}</span>}
      esquerda={<Button onClick={onClose} disabled={salvando}>Cancelar</Button>}
      direita={
        <Button type="submit" form={idForm} variant="primary" carregando={salvando}>
          {editando ? "Salvar" : ativar ? "Criar e ativar" : "Criar como rascunho"}
        </Button>
      }
    >
      <form
        id={idForm}
        ref={corpo}
        noValidate
        aria-label={editando ? "Editar agente" : "Novo agente"}
        onSubmit={(e) => {
          e.preventDefault();
          if (!salvando) void salvar();
        }}
        className="flex flex-col gap-4 pb-2"
      >
        {partida && (
          <section aria-label="Modelo escolhido" className="flex flex-col gap-1 rounded-xl border border-border bg-muted p-3 text-[12px]">
            <p>
              <strong>Modelo: {partida.nome}.</strong> Este agente nasce em <strong>rascunho</strong>: só roda em teste até você ativar.
            </p>
            <p className="text-muted-foreground">Permissões: {partida.permissoes}</p>
            <p className="font-medium">O que precisa configurar</p>
            <ul className="list-disc pl-4 text-muted-foreground">
              {partida.configurar.map((c) => (
                <li key={c}>{c}</li>
              ))}
            </ul>
          </section>
        )}
        <div className="flex items-start gap-3">
          <AvatarFuncionario f={{ id: f?.id ?? "novo", avatar: v.avatar, cor: v.cor }} tamanho={52} />
          <Campo rotulo="Nome" erro={erros.nome} className="flex-1">
            {(p) => <input {...p} className={CLASSE_CAMPO} {...texto("nome")} maxLength={80} autoFocus={!focar} autoComplete="off" />}
          </Campo>
        </div>
        <GaleriaAvatar avatar={v.avatar} cor={v.cor} corEfetiva={efetiva.cor.id} onAvatar={(avatar) => set({ avatar })} onCor={(cor) => set({ cor })} />
        <Campo rotulo="Papel (a tarefa em uma frase)" dica="Aparece na lista. Ex.: Cobra os boletos vencidos.">
          {(p) => <input {...p} className={CLASSE_CAMPO} {...texto("papel")} autoComplete="off" />}
        </Campo>

        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-[12px] font-medium text-muted-foreground">Tipo{editando && " (não muda depois de criado)"}</legend>
          <div role="radiogroup" aria-label="Tipo" className="grid gap-2 sm:grid-cols-3">
            {TIPOS.map((t) => (
              <button
                key={t}
                type="button"
                role="radio"
                aria-checked={v.tipo === t}
                disabled={editando && v.tipo !== t}
                onClick={() => !editando && trocaTipo(t)}
                className={cn("flex flex-col gap-1 rounded-xl border p-2 text-left disabled:opacity-40", v.tipo === t ? "border-foreground/50 bg-muted" : "border-border hover:bg-muted")}
              >
                <span className="font-semibold">{ROTULO_TIPO[t]}</span>
                <span className="text-[11px] leading-snug text-muted-foreground">{EXPLICA_TIPO[t]}</span>
              </button>
            ))}
          </div>
        </fieldset>

        {usaCampo(v.tipo, "instrucoes") && (
          <Campo rotulo="Instruções" erro={erros.instrucoes} dica={`O que ele deve fazer a cada execução. ${bytesInstr} de ${MAX_INSTRUCOES} bytes.`}>
            {(p) => <textarea {...p} className={CLASSE_CAMPO} rows={4} {...texto("instrucoes")} />}
          </Campo>
        )}
        {usaCampo(v.tipo, "comando_coleta") && (
          <Campo rotulo={v.tipo === "script" ? "Comando que o script executa" : "Comando de coleta"} erro={erros.comando_coleta} dica={v.tipo === "analista" ? "Roda antes do modelo; o que ele imprime é o que o analista lê." : undefined}>
            {(p) => <input {...p} className={cn(CLASSE_CAMPO, "font-mono")} {...texto("comando_coleta")} spellCheck={false} autoComplete="off" placeholder="./coleta.sh" />}
          </Campo>
        )}
        {usaCampo(v.tipo, "pasta") && (
          <Campo rotulo="Pasta de trabalho" erro={erros.pasta} dica="Caminho completo, onde o comando roda.">
            {(p) => <input {...p} className={cn(CLASSE_CAMPO, "font-mono")} {...texto("pasta")} spellCheck={false} autoComplete="off" placeholder="/Users/voce/projeto" />}
          </Campo>
        )}
        {usaCampo(v.tipo, "perfil_leitura") && (
          <>
            <Campo rotulo="O que o leitor pode ler" erro={erros.perfil_leitura} dica="Web e pastas locais nunca juntos: um texto lido no computador não pode mandar o modelo buscar uma URL.">
              {(p) => (
                <select {...p} className={CLASSE_CAMPO} value={v.perfil_leitura} onChange={(e) => set({ perfil_leitura: e.target.value as FormFuncionario["perfil_leitura"] })}>
                  <option value="">Escolha…</option>
                  <option value="web">A web</option>
                  <option value="local">Pastas do computador</option>
                </select>
              )}
            </Campo>
            {v.perfil_leitura === "local" && (
              <Campo rotulo="Pastas liberadas para leitura" erro={erros.pastas_leitura} dica="Uma por linha, caminho completo (de 1 a 10).">
                {(p) => <textarea {...p} className={cn(CLASSE_CAMPO, "font-mono")} rows={3} {...texto("pastas_leitura")} spellCheck={false} />}
              </Campo>
            )}
          </>
        )}
        {ia && (
          <div className="grid gap-3 sm:grid-cols-3">
            <Campo rotulo="Modelo" erro={erros.modelo}>
              {(p) =>
                modelos.length || modeloAtualFora ? (
                  <select {...p} className={CLASSE_CAMPO} value={v.modelo} onChange={(e) => set({ modelo: e.target.value, esforco: "" })}>
                    <option value="">Escolha…</option>
                    {modeloAtualFora && <option value={v.modelo}>{v.modelo}</option>}
                    {modelos.map((m) => (
                      <option key={m.id} value={m.id}>
                        {m.label}
                      </option>
                    ))}
                  </select>
                ) : (
                  <input {...p} className={CLASSE_CAMPO} {...texto("modelo")} placeholder="id do modelo" autoComplete="off" />
                )
              }
            </Campo>
            <Campo rotulo="Esforço" dica={v.esforco ? ESFORCO_AVISO[v.esforco as keyof typeof ESFORCO_AVISO] : undefined}>
              {(p) => (
                <select {...p} className={CLASSE_CAMPO} value={v.esforco} onChange={(e) => set({ esforco: e.target.value })} disabled={!v.modelo}>
                  <option value="">Padrão do modelo</option>
                  {esforcos.map((e) => (
                    <option key={e} value={e}>
                      {ESFORCO_ROTULO[e]}
                    </option>
                  ))}
                </select>
              )}
            </Campo>
            <Campo rotulo="Conta" dica="Qual conta paga a execução.">
              {(p) => (
                <select {...p} className={CLASSE_CAMPO} value={v.conta} onChange={(e) => set({ conta: e.target.value })}>
                  <option value="">Padrão</option>
                  {v.conta && !contas.some((c) => c.id === v.conta) && <option value={v.conta}>{v.conta}</option>}
                  {contas.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                    </option>
                  ))}
                </select>
              )}
            </Campo>
          </div>
        )}

        <AgendaCampo v={v} erros={erros} onChange={set} />

        <fieldset className="flex flex-col gap-2 rounded-xl border border-border p-3">
          <legend className="px-1 text-[12px] font-medium text-muted-foreground">Orçamento e limites</legend>
          <div className="grid gap-3 sm:grid-cols-2">
            <Campo rotulo="Prazo por execução (minutos)" erro={erros.prazo_min} dica="Passou disso, a execução é encerrada.">
              {(p) => <input {...p} className={CLASSE_CAMPO} inputMode="numeric" {...texto("prazo_min")} />}
            </Campo>
            <Campo rotulo={ia ? "Teto por execução (US$)" : "Teto por execução (US$, opcional)"} erro={erros.teto_execucao_usd}>
              {(p) => <input {...p} className={CLASSE_CAMPO} inputMode="decimal" {...texto("teto_execucao_usd")} />}
            </Campo>
            <Campo rotulo="Teto por dia (US$, opcional)" erro={erros.teto_dia_usd}>
              {(p) => <input {...p} className={CLASSE_CAMPO} inputMode="decimal" {...texto("teto_dia_usd")} placeholder="sem teto" />}
            </Campo>
            <Campo rotulo="Teto por mês (US$, opcional)" erro={erros.teto_mes_usd}>
              {(p) => <input {...p} data-campo="teto_mes_usd" className={CLASSE_CAMPO} inputMode="decimal" {...texto("teto_mes_usd")} placeholder="sem teto" />}
            </Campo>
          </div>
        </fieldset>

        <div className="grid gap-3 sm:grid-cols-2">
          <Campo rotulo="Avisar quando" dica="Quando o app te chama sobre este agente.">
            {(p) => (
              <select {...p} className={CLASSE_CAMPO} value={v.aviso} onChange={(e) => set({ aviso: e.target.value as FormFuncionario["aviso"] })}>
                <option value="so_alerta">Só em alerta ou falha</option>
                <option value="sempre">A cada entrega</option>
                <option value="nunca">Nunca</option>
              </select>
            )}
          </Campo>
          <Campo rotulo="Se o computador estava desligado na hora" dica="Execuções perdidas durante o desligamento.">
            {(p) => (
              <select {...p} className={CLASSE_CAMPO} value={v.politica_perdida} onChange={(e) => set({ politica_perdida: e.target.value as FormFuncionario["politica_perdida"] })}>
                <option value="recuperar_uma">Rodar uma vez ao voltar</option>
                <option value="pular">Pular e esperar a próxima</option>
              </select>
            )}
          </Campo>
        </div>

        {!editando && (
          <label className="flex items-center gap-2 text-[13px]">
            <input type="checkbox" checked={ativar} onChange={(e) => setAtivar(e.target.checked)} />
            Ativar agora (começa a rodar na agenda). Desmarcado, fica como rascunho e só roda em teste.
          </label>
        )}
      </form>
    </Modal>
  );
}
