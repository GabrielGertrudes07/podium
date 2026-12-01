import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach } from "vitest";
import { tourAuto } from "@/lib/tour";

afterEach(() => cleanup()); // sem `globals`, o RTL não limpa sozinho
afterEach(() => localStorage.clear()); // filtros e seleção ficam no localStorage: um teste não herda o do outro
// Padrão dos testes: animações reduzidas (troca de estado imediata, sem espera de saída). Os testes de animação
// (plano 25) ligam explicitamente com `data-animacoes="ligadas"`.
beforeEach(() => document.documentElement.setAttribute("data-animacoes", "reduzidas"));
afterEach(() => document.documentElement.removeAttribute("data-animacoes"));

// Plano 59A: o catálogo de modelos vem do daemon. Nos testes ele é escrito à mão aqui (como o GET /v1/models devolve)
// e o teste que quer outro catálogo (ou nenhum) chama registrarModelos.
import { registrarModelos } from "@/lib/modelos";
import { CATALOGO_TESTE } from "./catalogo";
beforeEach(() => registrarModelos(CATALOGO_TESTE));
afterEach(() => registrarModelos([]));

// Plano 74: o tour de primeiro uso abriria sozinho em todo teste que monta o app com o storage vazio. Os testes do tour ligam de propósito.
beforeEach(() => {
  tourAuto.ligado = false;
});
afterEach(() => {
  tourAuto.ligado = true;
});
