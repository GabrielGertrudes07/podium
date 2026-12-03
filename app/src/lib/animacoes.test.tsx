import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useListaAnimada } from "@/hooks/useListaAnimada";
import { useSaida } from "@/hooks/useSaida";
import { NumeroSuave } from "@/components/NumeroSuave";
import { Button } from "@/components/ui";
import { Modal } from "@/components/Modal";
import { StatusDot } from "@/components/StatusDot";
import { DesfazerAviso } from "@/components/DesfazerAviso";
import { CabecalhoSessao } from "@/components/CabecalhoSessao";
import { sess } from "@/test/fixtures";

const ligar = () => document.documentElement.setAttribute("data-animacoes", "ligadas");
const reduzir = () => document.documentElement.setAttribute("data-animacoes", "reduzidas");
const avanca = (ms: number) => act(() => void vi.advanceTimersByTime(ms));

function Lista({ ids }: { ids: string[] }) {
  const itens = useListaAnimada(ids, (i) => i);
  return (
    <ul>
      {itens.map(({ item, estado }) => (
        <li key={item} data-testid={item} data-estado={estado}>
          {item}
        </li>
      ))}
    </ul>
  );
}

describe("useListaAnimada: entrada e saída (itens A e E)", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("itens da primeira carga não animam; item novo entra com 'entra'", () => {
    ligar();
    const { rerender } = render(<Lista ids={["a", "b"]} />);
    expect(screen.getByTestId("a")).toHaveAttribute("data-estado", "normal");
    rerender(<Lista ids={["a", "b", "c"]} />);
    expect(screen.getByTestId("c")).toHaveAttribute("data-estado", "entra");
    expect(screen.getByTestId("a")).toHaveAttribute("data-estado", "normal");
  });

  it("quem sai fica no DOM como 'sai' e só some depois da transição", () => {
    ligar();
    const { rerender } = render(<Lista ids={["a", "b", "c"]} />);
    rerender(<Lista ids={["a", "c"]} />);
    expect(screen.getByTestId("b")).toHaveAttribute("data-estado", "sai");
    expect(screen.getAllByRole("listitem").map((l) => l.textContent)).toEqual(["a", "b", "c"]); // mantém a posição
    avanca(139);
    expect(screen.queryByTestId("b")).toBeInTheDocument();
    avanca(400);
    expect(screen.queryByTestId("b")).not.toBeInTheDocument(); // timeout de segurança: sem item fantasma
  });

  it("movimento reduzido remove na hora, sem 'sai' nem 'entra'", () => {
    reduzir();
    const { rerender } = render(<Lista ids={["a", "b"]} />);
    rerender(<Lista ids={["a", "b", "c"]} />);
    expect(screen.getByTestId("c")).toHaveAttribute("data-estado", "normal");
    rerender(<Lista ids={["a", "c"]} />);
    expect(screen.queryByTestId("b")).not.toBeInTheDocument();
  });

  it("item que volta durante a saída não duplica nem some depois", () => {
    ligar();
    const { rerender } = render(<Lista ids={["a", "b"]} />);
    rerender(<Lista ids={["a"]} />);
    rerender(<Lista ids={["a", "b"]} />);
    expect(screen.getAllByTestId("b")).toHaveLength(1);
    avanca(1000);
    expect(screen.getAllByTestId("b")).toHaveLength(1);
    expect(screen.getByTestId("b")).toHaveAttribute("data-estado", "normal");
  });

  it("desmontar no meio da saída não deixa timer pendente", () => {
    ligar();
    const { rerender, unmount } = render(<Lista ids={["a", "b"]} />);
    rerender(<Lista ids={["a"]} />);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});

describe("useSaida (fechar de trás para frente)", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  function Caixa({ onClose }: { onClose: () => void }) {
    const { saindo, fechar } = useSaida(onClose);
    return (
      <button data-saindo={saindo || undefined} onClick={fechar}>
        fechar
      </button>
    );
  }

  it("com animação, marca 'saindo' e só chama onClose ao fim da saída (uma vez)", () => {
    ligar();
    const onClose = vi.fn();
    render(<Caixa onClose={onClose} />);
    fireEvent.click(screen.getByRole("button"));
    fireEvent.click(screen.getByRole("button"));
    expect(screen.getByRole("button")).toHaveAttribute("data-saindo", "true");
    expect(onClose).not.toHaveBeenCalled();
    avanca(140);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("reduzido: onClose na hora", () => {
    reduzir();
    const onClose = vi.fn();
    render(<Caixa onClose={onClose} />);
    fireEvent.click(screen.getByRole("button"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});

describe("Modal e aviso: abrir e fechar (itens C e D)", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("Modal abre com a animação de entrada e Esc fecha de trás para frente", () => {
    ligar();
    const onClose = vi.fn();
    render(
      <Modal titulo="Teste" onClose={onClose}>
        corpo
      </Modal>,
    );
    const caixa = screen.getByRole("dialog");
    expect(caixa.className).toContain("anim-pop");
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.getByRole("dialog").className).toContain("anim-pop-sai");
    expect(onClose).not.toHaveBeenCalled();
    avanca(140);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("clique no fundo também fecha animado; reduzido fecha na hora", () => {
    ligar();
    const onClose = vi.fn();
    const { unmount } = render(
      <Modal titulo="Teste" onClose={onClose}>
        corpo
      </Modal>,
    );
    fireEvent.mouseDown(screen.getByTestId("modal-fundo"));
    expect(onClose).not.toHaveBeenCalled();
    avanca(140);
    expect(onClose).toHaveBeenCalledTimes(1);
    unmount();
    reduzir();
    const onClose2 = vi.fn();
    render(
      <Modal titulo="Teste" onClose={onClose2}>
        corpo
      </Modal>,
    );
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose2).toHaveBeenCalledTimes(1);
  });

  it("Modal 'bloqueado' (enviando) continua sem fechar por Esc, animado ou não", () => {
    ligar();
    const onClose = vi.fn();
    render(
      <Modal titulo="Teste" bloqueado onClose={onClose}>
        corpo
      </Modal>,
    );
    fireEvent.keyDown(window, { key: "Escape" });
    avanca(1000);
    expect(onClose).not.toHaveBeenCalled();
  });

  it("aviso Desfazer: barra de 8 s por transform, e a expiração desliza para fora antes de chamar onExpirar", () => {
    ligar();
    const onExpirar = vi.fn();
    render(<DesfazerAviso texto="Encerrada." onDesfazer={() => {}} onExpirar={onExpirar} />);
    const barra = screen.getByTestId("aviso-barra");
    expect(barra.style.animationDuration).toBe("8000ms");
    avanca(8000);
    expect(screen.getByTestId("aviso-desfazer").className).toContain("anim-aviso-sai");
    expect(onExpirar).not.toHaveBeenCalled();
    avanca(140);
    expect(onExpirar).toHaveBeenCalledTimes(1);
  });

  it("Desfazer responde na hora, sem esperar a animação", () => {
    ligar();
    const onDesfazer = vi.fn();
    render(<DesfazerAviso texto="Encerrada." onDesfazer={onDesfazer} onExpirar={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Desfazer" }));
    expect(onDesfazer).toHaveBeenCalledTimes(1);
  });
});

describe("StatusDot (item B)", () => {
  it("troca de cor com transição; só 'ativa' pulsa", () => {
    const { container, rerender } = render(<StatusDot status="ativa" />);
    const ponto = () => container.querySelector("i")!;
    expect(ponto().className).toContain("transition-colors");
    expect(ponto().className).toContain("pulse");
    rerender(<StatusDot status="parada" />);
    expect(ponto().className).not.toContain("pulse");
    expect(ponto().className).not.toContain("anim-destaque");
  });

  it("'precisa_voce' tem um destaque curto (uma vez), sem pulso em loop", () => {
    const { container } = render(<StatusDot status="precisa_voce" />);
    const c = container.querySelector("i")!.className;
    expect(c).toContain("anim-destaque");
    expect(c).not.toContain("pulse");
  });
});

describe("NumeroSuave: contador agrupado (item D)", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());
  const fmt = (n: number) => `US$ ${n.toFixed(2)}`;

  it("muitas mudanças em 1 s viram no máximo 2 atualizações visíveis, e o valor final chega", () => {
    ligar();
    const { rerender } = render(<NumeroSuave valor={1} formato={fmt} />);
    const el = screen.getByText("US$ 1.00");
    const vistos = new Set<string>();
    const obs = new MutationObserver(() => vistos.add(el.textContent ?? ""));
    obs.observe(el, { childList: true, characterData: true, subtree: true });
    for (let i = 2; i <= 12; i++) {
      rerender(<NumeroSuave valor={i} formato={fmt} />);
      avanca(80);
    }
    avanca(1500);
    obs.takeRecords().forEach(() => {});
    expect(el.textContent).toBe("US$ 12.00");
    // texto exibido ao longo dos ~900 ms de rajada + espera: ≤ 2 trocas (a imediata e a do fim do intervalo)
    expect(new Set([...vistos].filter((t) => t !== "US$ 12.00")).size).toBeLessThanOrEqual(1);
  });

  it("reduzido mostra o valor na hora, sem agrupar", () => {
    reduzir();
    const { rerender } = render(<NumeroSuave valor={1} formato={fmt} />);
    rerender(<NumeroSuave valor={2} formato={fmt} />);
    expect(screen.getByText("US$ 2.00")).toBeInTheDocument();
  });

  it("valor igual não agenda nada", () => {
    ligar();
    const { rerender } = render(<NumeroSuave valor={3} formato={fmt} />);
    rerender(<NumeroSuave valor={3} formato={fmt} />);
    expect(vi.getTimerCount()).toBe(0);
  });
});

describe("Button carregando (item D)", () => {
  it("mostra o spinner, fica ocupado, desabilitado e não dispara o clique", async () => {
    const onClick = vi.fn();
    render(
      <Button carregando onClick={onClick}>
        Salvar
      </Button>,
    );
    const b = screen.getByRole("button", { name: /Salvar/ });
    expect(b).toHaveAttribute("aria-busy", "true");
    expect(b).toBeDisabled();
    expect(b.querySelector(".anim-spin")).not.toBeNull();
    await userEvent.click(b);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("sem carregando não há spinner", () => {
    render(<Button>Salvar</Button>);
    expect(screen.getByRole("button").querySelector(".anim-spin")).toBeNull();
  });
});

describe("abas com indicador deslizante (item C)", () => {
  it("o indicador anda por transform e a aba selecionada continua sendo anunciada", () => {
    const s = sess({ title: "X" });
    const props = { session: s, abas: ["terminal", "custo"] as const, editando: false, onEditar() {}, onSalvar() {}, onCancelar() {}, acoes: null };
    const { rerender } = render(<CabecalhoSessao {...props} abaAtual="terminal" onAba={() => {}} />);
    const ind = screen.getByTestId("aba-indicador");
    expect(ind.className).toContain("transition-transform");
    expect(ind.getAttribute("aria-hidden")).toBe("true");
    expect(screen.getByRole("tab", { name: "Terminal" })).toHaveAttribute("aria-selected", "true");
    rerender(<CabecalhoSessao {...props} abaAtual="custo" onAba={() => {}} />);
    expect(screen.getByRole("tab", { name: "Custo" })).toHaveAttribute("aria-selected", "true");
    expect(ind.style.transform).toMatch(/translateX\(/);
  });
});

describe("plano 245: nada de animação infinita em item parado", () => {
  it("a classe .pulse do StatusDot 'ativa' tem número finito de ciclos no CSS", async () => {
    const { readFileSync } = await import("node:fs");
    const css = readFileSync("src/styles/index.css", "utf8");
    const bloco = /\n\.pulse \{([^}]*)\}/.exec(css)?.[1] ?? "";
    expect(bloco).toContain("animation:");
    expect(bloco).not.toMatch(/infinite/);
  });

  it("StatusDot ativa e CartaoAgente rodando não usam animate-pulse nem classe infinita", async () => {
    const { readFileSync } = await import("node:fs");
    const cartao = readFileSync("src/components/agentes/CartaoAgente.tsx", "utf8");
    expect(cartao).not.toMatch(/animate-pulse|animate-spin/);
    render(<StatusDot status="ativa" />);
    const ponto = document.querySelector("i[aria-hidden]")!;
    expect(ponto.className).not.toMatch(/animate-(pulse|spin|ping|bounce)|anim-skeleton|anim-spin/);
  });
});
