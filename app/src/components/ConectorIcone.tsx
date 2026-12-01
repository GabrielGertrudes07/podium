// Plano 43: ícone de um conector (menu "+" › Conectores). A inicial do serviço aparece na hora; a imagem do daemon a substitui quando
// chega. Sem ícone, erro ou imagem que não decodifica: fica a inicial. A imagem é sempre <img> (SVG nunca inline: não roda script).
import { useEffect, useState } from "react";
import { corDoConector, iconeEmCache, inicialDoConector } from "@/lib/conectorIcone";

interface Props {
  id: string;
  nome: string;
  /** Busca o ícone no daemon: data URL, ou null quando não há. Ausente = só a inicial. */
  carregar?: (id: string) => Promise<string | null>;
}

export function ConectorIcone({ id, nome, carregar }: Props) {
  const [src, setSrc] = useState<string | null>(null);
  const [quebrou, setQuebrou] = useState(false);

  useEffect(() => {
    setSrc(null);
    setQuebrou(false);
    if (!carregar) return;
    let vivo = true;
    iconeEmCache(id, () => carregar(id)).then(
      (url) => vivo && setSrc(url),
      () => {}, // sem ícone agora: a inicial já está na tela
    );
    return () => {
      vivo = false;
    };
  }, [id, carregar]);

  if (src && !quebrou) {
    return (
      <img
        src={src}
        alt={nome}
        width={24}
        height={24}
        draggable={false}
        data-testid={`conector-icone-${id}`}
        onError={() => setQuebrou(true)}
        className="h-6 w-6 flex-none rounded-[8px] bg-background object-contain"
      />
    );
  }
  return (
    <span
      aria-hidden="true"
      data-testid={`conector-inicial-${id}`}
      style={{ backgroundColor: corDoConector(nome) }}
      className="grid h-6 w-6 flex-none place-items-center rounded-[8px] text-[12px] font-semibold text-white"
    >
      {inicialDoConector(nome)}
    </span>
  );
}
