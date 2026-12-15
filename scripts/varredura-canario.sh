#!/usr/bin/env bash
# Procura valores canário (EGCAN-<16 hex>) fora do .env.enc.
# Uso: scripts/varredura-canario.sh [diretório do projeto]   (padrão: ~/envguard-demo)
# Saída 0: nada encontrado. Saída 1: algum vazamento (mostra só o arquivo, nunca o valor).
set -uo pipefail
proj="${1:-$HOME/envguard-demo}"
re='EGCAN-[0-9a-f]{16}'
found=0
hit() { echo "VAZAMENTO: $1"; found=1; }
# Pastas temporárias: só arquivos recentes (2 dias) e pequenos, para não demorar.
scan_recent() {
  find "$1" -maxdepth 4 -type f -mtime -2 -size -5M -print0 2>/dev/null |
    xargs -0 -r grep -ElI "$re" 2>/dev/null
}

for f in "$HOME/.bash_history" "$HOME/.zsh_history" "$HOME/.python_history"; do
  [ -f "$f" ] && grep -Eq "$re" "$f" && hit "$f"
done
for d in "$proj" "$HOME/.claude/projects" "$HOME/.local/state/envguard"; do
  [ -d "$d" ] || continue
  while read -r f; do [ -n "$f" ] && hit "$f"; done < <(grep -rElI --exclude='*.enc' "$re" "$d" 2>/dev/null)
done
while read -r f; do [ -n "$f" ] && hit "$f"; done < <(scan_recent "${TMPDIR:-/tmp}")
if [ -d "$proj/.git" ] && git -C "$proj" log -p --all 2>/dev/null | grep -Eq "$re"; then
  hit "$proj/.git (histórico)"
fi
if command -v cmd.exe >/dev/null 2>&1; then
  wt=$(wslpath "$(cmd.exe /c 'echo %TEMP%' 2>/dev/null | tr -d '\r')" 2>/dev/null || true)
  if [ -n "$wt" ] && [ -d "$wt" ]; then
    while read -r f; do [ -n "$f" ] && hit "$f"; done < <(scan_recent "$wt")
  fi
fi
[ "$found" = 0 ] && echo "OK: nenhum valor canário fora do .env.enc"
exit "$found"
