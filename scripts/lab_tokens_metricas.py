#!/usr/bin/env python3
"""Métricas de uma execução do laboratório de tokens (plano 23).

Lê o JSON de `claude -p --output-format json` e o transcript da sessão (em <config>/projects/**/<session>.jsonl)
e grava metricas.json: custo (do próprio claude, preço de lista), chamadas à API, contexto máximo
(entrada + cache lido + cache escrito da maior chamada), tokens por tipo e chamadas de ferramenta por nome.

Uso:
  lab_tokens_metricas.py run <pasta-da-execucao> <config-dir>
  lab_tokens_metricas.py resumo <pasta-dos-resultados>   # tabela por braço e tarefa (média das execuções)
Só biblioteca padrão.
"""
import glob
import json
import os
import sys
from collections import Counter, defaultdict


# US$ por milhão de tokens: (entrada, saída, cache escrito 5 min, cache lido).
PRECOS = {
    "claude-sonnet-5-5": (2, 10, 2.5, 0.1),
    "claude-opus-5-5": (4, 20, 5, 0.2),
    "claude-haiku-5-5": (0.1, 0.5, 0.125, 0.01),
}


def custo_de(usos, preco, primeira_quente):
    """Custo recalculado das chamadas. primeira_quente=True reprecifica o cache ESCRITO da 1ª chamada como cache LIDO:
    é o que a execução custaria com o prefixo estático (sistema + ferramentas) já quente, como numa sessão longa. Tira da
    comparação o acaso de o cache de 5 min ter esfriado entre uma execução e a seguinte."""
    t = 0.0
    for i, u in enumerate(usos):
        w = u.get("cache_creation_input_tokens", 0)
        r = u.get("cache_read_input_tokens", 0)
        if i == 0 and primeira_quente:
            r, w = r + w, 0
        t += (u.get("input_tokens", 0) * preco[0] + u.get("output_tokens", 0) * preco[1] + w * preco[2] + r * preco[3]) / 1e6
    return t


def ler_resultado(pasta):
    with open(os.path.join(pasta, "saida.json"), encoding="utf-8") as f:
        return json.load(f)


def achar_transcript(config, session_id):
    for p in glob.glob(os.path.join(config, "projects", "*", session_id + ".jsonl")):
        return p
    return None


def metricas_run(pasta, config):
    out = ler_resultado(pasta)
    m = {
        "custo_usd": out.get("total_cost_usd", 0.0),
        "turnos": out.get("num_turns"),
        "duracao_s": round((out.get("duration_ms") or 0) / 1000, 1),
        "erro": bool(out.get("is_error")),
        "session_id": out.get("session_id"),
    }
    chamadas = {}  # id da mensagem -> usage (a última vence: o stream repete a mensagem)
    ferramentas = Counter()
    bytes_saida_ferramentas = 0
    tp = achar_transcript(config, out.get("session_id", ""))
    if tp:
        with open(tp, encoding="utf-8") as f:
            for linha in f:
                try:
                    e = json.loads(linha)
                except ValueError:
                    continue
                msg = e.get("message") or {}
                if e.get("type") == "assistant" and msg.get("usage"):
                    chamadas[msg.get("id") or e.get("uuid")] = msg["usage"]
                    for b in msg.get("content") or []:
                        if isinstance(b, dict) and b.get("type") == "tool_use":
                            ferramentas[b.get("name", "?")] += 1
                if e.get("type") == "user":
                    c = msg.get("content")
                    if isinstance(c, list):
                        for b in c:
                            if isinstance(b, dict) and b.get("type") == "tool_result":
                                cc = b.get("content")
                                if isinstance(cc, str):
                                    bytes_saida_ferramentas += len(cc.encode("utf-8"))
                                elif isinstance(cc, list):
                                    for x in cc:
                                        if isinstance(x, dict) and x.get("type") == "text":
                                            bytes_saida_ferramentas += len(x.get("text", "").encode("utf-8"))
    usos = list(chamadas.values())  # dict mantém a ordem de inserção = ordem das chamadas
    modelo = next(iter(out.get("modelUsage") or {}), "claude-sonnet-5-5")
    preco = PRECOS.get(modelo, PRECOS["claude-sonnet-5-5"])
    m["custo_calc_usd"] = round(custo_de(usos, preco, False), 5)
    m["custo_quente_usd"] = round(custo_de(usos, preco, True), 5)
    ctx = [(u.get("input_tokens", 0) + u.get("cache_read_input_tokens", 0) + u.get("cache_creation_input_tokens", 0)) for u in chamadas.values()]
    m["chamadas"] = len(chamadas)
    m["contexto_max"] = max(ctx) if ctx else 0
    m["primeiro_contexto"] = ctx[0] if ctx else 0
    m["tok_entrada"] = sum(u.get("input_tokens", 0) for u in chamadas.values())
    m["tok_saida"] = sum(u.get("output_tokens", 0) for u in chamadas.values())
    m["tok_cache_lido"] = sum(u.get("cache_read_input_tokens", 0) for u in chamadas.values())
    m["tok_cache_escrito"] = sum(u.get("cache_creation_input_tokens", 0) for u in chamadas.values())
    m["ferramentas"] = dict(ferramentas)
    m["bytes_saida_ferramentas"] = bytes_saida_ferramentas
    pf = os.path.join(pasta, "passou.txt")
    m["passou"] = open(pf).read().strip() == "1" if os.path.exists(pf) else None
    with open(os.path.join(pasta, "metricas.json"), "w", encoding="utf-8") as f:
        json.dump(m, f, ensure_ascii=False, indent=1)
    return m


