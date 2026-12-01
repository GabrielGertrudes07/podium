#!/usr/bin/env bash
# Mede o custo da orquestração (plano 94, item E / absorve o 91.12). SÓ LEITURA: abre o mesa.db com mode=ro, não escreve nada,
# não fala com o daemon (pode rodar com ele no ar) e não imprime token nem texto de conversa: só somas.
#
# Soma, por PAPEL e por RODADA: sessões, tokens (total, fora de cache e leitura de cache), custo em US$ e vezes acordada
# (transições parada → ativa em session_event). Tokens e custo vêm de cost_message (a transcrição de cada sessão, ligada pelo
# cost_link); "vezes acordada" separa o que o daemon digitou (input_sent: aviso [Podium] ou mensagem do dono pela API) do que foi
# digitado no terminal (user_prompt). Não há marca própria do aviso [Podium] no banco: input_sent é o teto dele.
#
#   scripts/medir-orquestracao.sh --rodadas 6-8            linha de base: as integradoras "rodada N" e tudo que a mãe delas fez
#   scripts/medir-orquestracao.sh --esforco SLUG           um esforço do ciclo (papéis de effort_session)
#   scripts/medir-orquestracao.sh --mae ID --de ISO --ate ISO   janela livre (--mae aceita vários ids separados por vírgula)
#   --coordenacao ARQ  COORDENACAO.md com linhas '... | lote | rodada N | inicio=ISO fim=ISO' (o lote gravado vence a inferência por horário)
#   opções: --db CAMINHO (padrão: $PODIUM_DATA_DIR ou ~/Library/Application Support/Podium/mesa.db)  --json  --consulta
#
# Rodada N = (fim da integradora da rodada anterior, fim da integradora da rodada N]; a 1ª usa 6 h antes do início dela.
# Família = a mãe e as sessões filhas diretas dela. Papel: orquestradora (orchestrator=1) > papel de effort_session
# (planejar, cortar_orcamento, executar, revisar...) > integradora (título com "integra") > executar (título "PLANO ...") > outra.
# Mensagem de transcrição conta na rodada pelo carimbo dela (ts), então uma executora que atravessa duas rodadas se divide.
set -euo pipefail
exec python3 -I - "$@" <<'PY'
import json, os, re, sqlite3, sys
from datetime import datetime, timedelta, timezone

SQL_PAPEL = """CASE WHEN s.orchestrator = 1 THEN 'orquestradora'
  WHEN es.papel IS NOT NULL THEN es.papel
  WHEN lower(s.title) LIKE '%integra%' THEN 'integradora'
  WHEN s.title LIKE 'PLANO %' THEN 'executar'
  ELSE 'outra' END"""
SQL_FAMILIA = "FROM session s LEFT JOIN effort_session es ON es.session_id = s.id WHERE (s.id IN ({m}) OR s.parent_id IN ({m}))"
SQL_TOKENS = """SELECT s.id AS sid, {papel} AS papel,
  COUNT(*) AS msgs, SUM(m.tokens_in + m.tokens_out + m.cache_read + m.cache_write_5m + m.cache_write_1h) AS total,
  SUM(m.tokens_in + m.tokens_out + m.cache_write_5m + m.cache_write_1h) AS fora_cache, SUM(m.cache_read) AS cache_read, SUM(m.cost_usd) AS usd
FROM cost_message m JOIN cost_link l ON l.session_ref = m.session_ref
JOIN session s ON s.id = l.session_id LEFT JOIN effort_session es ON es.session_id = s.id
WHERE (s.id IN ({m}) OR s.parent_id IN ({m})) AND m.ts > ? AND m.ts <= ? GROUP BY s.id"""
SQL_ACORDADA = """SELECT s.id AS sid, {papel} AS papel, json_extract(e.data, '$.cause') AS causa, COUNT(*) AS n
FROM session_event e JOIN session s ON s.id = e.session_id LEFT JOIN effort_session es ON es.session_id = s.id
WHERE e.type = 'status' AND json_extract(e.data, '$.previous') = 'parada' AND json_extract(e.data, '$.status') = 'ativa'
AND (s.id IN ({m}) OR s.parent_id IN ({m})) AND e.at > ? AND e.at <= ? GROUP BY s.id, causa"""
# Plano entregue = sessão de plano (título "PLANO ...", não integradora) encerrada dentro da janela. Antes do plano 94 o dono (ou a mãe)
# encerrava a executora depois de integrar, e o campo concluded quase nunca estava marcado: o encerramento é o proxy possível.
SQL_ENTREGUES = """SELECT COUNT(*) FROM session s WHERE s.parent_id IN ({m}) AND s.title LIKE 'PLANO %'
AND lower(s.title) NOT LIKE '%integra%' AND s.ended_at > ? AND s.ended_at <= ?"""

