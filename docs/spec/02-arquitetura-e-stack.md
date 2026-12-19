# 02 — Arquitetura e stack do MVP

> Status: **aprovada em 2026-12-14** (P1–P8 aceitas conforme recomendação). Cobre os itens 5, 6 e 7 da tarefa em `00-especificacao-inicial.md`. Parte das decisões já tomadas em `01-viabilidade-e-ameacas.md`: §0 (princípio), D2 (A2+A3), §9 (liberador genérico), §10 (OIDC pelo navegador, chave local).

## 1. Visão geral

**Um único binário de CLI**, sem app desktop, sem daemon, sem servidor e sem banco de dados. Roda em Windows, WSL2/Linux e macOS. Cada execução é autocontida: nasce, pede liberação, executa e morre.

> **Exceção no Windows (doc 06 §27.6, aprovada em 19/12/2026):** o release traz também o `envguardw.exe`, compilado do mesmo código como aplicativo de janela (sem console), só para o atalho e o link dos avisos. Continua um código só, sem daemon e sem servidor.

```
┌──────────────────────────── envguard (um processo por operação) ────────────────────────────┐
│                                                                                            │
│  pedido ──► liberador ──► desembrulha ──► decifra ──► executa ──► auditoria                │
│  (request)  (release)     identidade      .age        (runner)    (audit)                  │
│     │          │          (keystore)      (vault)                                          │
│     │          ▼                                                                           │
│     │   127.0.0.1:<porta> ◄── navegador ◄──► Google OIDC                                   │
│     │   página de aprovação/edição (HTML embutido)                                         │
│     ▼                                                                                      │
│  git, cwd, argv, cadeia de processos                                                       │
└────────────────────────────────────────────────────────────────────────────────────────────┘
```

O que **não** existe: processo residente, sessão, refresh token, arquivo temporário em texto puro, porta aberta fora da duração de um pedido. A janela opcional sem reautenticação (doc 01 §10.7) não cria estado: é calculada a partir da auditoria.

## 2. Componentes

| Pacote | Responsabilidade | Observação |
|---|---|---|
| `request` | Monta o pedido canônico: projeto (raiz git, remote, HEAD, sujo/limpo), arquivo, SHA-256 do `.age`, argv, cwd, host, cadeia de processos pai (heurística) | O hash do pedido vira o `nonce` do OIDC |
| `release` | Interface `Releaser`. Implementação do MVP: `oidc` (loopback + PKCE + nonce) | Evoluções: `kms`, `yubikey`, `hello` |
| `web` | Servidor HTTP efêmero em `127.0.0.1`, porta aleatória, um pedido, encerrado logo após. Páginas: aprovar, editar | HTML/CSS/JS mínimo embutido com `go:embed`, sem framework |
| `keystore` | Desembrulha a identidade age do dispositivo. Windows: DPAPI. Linux/WSL e macOS (MVP): arquivo `0600` | Evolução: Keychain no macOS, KMS (opção 3) |
| `vault` | Cifra e decifra com age para N recipients; lê e grava `.envguard/` | Usa a biblioteca de referência do age |
| `runner` | Executa o comando com as variáveis | Unix: `execve` (substitui o processo, com TTY e sinais perfeitos). Windows: processo filho, a CLI espera e repassa o código de saída, e o Ctrl+C chega naturalmente pelo console |
| `audit` | JSONL com cadeia de hashes + cópia no Windows Event Log | Nunca contém valores |

### Interfaces centrais

```go
// O pedido é imutável depois de montado; o hash dele vincula tudo.
type Request struct { /* projeto, arquivo, fileSHA256, argv, cwd, host, origem... */ }
func (r Request) Hash() [32]byte

// Liberador genérico: decide se esta operação está liberada.
type Releaser interface {
    Release(ctx context.Context, req Request) (Grant, error)
}

// Evidência da liberação; vai para a auditoria (sem tokens).
type Grant struct {
    Method   string    // "oidc-google"
    Subject  string    // sub/e-mail
    AuthTime time.Time
    Nonce    string    // == hex(req.Hash())
    secret   any       // só em memória; usado na opção 3 (access token p/ KMS)
}

// Desembrulho da identidade age; recebe o Grant para permitir a opção 3 sem mudar nada.
type KeyStore interface {
    Unwrap(ctx context.Context, g Grant) (age.Identity, error)
}
```

## 3. Arquivos e layout

> **Substituído:** esta seção e a §4 foram substituídas pelo doc 04 (`.env.enc` versionado como cofre, cifra por valor). Mantidas aqui só como histórico.

### No repositório (versionado)

```
.envguard/
  recipients.txt     # chaves públicas age: uma por dispositivo + recuperação (com comentário de origem)
  dev.age            # .env cifrado inteiro (D6)
  staging.age        # opcional, um arquivo por ambiente
```

