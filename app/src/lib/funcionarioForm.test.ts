import { describe, expect, it } from "vitest";
import { funcionario } from "@/test/funcionarioFixtures";
import { campoDoErro, corpoCriar, corpoEditar, formDe, formVazio, validarForm, type FormFuncionario } from "./funcionarioForm";

const script = (e: Partial<FormFuncionario> = {}) => formVazio("script", { nome: "Cobrador", comando_coleta: "./coleta.sh", pasta: "/tmp/x", ...e });
const analista = (e: Partial<FormFuncionario> = {}) => formVazio("analista", { nome: "Analista", instrucoes: "Resuma.", comando_coleta: "./c.sh", pasta: "/tmp/x", modelo: "claude-sonnet-5-5", ...e });
const leitor = (e: Partial<FormFuncionario> = {}) => formVazio("leitor", { nome: "Leitor", instrucoes: "Leia.", modelo: "claude-haiku-5-5", perfil_leitura: "web", ...e });

describe("corpoCriar: o corpo do POST muda por tipo", () => {
  it("script manda comando e pasta, e nada de modelo, instruções ou leitura", () => {
    expect(corpoCriar(script({ papel: " Cobra boletos ", prazo_min: "10" }))).toEqual({
      tipo: "script", nome: "Cobrador", papel: "Cobra boletos", aviso: "so_alerta", politica_perdida: "recuperar_uma", prazo_s: 600,
      agenda_cron: "0 8 * * *", comando_coleta: "./coleta.sh", pasta: "/tmp/x",
    });
  });
  it("analista manda instruções, comando, pasta, modelo, esforço, conta e o teto por execução", () => {
    expect(corpoCriar(analista({ esforco: "high", conta: "acc1", teto_dia_usd: "2", agenda: { modo: "nenhuma" } }))).toEqual({
      tipo: "analista", nome: "Analista", aviso: "so_alerta", politica_perdida: "recuperar_uma", prazo_s: 300, instrucoes: "Resuma.", comando_coleta: "./c.sh", pasta: "/tmp/x",
      modelo: "claude-sonnet-5-5", esforco: "high", conta: "acc1", teto_execucao_usd: 0.25, teto_dia_usd: 2,
    });
  });
  it("leitor web não manda pasta nem comando; leitor local manda as pastas, uma por linha", () => {
    const web = corpoCriar(leitor({ agenda: { modo: "nenhuma" } }));
    expect(web).toMatchObject({ tipo: "leitor", perfil_leitura: "web", modelo: "claude-haiku-5-5", instrucoes: "Leia." });
    for (const k of ["pasta", "comando_coleta", "pastas_leitura"]) expect(web).not.toHaveProperty(k);
    expect(corpoCriar(leitor({ perfil_leitura: "local", pastas_leitura: "/a/b\n\n  /c  \n" })).pastas_leitura).toEqual(["/a/b", "/c"]);
    // trocar de local para web não pode carregar as pastas digitadas antes (o daemon recusa pastas_leitura no perfil web)
    expect(corpoCriar(leitor({ perfil_leitura: "web", pastas_leitura: "/a/b" }))).not.toHaveProperty("pastas_leitura");
  });
  it("avatar e cor só vão quando escolhidos (vazio = o app escolhe pelo id)", () => {
    expect(corpoCriar(script())).not.toHaveProperty("avatar");
    expect(corpoCriar(script({ avatar: "robo", cor: "run" }))).toMatchObject({ avatar: "robo", cor: "run" });
  });
  it("cron do modo avançado vale em vez da escolha amigável", () => {
    expect(corpoCriar(script({ avancado: true, cron: " 30 7 * * 1-5 " })).agenda_cron).toBe("30 7 * * 1-5");
  });
  it("vírgula decimal vira ponto", () => expect(corpoCriar(analista({ teto_execucao_usd: "0,5" })).teto_execucao_usd).toBe(0.5));
});

describe("corpoEditar: só o que mudou", () => {
  const f = funcionario(); // script, "0 8 * * 1-5", prazo 600, tetos 1/2/10
  it("sem mudança = corpo vazio (nada a salvar)", () => expect(corpoEditar(f, formDe(f))).toEqual({}));
  it("mudar o nome manda só o nome", () => expect(corpoEditar(f, { ...formDe(f), nome: "Cobrador 2" })).toEqual({ nome: "Cobrador 2" }));
  it("mudar a agenda manda só o cron novo", () => {
    expect(corpoEditar(f, { ...formDe(f), agenda: { modo: "diaria", hora: "09:30" } })).toEqual({ agenda_cron: "30 9 * * *" });
  });
  it("limpar o teto manda zero (e só ele); prazo em minutos volta a segundos", () => {
    expect(corpoEditar(f, { ...formDe(f), teto_dia_usd: "" })).toEqual({ teto_dia_usd: 0 });
    expect(corpoEditar(f, { ...formDe(f), prazo_min: "15" })).toEqual({ prazo_s: 900 });
  });
  it("tipo nunca vai; campos de IA não vão para um script", () => {
    const c = corpoEditar(f, { ...formDe(f), tipo: "analista", modelo: "x", instrucoes: "y" });
    expect(c).toEqual({});
  });
  it("trocar de local para web manda pastas_leitura vazio", () => {
    const l = funcionario({ tipo: "leitor", perfil_leitura: "local", pastas_leitura: ["/a"], modelo: "m", comando_coleta: undefined, pasta: undefined });
    expect(corpoEditar(l, { ...formDe(l), perfil_leitura: "web" })).toEqual({ perfil_leitura: "web", pastas_leitura: [] });
  });
  it("avatar e cor entram quando mudam, inclusive voltar ao automático (vazio)", () => {
    const g = { ...f, avatar: "robo", cor: "run" };
    expect(corpoEditar(g, { ...formDe(g), avatar: "gato" })).toEqual({ avatar: "gato" });
    expect(corpoEditar(g, { ...formDe(g), avatar: "", cor: "" })).toEqual({ avatar: "", cor: "" });
  });
});

