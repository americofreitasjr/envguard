# EnvGuard

Proteção para arquivos `.env`: os segredos ficam cifrados no repositório, e cada uso exige a sua liberação explícita, feita fora do terminal.

> **Status:** protótipo (Fase 1) em desenvolvimento. O login Google ainda não foi validado de ponta a ponta. **Não use com credenciais reais.**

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

## Uso (protótipo)

```bash
go build -o bin/envguard ./cmd/envguard

# uma vez por máquina, fora do agente de IA
envguard setup --client-file client_secret.json --email voce@gmail.com

# no projeto: cifra o .env em .env.enc, remove o .env, ajusta .gitignore e instala o hook
envguard init

# variáveis novas coladas num .env são juntadas ao .env.enc
envguard encrypt

# executa com aprovação no navegador
envguard run -- npm run dev

envguard check          # usado pelo hook de pre-commit e no CI
envguard log --verify   # confere a integridade da auditoria
```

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
