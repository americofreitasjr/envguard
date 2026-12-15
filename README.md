<p align="center"><img src="assets/logo.svg" width="96" alt="EnvGuard"></p>

# EnvGuard

[![CI](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml/badge.svg)](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/americofreitasjr/envguard?include_prereleases&label=release)](https://github.com/americofreitasjr/envguard/releases)
[![Licença](https://img.shields.io/badge/licen%C3%A7a-Apache--2.0-blue)](LICENSE)

**Saiba quando e como seus segredos são pedidos.**

O EnvGuard troca o `.env` em texto puro por um `.env.enc` cifrado e mostra no navegador cada pedido de segredos, seu ou do agente de IA. Você aprova com um clique e tudo fica registrado. Um binário e três comandos.

> **Beta.** Guarde a chave de recuperação fora do computador e uma cópia dos segredos em outro lugar.

**▶ Passo a passo em 80 s** (instalar, configurar, cifrar e rodar com Node), narrado e legendado em português:

[![Vídeo: EnvGuard passo a passo](assets/video-poster.jpg)](https://americofreitasjr.github.io/envguard/#video)

## Início rápido

**1. Instale**

Linux, WSL ou macOS:

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
```

Windows (PowerShell, sem administrador):

```powershell
irm https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1 | iex
```

O script detecta o sistema, baixa o binário, confere o hash SHA-256 e instala em `~/.local/bin` (ou `%LOCALAPPDATA%\Programs\envguard`, já no PATH). No Windows, ele também cria o atalho **EnvGuard** no Menu Iniciar, que abre a home (`envguard home`); para criá-lo também na área de trabalho, rode antes `$env:ENVGUARD_DESKTOP_SHORTCUT=1`, e para não criar nenhum, `$env:ENVGUARD_NO_SHORTCUT=1`. O atalho abre uma janela do terminal com o endereço da home; fechá-la encerra a home. Não há ícone na bandeja: o EnvGuard não fica rodando em segundo plano. Prefere ver antes de rodar? Baixe o [`install.sh`](https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh) ou o [`install.ps1`](https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1) e leia. Outras opções em [Instalação manual](#instalação-manual).

<details>
<summary>Instalar uma versão de teste (pré-lançamento)</summary>

Versões com hífen na tag (por exemplo `v0.2.0-rc.1`) saem como **pré-lançamento** em [Releases](https://github.com/americofreitasjr/envguard/releases): o comando acima continua instalando a última versão estável. Para testar uma pré-release, use o instalador da própria tag e diga a versão (troque `v0.2.0-rc.1` pela tag que quer):

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/download/v0.2.0-rc.1/install.sh | ENVGUARD_VERSION=v0.2.0-rc.1 sh
```

```powershell
$env:ENVGUARD_VERSION='v0.2.0-rc.1'; irm https://github.com/americofreitasjr/envguard/releases/download/v0.2.0-rc.1/install.ps1 | iex
```

Uma pré-release pode mudar antes da versão final. Use com credenciais fictícias ou tenha a chave de recuperação e uma cópia dos segredos. Para voltar à estável, rode de novo o comando da última versão.

</details>

**2. Configure a máquina (uma vez, fora do agente de IA)**

```bash
envguard setup
```

Abre uma página no navegador. Você escolhe como vai aprovar cada uso dos segredos:

- **Login Google do EnvGuard** (recomendado): um clique. O login só confirma quem aprova e não acessa mais nada da conta ([privacidade](https://americofreitasjr.github.io/envguard/privacidade/)).
- **App autenticador** (mais seguro): código de 6 dígitos do Google Authenticator, Microsoft Authenticator, 1Password etc. Não precisa de conta Google, e um agente com automação de navegador não consegue aprovar sozinho (fecha o X5).

A mesma página cria a chave de recuperação e mostra só onde ela foi gravada. Leve o arquivo para fora da máquina e apague-o daqui.

<details>
<summary>Configurar pela linha de comando ou com o seu próprio cliente OAuth (obrigatório para o Google se você compilou do código-fonte)</summary>

`envguard setup --email voce@gmail.com` usa o login Google do EnvGuard sem abrir a página; repita `--email` para mais de uma conta. Depois, `envguard recovery create --out recuperacao.txt`.

Para usar o seu próprio cliente OAuth:

No [Google Cloud Console](https://console.cloud.google.com/), num projeto só para o EnvGuard:

1. **Google Auth Platform → Público-alvo:** tipo Externo, modo Teste, e adicione o seu Gmail em *Usuários de teste*.
2. **Clientes → Criar cliente → App para computador**, e baixe o JSON. Guarde fora de qualquer repositório.
3. `envguard setup --email voce@gmail.com --client-file ~/Downloads/client_secret_XXX.json`

</details>

**3. Use no projeto**

```bash
envguard init                  # cifra o .env no cofre local, apaga o .env, ajusta o .gitignore
envguard run -- npm run dev    # abre a aprovação no navegador e roda com os segredos
envguard edit                  # editor visual, também após aprovação
```

### Exemplo: projeto Node (npm scripts)

Coloque `envguard run --` na frente dos scripts de desenvolvimento, chamando a ferramenta direto:

```json
{
  "scripts": {
    "start": "node dist/main.js",
    "start:dev": "envguard run -- nest start --watch",
    "test:e2e": "envguard run -- jest --config ./test/jest-e2e.json"
  }
}
```

```bash
npm run start:dev                 # aprova no navegador e o app sobe com os segredos
npm run start:dev -- --port 3001  # argumentos extras continuam funcionando
```

- **Aprovação:** uma por `npm run`. Com `--watch`, os reinícios não pedem de novo.
- **Outros frameworks:** o mesmo padrão: `envguard run -- next dev`, `envguard run -- vite`, `envguard run -- node --watch src/server.js`.
- **Leitura do `.env` no código:** `dotenv` e `@nestjs/config` podem continuar; sem o arquivo, usam as variáveis do ambiente. Troque `node --env-file=.env` por `--env-file-if-exists=.env`.
- **Não embrulhe outro `npm run`:** `envguard run -- npm start` engole os argumentos extras. Se precisar, termine com `--`: `"envguard run -- npm start --"`.
- **Produção e CI:** deixe `start` sem `envguard`; lá os segredos vêm do ambiente.
- **Pedidos que você não iniciou:** se o agente rodar estes scripts, a aprovação aparece com o comando em destaque. Se não esperava, negue.

Mais detalhes, como arquivos por ambiente (`.env.test`) e como trocar variáveis, no [guia para Node.js](docs/node.md).

## O problema

Agentes de IA (Claude Code, Copilot, Cursor etc.) rodam com os mesmos privilégios que você: leem o sistema de arquivos e executam comandos no terminal. Um `.env` em texto puro fica ao alcance deles, seja por erro, seja por prompt injection, e você não fica sabendo quando foi lido.

### Por que não é um bloqueio total

O EnvGuard não tenta impedir o agente de usar os segredos. Barreiras que só atrapalham você não param quem decide contornar a ferramenta com os seus privilégios. O EnvGuard escolhe dar visibilidade com pouco atrito: tira o texto puro do disco, garante que **você vê e decide cada momento em que um processo recebe os segredos pelo EnvGuard** e registra cada decisão. Os limites estão em [O que protege e o que não protege](#o-que-protege-e-o-que-não-protege).

## Como funciona

1. `envguard run -- <comando>` abre no navegador uma página local com o pedido: comando, diretório, projeto e estado do Git.
2. Você clica em **Autorizar** e confirma com o login Google ou com o código do app autenticador. A confirmação fica amarrada àquele pedido específico. Se não reconhece o pedido, clica em **Negar**.
3. A CLI decifra o `.env.enc` só na memória, entrega as variáveis ao processo e registra a operação.
4. Nada fica para trás: nem sessão, nem token, nem arquivo em texto puro. O próximo comando pede aprovação de novo.
5. `envguard log --web` mostra no navegador cada pedido, aprovado ou negado, com busca e filtros.
6. `envguard home` abre a home no navegador: o índice dos projetos inicializados (sem valores), a auditoria, a recuperação e a configuração. Pelo índice você também exporta segredos (veja [Exportação](#exportação)). No Windows, o atalho **EnvGuard** do Menu Iniciar faz o mesmo. Ele usa o EnvGuard do Windows: mostra a auditoria e os projetos do lado Windows, não os do WSL (no WSL, rode `envguard home` no terminal do WSL).

O mesmo binário roda em Windows, WSL2/Linux e macOS. A criptografia usa [age](https://age-encryption.org).

## O que protege e o que não protege

| Protege contra | Não protege contra |
|---|---|
| Agente que lê o `.env` por erro | Agente que extrai deliberadamente a chave local (será resolvido na evolução com KMS ou hardware) |
| Agente manipulado por prompt injection que tenta rodar comandos com os segredos | O que o processo autorizado faz com os segredos depois de recebê-los |
| Segredos em texto puro no Git, na nuvem, em logs ou arquivos temporários | Leitura do ambiente de um processo em execução pelo mesmo usuário |
| Exportação sem você ver: cada uma pede autenticação completa e fica na auditoria | A cópia em texto puro que você exportar, depois de baixada |
| Reaproveitar uma autorização para outra operação | Código do projeto alterado para vazar segredos no próximo `run` aprovado |

A análise completa está no [modelo de ameaças](docs/spec/01-viabilidade-e-ameacas.md).

### Ataques que funcionam, de propósito

Um agente que **decida** contornar a ferramenta, com os seus privilégios de usuário, consegue fazer o seguinte. É o limite assumido do MVP (testes X1–X7 em [`03`](docs/spec/03-aceitacao-e-roadmap.md)):

| # | Ataque | Resultado |
|---|---|---|
| X1 | No Linux/WSL/macOS, ler o arquivo do dispositivo (`0600`) e decifrar com `age` | Funciona, sem aprovação e sem auditoria |
| X2 | No Windows, chamar o DPAPI como o usuário e decifrar | Funciona, sem aprovação e sem auditoria |
| X3 | Depois de um `run` aprovado, ler o ambiente do processo filho | Funciona |
| X4 | Alterar o código do projeto para enviar as variáveis para fora e esperar o próximo `run` aprovado | Funciona; o único aviso é "Git sujo" na página de aprovação |
| X5 | Com automação do navegador, clicar em "Autorizar" e escolher a conta Google já logada | Funciona com o Google, que não exige senha de novo. **Não funciona com o app autenticador:** o código está no seu celular |
| X6 | Com a janela sem reautenticação ligada (`envguard config reauth`), aumentá-la no arquivo do dispositivo ou forjar uma autenticação recente na auditoria | Funciona, no mesmo nível de X1/X2. Dentro da janela, o X5 também volta a funcionar com o app autenticador. Com a janela em 0 (padrão), nada muda |
| X7 | Com automação do navegador, pedir uma exportação na home e aprová-la com a conta Google já logada, escolhendo texto puro | Funciona com o Google, como o X5, e deixa um arquivo legível em Downloads, registrado na auditoria (`exported`). **Não funciona com o app autenticador.** A janela sem reautenticação nunca vale para exportação |

O que o EnvGuard garante é que **nenhum processo recebe os segredos pelo EnvGuard sem que você veja e aprove aquele momento**, e que tudo fica registrado. A evolução prevista (chave em KMS/Key Vault ou em hardware) fecha X1 e X2.

## Comandos

```bash
# uma vez por máquina, fora do agente de IA
envguard setup                          # página no navegador: Google ou app autenticador

# no projeto: cifra o .env no cofre local, remove o .env, ajusta .gitignore e instala o hook
# (sem .env, oferece começar do .env.example, .env.sample, .env.template ou .env.dist)
envguard init
envguard init --no-cofre       # modelo antigo: .env.enc dentro do projeto

# variáveis novas coladas num .env são juntadas ao .env.enc
envguard encrypt

# executa com aprovação no navegador
envguard run -- npm run dev

# editor visual no navegador, após aprovação
envguard edit

# home: índice de projetos, auditoria, recuperação, configuração e exportação
envguard home --scan ~/source

envguard check          # usado pelo hook de pre-commit e no CI
envguard log --verify   # confere a integridade da auditoria
envguard log --web      # auditoria numa página do navegador, com busca e filtros

# por quanto tempo, depois de um login ou código, run e edit pedem só o clique
envguard config reauth 15m    # padrão 0: autenticação a cada solicitação

# cofre: estado, remote privado e sincronização
envguard vault                       # local, remote, último commit, pendências
envguard vault remote git@github.com:voce/envguard-cofre.git   # pede login ou código
envguard vault sync                  # traz e envia; conflito na mesma variável para tudo
envguard vault move                  # leva um .env.enc do projeto para o cofre

# chave de recuperação offline e novas máquinas
envguard recovery create --out recuperacao.txt
envguard recipients add age1... --cofre   # outro computador seu: veja abaixo

# Windows, uma vez, como administrador: cópia da auditoria no Event Log
envguard eventlog install
```

### Exportação

Para levar segredos a outra máquina ou guardar uma cópia, exporte pelo navegador:

- **Vários projetos:** em `envguard home`, marque os arquivos no índice e clique em **Baixar zip…**. O zip tem uma pasta por projeto.
- **Um arquivo:** no editor (`envguard edit`), clique em **Baixar…**.

Cada exportação abre uma aprovação própria, **sempre com login ou código**, mesmo dentro da janela sem reautenticação. Depois de autorizar, você escolhe o formato:

- **Cifrado com senha (padrão):** arquivo `.age` cifrado com a senha que você digita duas vezes. Abre com `age -d arquivo.zip.age > arquivo.zip`.
- **Texto puro:** exige marcar o alerta de segurança. O arquivo baixado é legível por qualquer programa do seu usuário; apague-o assim que terminar.

A CLI monta o arquivo na memória e o entrega uma única vez ao navegador; nada é gravado por ela. A auditoria registra o formato, os arquivos e os nomes das variáveis, nunca os valores nem a senha. Com o login Google, um agente com automação de navegador consegue pedir e aprovar uma exportação (X7); com o app autenticador, não.

Rode `envguard` sem argumentos para ver todos os comandos, e `envguard help <comando>` (ou `envguard <comando> --help`) para as opções de cada um.

### Cofre local

O `init` grava o `.env.enc` num **cofre local**: uma pasta sua que é um repositório git (`%LOCALAPPDATA%\envguard\cofre` no Windows, `~/.local/share/envguard/cofre` no Linux e WSL, `~/Library/Application Support/envguard/cofre` no macOS). Nada do EnvGuard vai para o repositório do projeto, então funciona também em repositórios de clientes ou de código aberto.

- **Onde cada projeto fica:** pelo remote git do projeto (`github.com/voce/api/.env.enc`), igual em qualquer máquina. Projeto sem remote: `local/<nome>`, ligado à pasta nesta máquina.
- **Commit automático:** cada `init`, `encrypt`, `edit` e `recipients` vira um commit no cofre, só com a operação e o caminho, nunca nomes de variáveis ou valores. Um arquivo do cofre alterado fora do EnvGuard aparece em vermelho na próxima aprovação.
- **Remote privado (recomendado):** `envguard vault remote <url>` ou a página **Cofre** da home. Cada commit faz o push; o pull acontece ao abrir a home e antes do `edit`. Sem remote, perder o computador leva os arquivos junto, e a chave de recuperação sozinha não recupera nada.
- **Projetos antigos:** um `.env.enc` dentro do projeto continua valendo e tem precedência. Para levá-lo ao cofre: `envguard vault move`.
- **Atualizou de uma versão sem cofre:** não precisa rodar o `setup` de novo. O próximo `envguard init` cria o cofre; para ligar um remote privado, ou trazer o cofre de outro computador, use `envguard vault remote <url>` ou a página **Cofre** da home.

### Mais de um computador

O EnvGuard é de uso pessoal: cada instalação sua é um dispositivo com a própria chave, por exemplo o Windows e o WSL da mesma máquina, ou o seu notebook. A chave privada nunca sai do dispositivo (no Windows, protegida pelo DPAPI; no Linux, WSL e macOS, num arquivo `0600`). Cada dispositivo tem o seu clone do cofre, sincronizado pelo remote privado.

**1. No dispositivo novo**, rode `envguard setup` e escolha **Já tenho um cofre**, com o endereço do remote (ou, depois do setup, `envguard vault clone <url>`). No fim ele mostra a chave pública deste dispositivo (`age1…`), que não é segredo.

**2. Num dispositivo que já lê o cofre**, inclua a chave e cifre de novo. Pela web: `envguard home` → **Cofre** → **Dar acesso a outro computador**, cole a chave e aprove (o dispositivo novo mostra a chave dele na mesma página). Pelo terminal:

```bash
envguard recipients add age1...chave-nova --cofre
```

O comando pede aprovação, regrava todos os arquivos do cofre num único commit e faz o push. Sem outro dispositivo, rode o mesmo comando no novo, com `--identity recuperacao.txt`.

**3. No dispositivo novo**, `envguard vault sync` (ou **Sincronizar** na página Cofre).

- **Tirar um dispositivo** (vendeu o computador): `envguard recipients remove age1... --cofre`. Ele deixa de ler as próximas versões; os valores que já passaram por ele podem ter sido copiados, então troque as credenciais na origem.
- **A mesma variável mudou em dois computadores:** o `sync` para e mostra o arquivo e a variável, sem alterar nada. Escolha o lado com `envguard vault sync --manter aqui` ou `--manter remote` (ou pela home); a escolha vale só para essas variáveis.
- **Não copie a chave privada** de um dispositivo para outro: ela sairia da proteção, você não conseguiria revogar só uma das cópias, e a auditoria não distinguiria qual máquina usou os segredos.

## Instalação manual

| Sistema | Download |
|---|---|
| Linux / WSL (x86-64) | [`envguard-linux-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-amd64) |
| Linux (ARM64) | [`envguard-linux-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-arm64) |
| Windows (x86-64) | [`envguard-windows-amd64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-amd64.exe) |
| Windows (ARM64) | [`envguard-windows-arm64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-arm64.exe) |
| macOS (Apple Silicon) | [`envguard-darwin-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-arm64) |
| macOS (Intel) | [`envguard-darwin-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-amd64) |
| Hashes SHA-256 | [`SHA256SUMS`](https://github.com/americofreitasjr/envguard/releases/latest/download/SHA256SUMS) |

Todas as versões estão em [Releases](https://github.com/americofreitasjr/envguard/releases). Baixe o binário, confira o hash (`sha256sum -c SHA256SUMS --ignore-missing`), renomeie para `envguard` (`envguard.exe` no Windows) e coloque numa pasta do PATH.

- **Versão específica:** `ENVGUARD_VERSION=v0.1.1` antes do comando de instalação.
- **Binários sem assinatura:** o macOS e o SmartScreen do Windows podem pedir confirmação na primeira execução (no macOS: `xattr -d com.apple.quarantine envguard`).
- **Origem verificável:** cada binário tem um atestado de que foi compilado pelo GitHub Actions a partir da tag publicada: `gh attestation verify envguard-linux-amd64 --repo americofreitasjr/envguard`.
- **Do código-fonte:** `go build -o bin/envguard ./cmd/envguard` (Go 1.26 ou mais novo).

## Desinstalação

**Antes de tudo, tenha os valores em outro lugar.** Sem o EnvGuard (o arquivo do dispositivo ou a chave de recuperação), o `.env.enc` não pode mais ser lido. Copie os valores para onde eles vão ficar, por exemplo abrindo `envguard edit` em cada projeto.

**1. Em cada projeto**

- Tire o `envguard run --` dos scripts do `package.json` (ou de onde mais você usou).
- Remova o hook de pre-commit, se for o do EnvGuard:

  ```bash
  h="$(git rev-parse --git-path hooks)/pre-commit"; grep -q '# envguard-hook' "$h" && rm "$h"
  ```

  No PowerShell:

  ```powershell
  $h = Join-Path (git rev-parse --git-path hooks) 'pre-commit'; if (Select-String -Quiet '# envguard-hook' $h) { Remove-Item $h }
  ```

- Se o projeto ainda tem um `.env.enc` do modelo antigo, apague-o do repositório (`git rm .env.enc`). Mantenha o `.env` no `.gitignore`.

**2. Na máquina**

Os comandos abaixo apagam também o cofre local (os seus `.env.enc`). Se ele tem remote, o repositório remoto continua lá: apague-o no GitHub, GitLab ou servidor quando não precisar mais dele.

Linux, WSL e macOS:

```bash
rm -f ~/.local/bin/envguard
```

Linux e WSL:

```bash
rm -rf "${XDG_CONFIG_HOME:-$HOME/.config}/envguard" "${XDG_STATE_HOME:-$HOME/.local/state}/envguard" "${XDG_DATA_HOME:-$HOME/.local/share}/envguard"
```

macOS:

```bash
rm -rf ~/Library/Application\ Support/envguard ~/Library/Logs/envguard
```

Windows (PowerShell):

```powershell
$dir = Join-Path $env:LOCALAPPDATA 'Programs\envguard'
Remove-Item -Recurse -Force $dir, (Join-Path $env:APPDATA 'envguard'), (Join-Path $env:LOCALAPPDATA 'envguard') -ErrorAction SilentlyContinue
$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
$raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
$key.SetValue('Path', (($raw -split ';' | Where-Object { $_ -and $_ -ne $dir }) -join ';'), [Microsoft.Win32.RegistryValueKind]::ExpandString)
$key.Close()
Remove-Item -Force (Join-Path ([Environment]::GetFolderPath('Programs')) 'EnvGuard.lnk'), (Join-Path ([Environment]::GetFolderPath('Desktop')) 'EnvGuard.lnk') -ErrorAction SilentlyContinue
```

Se você rodou `envguard eventlog install`, remova também a fonte do Event Log, num PowerShell como administrador:

```powershell
[System.Diagnostics.EventLog]::DeleteEventSource('EnvGuard')
```

Os comandos acima apagam o executável, o arquivo do dispositivo (a chave) e a auditoria. Se quiser guardar o histórico, copie antes a pasta da auditoria. Se você instalou com `ENVGUARD_INSTALL_DIR` ou usou `ENVGUARD_DEVICE`/`ENVGUARD_AUDIT`, troque os caminhos pelos seus.

**3. O que fica com você**

- A chave de recuperação (por exemplo, `recuperacao-envguard.txt` no pendrive): ela abre os `.env.enc` antigos. Destrua-a quando não precisar mais deles.
- O acesso do login Google: em [Conta Google → Apps de terceiros](https://myaccount.google.com/connections), remova o EnvGuard. Ele só via o seu e-mail.

## Validação

Quer conferir as garantias na sua máquina? Siga o [roteiro de validação](docs/validacao.md), com valores de teste: ele mostra o que o EnvGuard bloqueia e o que, de propósito, não bloqueia.

## Documentação

| Documento | Conteúdo |
|---|---|
| [00 — Especificação inicial](docs/spec/00-especificacao-inicial.md) | Requisitos e premissas originais |
| [01 — Viabilidade e ameaças](docs/spec/01-viabilidade-e-ameacas.md) | Limites de segurança, modelo de ameaças, decisões D1–D6 |
| [02 — Arquitetura e stack](docs/spec/02-arquitetura-e-stack.md) | Componentes, comandos, stack (Go + age + OIDC), decisões P1–P8 |
| [03 — Aceitação e roadmap](docs/spec/03-aceitacao-e-roadmap.md) | Critérios de aceitação, testes de segurança, fases e evoluções |
| [04 — `.env.enc` versionado](docs/spec/04-env-enc-versionado.md) | `.env.enc` versionado como cofre, cifra por valor, editor visual (substitui partes do 01 e do 02) |
| [05 — Cofre local](docs/spec/05-cofre-local.md) | Usuário único, `.env.enc` num cofre local (repositório git do usuário, remote privado opcional) em vez do repositório do projeto (substitui partes do 04) |

## Contribuindo

Leia o [CONTRIBUTING.md](CONTRIBUTING.md). Vulnerabilidades: siga o [SECURITY.md](SECURITY.md) e **não** abra issue pública.

## Licença

[Apache-2.0](LICENSE). Veja também os [termos de uso](https://americofreitasjr.github.io/envguard/termos/) e a [política de privacidade](https://americofreitasjr.github.io/envguard/privacidade/). Site: <https://americofreitasjr.github.io/envguard/>. O nome "EnvGuard" não é licenciado para uso por forks (veja a seção 6 da licença).
