# EnvGuard — instruções para agentes

EnvGuard protege arquivos `.env`: a versão cifrada (`.env.enc`, valores cifrados com age) é versionada no repositório, e os valores são liberados por operação via login OIDC no navegador. Leia o README e `docs/spec/` antes de propor mudanças.

## Estado atual

- Especificação aprovada em `docs/spec/00` a `04`. O doc `04` substitui o layout e os comandos do `02`.
- Fases 1 e 2 implementadas em `cmd/` e `internal/` (edit, recipients, recovery, Event Log, CI). S7 concluído: o Google não força reautenticação com sessão ativa (esperado); o plano B é o modelo (aprovação = clique na página local, login = identidade) e o residual X5 está no doc 01 §10.3. Pendente: testes manuais com o agente (T22–T24) e o Event Log testado como administrador.
- Publicado como **beta** (15/12/2026): o README, o site e os termos liberam o uso com credenciais reais, com chave de recuperação e cópia dos segredos fora do computador. O critério do doc 03 §5 ainda está aberto e define a saída do beta. A regra de agentes abaixo (só credenciais fictícias) não muda.
- Doc 05 aprovado e implementado em 15/12/2026 (cofre local, usuário único; telas na página "Cofre local" do Figma; ajustes no doc 05 §15). O `init` grava no cofre; `--no-cofre` mantém o modelo do doc 04.
- Doc 06 aprovado e implementado em 15/12/2026 (experiência de uso: glossário, console reduzido ao essencial com a home como único lugar de configuração, modais sem script, README curto, atualização assinada e desinstalação pela home; telas na página "Experiência de uso (doc 06)" do Figma). `envguard` abre a home ou o setup; `config`, `recipients`, `recovery`, `vault`, `log`, `encrypt` e as opções do `setup`/`init` avisam por duas versões e depois saem. Abertos: trocar método e contas pela home, JSON do cliente OAuth na página do setup, F5. Doc 06 §14 (enviar arquivos .env pela home, R27, T66–T68) implementado em 16/12/2026. Doc 06 §15 (tags de ambiente, `envguard run <tag>`, "A organizar" no cofre, R28, T69–T72) aprovado e implementado em 16/12/2026; a recuperação dos arquivos juntados na v0.2.0 (§15.8) é feita com o autor. Doc 06 §16 (excluir arquivos protegidos pela home, R29, T73–T75) aprovado e implementado em 16/12/2026. Doc 06 §18 (janela de aplicativo: Edge/Chrome em modo app com perfil próprio, T76–T79; issue #7), §19 (avisos de aprovação no Windows, WSL e Linux, sem bandeja, link `envguard:` e página que fecha sozinha, R30, T80–T86; issue #8), §20 (onde instalar: Windows e WSL como computadores separados, uma porta por lado, nome da instalação, setup do WSL com o mesmo cofre do Windows, T87–T90; issue #9, spike S12) e §22 (projetos agrupados pela pasta deste computador e ambiente padrão por pasta em `padroes.json` local, segunda exceção ao C7, R32, T96–T99; issues #4 e #5) aprovados e implementados em 17/12/2026; telas do manual e do Figma ainda não refeitas. Doc 06 §21 (passkey como terceiro método: computador, celular ou chave física, cadastro protegido pelo método já configurado, origem exata, R31, `go-webauthn`, T91–T95; issue #6) aprovado e implementado em 17/12/2026 (`internal/passkey`; notas no §21.11; testes manuais com Windows Hello, celular, chave física e Touch ID pendentes; telas do manual pendentes). Doc 06 §24 (projetos com nome, pastas por computador e padrão por projeto num `projetos.json` no cofre, com uma seção assinada por computador; seletor de pastas na home; migração do `ligacoes.json`/`padroes.json`; R34, R35, T105–T110; issues #15 e #16) aprovado e implementado em 18/12/2026 (`internal/registry`; notas no §24.12). Doc 06 §25 (salvar pela home sem esperar o repositório, com envio em segundo plano; scripts das páginas locais só pelo pacote `internal/webjs`, liberados no CSP pelo hash; indicador "Gravando…"; T111–T114; issue #18) aprovado e implementado em 18/12/2026. Spikes S10 (passkey), S11 (bandeja e avisos) e S12 (WSL e Windows) em `docs/spikes/`. Termos internos (X5, S7, dispositivo, recifrar) não aparecem na interface; `TestNoJargonInUserText` confere.
- Atualização assinada (R26): o release precisa do secret `ENVGUARD_RELEASE_SIGNING_KEY` e da variável `ENVGUARD_RELEASE_PUBLIC_KEY` (gerados pelo autor com `go run ./cmd/releasesign genkey`); sem eles, a home só mostra o comando do instalador.
- Build e testes: `go build ./cmd/envguard`, `go test ./...` (veja CONTRIBUTING.md).

## Decisões já tomadas (não reabrir sem o autor)

- Princípio de segurança: fronteira de controle e observação, alvo A2+A3 (`01` §0, D2).
- Liberação: OIDC pelo navegador (Google), página local em `127.0.0.1`, `nonce = hash(pedido)`, chave local (`01` §10, opção 2). Segundo método: app autenticador TOTP (`01` §10.6), que fecha o X5.
- Arquitetura: um único binário de CLI, sem app desktop, daemon, servidor ou banco (`02`). Exceção no Windows: `envguardw.exe`, o mesmo código sem console, para o atalho e os avisos (doc 06 §27.6, 19/12/2026).
- Stack: Go, `filippo.io/age`, `golang.org/x/oauth2`, `github.com/coreos/go-oidc/v3`, `golang.org/x/sys`, `rsc.io/qr` (QR do app autenticador, `01` §10.6). Nenhuma outra dependência sem justificativa.
- Plataformas: Windows e WSL2 no MVP; macOS com o mesmo binário (chave em arquivo `0600`).
- Formato: cifra por valor, recipients no cabeçalho; o `.env` em texto puro é removido após o `init`/`encrypt` e nunca versionado (`04`).
- Cofre local (`05`, aprovado em 15/12/2026): usuário único, sem compartilhar com outras pessoas. O `.env.enc` fica num cofre do usuário que é um repositório git (commit automático, push se houver remote privado; URL do remote no arquivo do dispositivo). O `.env.enc` no projeto vale só por compatibilidade, com precedência. Único estado novo: `ligacoes.json` por máquina, para projetos sem remote.
- Dispositivo: um único arquivo com a chave age + config OIDC, embrulhado (DPAPI/`0600`). Auditoria em JSONL, sem outra base de dados (`04` §3).
- Janela sem reautenticação (`01` §10.7): opcional, padrão 0; dispensa só o login/código em `run` e `edit`, nunca o clique por operação; calculada da auditoria, sem estado novo. `recipients` e `config` sempre autenticam.
- Home e exportação (`01` §10.8, `04` §4.2, aprovadas em 15/12/2026; telas na página "Home, índice e exportação" do Figma "EnvGuard — Editor (validação)"): `envguard home` com índice de projetos derivado da auditoria e de varredura explícita, sem estado novo e sem valores na tabela. Exportação (zip pelo índice ou um arquivo pelo editor) com formato escolhido na hora: cifrado com senha (padrão) ou texto puro; sempre autenticação completa, nunca pela janela. PWA no Windows é só expectativa futura, não decisão.
- Licença: Apache-2.0.

## Regras invioláveis

- Usar **apenas credenciais fictícias** (valores canário). Nunca ler, pedir ou commitar credenciais reais.
- Não implementar criptografia própria. Não fazer parsing de JWT à mão.
- Nenhum valor de segredo em stdout/stderr da CLI, logs, auditoria, mensagens de erro ou arquivos temporários. A única exceção é a exportação em texto puro pedida pelo usuário no navegador (`01` §10.8): a CLI entrega a resposta HTTP montada em memória e nunca grava o arquivo.
- Nenhuma sessão, token ou cache de autorização persistido.
- Toda mudança que afete uma garantia (G1–G4) ou um risco (R1–R18) precisa atualizar `docs/spec/` e os testes correspondentes em `03`.
- Estas regras orientam agentes, mas **a segurança do EnvGuard não pode depender delas**: ela precisa ser imposta pelo código.

## Convenções

- Toda versão publicada traz notas de versão: a seção `## vX.Y.Z` no `CHANGELOG.md`, no formato das notas de release do GitHub, escrita e enviada antes da tag. O workflow de Release não publica sem ela. Passo a passo na skill `release` (`.claude/skills/release/SKILL.md`).

- Toda mudança que altere uma tela ou uma funcionalidade atualiza, no mesmo commit ou logo em seguida, o [manual funcional](docs/manual/README.md): as instruções do caso de uso e as telas em `docs/manual/img/`. As telas vêm de um ambiente isolado com dados fictícios, com a pasta pessoal como `/home/ana` e sem nome de usuário ou caminho real; comprima com pngquant. Se o comportamento mudou e a tela ainda não foi refeita, diga isso no manual.
- **Figma por issue:** toda funcionalidade desenhada no Figma (arquivo `5UjZrwk8ABS1j00k1Ehgxo`) fica numa página com o número e o título da issue, por exemplo `#7 · Home e aprovações em janela de aplicativo`. Sem issue, abra uma antes de desenhar. Depois de implementar, as telas do produto no Figma passam a refletir o que foi implementado de verdade (inclusive o que mudou na implementação), junto com o manual, e a página da issue vai para o histórico (organização na issue #10).
- Documentação e mensagens para o usuário em português.
- Commits no formato Conventional Commits (ver CONTRIBUTING.md).
