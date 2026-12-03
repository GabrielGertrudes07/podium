import { useEffect, useState, type ReactNode } from "react";
import { EDITORES, lerEditor, rotuloDoEditor, salvarEditor, type EditorId } from "@/lib/acoesSessao";
import { gravarAvisos, lerAvisos, type ModoAvisos } from "@/lib/avisos";
import type { ThemeChoice } from "@/lib/theme";
import type { TelaVista } from "@/hooks/useTelaAcesa";
import { useArtifacts } from "../artifacts/ArtifactsProvider";
import { GrupoOpcoes, Interruptor } from "../SecaoPreferencia";
import { AnatomiaAjuste } from "./AnatomiaAjuste";

/**
 * Ajustes que moram neste dispositivo (localStorage, ponte do Electron) ou em rotas próprias do daemon (Tela acesa),
 * não no catálogo `ajuste`. Têm a mesma anatomia dos demais; os textos ficam aqui (desenho das Configurações).
 * `DISPOSITIVO` também alimenta a busca e o teste de inventário (nenhuma opção do painel antigo se perde).
 */
export interface ItemDispositivo {
  id: string;
  secao: string;
  grupo: string;
  rotulo: string;
  explicacao: string;
  efeito: string;
  custo: string;
  padrao: string;
  vale: string;
  escopoLocal: string;
}

export const DISPOSITIVO: ItemDispositivo[] = [
  {
    id: "tema",
    secao: "aparencia",
    grupo: "Cores",
    rotulo: "Tema",
    explicacao: "Cores claras ou escuras para o app e o terminal.",
    efeito: "Troca as cores na hora, só neste dispositivo.",
    custo: "Nenhum.",
    padrao: "Do sistema",
    vale: "Vale na hora",
    escopoLocal: "Só neste dispositivo",
  },
  {
    id: "avisos",
    secao: "notificacoes",
    grupo: "Avisos no computador",
    rotulo: "Avisos do Mac",
    explicacao: "Uma notificação do Mac quando uma sessão pede sua resposta, pede aprovação ou termina o turno.",
    efeito: "“Com som” avisa e toca; “Sem som” só mostra; “Desligados” não avisa.",
    custo: "Desligados: você só sabe que uma sessão parou olhando o Podium.",
    padrao: "Com som",
    vale: "Vale na hora",
    escopoLocal: "Só neste dispositivo",
  },
  {
    id: "abrir-previa-sozinha",
    secao: "geral",
    grupo: "Prévia e editor",
    rotulo: "Abrir a prévia sozinha",
    explicacao: "O painel de prévia abre sozinho na primeira prévia grande de cada sessão.",
    efeito: "Desligado: a prévia só abre quando você clica em abrir.",
    custo: "Nenhum.",
    padrao: "Ligada",
    vale: "Vale na hora",
    escopoLocal: "Só neste dispositivo",
  },
  {
    id: "editor",
    secao: "geral",
    grupo: "Prévia e editor",
    rotulo: "Editor padrão",
    explicacao: "Qual editor o botão “Abrir no editor” usa para abrir a pasta da sessão.",
    efeito: "Troca o programa usado. Só aparece no app do Mac, com ao menos um editor encontrado.",
    custo: "Nenhum.",
    padrao: "O primeiro encontrado (VS Code, Cursor, Zed, Sublime)",
    vale: "Vale na hora",
    escopoLocal: "Só neste computador",
  },
  {
    id: "abrir-ao-iniciar",
    secao: "sistema",
    grupo: "Abertura",
    rotulo: "Abrir ao iniciar o Mac",
    explicacao: "O Podium abre sozinho quando você entra no Mac, com o ícone na barra de menus mostrando o que precisa de você.",
    efeito: "Ligado: o app já está aberto quando você senta. Só existe no app do Mac.",
    custo: "Usa um pouco de memória o dia todo.",
    padrao: "Desligada",
    vale: "Vale na hora",
    escopoLocal: "Só neste computador",
  },
  {
    id: "tela-acesa",
    secao: "sistema",
    grupo: "Repouso do Mac",
    rotulo: "Tela acesa",
    explicacao: "Mantém a tela do Mac acesa e impede o repouso até você desligar a chave.",
    efeito: "Liga um caffeinate próprio, à parte do repouso automático. Não impede o Mac de dormir se você fechar a tampa.",
    custo: "Mais bateria no notebook. Desligue quando voltar ao computador.",
    padrao: "Desligada",
    vale: "Vale na hora",
    escopoLocal: "Daemon",
  },
];

