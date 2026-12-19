#!/bin/sh
# Piso de cobertura de testes.
#
# Roda `go test -coverprofile` em todos os pacotes, mostra a cobertura total e
# a de cada pacote, e falha se o total ou algum pacote listado em
# scripts/coverage-floors.txt ficar abaixo do seu piso.
#
# Uso:
#   sh scripts/coverage.sh                 # roda os testes e confere os pisos
#   sh scripts/coverage.sh -p perfil.out   # confere um perfil já gerado
#   sh scripts/coverage.sh -f pisos.txt    # usa outro arquivo de pisos
#
# Formato do arquivo de pisos: uma linha "pacote piso" por pacote, com o
# caminho relativo ao módulo (internal/request) ou "total"; linhas com # são
# comentários. O piso é um percentual (pode ter casa decimal); a cobertura é
# comparada com uma casa decimal, como aparece na saída.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
floors="$root/scripts/coverage-floors.txt"
profile=""

while [ $# -gt 0 ]; do
	case "$1" in
	-p) profile=$2; shift 2 ;;
	-f) floors=$2; shift 2 ;;
	-h | --help) sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
	*) echo "coverage.sh: opção desconhecida: $1" >&2; exit 2 ;;
	esac
done

if [ ! -f "$floors" ]; then
	echo "coverage.sh: arquivo de pisos não encontrado: $floors" >&2
	exit 2
fi

cd "$root"
module=$(go list -m)

tmp=""
if [ -z "$profile" ]; then
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT INT TERM
	profile="$tmp/coverage.out"
	go test -count=1 -coverprofile="$profile" ./...
fi

if [ ! -s "$profile" ]; then
	echo "coverage.sh: perfil de cobertura vazio: $profile" >&2
	exit 2
fi

# Lê o perfil (blocos "arquivo:linhas instruções contagem"), agrega por pacote
# e confere os pisos. Um bloco repetido conta uma vez, coberto se alguma das
# ocorrências foi executada.
awk -v module="$module/" -v floorsfile="$floors" '
function pct(c, t) { return t > 0 ? 100 * c / t : 0 }
FNR == 1 && /^mode:/ { next }
{
	split($1, part, ":")
	file = part[1]
	pkg = file
	sub(/\/[^\/]*$/, "", pkg)
	if (index(pkg, module) == 1) pkg = substr(pkg, length(module) + 1)
	else if (pkg "/" == module) pkg = "."
	key = $1
	if (!(key in stmts)) {
		stmts[key] = $2
		blockpkg[key] = pkg
		seen[pkg] = 1
	}
	if ($3 > 0) hit[key] = 1
}
END {
	for (k in stmts) {
		p = blockpkg[k]
		total[p] += stmts[k]
		alltotal += stmts[k]
		if (k in hit) { covered[p] += stmts[k]; allcovered += stmts[k] }
	}
	n = 0
	for (p in seen) names[++n] = p
	for (i = 2; i <= n; i++) {
		v = names[i]
		for (j = i - 1; j >= 1 && names[j] > v; j--) names[j + 1] = names[j]
		names[j + 1] = v
	}
	print ""
	print "Cobertura por pacote:"
	for (i = 1; i <= n; i++)
		printf "  %-28s %5.1f%%\n", names[i], pct(covered[names[i]], total[names[i]])
	all = pct(allcovered, alltotal)
	printf "  %-28s %5.1f%%\n", "total", all
	print ""

	fail = 0
	checked = 0
	while ((getline line < floorsfile) > 0) {
		sub(/#.*/, "", line)
		sub(/^[ \t]+/, "", line)
		if (split(line, f, /[ \t]+/) < 2) {
			if (line ~ /[^ \t]/) { printf "Linha inválida em %s: %s\n", floorsfile, line; fail = 1 }
			continue
		}
		name = f[1]; floor = f[2] + 0
		checked++
		if (name == "total") got = all
		else if (name in seen) got = pct(covered[name], total[name])
		else { printf "FALHOU  %-28s sem dados de cobertura (piso %.1f%%)\n", name, floor; fail = 1; continue }
		got = sprintf("%.1f", got) + 0
		if (got < floor) {
			printf "FALHOU  %-28s %5.1f%% < piso %.1f%%\n", name, got, floor
			fail = 1
		} else {
			printf "ok      %-28s %5.1f%% >= piso %.1f%%\n", name, got, floor
		}
	}
	close(floorsfile)
	if (checked == 0) { print "Nenhum piso definido em " floorsfile; fail = 1 }
	if (fail) {
		print ""
		print "A cobertura ficou abaixo do piso. Escreva testes para o código novo ou alterado."
		exit 1
	}
	print ""
	print "Cobertura dentro dos pisos."
}
' "$profile"