def iso(d): return d.strftime("%Y-%m-%dT%H:%M:%SZ")
def parse(t): return datetime.strptime(t[:19], "%Y-%m-%dT%H:%M:%S").replace(tzinfo=timezone.utc)

def lotes_gravados(arq):
    """Linhas 'AAAA-MM-DDTHH:MMZ | lote | rodada N | inicio=ISO fim=ISO' (plano 67/73) do COORDENACAO: {N: (ini, fim)}."""
    out = {}
    if not arq or not os.path.exists(arq): return out
    for l in open(arq, encoding="utf-8"):
        p = [x.strip() for x in l.split(" | ")]
        if len(p) < 4 or p[1] != "lote": continue
        n, i, f = re.fullmatch(r"rodada (\d+)", p[2]), re.search(r"inicio=(\S+)", p[3]), re.search(r"fim=(\S+)", p[3])
        if n and i and f: out[int(n[1])] = (i[1], f[1])
    return out

def args():
    a = {"db": None, "rodadas": None, "esforco": None, "mae": None, "de": None, "ate": None, "json": False, "consulta": False, "coordenacao": None}
    it = iter(sys.argv[1:])
    for k in it:
        if k in ("--json", "--consulta"): a[k[2:]] = True
        elif k in ("--db", "--rodadas", "--esforco", "--mae", "--de", "--ate", "--coordenacao"): a[k[2:]] = next(it, None) or sys.exit(f"{k} pede um valor")
        else: sys.exit(__doc__ or "uso: scripts/medir-orquestracao.sh --rodadas 6-8 | --esforco SLUG | --mae ID --de ISO --ate ISO")
    if not (a["rodadas"] or a["esforco"] or (a["mae"] and a["de"] and a["ate"])):
        a["rodadas"] = "6-8"
    return a

def consultas(m):
    marcas = ",".join("?" * len(m))
    return {k: v.format(papel=SQL_PAPEL, m=marcas) for k, v in (("tokens", SQL_TOKENS), ("acordadas", SQL_ACORDADA), ("entregues", SQL_ENTREGUES))}

def medir(db, maes, ini, fim):
    q = consultas(maes)
    r = {"de": ini, "ate": fim, "papeis": {}, "sessoes": {}}
    def papel(p): return r["papeis"].setdefault(p, {"sessoes": 0, "total": 0, "fora_cache": 0, "cache_read": 0, "usd": 0.0, "acordadas": 0, "acordadas_input_daemon": 0})
    for sid, p, msgs, total, fora, cr, usd in db.execute(q["tokens"], [*maes, *maes, ini, fim]):
        x = papel(p); x["sessoes"] += 1; x["total"] += total or 0; x["fora_cache"] += fora or 0; x["cache_read"] += cr or 0; x["usd"] += usd or 0
        r["sessoes"][sid] = {"papel": p, "total": total or 0, "fora_cache": fora or 0, "usd": round(usd or 0, 4)}
    for sid, p, causa, n in db.execute(q["acordadas"], [*maes, *maes, ini, fim]):
        x = papel(p); x["acordadas"] += n
        if causa == "input_sent": x["acordadas_input_daemon"] += n
    r["planos_entregues"] = db.execute(q["entregues"], [*maes, ini, fim]).fetchone()[0]
    r["total"] = {k: sum(x[k] for x in r["papeis"].values()) for k in ("sessoes", "total", "fora_cache", "cache_read", "usd", "acordadas", "acordadas_input_daemon")}
    nao_exec = sum(x["usd"] for p, x in r["papeis"].items() if p != "executar")
    r["usd_orquestracao"] = nao_exec  # tudo que não é executora: mãe, integradora, planejadora, cortadora, revisora, decisora
    n = r["planos_entregues"]
    r["usd_orquestracao_por_plano"] = nao_exec / n if n else None
    r["usd_total_por_plano"] = r["total"]["usd"] / n if n else None
    return r

