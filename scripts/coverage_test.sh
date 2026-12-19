#!/bin/sh
# Testes de scripts/coverage.sh com um perfil e pisos fixos, sem rodar os
# testes Go. Uso: sh scripts/coverage_test.sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
script="$root/scripts/coverage.sh"
module=$(cd "$root" && go list -m)

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

# Perfil fixo:
#   internal/a: 3 de 4 instruções = 75,0% (o bloco repetido conta uma vez,
#               coberto porque uma das ocorrências rodou)
#   internal/b: 2 de 3 instruções = 66,7%
#   total: 5 de 7 = 71,4%
profile="$tmp/perfil.out"
cat >"$profile" <<PERFIL
mode: set
$module/internal/a/a.go:1.1,2.2 2 1
$module/internal/a/a.go:3.1,4.2 1 0
$module/internal/a/a.go:3.1,4.2 1 1
$module/internal/a/a.go:5.1,6.2 1 0
$module/internal/b/b.go:1.1,2.2 2 1
$module/internal/b/b.go:3.1,4.2 1 0
PERFIL

fails=0
n=0

# check nome código-esperado conteúdo-dos-pisos [texto-esperado]
check() {
	name=$1 want=$2 floors=$3 text=${4:-}
	n=$((n + 1))
	printf '%s\n' "$floors" >"$tmp/pisos.txt"
	set +e
	out=$(sh "$script" -p "$profile" -f "$tmp/pisos.txt" 2>&1)
	got=$?
	set -e
	if [ "$got" -ne "$want" ]; then
		echo "FALHOU  $name: saída $got, esperado $want"
		printf '%s\n' "$out" | sed 's/^/        /'
		fails=$((fails + 1))
		return
	fi
	if [ -n "$text" ] && ! printf '%s\n' "$out" | grep -qF -- "$text"; then
		echo "FALHOU  $name: a saída não tem \"$text\""
		printf '%s\n' "$out" | sed 's/^/        /'
		fails=$((fails + 1))
		return
	fi
	echo "ok      $name"
}

check "piso igual à cobertura passa" 0 "internal/a 75
internal/b 66.7
total 71.4" "ok      internal/a"
check "piso maior que a cobertura do pacote falha" 1 "internal/a 75.1" "FALHOU  internal/a"
check "piso maior que o total falha" 1 "total 71.5" "FALHOU  total"
check "pacote sem dados falha" 1 "internal/a 10
internal/naoexiste 10" "sem dados de cobertura"
check "piso menor passa" 0 "internal/b 50
total 70"
check "bloco repetido conta uma vez" 0 "internal/a 75" "internal/a                    75.0%"
check "arquivo só com comentários falha" 1 "# nada aqui" "Nenhum piso definido"
check "linha inválida falha" 1 "internal/a" "Linha inválida"

# Erros de uso saem com 2.
n=$((n + 1))
set +e
sh "$script" -x >/dev/null 2>&1
got=$?
sh "$script" -p "$profile" -f "$tmp/nao-existe.txt" >/dev/null 2>&1
got2=$?
: >"$tmp/vazio.out"
printf 'total 1\n' >"$tmp/pisos.txt"
sh "$script" -p "$tmp/vazio.out" -f "$tmp/pisos.txt" >/dev/null 2>&1
got3=$?
set -e
if [ "$got" -eq 2 ] && [ "$got2" -eq 2 ] && [ "$got3" -eq 2 ]; then
	echo "ok      erros de uso saem com 2"
else
	echo "FALHOU  erros de uso: opção $got, pisos ausentes $got2, perfil vazio $got3; esperado 2"
	fails=$((fails + 1))
fi

echo
if [ "$fails" -ne 0 ]; then
	echo "$fails de $n testes de coverage.sh falharam."
	exit 1
fi
echo "$n testes de coverage.sh passaram."