O `.gitignore` deve conter `.env`, `.env.*` e `!.envguard/`. O `envguard init` confere isso.

### No dispositivo (não versionado)

| Item | Windows | Linux/WSL | macOS (MVP) |
|---|---|---|---|
| Config (`config.json`) | `%APPDATA%\envguard\` | `~/.config/envguard/` | `~/Library/Application Support/envguard/` |
| Identidade age embrulhada | DPAPI blob no diretório de config | arquivo `0600` | arquivo `0600` |
| Auditoria (`audit.jsonl`) | `%LOCALAPPDATA%\envguard\` + Event Log | `~/.local/state/envguard/` | `~/Library/Logs/envguard/` |

`config.json`: issuer OIDC, client_id, client_secret (do tipo "Desktop app", não secreto), e-mails permitidos, tempo máximo de `auth_time`, timeout do pedido.

## 4. Comandos do MVP

| Comando | Exige liberação? | O que faz |
|---|---|---|
| `envguard setup` | Não | **Uma vez por dispositivo.** Gera a identidade age, embrulha, grava a config OIDC, mostra a chave pública. Com `--recovery`, gera a identidade de recuperação e grava em arquivo para você levar para fora da máquina. **Rode fora do agente** |
| `envguard init` | Não | Cria `.envguard/recipients.txt` com o dispositivo atual + recuperação e confere o `.gitignore` |
| `envguard import [.env] [--as dev]` | Não | Cifra para os recipients e **remove** o original após confirmação. Avisa se o `.env` aparece no histórico do Git. Cifrar não precisa de chave privada |
| `envguard run [--env dev] -- <cmd...>` | **Sim** | Pedido → navegador → login → decifra → executa |
| `envguard edit [--env dev]` | **Sim** | Pedido → navegador → login → **a mesma página local vira um editor** (chave/valor) → salvar recifra. Os valores nunca passam pelo terminal |
| `envguard keys [--env dev]` | **Sim** | Lista **nomes** de variáveis, nunca valores |
| `envguard recipients add <pubkey>` / `sync [--all <dir>] [--identity <arquivo-recuperação>]` | **Sim**, uma liberação por lote | Recifra os arquivos de um ou vários projetos para a lista atual de recipients. A página de aprovação lista todos os arquivos afetados |
| `envguard log [--verify]` | Não | Mostra a auditoria e valida a cadeia de hashes |

O requisito "aplicação desktop para visualizar e editar" é atendido pela **página local no navegador**, depois do login. A janela de aprovação e o editor são a mesma página.

## 5. Fluxo de `run` em detalhe

1. Monta o `Request`. Se `git status` estiver sujo, marca `git_dirty=true` e lista os arquivos alterados (até N).
2. Grava o evento `requested` na auditoria.
3. Sobe o servidor em `127.0.0.1:0`, gera `id` aleatório (128 bits), abre o navegador (`explorer.exe`/`wslview` no WSL, `start` no Windows, `open` no macOS) e **também** imprime a URL no stderr.
4. A página mostra o pedido. "Negar" grava `denied`. Nada acontecendo em 120 s grava `expired`.
5. "Autorizar com Google" → Authorization Code + PKCE (S256), `nonce = hex(req.Hash())`, `max_age=0`, `login_hint` = e-mail permitido.
6. Callback: troca o código, valida o ID token (assinatura via JWKS, `iss`, `aud`, `exp`, `email_verified`, e-mail na lista permitida, `nonce`, `auth_time` ≤ 60 s). Qualquer falha grava `denied` com o motivo.
7. Grava `approved` com a evidência do `Grant`. Encerra o servidor. Descarta os tokens.
8. Desembrulha a identidade, decifra o `.age` **conferindo que o SHA-256 lido agora é o do pedido**, e monta o ambiente (atual + variáveis).
9. Grava `executed` e executa. No Windows, espera e grava `exited` com o código de saída. No Unix, o `execve` substitui o processo, então `exited` não é registrável sem um processo pai (limitação aceita; ver P6).

## 6. Stack

| Componente | Escolha | Justificativa |
|---|---|---|
| Linguagem | **Go** | Binário único e estático, compilação cruzada trivial para windows/linux/darwin, biblioteca padrão cobre HTTP, exec e JSON. Rápido de iterar com IA. Rust daria o mesmo resultado com mais tempo de compilação e mais código para o OIDC |
| Criptografia | **`filippo.io/age`** | Implementação de referência do próprio autor do formato. Formato estável, multi-recipient nativo, ecossistema de plugins (YubiKey, Secure Enclave, TPM) para a evolução |
| OIDC | **`golang.org/x/oauth2`** + **`github.com/coreos/go-oidc/v3`** | Bibliotecas consolidadas para fluxo de código + PKCE e validação de ID token/JWKS. Nada de JWT feito à mão |
| DPAPI e Event Log | **`golang.org/x/sys/windows`** | `CryptProtectData`/`CryptUnprotectData` e `svc/eventlog` já existem, sem cgo |
| QR do app autenticador | **`rsc.io/qr`** | Gera o QR do cadastro TOTP como SVG embutido, sem JavaScript nem imagem externa (doc 01 §10.6). BSD, sem dependências |
| Passkey (doc 06 §21) | **`github.com/go-webauthn/webauthn`** v0.18.2 | Verifica o cadastro e a assinatura da passkey (CBOR, COSE, atestação, assinatura e flags). Fazer à mão seria criptografia própria. Versão fixada e conferida no `go.sum`; traz dependências indiretas próprias (`fxamacker/cbor`, `go-tpm`, `golang-jwt`, `google/uuid`, `go-viper/mapstructure`, `tinylib/msgp`, `go-webauthn/x`), nenhuma usada direto pelo EnvGuard |
| UI | HTML + CSS + JS vanilla embutido (`go:embed`) | Sem Tauri, React, Node ou webview. A superfície de ataque é uma página estática em loopback |
| Avisos de aprovação (doc 06 §19) | Programas do sistema, sem dependência Go nova: `powershell.exe -NoProfile -NonInteractive -EncodedCommand` (notificação do Windows com o AppUserModelID `EnvGuard`, também pelo interop do WSL) e `notify-send` no Linux com área de trabalho | Sem bandeja nem processo residente: o `envguard` que faz o pedido mostra o aviso e segue. Falhou, nada aparece e nada muda |
| Config e auditoria | JSON / JSONL (stdlib) | Sem banco e sem dependência de parser |

**Dependências diretas:** 6 (`age`, `oauth2`, `go-oidc`, `x/sys`, `rsc.io/qr` e, desde 17/12/2026, `go-webauthn/webauthn`); `go-jose` só nos testes.

**Descartados e por quê:**

| Descartado | Motivo |
|---|---|
| Tauri + React | O navegador do sistema já é a UI; um app desktop adicionaria runtime, build, IPC e superfície sem ganho de segurança no modelo A2/A3 |
| libsodium | Exigiria definir formato próprio; o age já é o formato |
| Keychain (macOS) no MVP | Exige cgo ou chamar `security`; não muda a proteção contra o agente (A2/A3). Fica para a evolução |
| Daemon/broker | Sem gesto de hardware, ele não acrescenta barreira; só complexidade (§9.5 do doc 01) |
| Ícone na bandeja do Windows | Exigiria um processo residente (o app desktop/daemon descartado acima), uma dependência nova e um alvo sempre ligado. No lugar, o instalador do Windows cria um atalho "EnvGuard" no Menu Iniciar (e, se pedido, na área de trabalho) que roda `envguard home` e termina com a home (decidido em 15/12/2026) |

## 7. Decisões antes de implementar (todas aceitas conforme a recomendação)

| | Decisão | Decidido |
|---|---|---|
| P1 | Layout: `.envguard/<env>.age` + `recipients.txt` | **Sim**, como na §3 |
| P2 | Edição pela página local após o login (em vez de comando no terminal) | **Sim** |
| P3 | Provedor e conta: Google, OAuth Client "Desktop app" criado por você, lista de e-mails permitidos | Uma conta pessoal sua, com passkey |
| P4 | `import` remove o `.env` original | **Sim**, com confirmação. Remoção comum: apagamento seguro não é confiável em SSD e fica fora do escopo |
| P5 | Linguagem Go | **Sim** |
| P6 | No Unix, `execve` (sem registro de `exited`) ou processo filho (com registro, mas a CLI fica viva e repassa sinais) | **`execve`**: mais simples e com melhor comportamento de terminal; o resultado registrado é "executado" |
| P7 | Event Log no Windows exige registrar a fonte uma vez como admin (`envguard setup --eventlog`) | **Sim**, opcional; sem ela, só o JSONL |
| P8 | Valores com várias linhas e caracteres especiais no `.env`: qual parser | Formato `.env` simples (`CHAVE=valor`, aspas, `\n`), compatível com dotenv; sem interpolação `${}` |

## 8. Residual registrado (não resolvido pela arquitetura)

- Agente deliberado (A4) lê a identidade local e decifra sem liberação nem auditoria. **Aceito no MVP**; a correção é a opção 3 (KMS) ou um liberador de hardware.
- No WSL não há Event Log: a auditoria é só o JSONL local.
- Strings em Go não podem ser zeradas de forma confiável: os valores ficam na memória da CLI até o `execve`/fim do processo.
- A página de edição tem os valores no DOM do navegador enquanto aberta; uma extensão ou automação do navegador pode lê-los.
