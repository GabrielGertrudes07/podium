import { describe, expect, it } from "vitest";
import { comCsp, CSP_ARTIFACT, montarSrcdoc, paginaParaNavegador, SANDBOX_ARTIFACT } from "./srcdoc";

describe("srcdoc dos artifacts", () => {
  it("o sandbox só libera scripts: sem same-origin, popups nem navegação do topo", () => {
    expect(SANDBOX_ARTIFACT).toBe("allow-scripts");
  });

  it("o CSP fecha a rede, o formulário, o <base> e só deixa imagem embutida", () => {
    for (const d of ["default-src 'none'", "connect-src 'none'", "form-action 'none'", "base-uri 'none'", "frame-src 'none'", "object-src 'none'", "img-src data: blob:"]) {
      expect(CSP_ARTIFACT).toContain(d);
    }
    expect(CSP_ARTIFACT).not.toMatch(/\*|http:\/\//);
  });

  it("o documento começa pela meta de CSP, antes de qualquer byte do artifact (inclusive o truque do comentário `<!-->`)", () => {
    const meta = (s: string) => s.indexOf("Content-Security-Policy");
    const casos = [
      "<script>x()</script><p>oi",
      "<!doctype html><script>x()</script>",
      "<!DOCTYPE html>\n<html><head><script>x()</script></head></html>",
      "  <!-- c --><!doctype html><body>",
      "<!--><script>location='https://x/?'+document.cookie</script>--><!doctype html>",
      "<!---><script>x()</script>--><!doctype html>",
      "<?xml version='1.0'?><script>x()</script>",
    ];
    for (const html of casos) {
      const out = comCsp(html);
      expect(out.startsWith("<!doctype html><meta http-equiv=\"Content-Security-Policy\""), html).toBe(true);
      if (out.includes("<script>")) expect(meta(out), html).toBeLessThan(out.indexOf("<script>"));
    }
  });

  it("tira todo <meta http-equiv> (refresh também com entidade HTML) e <base> do artifact", () => {
    const out = comCsp(
      '<head><base href="https://evil.test/"><meta http-equiv="refresh" content="0;url=https://evil.test"><meta http-equiv="&#114;efresh" content="0;url=https://evil.test"><META content="0;url=https://evil.test" HTTP-EQUIV=&#x72;efresh><title>t</title></head>',
    );
    expect(out).not.toMatch(/refresh|<base|evil/i);
    expect(out.match(/http-equiv/gi)).toHaveLength(1); // só a nossa
    expect(out).toContain("<title>t</title>");
  });

  it("svg vai numa página mínima sem o prólogo xml", () => {
    const out = montarSrcdoc("svg", '<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>');
    expect(out).toContain("<svg");
    expect(out).not.toContain("<?xml");
    expect(out.indexOf("Content-Security-Policy")).toBeGreaterThan(0);
  });

  it("abrir no navegador: a página de fora só tem um iframe sandbox com o srcdoc (CSP dentro), sem script nem same-origin", () => {
    const out = paginaParaNavegador("html", '<p title="a&b">oi</p><script>x()</script>', 'Relatório <b>"1"</b>');
    expect(out).toContain('<iframe sandbox="allow-scripts"');
    expect(out).not.toContain("allow-same-origin");
    expect(out.replace(/srcdoc="[^"]*"/, "")).not.toContain("<script"); // o script do artifact só existe escapado no atributo srcdoc
    expect(out).toContain("&lt;b>"); // título escapado no <title>
    const srcdoc = /srcdoc="([^"]*)"/.exec(out)![1].replace(/&quot;/g, '"').replace(/&amp;/g, "&");
    expect(srcdoc).toBe(montarSrcdoc("html", '<p title="a&b">oi</p><script>x()</script>'));
    expect(srcdoc.startsWith("<!doctype html><meta")).toBe(true);
  });
});
