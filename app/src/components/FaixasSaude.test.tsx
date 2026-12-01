import { describe, expect, it, vi, afterEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import type { Saude } from "@contrato/types";
import { FaixasSaude } from "./FaixasSaude";
import { faixasDaSaude, useSaudeDaemon } from "@/hooks/useSaudeDaemon";

const ok: Saude = { status: "ok", hooks_ok: true, ultimo_hook_em: null, socket_reparos: 0, versao_rodando: "cb1ef1f (aaaa1111)", versao_instalada: "cb1ef1f (aaaa1111)", versao_divergente: false, iniciado_em: "2026-11-30T06:10:00Z" };

describe("Faixas de saúde do daemon (plano 28)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("saudável: nenhuma faixa", () => {
    const { container } = render(<FaixasSaude faixas={faixasDaSaude(ok)} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("hooks fora: faixa vermelha com o texto do plano", () => {
    render(<FaixasSaude faixas={faixasDaSaude({ ...ok, hooks_ok: false })} />);
    expect(screen.getByTestId("faixa-hooks-fora")).toHaveTextContent("Hooks fora do ar: status e avisos não confiáveis");
    expect(screen.queryByTestId("faixa-versao-antiga")).toBeNull();
  });

  it("versão divergente: faixa amarela mostra rodando × instalada", () => {
    render(<FaixasSaude faixas={faixasDaSaude({ ...ok, versao_divergente: true, versao_rodando: "aaa", versao_instalada: "bbb" })} />);
    const f = screen.getByTestId("faixa-versao-antiga");
    expect(f).toHaveTextContent("Reinicie só quando não houver sessões vivas");
    expect(f).toHaveTextContent("rodando aaa");
    expect(f).toHaveTextContent("instalada bbb");
  });

  it("aviso retido: faixa explica que nada foi digitado e que a mãe lê pelo esperar_filhas", () => {
    const retido = { mae_id: "m1", titulo: "Orquestradora X", filhas: 2, desde: "2026-11-30T20:00:00Z", motivo: "mae_ativa_sem_evento" as const };
    render(<FaixasSaude faixas={faixasDaSaude({ ...ok, avisos_retidos: [retido] })} />);
    const f = screen.getByTestId("faixa-aviso-retido");
    expect(f).toHaveTextContent("2 filhas");
    expect(f).toHaveTextContent("Orquestradora X");
    expect(f).toHaveTextContent("não digitou nada no terminal");
    expect(f).toHaveTextContent("esperar_filhas");
  });

  it("hooks silenciosos: faixa própria, sem a vermelha (o socket atende)", () => {
    render(<FaixasSaude faixas={faixasDaSaude({ ...ok, hooks_silenciosos: true })} />);
    expect(screen.getByTestId("faixa-hooks-silenciosos")).toBeInTheDocument();
    expect(screen.queryByTestId("faixa-hooks-fora")).toBeNull();
  });

  it("sem resposta, ou daemon antigo sem a rota, não inventa faixa", () => {
    expect(faixasDaSaude(null)).toMatchObject({ hooksFora: false, versaoAntiga: false, hooksSilenciosos: false, avisosRetidos: [] });
    expect(faixasDaSaude({ items: [] } as unknown as Saude)).toMatchObject({ hooksFora: false, versaoAntiga: false, hooksSilenciosos: false, avisosRetidos: [] });
  });

  it("o hook lê GET /v1/health com o token e mostra a faixa quando o daemon diz que os hooks caíram", async () => {
    const f = vi.fn(async (url: string, init?: RequestInit) => {
      expect(String(url)).toContain("/v1/health");
      expect((init?.headers as Record<string, string>)?.Authorization).toBe("Bearer tok");
      return new Response(JSON.stringify({ ...ok, hooks_ok: false }), { status: 200, headers: { "Content-Type": "application/json" } });
    });
    vi.stubGlobal("fetch", f);
    function Probe() {
      const faixas = useSaudeDaemon({ addr: "http://127.0.0.1:7420", token: "tok" });
      return <FaixasSaude faixas={faixas} />;
    }
    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("faixa-hooks-fora")).toBeInTheDocument());
  });
});
