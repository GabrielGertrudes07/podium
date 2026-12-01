// Plano 56: modo teste do e2e. Os specs sobem o Electron real contra o `podiumd --fake`; nesse modo a janela nunca pode aparecer
// na tela de quem está trabalhando (nem roubar foco): nasce oculta e o app some do Dock. Fora dele nada muda.
// O modo exige PODIUM_E2E=1 (posto pelo playwright.config.ts) E PODIUM_FAKE=1 (daemon de mentira): um uso real nunca esconde a janela.

/** @param {Record<string, string | undefined>} env */
function modoTeste(env) {
  return env.PODIUM_E2E === "1" && env.PODIUM_FAKE === "1";
}

/**
 * Opções do BrowserWindow: em modo teste acrescenta `show: false` (a janela existe, a página carrega e o Playwright a controla, mas
 * nada aparece na tela) e `backgroundThrottling: false`: sem isso o Chromium trata a janela oculta como em segundo plano, estrangula
 * rAF/timers e o e2e trava (clique preso em "performing click action", xterm sem renderizar a última linha). Fora do modo teste
 * devolve as opções como vieram.
 * @param {Record<string, unknown>} base
 * @param {Record<string, string | undefined>} env
 */
function opcoesDaJanela(base, env) {
  if (!modoTeste(env)) return base;
  const web = /** @type {Record<string, unknown>} */ (base.webPreferences ?? {});
  return { ...base, show: false, webPreferences: { ...web, backgroundThrottling: false } };
}

module.exports = { modoTeste, opcoesDaJanela };
