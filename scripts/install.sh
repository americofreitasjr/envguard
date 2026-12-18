#!/bin/sh
# Instalador do EnvGuard para Linux, WSL e macOS.
#   curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
# Variáveis opcionais: ENVGUARD_VERSION (ex.: v0.1.2; padrão: última) e
# ENVGUARD_INSTALL_DIR (padrão: ~/.local/bin). Não usa sudo.
# A instalação de teste (doc 06 §23) usa install-rc.sh, que chama este
# instalador com ENVGUARD_INSTALACAO=teste: comando envguard-rc, separado do
# envguard.
set -eu

repo="americofreitasjr/envguard"
version="${ENVGUARD_VERSION:-latest}"
dir="${ENVGUARD_INSTALL_DIR:-$HOME/.local/bin}"
if [ "${ENVGUARD_INSTALACAO:-}" = teste ]; then
  cmd=envguard-rc; nome="EnvGuard RC"; instalador=install-rc
else
  cmd=envguard; nome=EnvGuard; instalador=install
fi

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
mv "$tmp/$bin" "$dir/$cmd"
echo "Instalado em $dir/$cmd"
"$dir/$cmd" version

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo
     echo "aviso: $dir não está no PATH. Adicione ao seu ~/.bashrc ou ~/.zshrc:"
     echo "  export PATH=\"$dir:\$PATH\"" ;;
esac
# ---- seção 19: avisos de aprovação (doc 06 §19.6) ----
# No Linux com área de trabalho (fora do WSL, que usa os avisos do Windows): o
# ícone do escudo para os avisos do notify-send e um lançador que abre a home no
# menu de aplicativos. O Desinstalar da home apaga os dois.
if [ "$os" = linux ] && ! grep -qi microsoft /proc/version 2>/dev/null; then
  icons="$HOME/.local/share/icons/hicolor/128x128/apps"
  apps="$HOME/.local/share/applications"
  if mkdir -p "$icons" "$apps" && "$dir/$cmd" __icone png "$icons/$cmd.png" 2>/dev/null; then
    cat > "$apps/$cmd.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=$nome
Comment=Home do $nome no navegador
Exec="$dir/$cmd" home
Icon=$cmd
Terminal=false
Categories=Utility;Security;
EOF
    echo "Atalho $nome criado no menu de aplicativos."
  fi
fi
# ---- fim da seção 19 ----

echo
if "$dir/$cmd" __info-publica 2>/dev/null | grep -q '"configurado":true'; then
  configurado=1
  echo "Este computador já está configurado. Para abrir a home: $cmd"
else
  configurado=""
  echo "Próximo passo (fora do agente de IA): $cmd setup"
fi

# §20 (doc 06): o Windows e o WSL do mesmo computador sao duas instalacoes,
# cada uma com a sua chave. Dentro do WSL, orienta sobre o lado Windows; fora
# do WSL, nao fala de Windows. So le nomes de arquivo; nada e copiado.
if [ -n "${WSL_DISTRO_NAME:-}" ]; then
  winexe=""
  if command -v cmd.exe >/dev/null 2>&1 && command -v wslpath >/dev/null 2>&1; then
    # cmd.exe reclama de pasta atual do Linux; roda a partir de /mnt/c.
    lad=$( (cd /mnt/c 2>/dev/null || :; cmd.exe /c echo %LOCALAPPDATA% 2>/dev/null) | tr -d '\r') || lad=""
    case "$lad" in
      [A-Za-z]:\\*) winexe="$(wslpath -u "$lad" 2>/dev/null)/Programs/$cmd/$cmd.exe" ;;
    esac
  fi
  echo
  if [ -n "$winexe" ] && [ -f "$winexe" ]; then
    echo "Este é o WSL ($WSL_DISTRO_NAME). O $nome do Windows já está instalado neste computador."
    [ -n "${configurado:-}" ] || echo "Próximo passo, aqui no WSL: $cmd (oferece usar o mesmo cofre do Windows)."
  else
    echo "Este é o WSL ($WSL_DISTRO_NAME). Para projetos do Windows, instale também no Windows (no PowerShell):"
    # A dica instala o mesmo tipo e a mesma versão deste lado.
    if [ "$version" = latest ] || [ "$instalador" = install-rc ]; then
      echo "  irm $base/$instalador.ps1 | iex"
    else
      echo "  \$env:ENVGUARD_VERSION='$version'; irm $base/$instalador.ps1 | iex"
    fi
  fi
fi
