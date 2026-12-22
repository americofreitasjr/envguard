# Instalador do EnvGuard para Windows (arquivo so com ASCII: o PowerShell 5.1 nao le UTF-8 sem BOM).
#   irm https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1 | iex
# Variaveis opcionais: $env:ENVGUARD_VERSION (ex.: v0.1.2; padrao: ultima) e
# $env:ENVGUARD_INSTALL_DIR (padrao: %LOCALAPPDATA%\Programs\envguard) e
# $env:ENVGUARD_NO_MODIFY_PATH=1 (nao mexe no PATH),
# $env:ENVGUARD_NO_SHORTCUT=1 (nao cria o atalho da home no Menu Iniciar) e
# $env:ENVGUARD_DESKTOP_SHORTCUT=1 (cria tambem o atalho na area de trabalho).
# Nao exige administrador.
# A instalacao de teste (doc 06, secao 23) usa install-rc.ps1, que chama este
# instalador com $env:ENVGUARD_INSTALACAO='teste': comando envguard-rc, atalho
# "EnvGuard RC" e link envguard-rc:, separados da instalacao principal.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$repo = 'americofreitasjr/envguard'
$version = if ($env:ENVGUARD_VERSION) { $env:ENVGUARD_VERSION } else { 'latest' }
$rc = ($env:ENVGUARD_INSTALACAO -eq 'teste')
$cmd = if ($rc) { 'envguard-rc' } else { 'envguard' }
$nome = if ($rc) { 'EnvGuard RC' } else { 'EnvGuard' }
$appid = if ($rc) { 'EnvGuard.RC' } else { 'EnvGuard' }
$instalador = if ($rc) { 'install-rc' } else { 'install' }
$dir = if ($env:ENVGUARD_INSTALL_DIR) { $env:ENVGUARD_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\$cmd" }

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  'AMD64' { 'amd64' }
  'ARM64' { 'arm64' }
  default { throw "arquitetura nao suportada: $env:PROCESSOR_ARCHITECTURE" }
}
$base = if ($version -eq 'latest') { "https://github.com/$repo/releases/latest/download" } else { "https://github.com/$repo/releases/download/$version" }
$bin = "envguard-windows-$arch.exe"
# Doc 06, secao 27.6: envguardw.exe e o mesmo programa sem janela de terminal.
# O atalho do menu Iniciar e o link dos avisos chamam ele; envguard.exe
# continua sendo o comando do terminal.
$wbin = "envguardw-windows-$arch.exe"
$wcmd = if ($rc) { 'envguardw-rc' } else { 'envguardw' }
# Doc 06, secao 39.2: a janela do EnvGuard e um programa a parte, ao lado.
$jbin = "envguard-janela-windows-$arch.exe"
$jcmd = "$cmd-janela"

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("envguard-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Invoke-WebRequest -UseBasicParsing "$base/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS')
  $sums = @{}
  foreach ($line in Get-Content (Join-Path $tmp 'SHA256SUMS')) {
    $parts = $line -split '\s+', 2
    if ($parts.Count -eq 2) { $sums[$parts[1].TrimStart('*')] = $parts[0].ToLower() }
  }
  if (-not $sums.ContainsKey($bin)) { throw "$bin nao esta no SHA256SUMS" }
  $files = @($bin)
  # Versoes anteriores a 27.6 nao tem envguardw.exe: o atalho abre a home por um terminal.
  if ($sums.ContainsKey($wbin)) { $files += $wbin }
  if ($sums.ContainsKey($jbin)) { $files += $jbin }
  foreach ($f in $files) {
    Write-Host "Baixando $f ($version)..."
    Invoke-WebRequest -UseBasicParsing "$base/$f" -OutFile (Join-Path $tmp $f)
    $got = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $f)).Hash.ToLower()
    if ($sums[$f] -ne $got) { throw "hash nao confere para $f (esperado $($sums[$f]), obtido $got)" }
  }
  Write-Host 'Hash SHA-256 conferido.'

  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  # Um programa aberto (a janela do EnvGuard, o envguardw) nao pode ser
  # sobrescrito, mas pode ser renomeado: o antigo vira <nome>.old.exe, como no
  # Atualizar, e sai na proxima instalacao.
  function Install-Bin($src, $dst) {
    $old = [IO.Path]::ChangeExtension($dst, '.old.exe')
    Remove-Item -Force $old -ErrorAction SilentlyContinue
    if (Test-Path $dst) {
      try { Remove-Item -Force $dst } catch { Move-Item -Force $dst $old }
    }
    Move-Item -Force $src $dst
  }
  $target = Join-Path $dir "$cmd.exe"
  $wtarget = Join-Path $dir "$wcmd.exe"
  # ---- secao 42: atalho eg (doc 06, secao 42) ----
  # O mesmo comando com um nome curto: eg.exe (eg-rc.exe na instalacao de teste),
  # copia do envguard.exe. So se o nome estiver livre; um eg de outro programa
  # fica como esta. E do EnvGuard o que tem o mesmo conteudo do envguard.exe
  # instalado antes, comparado antes da troca.
  $atalho = if ($cmd -eq 'envguard') { 'eg' } else { 'eg-rc' }
  $starget = Join-Path $dir "$atalho.exe"
  $sown = $false
  if (Test-Path -LiteralPath $starget) {
    $sown = (Test-Path -LiteralPath $target) -and ((Get-FileHash -Algorithm SHA256 -LiteralPath $starget).Hash -eq (Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash)
    $sfree = $sown
  } else {
    $sfree = -not (Get-Command $atalho -ErrorAction SilentlyContinue)
  }
  if ($sfree) {
    try {
      Copy-Item -Force -LiteralPath (Join-Path $tmp $bin) -Destination (Join-Path $tmp 'atalho.exe')
      Install-Bin (Join-Path $tmp 'atalho.exe') $starget
      Unblock-File $starget
      Write-Host "Atalho: $atalho faz o mesmo que $cmd."
    } catch {
      Write-Host "Aviso: nao foi possivel criar o atalho $atalho. Use $cmd."
    }
  } else {
    Write-Host "O atalho $atalho nao foi criado: ja existe outro comando com esse nome. Use $cmd."
  }
  # ---- fim da secao 42 ----
  Install-Bin (Join-Path $tmp $bin) $target
  Unblock-File $target
  Write-Host "Instalado em $target"
  if ($files -contains $wbin) {
    Install-Bin (Join-Path $tmp $wbin) $wtarget
    Unblock-File $wtarget
    Write-Host "Instalado em $wtarget (abre a home sem terminal)"
  } else {
    # Um envguardw.exe de outra versao nao fica ao lado deste envguard.exe.
    Remove-Item -Force $wtarget -ErrorAction SilentlyContinue
    $wtarget = $null
  }
  $jtarget = Join-Path $dir "$jcmd.exe"
  if ($files -contains $jbin) {
    Install-Bin (Join-Path $tmp $jbin) $jtarget
    Unblock-File $jtarget
    Write-Host "Instalado em $jtarget (a janela do EnvGuard)"
  } else {
    Remove-Item -Force $jtarget -ErrorAction SilentlyContinue
  }
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

if (-not $env:ENVGUARD_NO_MODIFY_PATH) {
  # Le e grava no registro preservando o tipo (REG_EXPAND_SZ), para nao quebrar entradas com %VAR%.
  $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
  $raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
  $entries = @($raw -split ';' | Where-Object { $_ })
  if ($entries -notcontains $dir) {
    $key.SetValue('Path', (($entries + $dir) -join ';'), [Microsoft.Win32.RegistryValueKind]::ExpandString)
    # Avisa o Windows da mudanca (terminais novos passam a ver o PATH atualizado).
    [Environment]::SetEnvironmentVariable('ENVGUARD_PATH_REFRESH', '1', 'User')
    [Environment]::SetEnvironmentVariable('ENVGUARD_PATH_REFRESH', $null, 'User')
    Write-Host 'Pasta adicionada ao PATH do usuario (vale para terminais novos).'
  }
  $key.Close()
}
if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$env:Path;$dir" }

# Atalho "EnvGuard" (ou "EnvGuard RC") para a home (envguardw home, sem terminal; doc 06,
# secao 27.6). Sem icone na bandeja: a home nao e um processo residente; ela fecha com a
# janela do EnvGuard. Sem envguardw.exe (versao anterior), o atalho abre a home por um
# terminal (cmd.exe), que mostra o endereco e espera uma tecla se o envguard falhar.
if (-not $env:ENVGUARD_NO_SHORTCUT) {
  try {
    $title = "$nome - feche para encerrar"
    $places = @([Environment]::GetFolderPath('Programs'))
    if ($env:ENVGUARD_DESKTOP_SHORTCUT) { $places += [Environment]::GetFolderPath('Desktop') }
    $shell = New-Object -ComObject WScript.Shell
    foreach ($place in $places) {
      $lnk = $shell.CreateShortcut((Join-Path $place "$nome.lnk"))
      if ($wtarget) {
        $lnk.TargetPath = $wtarget
        $lnk.Arguments = 'app'
      } else {
        $lnk.TargetPath = Join-Path $env:SystemRoot 'System32\cmd.exe'
        $lnk.Arguments = '/c title ' + $title + ' & "' + $target + '" home || pause'
      }
      $lnk.WorkingDirectory = $env:USERPROFILE
      $lnk.WindowStyle = 1
      # O executavel nao tem icone proprio; usa o cadeado do Windows (shell32.dll).
      $lnk.IconLocation = (Join-Path $env:SystemRoot 'System32\shell32.dll') + ',47'
      $lnk.Description = "Home do $nome no navegador (indice de projetos, auditoria, configuracao)"
      $lnk.Save()
      Write-Host "Atalho criado: $(Join-Path $place "$nome.lnk")"
    }
  } catch {
    Write-Host "Aviso: nao foi possivel criar o atalho: $($_.Exception.Message)"
  }
}

# ---- secao 19: avisos de aprovacao (doc 06, secao 19.4) ----
# O atalho "EnvGuard" do menu Iniciar ganha o identificador do aplicativo
# (AppUserModelID = EnvGuard) e o icone do escudo: os avisos do Windows saem com o
# nome e o logo do EnvGuard. O link envguard: (HKCU\Software\Classes\envguard, sem
# administrador) so reabre a pagina de um pedido que ainda espera neste computador
# (envguard __abrir); nunca aprova. Vale tambem para o envguard do WSL.
# O Desinstalar da home apaga o atalho, o link e os icones.
if (-not $env:ENVGUARD_NO_SHORTCUT) {
  try {
    $ico = Join-Path $dir 'envguard.ico'
    & $target __icone ico $ico
    & $target __icone png (Join-Path $dir 'envguard.png')
    if ($LASTEXITCODE -ne 0) { throw 'esta versao nao traz o icone' }
    $lnkPath = Join-Path ([Environment]::GetFolderPath('Programs')) "$nome.lnk"
    if (-not (Test-Path -LiteralPath $lnkPath)) { throw 'atalho do menu Iniciar ausente' }
    $lnk = (New-Object -ComObject WScript.Shell).CreateShortcut($lnkPath)
    $lnk.IconLocation = $ico + ',0'
    $lnk.Save()
    if (-not ('EnvGuardLnk' -as [type])) {
      Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
using System.Runtime.InteropServices.ComTypes;
[ComImport, Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IPropertyStore {
  void GetCount(out uint c); void GetAt(uint i, out PropertyKey k);
  void GetValue(ref PropertyKey k, out PropVariant v); void SetValue(ref PropertyKey k, ref PropVariant v); void Commit();
}
[StructLayout(LayoutKind.Sequential, Pack = 4)] public struct PropertyKey { public Guid fmtid; public uint pid; }
[StructLayout(LayoutKind.Explicit)] public struct PropVariant { [FieldOffset(0)] public ushort vt; [FieldOffset(8)] public IntPtr p; }
[ComImport, Guid("00021401-0000-0000-C000-000000000046")] class CShellLink {}
public static class EnvGuardLnk {
  public static void SetAppId(string lnk, string id) {
    var l = new CShellLink();
    ((IPersistFile)l).Load(lnk, 2);
    var k = new PropertyKey { fmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"), pid = 5 };
    var v = new PropVariant { vt = 31, p = Marshal.StringToCoTaskMemUni(id) };
    try { var ps = (IPropertyStore)l; ps.SetValue(ref k, ref v); ps.Commit(); ((IPersistFile)l).Save(lnk, true); }
    finally { Marshal.FreeCoTaskMem(v.p); }
  }
}
"@
    }
    [EnvGuardLnk]::SetAppId($lnkPath, $appid)
    $k = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey("Software\Classes\$cmd")
    $k.SetValue('', "URL:$nome")
    $k.SetValue('URL Protocol', '')
    $k.CreateSubKey('DefaultIcon').SetValue('', $ico + ',0')
    # O link chama o envguardw.exe (sem terminal); sem ele, o envguard.exe.
    $linkExe = if ($wtarget) { $wtarget } else { $target }
    $k.CreateSubKey('shell\open\command').SetValue('', '"' + $linkExe + '" __abrir "%1"')
    $k.Close()
    # Avisa o Windows do link novo; sem isso, o clique no aviso pode dizer
    # "Obter um aplicativo para abrir este link" ate o proximo login.
    if (-not ('EnvGuardAssoc' -as [type])) {
      Add-Type -TypeDefinition 'public static class EnvGuardAssoc { [System.Runtime.InteropServices.DllImport("shell32.dll")] public static extern void SHChangeNotify(int e, uint f, System.IntPtr a, System.IntPtr b); }'
    }
    [EnvGuardAssoc]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero)
    Write-Host "Avisos de aprovacao registrados (atalho $nome e link ${cmd}:)."
  } catch {
    Write-Host "Aviso: os avisos de aprovacao nao foram registrados: $($_.Exception.Message)"
  }
}
# ---- fim da secao 19 ----

& $target version
Write-Host ''
$configured = $false
try { $configured = ((& $target __info-publica 2>$null) -join '') -match '"configurado":true' } catch { }
if ($configured) {
  Write-Host "Este computador ja esta configurado. Para abrir a home: $cmd"
} else {
  Write-Host "Proximo passo (fora do agente de IA): $cmd"
}

# Sec. 20 (doc 06): o Windows e o WSL do mesmo computador sao duas instalacoes,
# cada uma com a sua chave. Se este Windows tem WSL com alguma distribuicao,
# orienta a instalar la tambem. Nada e copiado entre os lados.
try {
  $wslExe = Join-Path $env:SystemRoot 'System32\wsl.exe'
  if (Test-Path $wslExe) {
    $distros = & $wslExe -l -q 2>$null
    if ($LASTEXITCODE -eq 0 -and ((@($distros) -join '') -replace "`0", '').Trim()) {
      Write-Host ''
      Write-Host 'Seus projetos tambem rodam no WSL? Instale la tambem (no terminal do WSL):'
      # A dica instala o mesmo tipo e a mesma versao deste lado.
      if ($version -eq 'latest' -or $rc) {
        Write-Host "  curl -fsSL $base/$instalador.sh | sh"
      } else {
        Write-Host "  curl -fsSL $base/$instalador.sh | ENVGUARD_VERSION=$version sh"
      }
    }
  }
} catch { }