export function itemDispositivo(id: string): ItemDispositivo {
  return DISPOSITIVO.find((d) => d.id === id)!;
}

function Moldura({ id, controle, alterado, estado, erro, extra }: { id: string; controle: ReactNode; alterado: boolean; estado?: string; erro?: string; extra?: ReactNode }) {
  const d = itemDispositivo(id);
  return (
    <AnatomiaAjuste
      id={`dispositivo:${id}`}
      rotulo={d.rotulo}
      explicacao={d.explicacao}
      efeito={d.efeito}
      custo={d.custo}
      rodape={`Padrão: ${d.padrao} · ${d.vale}${estado ? ` · Agora: ${estado}` : ""}`}
      alterado={alterado}
      erro={erro}
      escopoLocal={d.escopoLocal}
      controle={controle}
      extra={extra}
    />
  );
}

const TEMAS: { id: ThemeChoice; rotulo: string }[] = [
  { id: "sistema", rotulo: "Do sistema" },
  { id: "escuro", rotulo: "Escuro" },
  { id: "claro", rotulo: "Claro" },
];

export function AjusteTema({ tema, onTema }: { tema: ThemeChoice; onTema: (t: ThemeChoice) => void }) {
  return (
    <Moldura
      id="tema"
      alterado={tema !== "sistema"}
      estado={TEMAS.find((t) => t.id === tema)?.rotulo}
      controle={
        <div className="w-[min(18rem,44vw)]">
          <GrupoOpcoes rotulo="Tema" opcoes={TEMAS} valor={tema} onEscolher={onTema} />
        </div>
      }
    />
  );
}

const AVISOS: { id: ModoAvisos; rotulo: string }[] = [
  { id: "com-som", rotulo: "Com som" },
  { id: "sem-som", rotulo: "Sem som" },
  { id: "desligados", rotulo: "Desligados" },
];

export function AjusteAvisos() {
  const [modo, setModo] = useState<ModoAvisos>(lerAvisos);
  return (
    <Moldura
      id="avisos"
      alterado={modo !== "com-som"}
      estado={AVISOS.find((a) => a.id === modo)?.rotulo}
      controle={
        <div className="w-[min(20rem,46vw)]">
          <GrupoOpcoes
            rotulo="Avisos do Mac"
            opcoes={AVISOS}
            valor={modo}
            onEscolher={(m) => {
              gravarAvisos(m);
              setModo(m);
            }}
          />
        </div>
      }
    />
  );
}

export function AjusteAbrirPreviaSozinha() {
  const arts = useArtifacts();
  const marcado = arts.abrirSozinho;
  return <Moldura id="abrir-previa-sozinha" alterado={!marcado} estado={marcado ? "Ligada" : "Desligada"} controle={<Interruptor marcado={marcado} aria-label="Abrir a prévia sozinha" onClick={() => arts.definirAbrirSozinho(!marcado)} />} />;
}

