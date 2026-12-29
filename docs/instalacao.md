# Instalação e desinstalação

## Instalador

Instale onde os seus projetos rodam. Com Windows e WSL, instale e configure no Windows, conecte o repositório do cofre e responda **Usar também no WSL?** no Início: ele instala no WSL e dá o acesso com uma aprovação (veja o [manual, Windows com WSL](manual/README.md#windows-com-wsl)). Também dá para instalar cada lado à parte.

Linux, WSL ou macOS:

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
```

Windows (PowerShell, sem administrador):

```powershell
irm https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1 | iex
```

O script detecta o sistema, baixa o binário, confere o hash SHA-256 e instala em `~/.local/bin` (ou `%LOCALAPPDATA%\Programs\envguard`, já no PATH). Prefere ler antes? Baixe o [`install.sh`](https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh) ou o [`install.ps1`](https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1).

- **Janela do EnvGuard:** o instalador põe também o `envguard-janela` ao lado do `envguard` (no Windows, `envguard-janela.exe`): é a janela própria do EnvGuard (doc 06 §39.2). No Linux, ela precisa da biblioteca WebKitGTK (no Ubuntu e no Debian, `sudo apt install libwebkit2gtk-4.1-0`); sem ela, o EnvGuard abre no navegador e avisa. No WSL, nada a instalar: a janela é a do EnvGuard do Windows.
- **Atalho no Windows:** o instalador cria **EnvGuard** no Menu Iniciar, que abre o EnvGuard sem janela de terminal: ele chama o `envguardw.exe`, instalado ao lado do `envguard.exe` (o mesmo programa, só para o app, a configuração e os avisos; os outros comandos ficam no `envguard` do terminal). Para criar também na área de trabalho, rode antes `$env:ENVGUARD_DESKTOP_SHORTCUT=1`; para não criar nenhum, `$env:ENVGUARD_NO_SHORTCUT=1`. Não há ícone na bandeja: o EnvGuard não fica rodando em segundo plano.
- **Avisos de aprovação:** o atalho recebe o identificador e o ícone do EnvGuard, e o instalador registra o link `envguard:` (em `HKCU`, sem administrador), para os avisos do Windows saírem com o nome e o logo e o clique reabrir o pedido. No Linux com área de trabalho, o `install.sh` grava o ícone e um atalho EnvGuard no menu de aplicativos. Veja o [manual, UC-33](manual/README.md#uc-33--avisos-de-aprovação).
- **Outra pasta:** `ENVGUARD_INSTALL_DIR`.
- **Versão específica:** `ENVGUARD_VERSION=v0.1.1` antes do comando.

## Homebrew e Scoop

Uma alternativa aos scripts, para quem já usa um gerenciador de pacotes. Os pacotes ainda não foram publicados; por enquanto, use o instalador. Quando saírem, só as versões estáveis entram.

macOS e Linux, com [Homebrew](https://brew.sh):

```bash
brew install americofreitasjr/tap/envguard
```

Windows, com [Scoop](https://scoop.sh):

```powershell
scoop bucket add envguard https://github.com/americofreitasjr/scoop-bucket
scoop install envguard
```

O pacote traz o mesmo binário do release, com o hash do `SHA256SUMS`. No Windows, ele instala o `envguard.exe` (terminal) e o `envguardw.exe` (abre o EnvGuard sem janela de terminal).

- **Atualizar:** `brew upgrade envguard` ou `scoop update envguard`. Use o gerenciador, não o **Atualizar** do EnvGuard, para ele continuar sabendo qual versão está instalada.
- **Atalho e avisos no Windows:** o Scoop não cria o atalho **EnvGuard** no Menu Iniciar nem registra o link `envguard:` dos avisos; para isso, use o `install.ps1`.
- **Desinstalar:** `brew uninstall envguard` ou `scoop uninstall envguard` removem o programa; a chave, o cofre e a auditoria ficam, como no **Remover só o programa** do EnvGuard.

## Versões de teste

Para instalar a versão de teste mais nova ao lado da principal, como `envguard-rc`, com cofre e chave próprios:

```bash
curl -fsSL https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.sh | sh
```

```powershell
irm https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.ps1 | iex
```

Tags com hífen (por exemplo `v0.3.0-rc.1`) saem como **pré-lançamento**; o instalador padrão continua na última estável. Para pôr uma delas no lugar da principal, use o instalador da própria tag:

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/download/v0.3.0-rc.1/install.sh | ENVGUARD_VERSION=v0.3.0-rc.1 sh
```

```powershell
$env:ENVGUARD_VERSION='v0.3.0-rc.1'; irm https://github.com/americofreitasjr/envguard/releases/download/v0.3.0-rc.1/install.ps1 | iex
```

Uma versão de teste instalada recebe, pelo EnvGuard, as versões de teste seguintes; uma estável, só as estáveis.

## Instalação manual

| Sistema | Download |
|---|---|
| Linux / WSL (x86-64) | [`envguard-linux-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-amd64) |
| Linux (ARM64) | [`envguard-linux-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-arm64) |
| Windows (x86-64) | [`envguard-windows-amd64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-amd64.exe) |
| Windows (ARM64) | [`envguard-windows-arm64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-arm64.exe) |
| Windows, sem terminal (para o atalho) | [`envguardw-windows-amd64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguardw-windows-amd64.exe) e [`envguardw-windows-arm64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguardw-windows-arm64.exe), renomeado para `envguardw.exe` |
| macOS (Apple Silicon) | [`envguard-darwin-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-arm64) |
| macOS (Intel) | [`envguard-darwin-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-amd64) |
| Hashes | [`SHA256SUMS`](https://github.com/americofreitasjr/envguard/releases/latest/download/SHA256SUMS) e a assinatura [`SHA256SUMS.sig`](https://github.com/americofreitasjr/envguard/releases/latest/download/SHA256SUMS.sig) |

Baixe o binário, confira o hash (`sha256sum -c SHA256SUMS --ignore-missing`), renomeie para `envguard` (`envguard.exe` no Windows) e coloque numa pasta do PATH.

- **Origem verificável:** cada binário tem um atestado de que foi compilado pelo GitHub Actions a partir da tag: `gh attestation verify envguard-linux-amd64 --repo americofreitasjr/envguard`.
- **Binários sem assinatura de sistema:** o macOS e o SmartScreen do Windows podem pedir confirmação na primeira execução (no macOS: `xattr -d com.apple.quarantine envguard`).

## Atualização

No EnvGuard: **Configuração → Versão → Atualizar**. O EnvGuard baixa o binário do seu sistema, confere a assinatura do EnvGuard e o hash, troca o programa e abre a versão nova na mesma janela. Não pede aprovação. O WSL ligado pelo Windows é atualizado junto; se você configurou cada lado à parte, cada EnvGuard atualiza a sua instalação. No Windows, a atualização troca juntos o `envguard.exe` e o `envguardw.exe`.

**Voltar atrás:** a versão anterior fica ao lado, como `envguard.old` (`envguard.old.exe` no Windows). Feche o EnvGuard e troque os nomes:

```bash
mv ~/.local/bin/envguard.old ~/.local/bin/envguard
```

```powershell
$d = Join-Path $env:LOCALAPPDATA 'Programs\envguard'; Move-Item -Force "$d\envguard.old.exe" "$d\envguard.exe"; Move-Item -Force "$d\envguardw.old.exe" "$d\envguardw.exe"
```

## Do código-fonte

```bash
go build -o bin/envguard ./cmd/envguard
```

Go 1.26 ou mais novo. Um binário compilado por você não tem a chave de verificação das atualizações (o EnvGuard mostra o comando do instalador) nem o cliente do login Google do EnvGuard: use o app autenticador, ou configure um cliente OAuth próprio.

### Cliente OAuth próprio

No [Google Cloud Console](https://console.cloud.google.com/), num projeto só para o EnvGuard:

1. **Google Auth Platform → Público-alvo:** tipo Externo, modo Teste, e adicione o seu Gmail em *Usuários de teste*.
2. **Clientes → Criar cliente → App para computador**, e baixe o JSON. Guarde fora de qualquer repositório.
3. `envguard setup --email voce@gmail.com --client-file ~/Downloads/client_secret_XXX.json` (as opções do `setup` ainda funcionam nesta versão, com aviso).

## Desinstalação

No EnvGuard: **Configuração → Desinstalar**. As duas opções pedem aprovação. Se este computador ainda não foi configurado, a primeira tela tem **Desinstalar**, que tira só o programa, com um clique.

- **Remover só o programa:** apaga os programas (o `envguard`, a janela e, no Windows, o `envguardw.exe`), os atalhos e o registro dos avisos (link `envguard:` e ícones). A chave deste computador, o cofre e a auditoria ficam; reinstalar continua de onde parou.
- **Remover tudo deste computador:** também apaga a configuração (a chave), o cofre local e a auditoria. Antes, a página mostra uma lista: chave de recuperação fora do computador, cofre com cópia em dia no repositório privado, outro computador com acesso. Se o cofre tem repositório, ela oferece tirar também o acesso deste computador, na mesma aprovação. Se nenhuma outra chave conferida abre o cofre, é preciso marcar que você quer perder os segredos. Confirme digitando `remover`.

A página também lista os projetos que ainda usam o EnvGuard: tire o `envguard run --` dos scripts (o EnvGuard não edita o `package.json`) e, se quiser, remova o hook de pre-commit (ele já avisa e deixa o commit seguir sem o EnvGuard).

**O que fica com você:**

- o repositório remoto do cofre: apague no GitHub (ou onde estiver) quando não precisar mais;
- a chave de recuperação: ela abre os arquivos antigos; destrua-a quando não precisar mais deles;
- o acesso do login Google: em [Conta Google → Apps de terceiros](https://myaccount.google.com/connections);
- no Windows, se ligou a cópia no Visualizador de Eventos: `Remove-EventLog -Source EnvGuard` num PowerShell de administrador.

### Sem o EnvGuard aberto

Se o programa já não abre, apague à mão. Linux e WSL:

```bash
rm -f ~/.local/bin/envguard ~/.local/bin/envguard.old ~/.local/bin/envguard-janela
[ "$(readlink ~/.local/bin/eg)" = envguard ] && rm ~/.local/bin/eg
rm -f ~/.local/share/applications/envguard.desktop ~/.local/share/icons/hicolor/128x128/apps/envguard.png
rm -rf "${XDG_CONFIG_HOME:-$HOME/.config}/envguard" "${XDG_STATE_HOME:-$HOME/.local/state}/envguard" "${XDG_DATA_HOME:-$HOME/.local/share}/envguard"
```

A segunda linha só apaga o `eg` se ele for o atalho do EnvGuard. Se o instalador pôs a pasta no PATH, apague do `~/.bashrc` (ou `~/.zshrc`) a linha que termina em `# EnvGuard`.

macOS:

```bash
rm -f ~/.local/bin/envguard ~/.local/bin/envguard.old ~/.local/bin/envguard-janela
[ "$(readlink ~/.local/bin/eg)" = envguard ] && rm ~/.local/bin/eg
rm -rf ~/Library/Application\ Support/envguard ~/Library/Logs/envguard
```

Windows (PowerShell):

```powershell
$dir = Join-Path $env:LOCALAPPDATA 'Programs\envguard'
Remove-Item -Recurse -Force $dir, (Join-Path $env:APPDATA 'envguard'), (Join-Path $env:LOCALAPPDATA 'envguard') -ErrorAction SilentlyContinue
Remove-Item -Force (Join-Path ([Environment]::GetFolderPath('Programs')) 'EnvGuard.lnk'), (Join-Path ([Environment]::GetFolderPath('Desktop')) 'EnvGuard.lnk') -ErrorAction SilentlyContinue
Remove-Item -Recurse -Force 'HKCU:\Software\Classes\envguard' -ErrorAction SilentlyContinue
```

O instalador do Windows também colocou a pasta no PATH do usuário; tire-a em **Configurações → Sistema → Sobre → Configurações avançadas → Variáveis de ambiente**. Se você usou `ENVGUARD_INSTALL_DIR`, `ENVGUARD_DEVICE`, `ENVGUARD_AUDIT` ou `ENVGUARD_VAULT`, troque os caminhos pelos seus.
