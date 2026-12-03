#!/usr/bin/env bash
# Plano 191: suíte de avaliação do harness (orquestração do Podium) sem agente real.
# Roda os testes de cada caso (daemon fake em pasta temporária: PODIUM_DATA_DIR=$(mktemp -d), nunca a pasta real nem o launchd)
# e grava .podium/harness.json com passou | falhou | não rodou por caso (nunca "passou" sem o teste ter rodado e passado).
# NÃO faz parte do preflight (o custo de tempo fica em harness.json: duracao_s). Uso: scripts/avaliar-harness.sh
# Variáveis: RACE=0 desliga o -race. Sai 0 se nenhum caso falhou; 1 se algum falhou; "não rodou" não reprova (é declarado).
set -uo pipefail

RAIZ="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SAIDA="${HARNESS_JSON:-$RAIZ/.podium/harness.json}"
mkdir -p "$(dirname "$SAIDA")"
DADOS="$(mktemp -d /tmp/pdharnessXXXX)"
BRUTO="$(mktemp /tmp/pdharness-jsonXXXX)"
trap 'rm -rf "$DADOS"; [ -n "${HARNESS_MANTER:-}" ] || rm -f "$BRUTO"' EXIT
export PODIUM_DATA_DIR="$DADOS" # os testes usam t.TempDir; a variável garante que nada aponte para a pasta real
unset PODIUM_SOB_LAUNCHD

RACE_FLAG="-race"
[ "${RACE:-1}" = "0" ] && RACE_FLAG=""

# caso | pacote | regex dos testes | motivo se não houver teste
CASOS=(
  "1#handoff obsoleto: o prompt de retomada manda conferir git e PR#./internal/session#^TestHarnessCaso1#"
  "2#retomada pós-rotação: plano+ESTADO na sucessora; avisos da mãe sem perder nem repetir#./internal/session#^TestHarnessCaso2#"
  "3#pausa respeitada: hooks mortos/estado desconhecido retêm o aviso e nada é digitado#./internal/session#^(TestMaePresaEmAtivaNaoRecebeTeclaNenhumaEOAvisoFicaRetido|TestHooksMortosNuncaDigitamNoTerminalDaMae)\$#"
  "4#conflito de recurso: duas executoras no mesmo recurso não rodam juntas (plano 190)#./internal/ciclo#^TestRegrasDePlanoComRecursosEDependencias\$#"
  "5#decisora que não decide em 20 min é encerrada e a mãe é avisada#./internal/ciclo#^(TestDecisoraParadaSemConcluirNaoTravaAFila|TestDecisoraQueConcluiNoPrazoNaoViraSemDecisao)\$#"
  "6#limite_conta + mover_conta: a sessão continua sozinha na conta nova#./internal/session#^TestHarnessCaso6#"
)

INICIO=$(date +%s)
: > "$BRUTO"
cd "$RAIZ/daemon" || exit 2
for linha in "${CASOS[@]}"; do
  IFS='#' read -r n _desc pacote regex _motivo <<<"$linha"
  # -list diz se há teste com o nome; sem teste o caso fica como declarado ("não rodou" com motivo), nunca "passou"
  lista="$(go test "$pacote" -list "$regex" 2>/dev/null)"
  if ! grep -q '^Test' <<<"$lista"; then
    printf '{"Action":"sem-teste","Caso":%s}\n' "$n" >>"$BRUTO"
    continue
  fi
  # shellcheck disable=SC2086
  go test $RACE_FLAG -count=1 -json -run "$regex" "$pacote" 2>&1 | sed "s/^{/{\"Caso\":$n,/" >>"$BRUTO"
done
FIM=$(date +%s)

CASOS_TXT="$(printf '%s\n' "${CASOS[@]}")"
CASOS_TXT="$CASOS_TXT" DURACAO=$((FIM - INICIO)) python3 -I - "$BRUTO" "$SAIDA" <<'PY'
import json, os, sys, datetime
bruto, saida = sys.argv[1], sys.argv[2]
casos = {}
for l in os.environ["CASOS_TXT"].splitlines():
    n, desc, pacote, regex, motivo = l.split("#", 4)
    casos[int(n)] = {"caso": int(n), "descricao": desc, "pacote": pacote, "testes": {}, "motivo": motivo, "saida": []}
for l in open(bruto, errors="replace"):
    try:
        e = json.loads(l)
    except ValueError:
        continue
    c = casos.get(e.get("Caso"))
    if c is None:
        continue
    if e.get("Action") == "sem-teste":
        c["sem_teste"] = True
    t = e.get("Test")
    if t and e.get("Action") in ("pass", "fail", "skip"):
        c["testes"][t] = e["Action"]
        c.setdefault("duracao_s", 0.0)
        if "/" not in t:
            c["duracao_s"] = round(c["duracao_s"] + float(e.get("Elapsed", 0)), 2)
    if e.get("Action") == "output" and e.get("Test") and ("FAIL" in e.get("Output", "") or "harness_test" in e.get("Output", "")):
        c["saida"].append(e["Output"].strip()[:400])
    if e.get("Action") == "fail" and not t:
        c["pacote_falhou"] = True
resultado = []
for n in sorted(casos):
    c = casos[n]
    raiz = {k: v for k, v in c["testes"].items() if "/" not in k}
    if c.get("sem_teste") or not raiz:
        if c["motivo"]:
            status, motivo = "não rodou", c["motivo"]  # declarado de propósito (ex.: depende de outro plano)
        else:  # o teste existe mas não produziu resultado (não compilou, sumiu): é defeito da suíte, não "não rodou" inocente
            status, motivo = "falhou", "o pacote não compilou ou os testes não produziram resultado"
    elif any(v == "fail" for v in c["testes"].values()):
        status, motivo = "falhou", "; ".join(c["saida"][:3])
    elif any(v == "skip" for v in raiz.values()):
        status, motivo = "não rodou", "teste pulado (t.Skip)"
    else:
        status, motivo = "passou", ""
    resultado.append({"caso": n, "descricao": c["descricao"], "status": status, "testes": sorted(raiz), "motivo": motivo, "duracao_s": c.get("duracao_s", 0)})
doc = {"gerado_em": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"), "duracao_s": int(os.environ["DURACAO"]), "casos": resultado,
       "resumo": {s: sum(1 for r in resultado if r["status"] == s) for s in ("passou", "falhou", "não rodou")}}
open(saida, "w").write(json.dumps(doc, ensure_ascii=False, indent=2) + "\n")
for r in resultado:
    print(f"caso {r['caso']}: {r['status']:10} {r['descricao']}" + (f"  [{r['motivo']}]" if r["motivo"] else ""))
print(f"resumo {doc['resumo']} em {doc['duracao_s']} s -> {saida}")
sys.exit(1 if doc["resumo"]["falhou"] else 0)
PY
