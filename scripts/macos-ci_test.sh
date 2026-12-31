#!/bin/sh
# Testes do scripts/macos-ci.sh, com um gh de mentira e um repositório novo.
set -eu
script="$(cd "$(dirname "$0")" && pwd)/macos-ci.sh"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/bin" "$dir/repo"

# O gh falso: responde pelo endereço e anota o que seria gravado.
cat > "$dir/bin/gh" <<'GH'
#!/bin/sh
case "$2" in
*/commits/*/statuses*) printf '%s\n' "${ESTADO:-}" ;;
*/jobs*) printf '%s\n' "${FALHAS:-0}" ;;
*issues\?*) printf '%s\n' "${ABERTA:-}" ;;
*) echo "$*" >> "$GRAVADO" ;;
esac
GH
chmod +x "$dir/bin/gh"
PATH="$dir/bin:$PATH"
export GRAVADO="$dir/gravado" GITHUB_REPOSITORY=ana/envguard GITHUB_SERVER_URL=https://github.com GITHUB_RUN_ID=7

cd "$dir/repo"
git init -q .
c() {
  GIT_COMMITTER_DATE="$1" GIT_AUTHOR_DATE="$1" git -c user.name=ana -c user.email=ana@example.com commit -q --allow-empty -m x
  GIT_COMMITTER_DATE="$1" git -c user.name=ana -c user.email=ana@example.com tag -a "$2" -m x
}
c 2026-01-01T00:00:00Z v0.9.0
c 2026-01-02T00:00:00Z v0.10.0-rc.1
nova="$(git rev-parse HEAD)"
git update-ref refs/remotes/origin/release/x "v0.9.0^{commit}"
velha="$(git rev-parse 'v0.9.0^{commit}')"

falhou=0
confere() { # nome, saída, trecho esperado
  case "$2" in *"$3"*) ;; *) echo "FALHOU $1: faltou '$3' em: $2"; falhou=1 ;; esac
}
roda() { : > "$GRAVADO"; sh "$script" "$@" 2>&1; }

confere "agendado, versão nova" "$(GITHUB_EVENT_NAME=schedule roda escolher)" "testar=sim
nome=v0.10.0-rc.1
sha=$nova"
for e in success failure; do
  confere "agendado, já testada ($e)" "$(GITHUB_EVENT_NAME=schedule ESTADO=$e roda escolher)" "testar=nao"
done
confere "à mão, repete" "$(GITHUB_EVENT_NAME=workflow_dispatch ESTADO=success roda escolher)" "testar=sim"
confere "à mão, tag" "$(VERSAO=v0.9.0 roda escolher)" "sha=$velha"
confere "à mão, ramo" "$(VERSAO=release/x roda escolher)" "sha=$velha"
for ruim in nada --all 'v0.9.0; echo oi'; do
  if VERSAO="$ruim" roda escolher >/dev/null; then echo "FALHOU: aceitou '$ruim'"; falhou=1; fi
done

export NOME=v0.10.0-rc.1 SHA="$nova"
RESULTADO=success roda registrar >/dev/null
confere "passou" "$(cat "$GRAVADO")" "state=success"
if grep -q issues "$GRAVADO"; then echo "FALHOU: passou e mexeu em issue"; falhou=1; fi
RESULTADO=success ABERTA=70 roda registrar >/dev/null
confere "passou, com issue aberta" "$(cat "$GRAVADO")" "issues/70/comments"
RESULTADO=failure FALHAS=1 roda registrar >/dev/null
confere "falhou" "$(cat "$GRAVADO")" "state=failure"
confere "falhou, abre issue" "$(cat "$GRAVADO")" "issues -f title="
RESULTADO=failure FALHAS=1 ABERTA=70 roda registrar >/dev/null
confere "falhou de novo" "$(cat "$GRAVADO")" "issues/70/comments"
if grep -q "title=" "$GRAVADO"; then echo "FALHOU: abriu a segunda issue"; falhou=1; fi
for r in failure cancelled; do
  confere "sem máquina ($r)" "$(RESULTADO=$r roda registrar)" "nada foi marcado"
  if [ -s "$GRAVADO" ]; then echo "FALHOU: sem máquina e gravou"; falhou=1; fi
done

confere "final, passou" "$(TAG=v0.10.0 ESTADO=success roda avisar)" "v0.10.0-rc.1 passou"
confere "final, falhou" "$(TAG=v0.10.0 ESTADO=failure roda avisar)" "::warning::v0.10.0-rc.1 falhou"
confere "final, sem teste" "$(TAG=v0.10.0 roda avisar)" "ainda não foi testada"
confere "final, a própria tag não conta" "$(TAG=v0.10.0-rc.1 ESTADO=success roda avisar)" "v0.9.0 passou"

[ "$falhou" = 0 ] && echo "macos-ci: ok"
exit "$falhou"
