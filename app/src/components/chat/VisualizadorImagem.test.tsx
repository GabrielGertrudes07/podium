import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";
import { MiniaturaAmpliavel, type ImagemAmpliavel } from "./VisualizadorImagem";
import { Mensagens } from "./Mensagens";

const IMGS: ImagemAmpliavel[] = [
  { src: "data:image/png;base64,AAAA", alt: "Anexo 1" },
  { src: "data:image/png;base64,BBBB", alt: "Anexo 2" },
  { src: "data:image/png;base64,CCCC", alt: "Anexo 3" },
];

function Galeria({ imagens = IMGS }: { imagens?: ImagemAmpliavel[] }) {
  return (
    <div>
      {imagens.map((_, n) => (
        <MiniaturaAmpliavel key={n} imagens={imagens} indice={n} />
      ))}
    </div>
  );
}

const atual = () => screen.getByTestId("visualizador-imagem").getAttribute("src");

// Fechar sem animação: o teste não espera o timer de saída.
beforeEach(() => document.documentElement.setAttribute("data-animacoes", "reduzidas"));
afterEach(() => document.documentElement.removeAttribute("data-animacoes"));

describe("VisualizadorImagem (plano 42)", () => {
  it("clicar na miniatura abre a imagem ampliada num diálogo, com foco no X", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    expect(screen.queryByRole("dialog")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 2" }));
    const d = screen.getByRole("dialog");
    expect(d.getAttribute("aria-modal")).toBe("true");
    expect(d.getAttribute("aria-label")).toBe("Anexo 2 (2 de 3)");
    expect(atual()).toBe(IMGS[1].src);
    expect(screen.getByTestId("visualizador-imagem").className).toContain("object-contain");
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Fechar imagem" }));
  });

  it("Enter na miniatura abre; Esc fecha e devolve o foco à miniatura", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    const mini = screen.getByRole("button", { name: "Ampliar Anexo 1" });
    mini.focus();
    await u.keyboard("{Enter}");
    expect(screen.getByRole("dialog")).toBeTruthy();
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(mini);
  });

  it("clicar fora da imagem fecha; clicar na imagem não fecha", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    fireEvent.mouseDown(screen.getByTestId("visualizador-imagem"));
    expect(screen.getByRole("dialog")).toBeTruthy();
    fireEvent.mouseDown(screen.getByTestId("visualizador-fundo"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("o botão X fecha", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    await u.click(screen.getByRole("button", { name: "Fechar imagem" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("← → navegam entre as imagens da mensagem, dando a volta nas pontas; os botões também", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    await u.keyboard("{ArrowRight}");
    expect(atual()).toBe(IMGS[1].src);
    expect(screen.getByTestId("visualizador-contador").textContent).toBe("2 / 3");
    await u.keyboard("{ArrowRight}{ArrowRight}");
    expect(atual()).toBe(IMGS[0].src); // deu a volta
    await u.keyboard("{ArrowLeft}");
    expect(atual()).toBe(IMGS[2].src);
    await u.click(screen.getByRole("button", { name: "Imagem anterior" }));
    expect(atual()).toBe(IMGS[1].src);
    await u.click(screen.getByRole("button", { name: "Próxima imagem" }));
    expect(atual()).toBe(IMGS[2].src);
  });

  it("com uma imagem só não há setas nem contador, e ← → não fazem nada", async () => {
    const u = userEvent.setup();
    render(<Galeria imagens={[IMGS[0]]} />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    expect(screen.queryByRole("button", { name: "Próxima imagem" })).toBeNull();
    expect(screen.queryByTestId("visualizador-contador")).toBeNull();
    await u.keyboard("{ArrowRight}");
    expect(atual()).toBe(IMGS[0].src);
    expect(screen.getByRole("dialog").getAttribute("aria-label")).toBe("Anexo 1");
  });

  it("imagem que falha ao carregar mostra o estado de erro, e a próxima volta a carregar", async () => {
    const u = userEvent.setup();
    render(<Galeria />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    fireEvent.error(screen.getByTestId("visualizador-imagem"));
    expect(screen.getByTestId("visualizador-erro").textContent).toContain("Não foi possível carregar");
    expect(screen.queryByTestId("visualizador-imagem")).toBeNull();
    expect(screen.getByRole("button", { name: "Fechar imagem" })).toBeTruthy(); // ainda dá para fechar
    await u.keyboard("{ArrowRight}");
    expect(atual()).toBe(IMGS[1].src);
  });

  it("no chat, a imagem que o dono enviou abre ampliada com a data URI completa e navega entre as da mensagem", async () => {
    const u = userEvent.setup();
    const ev = (p: Partial<ChatEvent> & Pick<ChatEvent, "kind">): ChatEvent => ({ seq: 1, ts: "2026-11-30T12:00:00Z", turn: 1, ...p });
    const estado = aplicarVarios(ESTADO_VAZIO, [
      ev({
        kind: "message",
        role: "user",
        blocks: [
          { type: "image", media_type: "image/png", data: "QUFBQQ==" },
          { type: "image", media_type: "image/jpeg", data: "QkJCQg==" },
          { type: "text", text: "olha isso" },
        ],
      }),
    ]);
    render(<Mensagens estado={estado} acoes={{ decidir: () => {}, abrirFila: () => {} }} temMais={false} carregandoMais={false} onCarregarMais={() => {}} />);
    await u.click(screen.getByRole("button", { name: "Ampliar Anexo 1" }));
    expect(atual()).toBe("data:image/png;base64,QUFBQQ==");
    await u.keyboard("{ArrowRight}");
    expect(atual()).toBe("data:image/jpeg;base64,QkJCQg==");
    await u.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
