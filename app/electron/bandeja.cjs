// Plano 241: ícone na barra de menus (Tray) e "Abrir ao iniciar". Funções puras (testáveis sem Electron); o main.cjs só liga a elas.

/** Número seguro vindo da tela (o renderer não é de confiança): inteiro >= 0, teto 999. */
function contagemValida(n) {
  return Number.isInteger(n) && n >= 0 ? Math.min(n, 999) : 0;
}

/** Texto do item/dica: "Nenhum pedido…" ou "N precisa(m) de você". */
function textoContagem(n) {
  const c = contagemValida(n);
  if (c === 0) return "Nada precisa de você";
  return c === 1 ? "1 precisa de você" : `${c} precisam de você`;
}

/** Título ao lado do ícone (só macOS): vazio quando não há nada, para a barra ficar limpa. */
function tituloDaBandeja(n) {
  const c = contagemValida(n);
  return c === 0 ? "" : String(c);
}

/**
 * Modelo do menu. `acoes` traz abrir, sessoes e sair (injetados). Sair encerra SÓ o app: o podiumd é do launchd e nunca é tocado aqui.
 * @param {number} n
 * @param {{abrir: () => void, sessoes: () => void, sair: () => void}} acoes
 */
function modeloDoMenu(n, acoes) {
  return [
    { label: textoContagem(n), enabled: false },
    { type: "separator" },
    { label: "Abrir Podium", click: acoes.abrir },
    { label: "Sessões", click: acoes.sessoes },
    { type: "separator" },
    { label: "Sair do Podium", click: acoes.sair },
  ];
}

/** Abrir ao iniciar só existe no macOS e no Windows (setLoginItemSettings); em Linux a opção não aparece. */
function loginItemSuportado(plataforma) {
  return plataforma === "darwin" || plataforma === "win32";
}

/** Lê o estado do `app.getLoginItemSettings()` como booleano. Em modo teste nunca registra nada no sistema. */
function abrirAoIniciarLigado(app, plataforma) {
  if (!loginItemSuportado(plataforma)) return false;
  try {
    return !!app.getLoginItemSettings().openAtLogin;
  } catch {
    return false;
  }
}

/** Liga/desliga; devolve o estado real lido de volta. `ligar` precisa ser boolean (nada de truthy vindo da tela). */
function definirAbrirAoIniciar(app, plataforma, ligar) {
  if (typeof ligar !== "boolean" || !loginItemSuportado(plataforma)) return { ok: false, ligado: abrirAoIniciarLigado(app, plataforma) };
  try {
    app.setLoginItemSettings({ openAtLogin: ligar });
  } catch {
    return { ok: false, ligado: abrirAoIniciarLigado(app, plataforma) };
  }
  return { ok: true, ligado: abrirAoIniciarLigado(app, plataforma) };
}

module.exports = { contagemValida, textoContagem, tituloDaBandeja, modeloDoMenu, loginItemSuportado, abrirAoIniciarLigado, definirAbrirAoIniciar };
