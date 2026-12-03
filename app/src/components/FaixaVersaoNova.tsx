import { useState } from "react";
import { recarregarCliente, salvarRascunhosETemTexto, useVersaoNova } from "@/lib/versao";
import { Button } from "./ui";

/** Plano 77: faixa "Versão nova instalada". Nunca recarrega sozinha; com texto no compositor, pergunta antes. */
export function FaixaVersaoNova({ construcao, className = "mx-4 mt-3" }: { construcao?: string; className?: string }) {
  const nova = useVersaoNova(construcao);
  const [confirmando, setConfirmando] = useState(false);
  if (!nova) return null;
  const atualizar = () => {
    if (salvarRascunhosETemTexto() && !confirmando) {
      setConfirmando(true);
      return;
    }
    void recarregarCliente();
  };
  return (
    <div role="status" data-testid="faixa-versao-nova" className={`${className} flex flex-wrap items-center gap-2 rounded-xl border border-aviso-borda bg-aviso px-4 py-2 text-aviso-texto`}>
      <span className="min-w-0 flex-1">
        {confirmando
          ? "Há texto no compositor. Ele fica salvo e volta depois de atualizar. Atualizar agora?"
          : "Versão nova do Podium instalada."}
      </span>
      <Button onClick={atualizar} className="min-h-[44px]">
        {confirmando ? "Sim, atualizar" : "Atualizar agora"}
      </Button>
      {confirmando && (
        <Button onClick={() => setConfirmando(false)} className="min-h-[44px]">
          Agora não
        </Button>
      )}
    </div>
  );
}
