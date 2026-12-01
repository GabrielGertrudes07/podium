#!/usr/bin/env python3
"""Composição do custo por categoria a partir das capturas do cost-xray (plano 23).

Uso: lab_tokens_xray.py <pasta .cost-xray/sessions/claude> [rótulo=<prefixo-do-projeto> ...]
Cada sessão capturada vira um bloco (o 'project' do xray é a pasta da execução, ex.: .../runs/base__achar__x1).
Lê só summary.json (contagens de tokens e US$ por categoria); nunca abre raw.jsonl, que tem o conteúdo dos prompts.
"""
import glob
import json
import os
import sys


def blocos(raiz):
    roll = json.load(open(os.path.join(raiz, "_rollup.json")))
    for sid, meta in sorted(roll["sessions"].items(), key=lambda kv: kv[1]["project"]):
        s = json.load(open(os.path.join(raiz, sid, "summary.json")))
        yield os.path.basename(meta["project"]), s


def tabela(nome, s):
    cols = s["columns"]
    print(f"\n### {nome} — {s['n_turns']} chamadas, US$ {s['bill']:.4f}")
    print(f"cache lido {cols['cached']:,.0f} · cache escrito {cols['rewrote']:,.0f} · entrada nova {cols['fresh']:,.0f} · saída {cols['output']:,.0f} tokens\n")
    print("| categoria | tokens (soma das chamadas) | US$ | % do custo | cache lido US$ | cache escrito US$ | saída US$ |")
    print("|---|---:|---:|---:|---:|---:|---:|")
    cats = sorted(s["by_category"].items(), key=lambda kv: -kv[1]["usd"])
    for nome_cat, c in cats:
        print(f"| {nome_cat.replace('|', ' › ')} | {c['tokens']:,.0f} | {c['usd']:.4f} | {100 * c['usd'] / s['bill']:.1f}% | "
              f"{c['cached_usd']:.4f} | {c['rewrote_usd']:.4f} | {c['output_usd']:.4f} |")


if __name__ == "__main__":
    if len(sys.argv) < 2:
        print(__doc__)
        sys.exit(2)
    for nome, s in blocos(sys.argv[1]):
        tabela(nome, s)
