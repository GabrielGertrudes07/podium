import { useEffect, useState } from "react";
import { EDITORES, lerEditor, rotuloDoEditor, salvarEditor, type EditorId } from "@/lib/acoesSessao";
import { GrupoOpcoes, SecaoPreferencia } from "./SecaoPreferencia";

/** Plano 194: editor padrão do "Abrir no editor". Só na casca Electron e só com editor detectado; fica guardado neste computador. */
export function EditorPadraoPref() {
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
    <SecaoPreferencia id="editor" titulo="Editor padrão" explicacao="Qual editor o botão “Abrir no editor” usa para abrir a pasta da sessão." estado={rotuloDoEditor(valor)}>
      <GrupoOpcoes
        rotulo="Editor padrão"
        opcoes={instalados.map((id) => ({ id, rotulo: rotuloDoEditor(id) }))}
        valor={valor}
        onEscolher={(id) => {
          salvarEditor(id);
          setAtual(id);
        }}
      />
    </SecaoPreferencia>
  );
}
