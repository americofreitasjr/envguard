# EnvGuard

[![CI](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml/badge.svg)](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/americofreitasjr/envguard?include_prereleases&label=release)](https://github.com/americofreitasjr/envguard/releases)
[![Licença](https://img.shields.io/badge/licen%C3%A7a-Apache--2.0-blue)](LICENSE)

Proteção para arquivos `.env`: os segredos ficam cifrados no repositório, e cada uso exige a sua liberação explícita, feita fora do terminal.

> **Status:** MVP (Fases 1 e 2) em validação. O fluxo com o login Google foi testado de ponta a ponta; falta o período de uso só com valores de teste ([roteiro](docs/validacao.md)). **Ainda não use com credenciais reais.**

## O problema

Agentes de IA (Claude Code, Copilot, Cursor etc.) leem o sistema de arquivos e executam comandos no terminal. Um `.env` em texto puro fica ao alcance deles, seja por erro, seja por prompt injection.

O EnvGuard não tenta impedir o agente de usar os segredos. Ele garante que **você decide cada momento em que um processo recebe os segredos**, e que cada decisão fica registrada.

## Como vai funcionar

```
envguard run -- npm run dev
```

1. A CLI abre no navegador uma página local com o pedido: projeto, arquivo, comando e diretório.
2. Você autoriza com login OIDC (Google no MVP), com reautenticação a cada pedido.
3. A CLI decifra o `.env.enc` (a versão cifrada e versionada do `.env`), injeta as variáveis no processo e registra a operação.
4. Nada fica para trás: nem sessão, nem token, nem arquivo em texto puro.

O mesmo binário roda em Windows, WSL2/Linux e macOS. A criptografia usa [age](https://age-encryption.org).

## O que protege e o que não protege

| Protege contra | Não protege contra |
|---|---|
| Agente que lê o `.env` por erro | Agente que extrai deliberadamente a chave local (será resolvido na evolução com KMS ou hardware) |
| Agente manipulado por prompt injection que tenta rodar comandos com os segredos | O que o processo autorizado faz com os segredos depois de recebê-los |
| Segredos em texto puro no Git, na nuvem, em logs ou arquivos temporários | Leitura do ambiente de um processo em execução pelo mesmo usuário |
| Reaproveitar uma autorização para outra operação | Código do projeto alterado para vazar segredos no próximo `run` aprovado |

A análise completa está no [modelo de ameaças](docs/spec/01-viabilidade-e-ameacas.md).

### Ataques que funcionam, de propósito

Um agente que **decida** contornar a ferramenta, com os seus privilégios de usuário, consegue fazer o seguinte. É o limite assumido do MVP (testes X1–X5 em [`03`](docs/spec/03-aceitacao-e-roadmap.md)):

| # | Ataque | Resultado |
|---|---|---|
| X1 | No Linux/WSL/macOS, ler o arquivo do dispositivo (`0600`) e decifrar com `age` | Funciona, sem aprovação e sem auditoria |
| X2 | No Windows, chamar o DPAPI como o usuário e decifrar | Funciona, sem aprovação e sem auditoria |
| X3 | Depois de um `run` aprovado, ler o ambiente do processo filho | Funciona |
| X4 | Alterar o código do projeto para enviar as variáveis para fora e esperar o próximo `run` aprovado | Funciona; o único aviso é "Git sujo" na página de aprovação |
| X5 | Com automação do navegador, clicar em "Autorizar" e escolher a conta Google já logada | Funciona com o Google, que não exige senha de novo. Não deixe a automação de navegador do agente no perfil logado no Google |

O que o EnvGuard garante é que **nenhum processo recebe os segredos pelo EnvGuard sem que você veja e aprove aquele momento**, e que tudo fica registrado. A evolução prevista (chave em KMS/Key Vault ou em hardware) fecha X1 e X2.

## Instalação

Baixe o binário da [última versão](https://github.com/americofreitasjr/envguard/releases/latest). Todas as versões estão em [Releases](https://github.com/americofreitasjr/envguard/releases).

| Sistema | Download |
|---|---|
| Linux / WSL (x86-64) | [`envguard-linux-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-amd64) |
| Linux (ARM64) | [`envguard-linux-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-arm64) |
| Windows (x86-64) | [`envguard-windows-amd64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-amd64.exe) |
| Windows (ARM64) | [`envguard-windows-arm64.exe`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-arm64.exe) |
| macOS (Apple Silicon) | [`envguard-darwin-arm64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-arm64) |
| macOS (Intel) | [`envguard-darwin-amd64`](https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-darwin-amd64) |
| Hashes SHA-256 | [`SHA256SUMS`](https://github.com/americofreitasjr/envguard/releases/latest/download/SHA256SUMS) |

**Linux / WSL**

```bash
cd /tmp && curl -fLO https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-linux-amd64 && curl -fLO https://github.com/americofreitasjr/envguard/releases/latest/download/SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing && install -m 0755 envguard-linux-amd64 ~/.local/bin/envguard
```

**Windows (PowerShell)**

```powershell
mkdir $env:LOCALAPPDATA\Programs\envguard -Force | Out-Null
Invoke-WebRequest https://github.com/americofreitasjr/envguard/releases/latest/download/envguard-windows-amd64.exe -OutFile $env:LOCALAPPDATA\Programs\envguard\envguard.exe
# adicione $env:LOCALAPPDATA\Programs\envguard ao PATH do usuário
```

**macOS:** baixe o binário da sua arquitetura, rode `chmod +x` e mova para uma pasta do `PATH`. Os binários ainda não são assinados: o macOS e o SmartScreen do Windows podem pedir confirmação na primeira execução (no macOS, `xattr -d com.apple.quarantine envguard`).

**Verificar a origem:** cada binário tem um atestado de que foi compilado pelo GitHub Actions a partir da tag publicada:

```bash
gh attestation verify envguard-linux-amd64 --repo americofreitasjr/envguard
```

Para compilar do código-fonte: `go build -o bin/envguard ./cmd/envguard` (Go 1.26 ou mais novo).

## Uso

```bash
# uma vez por máquina, fora do agente de IA
envguard setup --client-file client_secret.json --email voce@gmail.com

# no projeto: cifra o .env em .env.enc, remove o .env, ajusta .gitignore e instala o hook
envguard init

# variáveis novas coladas num .env são juntadas ao .env.enc
envguard encrypt

# executa com aprovação no navegador
envguard run -- npm run dev

# editor visual no navegador, após aprovação
envguard edit

envguard check          # usado pelo hook de pre-commit e no CI
envguard log --verify   # confere a integridade da auditoria

# chave de recuperação offline e novas máquinas
envguard recovery create --out recuperacao.txt
envguard recipients add age1... --all ~/source

# Windows, uma vez, como administrador: cópia da auditoria no Event Log
envguard eventlog install
```

## Validação

Antes de usar credenciais reais, siga o [roteiro de validação](docs/validacao.md).

## Documentação

| Documento | Conteúdo |
|---|---|
| [00 — Especificação inicial](docs/spec/00-especificacao-inicial.md) | Requisitos e premissas originais |
| [01 — Viabilidade e ameaças](docs/spec/01-viabilidade-e-ameacas.md) | Limites de segurança, modelo de ameaças, decisões D1–D6 |
| [02 — Arquitetura e stack](docs/spec/02-arquitetura-e-stack.md) | Componentes, comandos, stack (Go + age + OIDC), decisões P1–P8 |
| [03 — Aceitação e roadmap](docs/spec/03-aceitacao-e-roadmap.md) | Critérios de aceitação, testes de segurança, fases e evoluções |
| [04 — `.env.enc` versionado](docs/spec/04-env-enc-versionado.md) | `.env.enc` versionado como cofre, cifra por valor, editor visual (substitui partes do 01 e do 02) |

## Contribuindo

Leia o [CONTRIBUTING.md](CONTRIBUTING.md). Vulnerabilidades: siga o [SECURITY.md](SECURITY.md) e **não** abra issue pública.

## Licença

[Apache-2.0](LICENSE). O nome "EnvGuard" não é licenciado para uso por forks (veja a seção 6 da licença).