def media(xs):
    xs = [x for x in xs if x is not None]
    return sum(xs) / len(xs) if xs else 0.0


def resumo(raiz):
    grupos = defaultdict(list)
    for mp in sorted(glob.glob(os.path.join(raiz, "*", "metricas.json"))):
        nome = os.path.basename(os.path.dirname(mp))  # braco__tarefa__n
        partes = nome.split("__")
        if len(partes) != 3:
            continue
        with open(mp, encoding="utf-8") as f:
            grupos[(partes[0], partes[1])].append(json.load(f))
    print("| braço | tarefa | n | US$/tarefa (média) | US$ com cache quente | chamadas | contexto máx | 1º contexto | tool_result (KB) | aprovação |")
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---|")
    for (braco, tarefa), ms in sorted(grupos.items()):
        ok = sum(1 for m in ms if m.get("passou"))
        print(f"| {braco} | {tarefa} | {len(ms)} | {media([m['custo_usd'] for m in ms]):.3f} | {media([m['custo_quente_usd'] for m in ms]):.3f} | {media([m['chamadas'] for m in ms]):.1f} | "
              f"{media([m['contexto_max'] for m in ms]):,.0f} | {media([m['primeiro_contexto'] for m in ms]):,.0f} | "
              f"{media([m['bytes_saida_ferramentas'] for m in ms]) / 1024:.1f} | {ok}/{len(ms)} |")
    print()
    print("| braço | n | US$ total | US$/tarefa | US$ com cache quente | chamadas | contexto máx | aprovação |")
    print("|---|---:|---:|---:|---:|---:|---:|---|")
    por_braco = defaultdict(list)
    for (braco, _), ms in grupos.items():
        por_braco[braco] += ms
    for braco, ms in sorted(por_braco.items()):
        ok = sum(1 for m in ms if m.get("passou"))
        print(f"| {braco} | {len(ms)} | {sum(m['custo_usd'] for m in ms):.2f} | {media([m['custo_usd'] for m in ms]):.3f} | "
              f"{media([m['custo_quente_usd'] for m in ms]):.3f} | {media([m['chamadas'] for m in ms]):.1f} | {media([m['contexto_max'] for m in ms]):,.0f} | {ok}/{len(ms)} |")


if __name__ == "__main__":
    if len(sys.argv) >= 4 and sys.argv[1] == "run":
        print(json.dumps(metricas_run(sys.argv[2], sys.argv[3]), ensure_ascii=False))
    elif len(sys.argv) >= 3 and sys.argv[1] == "resumo":
        resumo(sys.argv[2])
    else:
        print(__doc__)
        sys.exit(2)
