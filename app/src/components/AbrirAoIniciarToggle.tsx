import { useEffect, useState } from "react";
import { Interruptor, SecaoPreferencia } from "./SecaoPreferencia";

/**
 * Plano 241: "Abrir ao iniciar o Mac" (setLoginItemSettings no processo principal). Padrão desligado: o app não muda de
 * comportamento sem o dono pedir. Só aparece na casca Electron em macOS/Windows; no navegador não existe.
 */
export function AbrirAoIniciarToggle() {
  const ponte = typeof window === "undefined" ? undefined : window.podium?.abrirAoIniciar;
  const [ligado, setLigado] = useState(false);
  const [suportado, setSuportado] = useState(false);
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");

  useEffect(() => {
    let vivo = true;
    void ponte?.().then((r) => {
      if (!vivo) return;
      setSuportado(r.suportado);
      setLigado(r.ligado);
    }).catch(() => {});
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
  return (
    <SecaoPreferencia
      id="abrir-ao-iniciar"
      titulo="Abrir ao iniciar o Mac"
      explicacao="O Podium abre sozinho quando você entra no Mac, com o ícone na barra de menus mostrando o que precisa de você."
      estado={ligado ? "Ligada" : "Desligada"}
      detalhe={erro || undefined}
      acao={<Interruptor marcado={ligado} aria-label={`Abrir ao iniciar o Mac: ${ligado ? "ligada" : "desligada"}`} disabled={ocupado} onClick={() => void alternar()} />}
    />
  );
}
