// Plano 26: menu "+" do compositor (Upload, Skills ›, Conectores ›), no desktop e na folha do celular.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createRef, type ComponentProps } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ConectorSessao, SkillItem } from "@contrato/types";
import { Compositor, type CompositorHandle } from "./Compositor";
import type { MenuMaisDados } from "./MenuMais";

const sessao = { id: "s1", agent: "claude" as const, model: "claude-opus-5-5", effort: "high" as const, folder: "/p/proj" };
const skillsPadrao: SkillItem[] = [
  { nome: "testar", descricao: "Escreve teste que pega defeito.", origem: "usuario" },
  { nome: "entregar", descricao: "Fecha o trabalho antes de dizer pronto.", origem: "projeto" },
];
const con = (c: Partial<ConectorSessao> & { id: string }): ConectorSessao => ({ nome: c.id, origem: "claude.ai", ligado: false, estado: "ok", ...c });

function dadosFalsos(p: Partial<MenuMaisDados> = {}): MenuMaisDados {
  return {
    carregarSkills: vi.fn(async () => skillsPadrao),
    carregarConectores: vi.fn(async () => [con({ id: "Gmail" }), con({ id: "Drive", ligado: true })]),
    ligarConector: vi.fn(async () => ({ aplica_em: "agora" as const })),
    autenticarConector: vi.fn(async () => ({ instrucao: "Conclua o login no navegador." })),
    abrirLogin: vi.fn(async () => true),
    ...p,
  };
}

function montar(p: Partial<ComponentProps<typeof Compositor>> = {}, dados: MenuMaisDados | null = dadosFalsos()) {
  const props = {
    session: sessao,
    rodando: false,
    parando: false,
    fila: [],
    onEnviar: vi.fn(async () => true),
    onParar: vi.fn(),
    copiar: vi.fn(async (f: File) => ({ name: f.name, path: `/anexos/${f.name}`, bytes: f.size, type: f.type })),
    menuMais: dados ?? undefined,
    ...p,
  } as ComponentProps<typeof Compositor>;
  const ref = createRef<CompositorHandle>();
  render(<Compositor ref={ref} {...props} />);
  return { props, dados, caixa: () => screen.getByRole("textbox", { name: "Mensagem para a sessão" }) as HTMLTextAreaElement };
}
const abrirMenu = async (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByTestId("botao-anexar"));

