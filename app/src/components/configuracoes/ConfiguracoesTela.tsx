import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { AwakeRepouso, ConfigItem, Saude } from "@contrato/types";
import type { Api, DaemonConfig } from "@/lib/api";
import type { TelaVista } from "@/hooks/useTelaAcesa";
import type { ThemeChoice } from "@/lib/theme";
import { buscar, formatarValor, montarSecoes, porGrupo, visiveis } from "@/lib/configuracoes";
import { cn } from "@/lib/cn";
import { Button } from "../ui";
import { Settings } from "../Settings";
import { Interruptor } from "../SecaoPreferencia";
import { AnatomiaAjuste } from "./AnatomiaAjuste";
import { AjusteCatalogo } from "./AjusteCatalogo";
import { AjusteAbrirAoIniciar, AjusteAbrirPreviaSozinha, AjusteAvisos, AjusteEditor, AjusteTelaAcesa, AjusteTema, DISPOSITIVO, useDisponiveisDoDispositivo } from "./dispositivo";
import { SecaoDados } from "./SecaoDados";
import { FaixaConfig, GrupoAjustes, TituloSecao } from "./Pecas";
import { useConfiguracoes } from "./useConfiguracoes";

const CHAVE_AVANCADO = "podium.config.avancado";

function lerAvancado(): boolean {
  try {
    return localStorage.getItem(CHAVE_AVANCADO) === "1";
  } catch {
    return false;
  }
}

/** Uma linha da tela: ajuste do catálogo, do dispositivo ou bloco próprio. `no` só é montado quando a entrada aparece. */
interface Entrada {
  id: string;
  secao: string;
  grupo: string;
  rotulo: string;
  explicacao: string;
  efeito: string;
  avancado: boolean;
  no: ReactNode;
}

function nomeDoProjeto(pasta: string): string {
  const partes = pasta.split("/").filter(Boolean);
  return partes[partes.length - 1] || pasta;
}

/** "Rodando agora" do repouso automático (plano 217): relê a cada 15 s enquanto a tela está aberta. */
function EstadoRepouso({ api, versao }: { api: Api; versao: number }) {
  const [r, setR] = useState<AwakeRepouso | null>(null);
  useEffect(() => {
    let vivo = true;
    const ler = () =>
      api
        .getRepouso()
        .then((x) => vivo && setR(x))
        .catch(() => vivo && setR(null));
    void ler();
    const t = window.setInterval(ler, 15000);
    return () => {
      vivo = false;
      window.clearInterval(t);
    };
  }, [api, versao]);
  if (!r) return null;
  const texto = !r.ligado ? "Desligado: o Mac dorme no tempo normal." : r.rodando ? `Rodando agora: ${r.ativas} ${r.ativas === 1 ? "agente segura" : "agentes seguram"} o Mac acordado.` : "Ligado, parado agora: ninguém está trabalhando.";
  return (
    <div className="mt-2 space-y-1 text-[12px]">
      <p data-testid="repouso-estado" className="font-medium">
        {texto}
      </p>
      {r.erro && (
        <p role="alert" className="text-err">
          Não consegui manter o Mac acordado: {r.erro}
        </p>
      )}
    </div>
  );
}

function VersaoDoDaemon({ api }: { api: Api }) {
  const [s, setS] = useState<Saude | null>(null);
  useEffect(() => {
    let vivo = true;
    void api
      .getSaude()
      .then((x) => vivo && setS(x))
      .catch(() => {});
    return () => {
      vivo = false;
    };
  }, [api]);
  if (!s) return null;
  return (
    <p className="mt-2 text-[12px] text-muted-foreground">
      Versão rodando: {s.versao_rodando || "—"}
      {s.versao_divergente && ` · instalada: ${s.versao_instalada} (reinicie o daemon quando não houver sessão viva)`}
    </p>
  );
}

function Esqueleto() {
  return (
    <div aria-busy="true" data-testid="config-esqueleto" className="space-y-4">
      <span className="sr-only">Carregando os ajustes…</span>
      {[0, 1, 2].map((i) => (
        <div key={i} aria-hidden="true" className="h-24 animate-pulse rounded-2xl bg-muted/60 motion-reduce:animate-none" />
      ))}
    </div>
  );
}

/**
 * Tela de Configurações (plano 217; desenho das Configurações): seções à esquerda, ajustes à direita, busca, modo avançado,
 * escopo por projeto, gravação inline, desfazer, conflito 409 e os estados de carregando e daemon fora do ar.
 * Cada ajuste do catálogo é desenhado pelo `tipo`; os do dispositivo (tema, avisos…) usam a mesma anatomia.
 */
