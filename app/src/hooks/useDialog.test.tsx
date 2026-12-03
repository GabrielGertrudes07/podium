import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useRef, useState } from "react";
import { useDialog } from "./useDialog";

function Caixa({ nome, onClose, filho }: { nome: string; onClose: () => void; filho?: React.ReactNode }) {
  const caixa = useRef<HTMLDivElement>(null);
  useDialog(caixa, onClose);
  return (
    <div ref={caixa} role="dialog" aria-label={nome}>
      <button type="button">{nome}-botão</button>
      {filho}
    </div>
  );
}

describe("useDialog: pilha de diálogos (plano 228, B8)", () => {
  // a paleta abre por cima de um Modal já aberto: dois irmãos, o de cima montado depois
  function App({ fechaBaixo, fechaTopo }: { fechaBaixo: () => void; fechaTopo?: () => void }) {
    const [topo, setTopo] = useState(false);
    return (
      <>
        <Caixa nome="baixo" onClose={fechaBaixo} />
        <button type="button" onClick={() => setTopo(true)}>abrir-topo</button>
        {topo && <Caixa nome="topo" onClose={() => { fechaTopo?.(); setTopo(false); }} />}
      </>
    );
  }

  it("com dois diálogos empilhados, um Esc fecha só o de cima", async () => {
    const u = userEvent.setup();
    const fechaBaixo = vi.fn();
    const fechaTopo = vi.fn();
    render(<App fechaBaixo={fechaBaixo} fechaTopo={fechaTopo} />);
    await u.click(screen.getByText("abrir-topo"));
    await u.keyboard("{Escape}");
    expect(fechaTopo).toHaveBeenCalledTimes(1);
    expect(fechaBaixo).not.toHaveBeenCalled();
  });

  it("fechado o de cima, o Esc seguinte fecha o de baixo", async () => {
    const u = userEvent.setup();
    const fechaBaixo = vi.fn();
    render(<App fechaBaixo={fechaBaixo} />);
    await u.click(screen.getByText("abrir-topo"));
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog", { name: "topo" })).toBeNull();
    expect(fechaBaixo).not.toHaveBeenCalled();
    await u.keyboard("{Escape}");
    expect(fechaBaixo).toHaveBeenCalledTimes(1);
  });
});
