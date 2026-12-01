#!/usr/bin/env bash
# Sonda de latência do podiumd (plano de otimização 01, frente 0). SÓ LEITURA: faz GET /v1/sessions em
# 127.0.0.1:7420 a cada 0,5 s e, ao mesmo tempo, GET em um servidor trivial (python http.server) em
# loopback como controle: se o controle também fica lento, o problema é a máquina, não o daemon.
# Não reinicia nem altera nada. Não grava sessão. O token é lido de <data-dir>/token e nunca é impresso.
#
#   scripts/medir-daemon.sh [rodadas=2] [duração_s=60] [intervalo_s=0.5]
#
# Critério de parada do plano (critério C), com 6 sessões vivas e as 2 correções
# instaladas: a frente do daemon só abre se, em TODAS as 2 rodadas, o daemon tem >1% das sondas acima de
# 50 ms OU alguma acima de 150 ms, E o controle teve 0 sondas acima de 50 ms no mesmo momento.
# Se o daemon passa do limite e o controle também, é a máquina: encerra. Com menos de 2 rodadas o
# veredito é só indicativo. Rode com a máquina calma (nada de go test/build ao lado).
set -euo pipefail
rodadas="${1:-2}"
duracao="${2:-60}"
intervalo="${3:-0.5}"
export PODIUM_DATA_DIR="${PODIUM_DATA_DIR:-$HOME/Library/Application Support/Podium}"
echo "== carga: $(uptime | sed 's/.*load averages*: //')  núcleos: $(sysctl -n hw.ncpu 2>/dev/null || nproc)"
exec python3 -I - "$rodadas" "$duracao" "$intervalo" <<'PY'
import http.client, os, subprocess, sys, tempfile, threading, time, socket

rodadas, duracao, intervalo = int(sys.argv[1]), float(sys.argv[2]), float(sys.argv[3])
LIMITE_MS, MAX_MS, PCT_MAX = 50.0, 150.0, 1.0
try:
    token = open(os.path.join(os.environ["PODIUM_DATA_DIR"], "token")).read().strip()
except OSError as e:
    sys.exit(f"não consegui ler o token ({e.strerror}); o daemon está instalado?")

def sonda(host, porta, caminho, cab):
    t0 = time.perf_counter()
    try:
        c = http.client.HTTPConnection(host, porta, timeout=10)
        c.request("GET", caminho, headers=cab)
        r = c.getresponse(); corpo = r.read(); c.close()
        return (time.perf_counter() - t0) * 1000, r.status, corpo
    except Exception:
        return (time.perf_counter() - t0) * 1000, 0, b""

def laco(host, porta, caminho, cab, fim, saida):
    prox = time.monotonic()
    while time.monotonic() < fim:
        t = time.monotonic()
        ms, st, corpo = sonda(host, porta, caminho, cab)
        saida.append((t, ms, st, corpo))
        prox += intervalo
        time.sleep(max(0, prox - time.monotonic()))

def pct(v, p):
    s = sorted(v); return s[min(len(s) - 1, int(round(p / 100 * (len(s) - 1))))] if s else 0.0

def agrupa(tempos):
    g = []
    for t in sorted(tempos):
        if not g or t - g[-1][-1] > 2.0: g.append([t])
        else: g[-1].append(t)
    return [x[0] for x in g]