describe("formDe: cron sem forma amigável abre no modo avançado", () => {
  it("amigável", () => expect(formDe(funcionario({ agenda_cron: "0 8 * * 1-5" }))).toMatchObject({ avancado: false, agenda: { modo: "uteis", hora: "08:00" } }));
  it("avançado", () => expect(formDe(funcionario({ agenda_cron: "*/10 * * * *" }))).toMatchObject({ avancado: true, cron: "*/10 * * * *" }));
  it("sem agenda", () => expect(formDe(funcionario({ agenda_cron: undefined })).agenda).toEqual({ modo: "nenhuma" }));
});

describe("validarForm", () => {
  it("formulário vazio de script pede nome, comando e pasta", () => {
    expect(Object.keys(validarForm(formVazio("script"))).sort()).toEqual(["comando_coleta", "nome", "pasta"]);
  });
  it("válido não tem erro", () => {
    expect(validarForm(script())).toEqual({});
    expect(validarForm(analista())).toEqual({});
    expect(validarForm(leitor())).toEqual({});
  });
  it("analista e leitor exigem modelo, instruções e teto; leitor exige perfil", () => {
    expect(Object.keys(validarForm(formVazio("analista", { nome: "a", comando_coleta: "x", pasta: "/x" }))).sort()).toEqual(["instrucoes", "modelo"]);
    expect(Object.keys(validarForm(analista({ teto_execucao_usd: "0" })))).toEqual(["teto_execucao_usd"]);
    expect(Object.keys(validarForm(leitor({ perfil_leitura: "" })))).toEqual(["perfil_leitura"]);
  });
  it("leitor local: 1 a 10 pastas absolutas", () => {
    expect(validarForm(leitor({ perfil_leitura: "local", pastas_leitura: "" })).pastas_leitura).toMatch(/1 a 10/);
    expect(validarForm(leitor({ perfil_leitura: "local", pastas_leitura: "relativa" })).pastas_leitura).toMatch(/começando por \//);
    expect(validarForm(leitor({ perfil_leitura: "local", pastas_leitura: Array.from({ length: 11 }, (_, i) => `/p${i}`).join("\n") })).pastas_leitura).toMatch(/1 a 10/);
    expect(validarForm(leitor({ perfil_leitura: "local", pastas_leitura: "/a\n/b" }))).toEqual({});
  });
  it("pasta relativa, nome grande, instruções acima de 8 KB (em bytes), cron e prazo ruins", () => {
    expect(validarForm(script({ pasta: "tmp" })).pasta).toBeDefined();
    expect(validarForm(script({ nome: "x".repeat(81) })).nome).toMatch(/80/);
    expect(validarForm(analista({ instrucoes: "ç".repeat(4097) })).instrucoes).toMatch(/8 KB/); // 4097 × 2 bytes
    expect(validarForm(script({ avancado: true, cron: "0 8 *" })).cron).toMatch(/5 campos/);
    expect(validarForm(script({ prazo_min: "0" })).prazo_min).toBeDefined();
    expect(validarForm(script({ prazo_min: "1441" })).prazo_min).toBeDefined();
    expect(validarForm(script({ teto_dia_usd: "abc" })).teto_dia_usd).toBeDefined();
    expect(validarForm(script({ agenda: { modo: "semana", dias: [], hora: "08:00" } })).agenda).toMatch(/pelo menos um dia/);
    expect(validarForm(script({ agenda: { modo: "diaria", hora: "" } })).agenda).toMatch(/horário/i);
  });
});

describe("campoDoErro: o erro do daemon cai no campo certo", () => {
  const casos: [string, string, string][] = [
    ["invalido", "o nome é obrigatório (até 80 caracteres)", "nome"],
    ["invalido", 'já existe um agente com o nome "Cobrador"', "nome"],
    ["instrucoes_grandes", "as instruções passam de 8 KB", "instrucoes"],
    ["invalido", "o tipo script precisa do comando de coleta", "comando_coleta"],
    ["invalido", "a pasta do agente precisa ser um caminho absoluto", "pasta"],
    ["invalido", 'o modelo "x" não tem preço na tabela: sem preço não há como garantir o teto de gasto', "modelo"],
    ["invalido", "o analista precisa de teto de gasto por execução", "teto_execucao_usd"],
    ["invalido", 'agenda "0 8 *": precisa de 5 campos (minuto hora dia mês dia-da-semana)', "cron"],
    ["invalido", "o prazo precisa estar entre 1 s e 24 h", "prazo_min"],
    ["invalido", "o perfil local precisa de 1 a 10 pastas_leitura", "pastas_leitura"],
    ["invalido", "o leitor precisa de perfil_leitura: web ou local", "perfil_leitura"],
    ["invalido", "o leitor não pode ter web e local juntos: …", "perfil_leitura"],
    ["invalido", "janela e tetos não podem ser negativos", "teto_dia_usd"],
    ["corpo_invalido", "corpo JSON inválido: campo desconhecido", "geral"],
    ["interno", "falha interna do daemon", "geral"],
    ["invalido", "uma frase que ninguém previu", "geral"],
  ];
  it.each(casos)("%s: %s → %s", (codigo, msg, campo) => expect(campoDoErro(codigo, msg)).toBe(campo));
});
