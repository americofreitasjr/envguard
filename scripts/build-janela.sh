#!/bin/sh
# Compila o programa da janela (doc 06 §39.2, decisão 86): envguard-janela,
# feito com o Wails v2, num módulo Go próprio (janela/).
#
#   sh scripts/build-janela.sh <os> <arch> <saída> [versão]
#
# Windows: sem CGO, compila de qualquer sistema.
# Linux: com CGO, na própria máquina, com libwebkit2gtk-4.1-dev e pkg-config.
# macOS: com CGO, num Mac (arch amd64 ou arm64).
set -eu
os="$1"; arch="$2"; out="$3"; version="${4:-dev}"
tags="desktop,production"
ldflags="-s -w -X main.version=${version}"
cgo=1
case "$os" in
  windows) cgo=0; ldflags="$ldflags -H windowsgui" ;;
  linux) tags="$tags,webkit2_41" ;;
  darwin)
    # O runner do macOS é ARM: para o Intel (amd64), o clang precisa da
    # arquitetura certa, senão o link mistura as duas.
    # O Wails usa UTType, do framework UniformTypeIdentifiers, que o Xcode
    # novo não liga sozinho.
    fw="-framework UniformTypeIdentifiers"
    case "$arch" in
      amd64) export CC="clang -arch x86_64" CGO_CFLAGS="-arch x86_64" CGO_LDFLAGS="-arch x86_64 $fw" ;;
      arm64) export CC="clang -arch arm64" CGO_LDFLAGS="$fw" ;;
    esac ;;
  *) echo "sistema não suportado: $os" >&2; exit 2 ;;
esac
case "$out" in /*) ;; *) out="$(pwd)/$out" ;; esac
cd "$(dirname "$0")/../janela"
CGO_ENABLED="$cgo" GOOS="$os" GOARCH="$arch" go build -trimpath -tags "$tags" -ldflags "$ldflags" -o "$out" .