describe("menu + do compositor (plano 26)", () => {
  beforeEach(() => localStorage.clear());

  describe("itens e upload", () => {
    it("mostra Upload (⌘U), Skills e Conectores; sem 'Colar print'; a ajuda traz o limite", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      const menu = screen.getByTestId("menu-anexo");
      expect(within(menu).getByRole("menuitem", { name: /Fazer upload ou adicionar arquivo…/ }).textContent).toContain("⌘U");
      expect(within(menu).getByTestId("menu-skills")).toBeInTheDocument();
      expect(within(menu).getByTestId("menu-conectores")).toBeInTheDocument();
      expect(menu.textContent).not.toContain("Colar print");
      expect(menu.textContent).toContain("Arraste para cá ou cole com ⌘V. Até 20 MB por arquivo.");
    });

    it("sem dados de skills/conectores o menu só tem o upload", async () => {
      const u = userEvent.setup();
      montar({}, null);
      await abrirMenu(u);
      expect(screen.getByTestId("menu-upload")).toBeInTheDocument();
      expect(screen.queryByTestId("menu-skills")).toBeNull();
      expect(screen.queryByTestId("menu-conectores")).toBeNull();
    });

    it("clicar em Upload fecha o menu e abre o seletor, que aceita qualquer tipo", async () => {
      const u = userEvent.setup();
      montar();
      const entrada = screen.getByTestId("entrada-arquivo") as HTMLInputElement;
      expect(entrada).not.toHaveAttribute("accept");
      const clique = vi.spyOn(entrada, "click");
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-upload"));
      expect(clique).toHaveBeenCalledTimes(1);
      expect(screen.queryByTestId("menu-anexo")).toBeNull();
    });

    it("⌘U no campo abre o seletor; Ctrl+U e sessão encerrada não", () => {
      const { caixa } = montar();
      const clique = vi.spyOn(screen.getByTestId("entrada-arquivo"), "click");
      fireEvent.keyDown(caixa(), { key: "u", metaKey: true });
      expect(clique).toHaveBeenCalledTimes(1);
      fireEvent.keyDown(caixa(), { key: "u", ctrlKey: true });
      expect(clique).toHaveBeenCalledTimes(1);
    });

    it("⌘U não faz nada com a sessão desabilitada", () => {
      montar({ desabilitado: "Sessão encerrada" });
      const clique = vi.spyOn(screen.getByTestId("entrada-arquivo"), "click");
      fireEvent.keyDown(screen.getByTestId("compositor"), { key: "u", metaKey: true });
      expect(clique).not.toHaveBeenCalled();
    });

    it("subir .zip e .csv pelo seletor vira chip com nome e tamanho (nada de aviso de tipo)", async () => {
      const u = userEvent.setup();
      const { props } = montar({ session: { ...sessao, id: "s-upload" } }); // id próprio: os anexos pendentes ficam na memória por sessão
      const entrada = screen.getByTestId("entrada-arquivo") as HTMLInputElement;
      await u.upload(entrada, [new File([new Uint8Array(1536)], "backup.zip", { type: "application/zip" }), new File(["a,b"], "dados.csv", { type: "text/csv" })]);
      await waitFor(() => expect(screen.getAllByTestId("anexo-chip")).toHaveLength(2));
      expect(props.copiar).toHaveBeenCalledTimes(2);
      const zip = screen.getAllByTestId("anexo-chip")[0]!;
      expect(zip.textContent).toContain("backup.zip");
      expect(zip.textContent).toContain("1,5 KB");
      expect(screen.queryByRole("alert")).toBeNull();
      await u.click(screen.getByRole("button", { name: "Tirar o anexo backup.zip" }));
      expect(screen.getAllByTestId("anexo-chip")).toHaveLength(1);
    });
  });

  describe("Skills", () => {
    it("o submenu lista as skills (descrição no hover) e clicar insere /nome no compositor e fecha o menu", async () => {
      const u = userEvent.setup();
      const { caixa } = montar();
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      const item = await screen.findByRole("menuitem", { name: /testar/ });
      expect(item).toHaveAttribute("title", "Escreve teste que pega defeito.");
      await u.click(item);
      expect(caixa().value).toBe("/testar ");
      expect(screen.queryByTestId("menu-anexo")).toBeNull();
    });

    it("com texto já digitado, a skill entra no fim, separada por espaço", async () => {
      const u = userEvent.setup();
      const { caixa } = montar();
      await u.type(caixa(), "rode");
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      await u.click(await screen.findByRole("menuitem", { name: /entregar/ }));
      expect(caixa().value).toBe("rode /entregar ");
    });

    it("carregando, vazio e erro (com 'Tentar de novo') têm texto próprio", async () => {
      const u = userEvent.setup();
      let resolve!: (v: SkillItem[]) => void;
      const carregarSkills = vi
        .fn<() => Promise<SkillItem[]>>()
        .mockImplementationOnce(() => new Promise((r) => (resolve = r)))
        .mockRejectedValueOnce(new Error("x"))
        .mockResolvedValueOnce([]);
      montar({}, dadosFalsos({ carregarSkills }));
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      expect(screen.getByText("Carregando skills…")).toBeInTheDocument();
      resolve([]);
      expect(await screen.findByText("Nenhuma skill encontrada")).toBeInTheDocument();
      // Reabrir o menu relê (agora a rede falha), e o "Tentar de novo" busca outra vez
      await u.keyboard("{Escape}{Escape}");
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      expect((await screen.findByRole("alert")).textContent).toContain("Não consegui carregar as skills.");
      await u.click(screen.getByRole("menuitem", { name: "Tentar de novo" }));
      expect(await screen.findByText("Nenhuma skill encontrada")).toBeInTheDocument();
      expect(carregarSkills).toHaveBeenCalledTimes(3);
    });

    it("'Gerenciar skills' explica onde ficam as skills", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      await u.click(await screen.findByRole("menuitem", { name: "Gerenciar skills" }));
      expect(screen.getByText(/~\/\.claude\/skills/)).toBeInTheDocument();
    });
  });

  describe("Conectores", () => {
    const abrirConectores = async (u: ReturnType<typeof userEvent.setup>) => {
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-conectores"));
    };

    it("lista cada conector com interruptor; o estado inicial vem do daemon (desligado por padrão)", async () => {
      const u = userEvent.setup();
      montar();
      await abrirConectores(u);
      expect(await screen.findByRole("switch", { name: "Gmail" })).toHaveAttribute("aria-checked", "false");
      expect(screen.getByRole("switch", { name: "Drive" })).toHaveAttribute("aria-checked", "true");
    });

    it("carregando e vazio ('Nenhum conector na sua conta')", async () => {
      const u = userEvent.setup();
      let resolve!: (v: ConectorSessao[]) => void;
      montar({}, dadosFalsos({ carregarConectores: vi.fn(() => new Promise<ConectorSessao[]>((r) => (resolve = r))) }));
      await abrirConectores(u);
      expect(screen.getByText("Carregando conectores…")).toBeInTheDocument();
      resolve([]);
      expect(await screen.findByText("Nenhum conector na sua conta")).toBeInTheDocument();
    });

    it("falha ao carregar: mensagem e 'Tentar de novo'", async () => {
      const u = userEvent.setup();
      const carregarConectores = vi.fn<() => Promise<ConectorSessao[]>>().mockRejectedValueOnce(new Error("x")).mockResolvedValueOnce([con({ id: "Gmail" })]);
      montar({}, dadosFalsos({ carregarConectores }));
      await abrirConectores(u);
      expect((await screen.findByRole("alert")).textContent).toContain("Não consegui carregar os conectores.");
      await u.click(screen.getByRole("menuitem", { name: "Tentar de novo" }));
      expect(await screen.findByRole("switch", { name: "Gmail" })).toBeInTheDocument();
    });

    it("erro e precisa_login mostram ⚠ e o número no item pai", async () => {
      const u = userEvent.setup();
      montar({}, dadosFalsos({ carregarConectores: vi.fn(async () => [con({ id: "A", estado: "erro", aviso: "Servidor fora do ar." }), con({ id: "B", estado: "precisa_login" }), con({ id: "C" })]) }));
      await abrirMenu(u);
      const marca = await screen.findByTestId("conectores-problema");
      expect(marca.textContent).toBe("2");
      expect(marca).toHaveAttribute("aria-label", "2 conectores com problema");
      await u.click(screen.getByTestId("menu-conectores"));
      expect(screen.getByText("Servidor fora do ar.")).toBeInTheDocument();
      expect(screen.getByTestId("conector-A")).toHaveAttribute("data-estado", "erro");
    });

    it("sem conector com problema não há marca no item pai", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      await screen.findByTestId("menu-conectores");
      await waitFor(() => expect(screen.queryByTestId("conectores-problema")).toBeNull());
    });

    it("ligar: o interruptor vira na hora e o PUT leva o novo valor", async () => {
      const u = userEvent.setup();
      const { dados } = montar();
      await abrirConectores(u);
      const gmail = await screen.findByRole("switch", { name: "Gmail" });
      await u.click(gmail);
      expect(gmail).toHaveAttribute("aria-checked", "true");
      expect(dados!.ligarConector).toHaveBeenCalledWith("Gmail", true);
      await waitFor(() => expect(gmail).not.toBeDisabled());
      expect(screen.queryByText("Vale a partir da próxima resposta.")).toBeNull();
    });

    it("aplica_em 'proximo_turno' mostra 'Vale a partir da próxima resposta.'", async () => {
      const u = userEvent.setup();
      montar({}, dadosFalsos({ ligarConector: vi.fn(async () => ({ aplica_em: "proximo_turno" as const })) }));
      await abrirConectores(u);
      await u.click(await screen.findByRole("switch", { name: "Drive" })); // desligar
      expect(await screen.findByText("Vale a partir da próxima resposta.")).toBeInTheDocument();
      expect(screen.getByRole("switch", { name: "Drive" })).toHaveAttribute("aria-checked", "false");
    });

    it("PUT falha: o interruptor volta ao estado anterior e a mensagem diz o que houve", async () => {
      const u = userEvent.setup();
      montar({}, dadosFalsos({ ligarConector: vi.fn(async () => { throw new Error("boom"); }) }));
      await abrirConectores(u);
      const gmail = await screen.findByRole("switch", { name: "Gmail" });
      await u.click(gmail);
      expect((await screen.findByRole("alert")).textContent).toBe("Não consegui ligar Gmail. Tente de novo.");
      expect(gmail).toHaveAttribute("aria-checked", "false");
      expect(gmail).not.toBeDisabled();
    });

    it("falha ao desligar volta para ligado; o outro conector não é tocado", async () => {
      const u = userEvent.setup();
      montar({}, dadosFalsos({ ligarConector: vi.fn(async () => { throw new Error("boom"); }) }));
      await abrirConectores(u);
      const drive = await screen.findByRole("switch", { name: "Drive" });
      await u.click(drive);
      await screen.findByText("Não consegui desligar Drive. Tente de novo.");
      expect(drive).toHaveAttribute("aria-checked", "true");
      expect(screen.getByRole("switch", { name: "Gmail" })).toHaveAttribute("aria-checked", "false");
    });

    it("clique repetido enquanto o PUT não volta não manda outro (um por vez)", async () => {
      const u = userEvent.setup();
      let resolve!: (v: { aplica_em: "agora" }) => void;
      const ligarConector = vi.fn(() => new Promise<{ aplica_em: "agora" }>((r) => (resolve = r)));
      montar({}, dadosFalsos({ ligarConector }));
      await abrirConectores(u);
      const gmail = await screen.findByRole("switch", { name: "Gmail" });
      await u.click(gmail);
      expect(gmail).toBeDisabled();
      fireEvent.click(gmail);
      expect(ligarConector).toHaveBeenCalledTimes(1);
      resolve({ aplica_em: "agora" });
      await waitFor(() => expect(gmail).not.toBeDisabled());
    });

    it("com a sessão respondendo, avisa que a mudança vale na próxima resposta (e ainda deixa desligar)", async () => {
      const u = userEvent.setup();
      const { dados } = montar({ rodando: true });
      await abrirConectores(u);
      expect(await screen.findByText(/a mudança vale a partir da próxima resposta/)).toBeInTheDocument();
      await u.click(screen.getByRole("switch", { name: "Drive" }));
      expect(dados!.ligarConector).toHaveBeenCalledWith("Drive", false);
    });

    describe("precisa_login", () => {
      const precisaLogin = (extra: Partial<MenuMaisDados> = {}) =>
        dadosFalsos({ carregarConectores: vi.fn().mockResolvedValueOnce([con({ id: "Gmail", estado: "precisa_login", aviso: "Entre na sua conta." })]).mockResolvedValue([con({ id: "Gmail" })]), ...extra });

      it("o interruptor fica travado e aparece o botão Entrar", async () => {
        const u = userEvent.setup();
        montar({}, precisaLogin());
        await abrirConectores(u);
        expect(await screen.findByRole("switch", { name: "Gmail" })).toBeDisabled();
        expect(screen.getByText("Entre na sua conta.")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Entrar" })).toBeInTheDocument();
      });

      it("Entrar com url abre no navegador e mostra a instrução; 'Já entrei' recarrega a lista", async () => {
        const u = userEvent.setup();
        const dados = precisaLogin({ autenticarConector: vi.fn(async () => ({ url: "https://claude.ai/oauth/x", instrucao: "Conclua o login no navegador e volte." })) });
        montar({}, dados);
        await abrirConectores(u);
        await u.click(await screen.findByRole("button", { name: "Entrar" }));
        expect(dados.autenticarConector).toHaveBeenCalledWith("Gmail");
        await waitFor(() => expect(dados.abrirLogin).toHaveBeenCalledWith("https://claude.ai/oauth/x"));
        expect(await screen.findByText("Conclua o login no navegador e volte.")).toBeInTheDocument();
        await u.click(screen.getByRole("button", { name: "Já entrei" }));
        await waitFor(() => expect(screen.getByRole("switch", { name: "Gmail" })).not.toBeDisabled());
        expect(screen.queryByRole("button", { name: "Entrar" })).toBeNull();
        expect(dados.carregarConectores).toHaveBeenCalledTimes(2);
      });

      it("Entrar sem url só mostra a instrução (nada é aberto)", async () => {
        const u = userEvent.setup();
        const dados = precisaLogin({ autenticarConector: vi.fn(async () => ({ instrucao: "Rode /mcp no terminal da sessão." })) });
        montar({}, dados);
        await abrirConectores(u);
        await u.click(await screen.findByRole("button", { name: "Entrar" }));
        expect(await screen.findByText("Rode /mcp no terminal da sessão.")).toBeInTheDocument();
        expect(dados.abrirLogin).not.toHaveBeenCalled();
        expect(screen.getByRole("button", { name: "Já entrei" })).toBeInTheDocument();
      });

      it("não consegui abrir o navegador: avisa, e a instrução segue visível", async () => {
        const u = userEvent.setup();
        montar({}, precisaLogin({ autenticarConector: vi.fn(async () => ({ url: "https://claude.ai/x", instrucao: "Faça o login." })), abrirLogin: vi.fn(async () => false) }));
        await abrirConectores(u);
        await u.click(await screen.findByRole("button", { name: "Entrar" }));
        expect((await screen.findByRole("alert")).textContent).toContain("Não consegui abrir o navegador");
        expect(screen.getByText("Faça o login.")).toBeInTheDocument();
      });

      it("a rota de autenticar falha: mensagem e o botão Entrar volta", async () => {
        const u = userEvent.setup();
        montar({}, precisaLogin({ autenticarConector: vi.fn(async () => { throw new Error("x"); }) }));
        await abrirConectores(u);
        await u.click(await screen.findByRole("button", { name: "Entrar" }));
        expect((await screen.findByRole("alert")).textContent).toContain("Não consegui iniciar o login de Gmail");
        expect(screen.getByRole("button", { name: "Entrar" })).toBeInTheDocument();
      });
    });

    describe("adicionar e remover conector", () => {
      it("sem a função no daemon, não mostra o formulário nem o Remover", async () => {
        const u = userEvent.setup();
        montar({}, dadosFalsos({ carregarConectores: vi.fn(async () => [con({ id: "meu", origem: "usuario" })]) }));
        await abrirConectores(u);
        await screen.findByRole("switch", { name: "meu" });
        expect(screen.queryByRole("menuitem", { name: "Adicionar conector" })).toBeNull();
        expect(screen.queryByRole("button", { name: "Remover meu" })).toBeNull();
      });

      it("adiciona um remoto com header: manda o pedido, avisa e recarrega a lista", async () => {
        const u = userEvent.setup();
        const dados = dadosFalsos({ adicionarConector: vi.fn(async () => ({ id: "usuario-sentry-abc123", ligado: true, aplica_em: "agora" as const })) });
        montar({}, dados);
        await abrirConectores(u);
        await u.click(await screen.findByRole("menuitem", { name: "Adicionar conector" }));
        const form = screen.getByTestId("form-novo-conector");
        await u.type(within(form).getByLabelText("Nome"), "sentry");
        await u.type(within(form).getByLabelText("Endereço (URL)"), "https://mcp.exemplo.test/mcp");
        await u.type(within(form).getByLabelText(/Headers/), "Authorization: Bearer FALSO");
        await u.click(within(form).getByRole("button", { name: "Adicionar" }));
        await waitFor(() =>
          expect(dados.adicionarConector).toHaveBeenCalledWith({ nome: "sentry", tipo: "http", escopo: "usuario", ligar: true, url: "https://mcp.exemplo.test/mcp", headers: { Authorization: "Bearer FALSO" } }),
        );
        expect(await screen.findByText("sentry foi adicionado e ligado nesta sessão.")).toBeInTheDocument();
        expect(screen.queryByTestId("form-novo-conector")).toBeNull();
        expect(dados.carregarConectores).toHaveBeenCalledTimes(2);
      });

      it("pedido inválido não chama o daemon; erro do daemon aparece no formulário", async () => {
        const u = userEvent.setup();
        const adicionarConector = vi.fn(async () => {
          throw new Error("Já existe um conector com esse nome.");
        });
        montar({}, dadosFalsos({ adicionarConector }));
        await abrirConectores(u);
        await u.click(await screen.findByRole("menuitem", { name: "Adicionar conector" }));
        const form = screen.getByTestId("form-novo-conector");
        await u.type(within(form).getByLabelText("Nome"), "meu srv");
        await u.click(within(form).getByRole("button", { name: "Adicionar" }));
        expect((await within(form).findByRole("alert")).textContent).toContain("Nome");
        expect(adicionarConector).not.toHaveBeenCalled();
        await u.clear(within(form).getByLabelText("Nome"));
        await u.type(within(form).getByLabelText("Nome"), "srv");
        await u.selectOptions(within(form).getByLabelText("Tipo"), "stdio");
        await u.type(within(form).getByLabelText("Comando"), "npx -y pacote");
        await u.click(within(form).getByRole("button", { name: "Adicionar" }));
        expect((await within(form).findByRole("alert")).textContent).toContain("Já existe um conector");
        expect(adicionarConector).toHaveBeenCalledWith({ nome: "srv", tipo: "stdio", escopo: "usuario", ligar: true, comando: "npx", args: ["-y", "pacote"] });
      });

      it("remove só servidor do usuário/projeto, depois de confirmar", async () => {
        const u = userEvent.setup();
        const removerConector = vi.fn(async () => {});
        montar({}, dadosFalsos({ removerConector, carregarConectores: vi.fn(async () => [con({ id: "meu", origem: "usuario" }), con({ id: "Gmail" })]) }));
        await abrirConectores(u);
        await screen.findByRole("switch", { name: "meu" });
        expect(screen.queryByRole("button", { name: "Remover Gmail" })).toBeNull();
        await u.click(screen.getByRole("button", { name: "Remover meu" }));
        expect(removerConector).not.toHaveBeenCalled();
        await u.click(screen.getByRole("button", { name: "Remover" }));
        await waitFor(() => expect(removerConector).toHaveBeenCalledWith("meu"));
        await waitFor(() => expect(screen.queryByRole("switch", { name: "meu" })).toBeNull());
        expect(screen.getByText("meu foi removido.")).toBeInTheDocument();
      });
    });

    it("'Gerenciar conectores' explica de onde vêm", async () => {
      const u = userEvent.setup();
      montar();
      await abrirConectores(u);
      await u.click(await screen.findByRole("menuitem", { name: "Gerenciar conectores" }));
      expect(screen.getByText(/Todos começam desligados em cada sessão/)).toBeInTheDocument();
    });
  });

  describe("acabamento do menu (plano 170)", () => {
    it("a descrição da credencial é texto do item (sem title sobreposto) e a dica de arrastar é 2ª linha do upload", async () => {
      const u = userEvent.setup();
      montar({ onMandarCredencial: vi.fn() } as never);
      await abrirMenu(u);
      const cred = screen.getByTestId("menu-credencial");
      expect(cred).not.toHaveAttribute("title");
      expect(cred.textContent).toContain("Senha ou chave vão direto para ~/.config/credenciais, sem passar pelo chat");
      expect(screen.getByTestId("menu-upload").textContent).toContain("Arraste para cá ou cole com ⌘V. Até 20 MB por arquivo.");
      for (const id of ["menu-upload", "menu-credencial", "menu-skills", "menu-conectores"]) expect(screen.getByTestId(id).className).toContain("min-h-[44px]");
    });

    it("setas andam pelos 4 itens, Enter na credencial dispara a ação e Esc fecha", async () => {
      const u = userEvent.setup();
      const onCredencial = vi.fn();
      montar({ onMandarCredencial: onCredencial } as never);
      await abrirMenu(u);
      expect(screen.getByTestId("menu-upload")).toHaveFocus();
      await u.keyboard("{ArrowDown}");
      expect(screen.getByTestId("menu-credencial")).toHaveFocus();
      await u.keyboard("{ArrowDown}");
      expect(screen.getByTestId("menu-skills")).toHaveFocus();
      await u.keyboard("{ArrowUp}{Enter}");
      expect(onCredencial).toHaveBeenCalledTimes(1);
    });
  });

  describe("teclado", () => {
    it("ao abrir o foco vai ao primeiro item; ↓ e ↑ andam pelos itens e dão a volta", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      expect(screen.getByTestId("menu-upload")).toHaveFocus();
      await u.keyboard("{ArrowDown}");
      expect(screen.getByTestId("menu-skills")).toHaveFocus();
      await u.keyboard("{ArrowDown}");
      expect(screen.getByTestId("menu-conectores")).toHaveFocus();
      await u.keyboard("{ArrowDown}");
      expect(screen.getByTestId("menu-upload")).toHaveFocus();
      await u.keyboard("{ArrowUp}");
      expect(screen.getByTestId("menu-conectores")).toHaveFocus();
    });

    it("→ abre o submenu com o foco no primeiro item; Enter escolhe a skill", async () => {
      const u = userEvent.setup();
      const { caixa } = montar();
      await abrirMenu(u);
      await u.keyboard("{ArrowDown}{ArrowRight}");
      await waitFor(() => expect(screen.getByRole("menuitem", { name: /testar/ })).toHaveFocus());
      await u.keyboard("{ArrowDown}{Enter}");
      expect(caixa().value).toBe("/entregar ");
      expect(screen.queryByTestId("menu-anexo")).toBeNull();
    });

    it("Esc fecha o submenu primeiro (foco volta ao item pai) e só o segundo Esc fecha o menu", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      await u.keyboard("{ArrowDown}{ArrowRight}");
      await screen.findByTestId("submenu-skills".replace("submenu", "menu")).catch(() => null);
      await waitFor(() => expect(screen.getByRole("menuitem", { name: /testar/ })).toHaveFocus());
      await u.keyboard("{Escape}");
      expect(screen.queryByRole("menuitem", { name: /testar/ })).toBeNull();
      expect(screen.getByTestId("menu-anexo")).toBeInTheDocument();
      await waitFor(() => expect(screen.getByTestId("menu-skills")).toHaveFocus());
      await u.keyboard("{Escape}");
      expect(screen.queryByTestId("menu-anexo")).toBeNull();
      expect(screen.getByTestId("botao-anexar")).toHaveFocus();
    });

    it("← no submenu volta ao item pai", async () => {
      const u = userEvent.setup();
      montar();
      await abrirMenu(u);
      await u.keyboard("{ArrowDown}{ArrowRight}");
      await waitFor(() => expect(screen.getByRole("menuitem", { name: /testar/ })).toHaveFocus());
      await u.keyboard("{ArrowLeft}");
      await waitFor(() => expect(screen.getByTestId("menu-skills")).toHaveFocus());
      expect(screen.queryByRole("menuitem", { name: /testar/ })).toBeNull();
    });

    it("o interruptor liga com Espaço (teclado)", async () => {
      const u = userEvent.setup();
      const { dados } = montar();
      await abrirMenu(u);
      await u.keyboard("{ArrowDown}{ArrowDown}{ArrowRight}");
      const gmail = await screen.findByRole("switch", { name: "Gmail" });
      await waitFor(() => expect(gmail).toHaveFocus());
      await u.keyboard(" ");
      expect(dados!.ligarConector).toHaveBeenCalledWith("Gmail", true);
    });
  });

  describe("celular (folha)", () => {
    it("o submenu troca a tela da folha, com 'Voltar'; alvos de 44 px", async () => {
      const u = userEvent.setup();
      montar({ celular: true });
      await abrirMenu(u);
      expect(screen.getByTestId("popover-compositor").getAttribute("data-folha")).toBe("true");
      expect(screen.getByTestId("menu-upload").className).toContain("min-h-[44px]");
      expect(screen.getByTestId("menu-upload").textContent).not.toContain("⌘U");
      await u.click(screen.getByTestId("menu-conectores"));
      expect(screen.queryByTestId("menu-upload")).toBeNull();
      const gmail = await screen.findByRole("switch", { name: "Gmail" });
      expect(gmail.className).toContain("h-11");
      await u.click(screen.getByTestId("menu-voltar"));
      expect(screen.getByTestId("menu-upload")).toBeInTheDocument();
    });

    it("skills no celular mostram a descrição (não há hover)", async () => {
      const u = userEvent.setup();
      montar({ celular: true });
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      expect(await screen.findByText("Escreve teste que pega defeito.")).toBeInTheDocument();
    });

    it("Esc no submenu da folha volta à tela principal", async () => {
      const u = userEvent.setup();
      montar({ celular: true });
      await abrirMenu(u);
      await u.click(screen.getByTestId("menu-skills"));
      await u.keyboard("{Escape}");
      expect(screen.getByTestId("menu-upload")).toBeInTheDocument();
      expect(screen.queryByTestId("menu-voltar")).toBeNull();
    });
  });
});
