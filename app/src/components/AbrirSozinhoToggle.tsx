import { useArtifacts } from "./artifacts/ArtifactsProvider";
import { Interruptor, SecaoPreferencia } from "./SecaoPreferencia";

/** Plano 171: "Abrir o painel sozinho" saiu do rodapé do painel de prévia e vive em Preferências (mesma chave salva no navegador). */
export function AbrirSozinhoToggle() {
  const arts = useArtifacts();
  const marcado = arts.abrirSozinho;
  return (
    <SecaoPreferencia
      id="abrir-previa-sozinha"
      titulo="Abrir a prévia sozinha"
      explicacao="O painel de prévia abre sozinho na primeira prévia grande de cada sessão."
      estado={marcado ? "Ligada" : "Desligada"}
      acao={<Interruptor marcado={marcado} aria-label={`Abrir a prévia sozinha: ${marcado ? "ligada" : "desligada"}`} onClick={() => arts.definirAbrirSozinho(!marcado)} />}
    />
  );
}