def tabela(titulo, r):
    out = [f"### {titulo}", f"Janela: {r['de']} → {r['ate']} · planos entregues (planos encerrados) na janela: {r['planos_entregues']}", "",
           "| papel | sessões | tokens (total) | fora de cache | leitura de cache | custo US$ | acordada | (por input do daemon) |", "|---|--:|--:|--:|--:|--:|--:|--:|"]
    for p, x in sorted(r["papeis"].items(), key=lambda kv: -kv[1]["usd"]):
        out.append(f"| {p} | {x['sessoes']} | {x['total']:,} | {x['fora_cache']:,} | {x['cache_read']:,} | {x['usd']:.2f} | {x['acordadas']} | {x['acordadas_input_daemon']} |".replace(",", "."))
    t = r["total"]
    out.append(f"| **total** | {t['sessoes']} | {t['total']:,} | {t['fora_cache']:,} | {t['cache_read']:,} | {t['usd']:.2f} | {t['acordadas']} | {t['acordadas_input_daemon']} |".replace(",", "."))
    pp = lambda v: "—" if v is None else f"US$ {v:.2f}"
    out += ["", f"Orquestração (tudo menos executoras): US$ {r['usd_orquestracao']:.2f} · por plano entregue: {pp(r['usd_orquestracao_por_plano'])} · total por plano entregue: {pp(r['usd_total_por_plano'])}"]
    dec = [(s, v) for s, v in r["sessoes"].items() if v["papel"] in ("decisora", "decidir", "orquestradora", "integradora")]
    if dec:
        out.append("Tokens por sessão decisora (meta < 30.000 fora de cache): " + "; ".join(f"{v['papel']} {s[:13]} {v['fora_cache']:,}".replace(",", ".") for s, v in sorted(dec, key=lambda kv: -kv[1]["fora_cache"])[:8]))
    return "\n".join(out)

def main():
    a = args()
    base = os.environ.get("PODIUM_DATA_DIR") or os.path.expanduser("~/Library/Application Support/Podium")
    caminho = a["db"] or os.path.join(base, "mesa.db")
    if not os.path.exists(caminho): sys.exit(f"não achei o banco em {caminho}")
    db = sqlite3.connect(f"file:{caminho}?mode=ro", uri=True, timeout=10)
    db.execute("PRAGMA query_only = ON")
    if a["consulta"]:
        for k, v in consultas(["?"]).items(): print(f"-- {k}\n{v}\n")
        return
    resultados = []
    if a["rodadas"]:
        m = re.fullmatch(r"(\d+)(?:-(\d+))?", a["rodadas"]) or sys.exit("--rodadas N ou N-M")
        de, ate = int(m[1]), int(m[2] or m[1])
        integ = {}
        lotes = lotes_gravados(a["coordenacao"])
        for sid, titulo, parent, criada, fim in db.execute("SELECT id, title, parent_id, created_at, ended_at FROM session WHERE lower(title) LIKE '%integra%rodada %' AND ended_at IS NOT NULL ORDER BY created_at"):
            n = re.search(r"(?:rodada|lote) (\d+)", titulo.lower())
            if n: integ[int(n[1])] = (sid, parent, criada, fim)
        for n in range(de, ate + 1):
            if n not in integ: print(f"rodada {n}: sem integradora encerrada no banco (pulada)", file=sys.stderr); continue
            sid, mae, criada, fim = integ[n]
            ini = integ[n - 1][3] if (n - 1) in integ and integ[n - 1][1] == mae else iso(parse(criada) - timedelta(hours=6))
            if lotes.get(n): ini, fim = lotes[n]  # plano 67: o lote gravado manda
            else: print(f"rodada {n}: sem lote gravado no COORDENACAO; janela inferida pelo horário das integradoras", file=sys.stderr)
            resultados.append((f"rodada {n}", medir(db, [mae], ini, fim)))
    elif a["esforco"]:
        e = db.execute("SELECT id, orchestrator_id, created_at, updated_at FROM effort WHERE slug = ?", (a["esforco"],)).fetchone() or sys.exit("esforço não encontrado")
        # as sessões do esforço são filhas da orquestradora dele; a janela vai da criação ao último evento
        resultados.append((f"esforço {a['esforco']}", medir(db, [e[1]], e[2], iso(datetime.now(timezone.utc)) if not a["ate"] else a["ate"])))
    else:
        resultados.append(("janela", medir(db, a["mae"].split(","), a["de"], a["ate"])))
    if a["json"]: print(json.dumps({t: r for t, r in resultados}, ensure_ascii=False, indent=1)); return
    print("\n\n".join(tabela(t, r) for t, r in resultados))
    if len(resultados) > 1:
        soma = lambda f: sum(f(r) for _, r in resultados)
        n = soma(lambda r: r["planos_entregues"])
        print(f"\n### Soma das {len(resultados)} rodadas\nplanos entregues: {n} · orquestração US$ {soma(lambda r: r['usd_orquestracao']):.2f} · total US$ {soma(lambda r: r['total']['usd']):.2f} · acordadas {soma(lambda r: r['total']['acordadas'])}"
              + (f" · orquestração por plano entregue US$ {soma(lambda r: r['usd_orquestracao']) / n:.2f}" if n else ""))
main()
PY
