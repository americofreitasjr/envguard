#!/bin/sh
# Instalador do EnvGuard para Linux, WSL e macOS.
#   curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
# Variáveis opcionais: ENVGUARD_VERSION (ex.: v0.1.2; padrão: última) e
# ENVGUARD_INSTALL_DIR (padrão: ~/.local/bin). Não usa sudo.
set -eu

repo="americofreitasjr/envguard"
version="${ENVGUARD_VERSION:-latest}"
dir="${ENVGUARD_INSTALL_DIR:-$HOME/.local/bin}"

fail() { echo "erro: $*" >&2; exit 1; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "sistema não suportado: $(uname -s) (no Windows, use install.ps1)" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) fail "arquitetura não suportada: $(uname -m)" ;;
esac

if [ "$version" = latest ]; then
  base="https://github.com/$repo/releases/latest/download"
else
  base="https://github.com/$repo/releases/download/$version"
fi
bin="envguard-$os-$arch"

command -v curl >/dev/null 2>&1 || fail "curl não encontrado"
if command -v sha256sum >/dev/null 2>&1; then sha() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
else fail "sha256sum ou shasum não encontrado"; fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Baixando $bin ($version)..."
curl -fsSL -o "$tmp/$bin" "$base/$bin" || fail "download falhou: $base/$bin"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || fail "download falhou: $base/SHA256SUMS"

want=$(awk -v f="$bin" '$2 == f || $2 == "*"f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || fail "$bin não está no SHA256SUMS"
got=$(sha "$tmp/$bin")
[ "$want" = "$got" ] || fail "hash não confere para $bin (esperado $want, obtido $got)"
echo "Hash SHA-256 conferido."

mkdir -p "$dir"
chmod 0755 "$tmp/$bin"
mv "$tmp/$bin" "$dir/envguard"
echo "Instalado em $dir/envguard"
"$dir/envguard" version

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo
     echo "aviso: $dir não está no PATH. Adicione ao seu ~/.bashrc ou ~/.zshrc:"
     echo "  export PATH=\"$dir:\$PATH\"" ;;
esac
echo
echo "Próximo passo (fora do agente de IA): envguard setup --email voce@gmail.com --client-file <client_secret.json>"
