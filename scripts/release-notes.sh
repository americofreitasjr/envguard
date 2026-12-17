#!/bin/sh
# Imprime as notas de versão de uma tag, tiradas do CHANGELOG.md, no formato
# das notas de release do GitHub. Sai com erro se a versão não tiver seção:
# nenhum release sai sem notas.
#   scripts/release-notes.sh v0.4.0
# Um pré-lançamento (v0.5.0-rc.1) usa a própria seção, ou a da versão final.
set -eu
tag="${1:?uso: release-notes.sh vX.Y.Z}"
file="${2:-CHANGELOG.md}"

section() {
	awk -v v="$1" '
		/^## v/ { inside = ($2 == v) ; next }
		inside { sub(/^###/, "##"); print }
	' "$file"
}

notes=$(section "$tag")
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	base="${tag%%-*}"
	[ "$base" != "$tag" ] && notes=$(section "$base")
fi
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	echo "erro: $file não tem a seção \"## $tag\"; escreva as notas de versão antes de criar a tag" >&2
	exit 1
fi
if ! printf '%s\n' "$notes" | grep -q '^## O que mudou'; then
	echo "erro: a seção \"## $tag\" do $file precisa de \"### O que mudou\"" >&2
	exit 1
fi
printf '%s\n' "$notes" | sed -e '/./,$!d' | sed -e :a -e '/^\n*$/{$d;N;ba' -e '}'