def periodo(inicios, alvo, tol=0.15):
    gaps = [b - a for a, b in zip(inicios, inicios[1:])]
    if len(gaps) < 2: return False
    return sum(1 for d in gaps if abs(d - alvo) <= alvo * tol) >= max(2, len(gaps) // 2 + 1)

# servidor de controle: trivial, em loopback, porta livre, pasta vazia
with socket.socket() as s:
    s.bind(("127.0.0.1", 0)); cport = s.getsockname()[1]
vazio = tempfile.mkdtemp(prefix="podium-controle-")
ctl = subprocess.Popen([sys.executable, "-I", "-m", "http.server", str(cport), "--bind", "127.0.0.1"],
                       cwd=vazio, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
time.sleep(1.0)
resultados = []
try:
    for n in range(1, rodadas + 1):
        fim = time.monotonic() + duracao
        d, c = [], []
        th = [threading.Thread(target=laco, args=("127.0.0.1", 7420, "/v1/sessions", {"Authorization": "Bearer " + token}, fim, d)),
              threading.Thread(target=laco, args=("127.0.0.1", cport, "/", {}, fim, c))]
        for t in th: t.start()
        for t in th: t.join()
        erros = sum(1 for x in d if x[2] != 200)
        if erros == len(d):
            sys.exit(f"o daemon não respondeu 200 em nenhuma sonda (status {d[0][2] if d else '?'}): está no ar em 127.0.0.1:7420?")
        dms = [x[1] for x in d if x[2] == 200]; cms = [x[1] for x in c]
        lentas_d = [x[0] for x in d if x[1] > LIMITE_MS]
        lentas_c = [x for x in c if x[1] > LIMITE_MS]
        t0 = d[0][0]
        ini = [t - t0 for t in agrupa(lentas_d)]
        vivas = "?"
        try:
            import json
            vivas = sum(1 for s in json.loads(d[-1][3])["items"] if s.get("status") not in ("encerrada",))
        except Exception: pass
        r = dict(n=n, sondas=len(dms), erros=erros, pct=100 * len(lentas_d) / max(1, len(d)), maximo=max(dms or [0]),
                 p99=pct(dms, 99), mediana=pct(dms, 50), ctl_lentas=len(lentas_c), ctl_max=max(cms or [0]),
                 ctl_p99=pct(cms, 99), grupos=len(ini), p10=periodo(ini, 10), p60=periodo(ini, 60), vivas=vivas)
        r["ruim"] = r["pct"] > PCT_MAX or r["maximo"] > MAX_MS
        resultados.append(r)
        print(f"-- rodada {n}/{rodadas} ({duracao:g} s, a cada {intervalo:g} s, sessões não encerradas: {vivas})")
        print(f"   daemon  : {r['sondas']} sondas, {r['erros']} com erro | mediana {r['mediana']:.1f} ms | p99 {r['p99']:.1f} ms | máx {r['maximo']:.1f} ms | >50 ms: {r['pct']:.1f}% ({len(lentas_d)})")
        print(f"   controle: {len(cms)} sondas | p99 {r['ctl_p99']:.1f} ms | máx {r['ctl_max']:.1f} ms | >50 ms: {len(lentas_c)}")
        print(f"   lentas do daemon em {r['grupos']} grupo(s); padrão a cada 10 s: {'SIM' if r['p10'] else 'não'}; a cada 60 s: {'SIM' if r['p60'] else 'não'}"
              + ("" if duracao >= 130 else " (a cada 60 s só é detectável com duração ≥ 130 s ou entre rodadas: não conta como 'não')"))
finally:
    ctl.terminate()
    try: ctl.wait(3)
    except Exception: ctl.kill()
    try: os.rmdir(vazio)
    except OSError: pass

ruins = [r for r in resultados if r["ruim"]]
maquina = [r for r in resultados if r["ctl_lentas"] > 0]
if len(resultados) < 2:
    v = "INDICATIVO (precisa de 2 rodadas): daemon " + ("acima" if ruins else "dentro") + " do limite nesta rodada" + ("; controle também lento (máquina)" if maquina else "")
elif len(ruins) == len(resultados) and not maquina:
    v = "ABRE a frente do daemon (F1): limite excedido em todas as rodadas e o controle ficou limpo. Atacar só a etapa que PODIUM_LIST_TIMING=1 apontar."
elif ruins and maquina:
    v = "ENCERRA: o controle também teve sondas lentas, é a máquina, não o daemon (repita com a máquina calma se quiser prova)."
elif ruins:
    v = "NÃO ABRE (ainda): o limite foi excedido em só " + f"{len(ruins)} de {len(resultados)} rodadas; o critério exige todas."
else:
    v = "NÃO ABRE: daemon dentro dos limites (>1% acima de 50 ms ou algum > 150 ms) em todas as rodadas."
print("VEREDITO (critério C do daemon): " + v)
if any(isinstance(r["vivas"], int) and r["vivas"] < 6 for r in resultados):
    print("ressalva: o critério pressupõe 6 sessões vivas; houve menos nesta medição.")
PY
