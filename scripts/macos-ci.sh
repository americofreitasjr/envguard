#!/bin/sh
# Apoio do teste do macOS (.github/workflows/macos.yml, issue #38).
#
#   macos-ci.sh escolher    diz o que testar: testar=, nome= e sha=
#                           VERSAO: tag ou ramo; vazia, a tag mais nova
#   macos-ci.sh registrar   marca o commit e abre ou atualiza a issue da falha
#                           NOME, SHA e RESULTADO (o do job do teste)
#   macos-ci.sh avisar      antes de uma versão final: avisa se o teste da
#                           última versão não passou; nunca falha
#
# Usa o gh, com GH_TOKEN, e as variáveis do GitHub Actions.
set -eu

contexto="macOS"
titulo="macOS: o teste da versão falhou"
repo="${GITHUB_REPOSITORY:?}"

# estado do commit $1: success, failure ou vazio (nunca testado).
estado() {
  gh api "repos/$repo/commits/$1/statuses?per_page=100" \
    --jq "[.[] | select(.context == \"$contexto\")][0].state // \"\""
}

# a tag de versão mais nova, sem contar a tag $1.
ultima() {
  git for-each-ref --sort=-creatordate --format='%(refname:short)' 'refs/tags/v*' |
    grep -vxF -- "${1:-}" | head -n 1
}

case "${1:-}" in
escolher)
  nome="${VERSAO:-}"
  if [ -n "$nome" ]; then
    sha="$(git rev-parse --verify --quiet --end-of-options "refs/tags/$nome^{commit}" ||
      git rev-parse --verify --quiet --end-of-options "refs/remotes/origin/$nome^{commit}")" || {
      echo "::error::não há tag nem ramo com esse nome" >&2
      exit 1
    }
  else
    nome="$(ultima)"
    [ -n "$nome" ] || { echo "testar=nao"; exit 0; }
    sha="$(git rev-parse --verify "refs/tags/$nome^{commit}")"
  fi
  testar=sim
  if [ "${GITHUB_EVENT_NAME:-}" = schedule ] && [ -n "$(estado "$sha")" ]; then
    testar=nao
    echo "::notice::$nome já foi testada no macOS" >&2
  fi
  printf 'testar=%s\nnome=%s\nsha=%s\n' "$testar" "$nome" "$sha"
  ;;

registrar)
  link="${GITHUB_SERVER_URL:?}/$repo/actions/runs/${GITHUB_RUN_ID:?}"
  # Sem máquina, ou com a preparação interrompida, nenhum passo "Teste:" falha.
  falhas="$(gh api "repos/$repo/actions/runs/$GITHUB_RUN_ID/jobs?per_page=100" \
    --jq '[.jobs[].steps[]? | select((.name | startswith("Teste:")) and .conclusion == "failure")] | length')"
  if [ "$RESULTADO" = success ]; then
    novo=success texto="passou"
  elif [ "$falhas" -gt 0 ]; then
    novo=failure texto="falhou"
  else
    echo "::warning::o teste do macOS não chegou ao fim (sem máquina ou interrompido); nada foi marcado"
    exit 0
  fi
  gh api "repos/$repo/statuses/$SHA" -f state="$novo" -f context="$contexto" \
    -f description="$NOME $texto no macOS" -f target_url="$link" >/dev/null
  echo "$NOME $texto no macOS"

  aberta="$(gh api "repos/$repo/issues?state=open&creator=github-actions%5Bbot%5D&per_page=100" \
    --jq "[.[] | select(.title == \"$titulo\")][0].number // \"\"")"
  corpo="$NOME (\`$SHA\`) $texto no macOS: $link"
  if [ "$novo" = failure ] && [ -z "$aberta" ]; then
    gh api "repos/$repo/issues" -f title="$titulo" -f body="$corpo" >/dev/null
  elif [ -n "$aberta" ]; then
    gh api "repos/$repo/issues/$aberta/comments" -f body="$corpo" >/dev/null
  fi
  ;;

avisar)
  nome="$(ultima "${TAG:-}")"
  [ -n "$nome" ] || exit 0
  sha="$(git rev-parse --verify "refs/tags/$nome^{commit}")"
  case "$(estado "$sha" || true)" in
  success) echo "$nome passou no macOS" ;;
  failure) echo "::warning::$nome falhou no macOS; veja a issue antes de anunciar a versão" ;;
  *) echo "::warning::$nome ainda não foi testada no macOS; rode o workflow macOS à mão" ;;
  esac
  ;;

*)
  echo "uso: macos-ci.sh escolher | registrar | avisar" >&2
  exit 2
  ;;
esac
