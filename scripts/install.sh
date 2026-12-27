#!/bin/sh
# Instalador do EnvGuard para Linux, WSL e macOS.
#   curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
# Variáveis opcionais: ENVGUARD_VERSION (ex.: v0.1.2; padrão: última),
# ENVGUARD_INSTALL_DIR (padrão: ~/.local/bin) e ENVGUARD_NO_MODIFY_PATH=1 (não
# pergunta se acrescenta a pasta ao PATH). Não usa sudo.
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

# ---- seção 42: atalho eg (doc 06 §42) ----
# O mesmo comando com um nome curto: eg (eg-rc na instalação de teste). Só se o
# nome estiver livre; um eg de outro programa fica como está. O link segue as
# atualizações, e o Desinstalar tira só o do EnvGuard.
atalho=eg
[ "$cmd" = envguard ] || atalho=eg-rc
if [ "$(readlink "$dir/$atalho" 2>/dev/null || :)" = "$cmd" ]; then
  echo "Atalho: $atalho faz o mesmo que $cmd."
elif [ -e "$dir/$atalho" ] || [ -L "$dir/$atalho" ] || command -v "$atalho" >/dev/null 2>&1; then
  echo "O atalho $atalho não foi criado: já existe outro comando com esse nome. Use $cmd."
elif ln -s "$cmd" "$dir/$atalho" 2>/dev/null; then
  echo "Atalho: $atalho faz o mesmo que $cmd."
else
  echo "Aviso: não foi possível criar o atalho $atalho. Use $cmd."
fi
# ---- fim da seção 42 ----

# ---- doc 06 §39.2: a janela do EnvGuard ----
# Programa à parte (envguard-janela), ao lado do envguard. Sem ele, o EnvGuard
# abre no Edge/Chrome ou no navegador padrão; por isso, uma falha aqui só avisa.
# No WSL a janela é a do EnvGuard do Windows (§39.3): nada a instalar.
jbin="envguard-janela-$os-$arch"
if ! grep -qi microsoft /proc/version 2>/dev/null; then
  jwant=$(awk -v f="$jbin" '$2 == f || $2 == "*"f { print $1 }' "$tmp/SHA256SUMS")
  if [ -n "$jwant" ] && curl -fsSL -o "$tmp/$jbin" "$base/$jbin" && [ "$(sha "$tmp/$jbin")" = "$jwant" ]; then
    chmod 0755 "$tmp/$jbin"
    mv "$tmp/$jbin" "$dir/$cmd-janela"
    echo "Instalado em $dir/$cmd-janela (a janela do EnvGuard)"
    if [ "$os" = linux ] && command -v ldconfig >/dev/null 2>&1 && ! ldconfig -p 2>/dev/null | grep -q 'libwebkit2gtk-4\.1'; then
      echo "Aviso: a janela do EnvGuard precisa da biblioteca WebKitGTK. Sem ela, o EnvGuard abre no navegador."
      echo "  No Ubuntu e no Debian: sudo apt install libwebkit2gtk-4.1-0"
    fi
  elif [ -n "$jwant" ]; then
    echo "Aviso: a janela do EnvGuard não foi instalada (download ou hash); o EnvGuard abre no navegador."
  fi
fi

# ---- seção 30.2: PATH (doc 06 §30.2) ----
# Sem a pasta no PATH, pergunta (padrão N) se acrescenta uma linha marcada ao
# ~/.bashrc (~/.zshrc no zsh). A pergunta lê de /dev/tty, porque a entrada do
# curl | sh é o próprio script, e só aparece com a saída num terminal; sem
# resposta em 30 s, vale N. ENVGUARD_NO_MODIFY_PATH=1 não pergunta. O
# Desinstalar da home remove só a linha com a marca desta instalação.
run="$cmd"
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    case "$dir" in
      "$HOME"/*) run="~${dir#"$HOME"}/$cmd" ;;
      *) run="$dir/$cmd" ;;
    esac
    case "${SHELL:-}" in
      */zsh) rcname=.zshrc ;;
      *) rcname=.bashrc ;;
    esac
    rc="$HOME/$rcname"
    line="export PATH=\"$dir:\$PATH\" # $nome"
    _eg_tty="${_eg_tty:-/dev/tty}"
    _eg_wait="${_eg_wait:-30}"
    if [ -z "${_eg_ask:-}" ] && [ -t 1 ] && { : <"$_eg_tty"; } 2>/dev/null; then _eg_ask=1; fi
    added=""
    if [ -f "$rc" ] && grep -qxF "$line" "$rc" 2>/dev/null; then
      added=1 # já está lá: falta só abrir um novo terminal
    elif [ "${ENVGUARD_NO_MODIFY_PATH:-}" != 1 ] && [ -n "${_eg_ask:-}" ]; then
      case "$dir" in
        "$HOME"/*) shown="~${dir#"$HOME"}" ;;
        *) shown="$dir" ;;
      esac
      printf 'Acrescentar %s ao PATH no ~/%s? [s/N] ' "$shown" "$rcname"
      ans_file=$(mktemp)
      ( IFS= read -r r <"$_eg_tty" && printf '%s' "$r" >"$ans_file" ) 2>/dev/null &
      reader=$!
      ( sleep "$_eg_wait"; kill "$reader" 2>/dev/null ) &
      killer=$!
      wait "$reader" 2>/dev/null || :
      kill "$killer" 2>/dev/null || :
      ans=$(cat "$ans_file" 2>/dev/null || :)
      rm -f "$ans_file"
      [ -n "$ans" ] || echo
      case "$ans" in
        s|S|sim|Sim|SIM|y|Y)
          if printf '\n%s\n' "$line" >>"$rc"; then added=1; fi ;;
      esac
    fi
    echo
    if [ -n "$added" ]; then
      echo "PATH: $dir está no ~/$rcname. Abra um novo terminal para usar só $cmd."
    else
      echo "aviso: $dir não está no PATH. Adicione ao seu ~/.bashrc ou ~/.zshrc:"
      echo "  export PATH=\"$dir:\$PATH\""
    fi ;;
esac
# ---- fim da seção 30.2 ----
# ---- seção 19: avisos de aprovação (doc 06 §19.6) ----
# No Linux com área de trabalho (fora do WSL, que usa os avisos do Windows): o
# ícone do escudo para os avisos do notify-send e um lançador que abre a home no
# menu de aplicativos. O Desinstalar da home apaga os dois.
if [ "$os" = linux ] && ! grep -qi microsoft /proc/version 2>/dev/null; then
  icons="$HOME/.local/share/icons/hicolor/128x128/apps"
  apps="$HOME/.local/share/applications"
  if mkdir -p "$icons" "$apps" && "$dir/$cmd" __icone png "$icons/$cmd.png" 2>/dev/null; then
    # A sessão aberta só procura ícones novos quando a data desta pasta muda.
    touch "$HOME/.local/share/icons/hicolor" 2>/dev/null || :
    cat > "$apps/$cmd.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=$nome
Comment=Abrir o $nome
Exec="$dir/$cmd" app
Icon=$cmd
StartupWMClass=$cmd-janela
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
  echo "Este computador já está configurado. Para abrir a home: $run"
else
  configurado=""
  echo "Próximo passo (fora do agente de IA): $run"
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
    [ -n "${configurado:-}" ] || echo "Mais simples: no Windows, abra o $nome e use Início → Usar também no WSL? (ou, aqui: ${run:-$cmd})."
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