export function ConfiguracoesTela({
  cfg,
  tema,
  onTema,
  tela,
  onTela,
  projetos,
  onSalvarConexao,
}: {
  cfg: DaemonConfig;
  tema: ThemeChoice;
  onTema: (t: ThemeChoice) => void;
  tela: TelaVista;
  onTela: (ligar: boolean) => void;
  /** Pastas dos projetos conhecidas (para o seletor Escopo). */
  projetos: string[];
  onSalvarConexao: (c: DaemonConfig) => void;
}) {
  const [projeto, setProjeto] = useState("");
  const c = useConfiguracoes(cfg, projeto);
  const { catalogo, dados, fase, estados, erros, conflito, desfazer, impacto } = c;
  const [avancado, setAvancado] = useState(lerAvancado);
  const [busca, setBusca] = useState("");
  const [secaoId, setSecaoId] = useState("geral");
  const [aberta, setAberta] = useState(false); // celular: lista de seções → uma seção
  const campoBusca = useRef<HTMLInputElement>(null);
  const disp = useDisponiveisDoDispositivo();
  const buscando = busca.trim() !== "";

  useEffect(() => {
    const tecla = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") {
        e.preventDefault();
        campoBusca.current?.focus();
        campoBusca.current?.select();
      }
    };
    document.addEventListener("keydown", tecla);
    return () => document.removeEventListener("keydown", tecla);
  }, []);

  const mudarAvancado = useCallback((v: boolean) => {
    setAvancado(v);
    try {
      localStorage.setItem(CHAVE_AVANCADO, v ? "1" : "0");
    } catch {
      /* sem localStorage: vale só nesta abertura */
    }
  }, []);

  const foraDoAr = fase === "fora_do_ar";
  const temProjeto = projeto !== "";
  const temAjusteDeProjeto = !!catalogo?.itens.some((i) => i.escopos.includes("projeto"));

  const entradas = useMemo<Entrada[]>(() => {
    const out: Entrada[] = [];
    if (catalogo) {
      const itens = visiveis(catalogo.itens, { avancado: avancado || buscando, temProjeto });
      for (const it of itens) {
        out.push(catalogoEntrada(it, (extra) => <AjusteCatalogo key={it.chave} item={it} atual={dados?.valores[it.chave]} gravacao={estados[it.chave]} erro={erros[it.chave]} somenteLeitura={foraDoAr} onGravar={(k, v) => void c.gravar(k, v)} extra={extra} />, <EstadoRepouso api={c.api} versao={dados?.versao ?? 0} />));
      }
    }
    for (const d of DISPOSITIVO) {
      if ((d.id === "editor" && !disp.editor) || (d.id === "abrir-ao-iniciar" && !disp.abrirAoIniciar)) continue;
      let no: ReactNode = null;
      if (d.id === "tema") no = <AjusteTema key={d.id} tema={tema} onTema={onTema} />;
      else if (d.id === "avisos") no = <AjusteAvisos key={d.id} />;
      else if (d.id === "abrir-previa-sozinha") no = <AjusteAbrirPreviaSozinha key={d.id} />;
      else if (d.id === "editor") no = <AjusteEditor key={d.id} />;
      else if (d.id === "abrir-ao-iniciar") no = <AjusteAbrirAoIniciar key={d.id} />;
      else if (d.id === "tela-acesa") no = <AjusteTelaAcesa key={d.id} vista={tela} onAlternar={onTela} />;
      out.push({ id: `dispositivo:${d.id}`, secao: d.secao, grupo: d.grupo, rotulo: d.rotulo, explicacao: d.explicacao, efeito: d.efeito, avancado: false, no });
    }
    out.push({
      id: "dispositivo:conexao",
      secao: "sistema",
      grupo: "Conexão",
      rotulo: "Conexão com o daemon",
      explicacao: "Endereço e token do daemon que este app usa. O token nunca é mostrado depois de salvo.",
      efeito: "Troca com qual daemon este app conversa.",
      avancado: false,
      no: (
        <AnatomiaAjuste
          key="conexao"
          id="dispositivo:conexao"
          rotulo="Conexão com o daemon"
          explicacao="Endereço e token do daemon que este app usa. O token nunca é mostrado depois de salvo."
          efeito="Troca com qual daemon este app conversa."
          custo="Um token errado deixa o app sem dados até você corrigir."
          rodape="Só neste dispositivo · Vale na hora"
          alterado={false}
          escopoLocal="Só neste dispositivo"
          controle={null}
          extra={
            <div className="mt-3 max-w-md">
              <Settings embutido initial={cfg} onSave={onSalvarConexao} />
              <VersaoDoDaemon api={c.api} />
            </div>
          }
        />
      ),
    });
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [catalogo, dados, estados, erros, avancado, buscando, temProjeto, foraDoAr, disp, tema, tela, cfg, c.api, c.gravar]);

  const secoes = useMemo(() => {
    const todas = montarSecoes(catalogo?.secoes ?? []);
    return todas.filter((s) => (s.soComProjeto ? temProjeto : true) && (s.id === "dados" || entradas.some((e) => e.secao === s.id)));
  }, [catalogo, entradas, temProjeto]);

  const secaoAtual = secoes.find((s) => s.id === secaoId) ?? secoes[0];
  const resultados = useMemo(() => (buscando ? buscar(entradas.filter((e) => e.secao !== "dados"), busca) : []), [buscando, entradas, busca]);

  const itemDoConflito: ConfigItem | undefined = conflito ? catalogo?.itens.find((i) => i.chave === conflito.chave) : undefined;

  const conteudoSecao = (id: string): ReactNode => {
    const dessa = entradas.filter((e) => e.secao === id);
    const gs = porGrupo(dessa);
    return (
      <>
        {id === "dados" && <SecaoDados api={c.api} versao={dados?.versao ?? 0} desabilitado={foraDoAr || fase === "carregando"} onMudou={() => void c.recarregar()} />}
        {gs.map((g) => (
          <GrupoAjustes key={g.grupo} titulo={gs.length > 1 ? g.grupo : undefined}>
            {g.itens.map((e) => e.no)}
          </GrupoAjustes>
        ))}
        {id !== "dados" && dessa.length === 0 && !avancado && (
          <p className="text-muted-foreground">
            Nenhum ajuste básico aqui. <button type="button" className="text-foreground underline underline-offset-2" onClick={() => mudarAvancado(true)}>Mostrar opções avançadas</button>
          </p>
        )}
      </>
    );
  };

  const catalogoIndisponivel = !catalogo;
  const corpo = buscando ? (
    resultados.length === 0 ? (
      <p role="status" className="text-muted-foreground">
        Nenhum ajuste com “{busca.trim()}”. Tente outra palavra
        {!avancado && (
          <>
            {" "}ou{" "}
            <button type="button" className="text-foreground underline underline-offset-2" onClick={() => mudarAvancado(true)}>
              mostrar opções avançadas
            </button>
          </>
        )}
        .
      </p>
    ) : (
      <>
        <p role="status" className="mb-3 text-[12px] text-muted-foreground">
          {resultados.length} {resultados.length === 1 ? "ajuste encontrado" : "ajustes encontrados"}
        </p>
        {secoes
          .filter((s) => resultados.some((r) => r.secao === s.id))
          .map((s) => (
            <GrupoAjustes key={s.id} titulo={s.rotulo}>
              {resultados.filter((r) => r.secao === s.id).map((r) => r.no)}
            </GrupoAjustes>
          ))}
      </>
    )
  ) : fase === "carregando" && catalogoIndisponivel ? (
    <Esqueleto />
  ) : secaoAtual ? (
    <>
      <TituloSecao titulo={secaoAtual.rotulo} explicacao={secaoAtual.explicacao} />
      {conteudoSecao(secaoAtual.id)}
    </>
  ) : null;

  return (
    <div data-testid="configuracoes" className="flex min-h-0 flex-1 flex-col text-[13px]">
      <div data-testid="config-cabecalho" className="mb-4 flex flex-wrap items-center gap-3 rounded-2xl border border-border bg-superficie-2 px-4 py-3">
        <h1 className="mr-2 text-[17px] font-semibold">Configurações</h1>
        <label className="relative">
          <span className="sr-only">Buscar ajuste</span>
          <input
            ref={campoBusca}
            type="search"
            value={busca}
            placeholder="Buscar ajuste…  ⌘F"
            onChange={(e) => setBusca(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && setBusca("")}
            className="h-10 w-[min(22rem,70vw)] rounded-full border border-controle bg-background px-4"
          />
        </label>
        {projetos.length > 0 && temAjusteDeProjeto && (
          <label className="flex items-center gap-2">
            <span className="text-muted-foreground">Escopo</span>
            <select value={projeto} onChange={(e) => setProjeto(e.target.value)} className="h-10 max-w-[16rem] rounded-full border border-controle bg-background px-4">
              <option value="">Todos os projetos</option>
              {projetos.map((p) => (
                <option key={p} value={p}>
                  {nomeDoProjeto(p)}
                </option>
              ))}
            </select>
          </label>
        )}
        <span className="flex items-center gap-2">
          <Interruptor marcado={avancado} aria-label="Mostrar opções avançadas" onClick={() => mudarAvancado(!avancado)} />
          <span aria-hidden="true">Mostrar opções avançadas</span>
        </span>
      </div>

      {foraDoAr && (
        <FaixaConfig role="alert" testid="config-fora-do-ar">
          <span>Não consegui falar com o Podium. Os ajustes deste dispositivo (tema, avisos) continuam funcionando.{catalogo ? " Os da instalação ficam só para leitura e podem estar desatualizados." : ""}</span>
          <Button variant="ghost" onClick={() => void c.recarregar()}>
            Tentar de novo
          </Button>
        </FaixaConfig>
      )}
      {conflito && (
        <FaixaConfig role="alert" testid="config-conflito">
          <span>
            {itemDoConflito ? `“${itemDoConflito.rotulo}” mudou` : "Este ajuste mudou"} em outro dispositivo agora há pouco
            {itemDoConflito && ` (agora: ${formatarValor(itemDoConflito, conflito.atual?.valor ?? itemDoConflito.padrao)}; você tentou: ${formatarValor(itemDoConflito, conflito.meu ?? itemDoConflito.padrao)})`}.
          </span>
          <Button variant="ghost" onClick={c.usarONovo}>
            Usar o novo
          </Button>
          <Button variant="ghost" onClick={() => void c.manterOMeu()}>
            Manter o meu
          </Button>
        </FaixaConfig>
      )}
      {erros[""] && (
        <p role="alert" className="mb-4 text-err">
          {erros[""]}
        </p>
      )}
      {impacto && impacto.avisos.length > 0 && (
        <ul role="status" data-testid="config-impacto" className="mb-4 space-y-1 rounded-xl border border-aviso-borda bg-aviso px-4 py-2.5 text-[12px] text-aviso-texto">
          {impacto.avisos.map((a) => (
            <li key={a}>{a}</li>
          ))}
        </ul>
      )}

      <div className="flex min-h-0 flex-1 gap-6">
        <nav aria-label="Seções de configuração" data-testid="config-secoes" className={cn("w-full flex-none overflow-y-auto rounded-2xl border border-border bg-superficie-1 p-2 md:block md:w-[280px]", aberta ? "hidden" : "block")}>
          <ul className="space-y-1">
            {secoes.map((s) => (
              <li key={s.id}>
                <button
                  type="button"
                  aria-current={!buscando && secaoAtual?.id === s.id ? "page" : undefined}
                  onClick={() => {
                    setBusca("");
                    setSecaoId(s.id);
                    setAberta(true);
                  }}
                  className={cn("relative min-h-[44px] w-full rounded-full px-4 py-2 text-left hover:bg-superficie-3/60 md:min-h-[36px]", !buscando && secaoAtual?.id === s.id ? "bg-superficie-3 font-semibold text-foreground before:absolute before:left-1.5 before:top-1/2 before:h-4 before:w-1 before:-translate-y-1/2 before:rounded-full before:bg-foreground" : "text-muted-foreground hover:text-foreground")}
                >
                  {s.rotulo}
                </button>
              </li>
            ))}
          </ul>
        </nav>
        <div data-testid="config-conteudo" className={cn("min-w-0 flex-1 overflow-y-auto rounded-2xl border border-border bg-superficie-1 p-5 md:block", aberta || buscando ? "block" : "hidden")}>
          <button type="button" onClick={() => setAberta(false)} className="mb-3 min-h-[44px] rounded-full text-foreground underline underline-offset-2 md:hidden">
            ← Seções
          </button>
          <div className="max-w-3xl">{corpo}</div>
        </div>
      </div>

      {desfazer && (
        <div role="status" data-testid="config-desfazer" className="fixed bottom-6 left-1/2 z-40 flex max-w-[calc(100vw-1rem)] -translate-x-1/2 items-center gap-3 rounded-full border border-border bg-card px-4 py-2 shadow-lg">
          <span>Salvo · {desfazer.texto}</span>
          <Button variant="ghost" onClick={() => void c.desfazerUltimo()}>
            Desfazer
          </Button>
        </div>
      )}
    </div>
  );
}

/** Monta a Entrada de um item do catálogo. O repouso automático ganha o "rodando agora" embaixo. */
function catalogoEntrada(it: ConfigItem, desenhar: (extra: ReactNode) => ReactNode, repouso: ReactNode): Entrada {
  const extra = it.chave === "sistema.repouso_automatico" ? repouso : undefined;
  return { id: it.chave, secao: it.secao, grupo: it.grupo, rotulo: it.rotulo, explicacao: it.explicacao, efeito: it.efeito, avancado: it.nivel === "avancado", no: desenhar(extra) };
}