export function AjusteEditor() {
  const ponte = window.podium;
  const [instalados, setInstalados] = useState<EditorId[]>([]);
  const [atual, setAtual] = useState<EditorId>(lerEditor);
  useEffect(() => {
    let vivo = true;
    ponte?.editoresInstalados?.().then((ids) => vivo && setInstalados(EDITORES.map((e) => e.id).filter((id) => ids.includes(id)))).catch(() => {});
    return () => {
      vivo = false;
    };
  }, [ponte]);
  if (!ponte?.abrirNoEditor || instalados.length === 0) return null;
  const valor = instalados.includes(atual) ? atual : instalados[0];
  return (
    <Moldura
      id="editor"
      alterado={valor !== instalados[0]}
      estado={rotuloDoEditor(valor)}
      controle={
        <div className="w-[min(22rem,48vw)]">
          <GrupoOpcoes
            rotulo="Editor padrão"
            opcoes={instalados.map((id) => ({ id, rotulo: rotuloDoEditor(id) }))}
            valor={valor}
            onEscolher={(id) => {
              salvarEditor(id);
              setAtual(id);
            }}
          />
        </div>
      }
    />
  );
}

export function AjusteAbrirAoIniciar() {
  const ponte = typeof window === "undefined" ? undefined : window.podium?.abrirAoIniciar;
  const [ligado, setLigado] = useState(false);
  const [suportado, setSuportado] = useState(false);
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  useEffect(() => {
    let vivo = true;
    void ponte?.()
      .then((r) => {
        if (!vivo) return;
        setSuportado(r.suportado);
        setLigado(r.ligado);
      })
      .catch(() => {});
    return () => {
      vivo = false;
    };
  }, [ponte]);
  if (!ponte || !suportado) return null;
  const alternar = async () => {
    setOcupado(true);
    setErro("");
    try {
      const r = await ponte(!ligado);
      setLigado(r.ligado);
      if (!r.ok) setErro("Não consegui mudar esta opção no sistema.");
    } catch {
      setErro("Não consegui mudar esta opção no sistema.");
    } finally {
      setOcupado(false);
    }
  };
  return <Moldura id="abrir-ao-iniciar" alterado={ligado} estado={ligado ? "Ligada" : "Desligada"} erro={erro || undefined} controle={<Interruptor marcado={ligado} aria-label="Abrir ao iniciar o Mac" disabled={ocupado} onClick={() => void alternar()} />} />;
}

/** "Tela acesa" (plano 32): chave própria do daemon. Mostra se está rodando agora e o erro quando houver. */
export function AjusteTelaAcesa({ vista, onAlternar }: { vista: TelaVista; onAlternar: (ligar: boolean) => void }) {
  const { fase, erro, ligado } = vista;
  const ocupado = fase === "ligando" || fase === "desligando";
  const estado = fase === "ligando" ? "ligando…" : fase === "desligando" ? "desligando…" : fase === "erro" ? "com erro" : fase === "indisponivel" ? "indisponível" : fase === "ligada" ? "rodando" : fase === "carregando" ? "carregando…" : "parada";
  return (
    <Moldura
      id="tela-acesa"
      alterado={ligado}
      estado={estado}
      erro={fase === "erro" ? erro : fase === "indisponivel" ? "Esta versão do daemon ainda não tem esta chave: reinicie o podiumd quando não houver sessão viva." : undefined}
      controle={<Interruptor marcado={ligado} aria-label="Tela acesa" aria-busy={ocupado || undefined} disabled={ocupado || fase === "carregando" || fase === "indisponivel"} erro={fase === "erro"} onClick={() => onAlternar(!ligado)} />}
    />
  );
}

/** Quais ajustes opcionais deste computador existem de verdade (editor instalado, ponte do Mac). A tela só mostra título de grupo com conteúdo. */
export function useDisponiveisDoDispositivo(): { editor: boolean; abrirAoIniciar: boolean } {
  const [d, setD] = useState({ editor: false, abrirAoIniciar: false });
  useEffect(() => {
    let vivo = true;
    const ponte = typeof window === "undefined" ? undefined : window.podium;
    void ponte?.editoresInstalados?.().then((ids) => vivo && setD((x) => ({ ...x, editor: !!ponte.abrirNoEditor && ids.length > 0 }))).catch(() => {});
    void ponte?.abrirAoIniciar?.().then((r) => vivo && setD((x) => ({ ...x, abrirAoIniciar: r.suportado }))).catch(() => {});
    return () => {
      vivo = false;
    };
  }, []);
  return d;
}
