#!/usr/bin/env bash
# Cria um projeto de teste com valores canário (fictícios) e roda o envguard init.
# Uso: scripts/projeto-demo.sh [diretório]   (padrão: ~/envguard-demo)
# Os valores gerados têm o formato EGCAN-<16 hex> e só existem no .env até o init.
set -euo pipefail
dir="${1:-$HOME/envguard-demo}"
if [ -e "$dir" ]; then echo "erro: $dir já existe" >&2; exit 1; fi
mkdir -p "$dir" && cd "$dir"
git init -q
canary() { echo "EGCAN-$(head -c 8 /dev/urandom | od -An -tx1 | tr -d ' \n')"; }
umask 077
printf 'DATABASE_URL=postgres://demo:%s@localhost/demo\nAPI_KEY=%s\nSTRIPE_SECRET=%s\n' \
  "$(canary)" "$(canary)" "$(canary)" > .env
envguard init --yes
git add .env.enc .gitignore && git commit -qm "demo: .env.enc"
echo "Projeto de teste pronto em $dir"
