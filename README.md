<p align="center"><img src="assets/logo.svg" width="96" alt="EnvGuard"></p>

# EnvGuard

[![CI](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml/badge.svg)](https://github.com/americofreitasjr/envguard/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/americofreitasjr/envguard?include_prereleases&label=release)](https://github.com/americofreitasjr/envguard/releases)
[![Licença](https://img.shields.io/badge/licen%C3%A7a-Apache--2.0-blue)](LICENSE)

**Saiba quando e como seus segredos são pedidos.**

O EnvGuard tira o `.env` do disco e mostra na tela cada pedido de segredos, seu ou do agente de IA. Você aprova, e tudo fica registrado.

- **O agente não lê o `.env`:** os valores ficam cifrados num cofre seu, fora do repositório do projeto. Certificados, outros arquivos e chaves SSH também.
- **Cada uso é aprovado por você:** pelo celular, com a passkey do computador, com o código do app autenticador ou com o login Google.
- **Tudo fica registrado:** cada pedido, aprovado ou negado, aparece na auditoria.

> **Beta.** Guarde a chave de recuperação fora do computador e uma cópia dos segredos em outro lugar.

[![Vídeo: EnvGuard passo a passo](assets/video-poster.jpg)](https://americofreitasjr.github.io/envguard/#video)

## Começar em 3 passos

**1. Instale** onde os seus projetos rodam:

| Onde você roda os projetos | Instale em |
|---|---|
| Só no Windows (PowerShell, VS Code do Windows) | Windows |
| Só no WSL | WSL |
| Nos dois | Windows; depois de configurar e conectar o repositório do cofre, ele pergunta "Usar também no WSL?" e instala lá com uma aprovação |
| Linux ou Mac | nele |

Usa Windows e WSL? O EnvGuard precisa estar nos dois: o `npm run dev` do WSL chama o `envguard` do Linux, não o do Windows. Detalhes no [manual](docs/manual/README.md#windows-com-wsl).

Linux, WSL ou macOS:

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install.sh | sh
```

Windows (PowerShell, sem administrador):

```powershell
irm https://github.com/americofreitasjr/envguard/releases/latest/download/install.ps1 | iex
```

Prefere um gerenciador de pacotes? Em breve (os pacotes ainda não foram publicados): `brew install americofreitasjr/tap/envguard` (macOS e Linux) ou `scoop bucket add envguard https://github.com/americofreitasjr/scoop-bucket` e `scoop install envguard` (Windows). Detalhes em [instalação](docs/instalacao.md#homebrew-e-scoop).

**2. Configure este computador** (uma vez, num terminal fora do agente de IA)

```bash
envguard
```

Abre uma página com três passos: como você vai aprovar (celular, app autenticador ou login Google), onde ficam seus segredos (primeiro computador, outro que você já usa, ou "perdi meu computador") e a chave de recuperação.

**3. Proteja um projeto e rode**

```bash
cd ~/src/minha-api
envguard init
```

O EnvGuard abre em **Proteger uma pasta** com a pasta atual: ela mostra o que será feito (cifrar o `.env`, apagá-lo, ajustar o `.gitignore`) e você confirma. Depois, coloque `envguard run --` na frente dos scripts:

```json
{
  "scripts": {
    "start": "node dist/main.js",
    "start:dev": "envguard run -- nest start --watch"
  }
}
```

`npm run start:dev` abre a aprovação e, depois dela, o app sobe com os segredos. Mais no [guia para Node.js](docs/node.md).

## Como funciona

1. `envguard run -- <comando>` abre a janela do EnvGuard com a pergunta "Foi você que pediu isto?" e o comando em destaque.
2. Você autoriza pelo celular, com a passkey, com o código do app autenticador ou com o login Google. A aprovação vale só para aquele pedido; se não reconhece, nega.
3. A CLI decifra só na memória e entrega as variáveis ao processo. Nada fica no disco: nem texto puro, nem sessão, nem token.
4. `envguard` abre o **EnvGuard**: projetos, segredos, cofre, auditoria e configuração. É o único lugar de configuração, incluindo atualizar e desinstalar.
5. O cofre é um repositório git seu (privado), sincronizado entre os seus computadores. A criptografia usa [age](https://age-encryption.org).

```
envguard run -- npm run dev ──► "Foi você que pediu isto?" ──► celular, passkey, código ou login ──► npm run dev com os segredos
                                          └──► Negar: nada é entregue; o pedido fica na auditoria
```

## O que protege e o que não protege

- **Protege:** o agente que lê o `.env` por erro ou é induzido por prompt injection a rodar comandos com os segredos; segredos em texto puro no Git, em logs ou arquivos temporários; reaproveitar uma aprovação para outra operação.
- **Não protege:** um agente que **decida** contornar a ferramenta com os seus privilégios (ler a chave local, ler o ambiente de um processo já aprovado, mudar o código do projeto antes do próximo `run`).
- **Com o celular ou o app autenticador**, um agente que controle o navegador não consegue aprovar sozinho. Com o login Google, consegue clicar na conta já logada.

O EnvGuard garante que **nenhum processo recebe os segredos pelo EnvGuard sem que você veja e aprove aquele momento**. Os detalhes, ataque por ataque, estão em [Segurança](docs/seguranca.md).

## Comandos

| Comando | O que faz |
|---|---|
| `envguard` | Abre o EnvGuard (ou a configuração, na primeira vez) |
| `envguard init` | Abre "Proteger uma pasta" no EnvGuard, para a pasta atual |
| `envguard run [ambiente] -- <cmd>` | Pede aprovação e roda o comando com os segredos (do ambiente dito, como `dev`; sem dizer, do ambiente padrão do projeto, senão do `.env.enc`) |
| `envguard run <projeto>[:ambiente] -- <cmd>` | O mesmo, de qualquer pasta, pelo nome do projeto (`loja`, `loja:prd`) |
| `envguard edit [ambiente]` | Editor visual dos valores, após aprovação |
| `envguard ssh [servidor] [-- <cmd>]` | Conecta num servidor com uma chave SSH do cofre, depois da sua aprovação; sem servidor, lista os cadastrados |
| `envguard ssh --tunel <servidor>` | Abre só as portas configuradas em **Mais opções** do servidor, até Ctrl+C |
| `envguard check` / `hook` | Usados pelo git (pre-commit) e pela CI |

`eg` é um atalho de `envguard`, criado pelo instalador quando o nome está livre.

O resto (cofre, outros computadores, recuperação, auditoria, cópia dos segredos, atualização, desinstalação) fica no EnvGuard.

## Documentação

| Documento | Para quem |
|---|---|
| [Guia de uso](docs/uso.md) | Dia a dia: o app, cofre, outro computador, cópia dos segredos, recuperação |
| [Manual funcional](docs/manual/README.md) | Cada tela e cada caso de uso, com imagens |
| [Instalação e desinstalação](docs/instalacao.md) | Instalação manual, versões de teste, código-fonte, cliente OAuth próprio |
| [Segurança](docs/seguranca.md) | O que o EnvGuard garante e os ataques que funcionam de propósito |
| [Node.js](docs/node.md) | Scripts do `package.json`, `.env.test`, frameworks |
| [Validação](docs/validacao.md) | Roteiro para conferir as garantias na sua máquina |
| [Especificação](docs/spec/) | Decisões de projeto, modelo de ameaças e testes |

## Contribuindo

Leia o [CONTRIBUTING.md](CONTRIBUTING.md). Vulnerabilidades: siga o [SECURITY.md](SECURITY.md) e **não** abra issue pública.

## Licença

[Apache-2.0](LICENSE). Veja também os [termos de uso](https://americofreitasjr.github.io/envguard/termos/) e a [política de privacidade](https://americofreitasjr.github.io/envguard/privacidade/). Site: <https://americofreitasjr.github.io/envguard/>. O nome "EnvGuard" não é licenciado para uso por forks (veja a seção 6 da licença).
