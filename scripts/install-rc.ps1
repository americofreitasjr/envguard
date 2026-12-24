# Instalacao de teste do EnvGuard para Windows (doc 06, secao 23). Arquivo so
# com ASCII: o PowerShell 5.1 nao le UTF-8 sem BOM. Instala a versao mais nova,
# contando as versoes candidatas (RC), como envguard-rc, com atalho
# "EnvGuard RC" e link envguard-rc:, separada da instalacao principal.
#   irm https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.ps1 | iex
# $env:ENVGUARD_VERSION (ex.: v0.5.0-rc.3) fixa uma versao.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$repo = 'americofreitasjr/envguard'
$fixed = $env:ENVGUARD_VERSION
$version = $fixed
if (-not $version) {
  # A lista do GitHub vem da mais nova para a mais antiga; vale a primeira
  # versao publicada que ja traz este instalador.
  $rels = Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/$repo/releases?per_page=30"
  $pick = $rels | Where-Object { -not $_.draft -and (@($_.assets | ForEach-Object { $_.name }) -contains 'install-rc.ps1') } | Select-Object -First 1
  if (-not $pick) { throw 'nenhuma versao com a instalacao de teste foi encontrada' }
  $version = $pick.tag_name
}

Write-Host "Instalacao de teste do EnvGuard: $version"
$oldInst = $env:ENVGUARD_INSTALACAO
try {
  $env:ENVGUARD_VERSION = $version
  $env:ENVGUARD_INSTALACAO = 'teste'
  Invoke-RestMethod -UseBasicParsing "https://github.com/$repo/releases/download/$version/install.ps1" | Invoke-Expression
} finally {
  $env:ENVGUARD_VERSION = $fixed
  $env:ENVGUARD_INSTALACAO = $oldInst
}
