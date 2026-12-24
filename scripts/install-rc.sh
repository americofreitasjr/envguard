#!/bin/sh
# Instalação de teste do EnvGuard (doc 06 §23), para Linux, WSL e macOS:
# instala a versão mais nova, contando as versões candidatas (RC), como
# envguard-rc, separada da instalação principal (envguard).
#   curl -fsSL https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.sh | sh
# ENVGUARD_VERSION (ex.: v0.5.0-rc.3) fixa uma versão.
set -eu

repo="americofreitasjr/envguard"
fail() { echo "erro: $*" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || fail "curl não encontrado"

version="${ENVGUARD_VERSION:-}"
if [ -z "$version" ]; then
  # A lista do GitHub vem da mais nova para a mais antiga; vale a primeira
  # versão publicada que já traz este instalador.
  version=$(curl -fsSL "https://api.github.com/repos/$repo/releases?per_page=30" |
    awk '
      /"tag_name":/ { gsub(/.*"tag_name": *"|".*/, ""); tag = $0; draft = 0 }
      /"draft": *true/ { draft = 1 }
      /"name": *"install-rc\.sh"/ { if (tag != "" && !draft && !found) { print tag; found = 1 } }
    ') || fail "não foi possível consultar as versões no GitHub"
  [ -n "$version" ] || fail "nenhuma versão com a instalação de teste foi encontrada"
fi

echo "Instalação de teste do EnvGuard: $version"
curl -fsSL "https://github.com/$repo/releases/download/$version/install.sh" |
  ENVGUARD_VERSION="$version" ENVGUARD_INSTALACAO=teste sh
