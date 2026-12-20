# 04 — Revisão: `.env.enc` versionado como cofre

> Status: **aprovada em 2026-12-14** (V1–V8 aceitas conforme recomendação). **Substitui** D6 (doc 01), P1 e a tabela de comandos (doc 02, §3–§4) quando aprovada.
>
> **Revisado pelo doc 05 (cofre local, 15/12/2026):** o `.env.enc` passa a morar num cofre do usuário, um repositório git próprio; o arquivo no projeto vale só por compatibilidade (`init --no-cofre`) e tem precedência. O formato (§2) e o editor (§5) não mudam. Comandos novos: `envguard vault status|sync|remote|clone|move|link` e `recipients --cofre`.

## 1. O que muda

Pedido do autor:
1. **A única base de dados é a chave.** Nada de `.envguard/`, de arquivo de recipients separado nem de cofre paralelo.
2. **O arquivo versionado é o `.env.enc`**, a versão cifrada do `.env`. É ele que vai para o Git/GitHub e é ele que o `envguard` consome.
3. **O `.env` em texto puro não é versionado** e, depois da conversão, também não fica no disco.
4. **Inicializador:** converte um `.env` com valores em texto puro em `.env.enc`.
5. **Edição visual** de variáveis existentes e novas, em um HTML extremamente simples.

```
antes:   .env (texto puro, ignorado pelo Git, legível pelo agente)
depois:  .env.enc (cifrado, versionado)        .env (não existe)
```

Essa mudança **melhora a segurança** em relação à primeira versão deste documento: o `.env` volta a ficar no `.gitignore`, como é o padrão dos projetos, e o arquivo versionado nunca tem o mesmo nome que o arquivo em texto puro.

## 2. Formato do `.env.enc`: cifra por valor

Os nomes das variáveis ficam legíveis e cada valor é cifrado individualmente com age. O arquivo carrega os próprios recipients no cabeçalho.

```dotenv
# envguard:v1
# envguard:recipients age1qyq...dispositivo-pc age1zk8...dispositivo-mac age1r3c...recuperacao
DB_HOST=envguard:v1:YWdlLWVuY3J5cHRpb24ub3JnL3YxCi0+IFgyNTUxOS...
DB_PASSWORD=envguard:v1:YWdlLWVuY3J5cHRpb24ub3JnL3YxCi0+IFgyNTUxOS...
# comentários são preservados
API_KEY=envguard:v1:YWdlLWVuY3J5cHRpb24ub3JnL3YxCi0+IFgyNTUxOS...
```

- **Valor:** `envguard:v1:` + base64 de uma mensagem age completa, cifrada para todos os recipients do cabeçalho.
- **Vários ambientes:** `.env` → `.env.enc`, `.env.staging` → `.env.staging.enc`. Cada arquivo é autocontido.

### Por que cifrar por valor, agora que o arquivo é separado

Com o `.env.enc` separado, cifrar o arquivo inteiro voltou a ser viável: o app não lê mais esse arquivo, então não há problema de compatibilidade. Mesmo assim, recomendo cifrar por valor:

| | Por valor (recomendado) | Arquivo inteiro |
|---|---|---|
| Diff no Git | Legível: mostra qual variável mudou | Ilegível |
| Juntar variáveis novas sem login | Sim (cifrar só precisa das chaves públicas) | Não (precisa decifrar o arquivo para recifrar) |
| Aprovação mostra quais variáveis mudaram desde o último commit (R15) | Sim | Não (só "o arquivo mudou") |
| Nomes das variáveis | Visíveis, mas sem custo real: o código versionado já os contém | Escondidos, sem ganho real pelo mesmo motivo |

É o mesmo modelo do dotenvx e do sops, mas usando só o age, sem criptografia própria.

## 3. O que fica em cada lugar

| Onde | O quê |
|---|---|
| Repositório | `.env.enc` (versionado): nomes, valores cifrados, recipients públicos |
| Repositório | `.env`: **não existe**. Fica no `.gitignore` por garantia |
| Dispositivo: **um único arquivo** | Identidade age + config de liberação (método; para o Google: issuer, client_id, e-mails permitidos; para o app autenticador: a chave TOTP; e a janela sem reautenticação, doc 01 §10.7), **tudo embrulhado junto** (DPAPI no Windows, `0600` no Unix). Juntar a config com a chave impede trocar o e-mail permitido ou o issuer sem também desembrulhar a chave |
| Dispositivo: auditoria | `audit.jsonl` (+ Event Log). É um log só de acréscimo, não uma base de dados; continua por ser requisito da especificação inicial. Eventos novos do doc 06 (aprovados em 20/12/2026): `original_removed` (só o caminho do arquivo apagado de Downloads, §31.5) e `reverted` (retirada de acesso desfeita porque o envio falhou, ligada ao mesmo pedido, §34.2); a desinstalação com retirada grava `reencrypted` e `uninstalled` no mesmo pedido (§34.1) |

**Hash da cadeia (quarta rodada de QA, 19/12/2026).** Antes de calcular o hash de um evento, a auditoria normaliza os campos para a forma em que a conferência os lê de volta (um mapa JSON, com as chaves em ordem). Um campo gravado como struct, com as chaves em outra ordem (por exemplo a lista de arquivos de um pedido com o nome do projeto), dava outro hash na conferência e acusava "hash não confere" sem que nada tivesse sido alterado (achado B10 do manual). Teste: T129 (`TestAppendStructFieldsVerify`).

**Trava entre processos (rede de testes, 19/12/2026).** A gravação na auditoria é exclusiva entre processos. O `audit.Append` abre o `audit.jsonl`, trava o próprio arquivo e só então lê o último hash e grava a linha; dentro do mesmo processo, um mutex ordena as gravações. A trava é `flock` no Unix e `LockFileEx` no Windows, neste num byte muito além do fim do arquivo para não bloquear a leitura por outros processos. Nenhum arquivo novo fica na pasta de estado (sem `.lock`). O `Append` espera até 10 s; depois disso falha com "a auditoria está ocupada por outro processo do EnvGuard; tente de novo" e não grava nada, e a operação é cancelada como em qualquer falha da auditoria. Antes, a home em segundo plano e um `envguard run` gravando ao mesmo tempo podiam gerar dois eventos com o mesmo `prev`, e a cadeia ficava quebrada para sempre (G4, R10). A pasta de estado é criada com `0700` e o `audit.jsonl` com `0600` (fora do Windows). Testes: T131 a T133.

**A config OIDC não pode ficar no `.env.enc`.** O agente pode editar o repositório; trocar o issuer por um provedor controlado por ele daria liberações falsas.

## 4. Comandos revisados

| Comando | Exige liberação? | O que faz |
|---|---|---|
| `envguard setup` | Não | Uma vez por dispositivo: cria o arquivo único (chave + config). Sem argumentos, abre a página local de configuração (§4.1); com `--email` e opções, configura o Google pela linha de comando |
| `envguard recovery create --out <arquivo>` | Não | Gera a chave de recuperação offline e registra a chave pública no dispositivo; o `init` passa a incluí-la |
| `envguard init [.env]` | Não | Cria o `.env.enc` com o cabeçalho (dispositivo + recuperação), cifra todos os valores, **remove o `.env`** após confirmação, ajusta o `.gitignore` (ver §6) e instala o hook de pre-commit. Avisa se o histórico do Git já contém o `.env` |
| `envguard encrypt [.env]` | Não | Para quando um `.env` em texto puro aparecer de novo (ex.: você colou variáveis novas). Junta ao `.env.enc`, adicionando ou substituindo variáveis, e remove o `.env` |
| `envguard edit [.env.enc]` | **Sim** | Abre o editor visual após o login. Grava direto no `.env.enc` |
| `envguard run [-f .env.enc] -- <cmd>` | **Sim** | Lê o `.env.enc` (padrão), pede liberação, decifra e executa |
| `envguard check` | Não | Falha se: o `.env` estiver rastreado pelo Git, o `.env.enc` tiver valor sem cifra, ou o `.env.enc` estiver ignorado. Usado no hook e no CI |
| `envguard hook install` | Não | Instala o pre-commit que roda `check` |
| `envguard recipients list` | Não | Lista os recipients, marcando este dispositivo e a recuperação |
| `envguard recipients add\|remove <age1...> [--all dir] [--identity arquivo]` | **Sim**, uma liberação por lote | Recifra um arquivo ou todos sob `dir`; `--identity` decifra com a chave de recuperação (dispositivo novo). Tudo é recifrado em memória antes de gravar |
| `envguard log [--verify]` | Não | Igual ao doc 02 |
| `envguard log --web` | Não | Página local só de leitura com a auditoria: mais recente primeiro, busca, filtro por tipo e por pedido, e o resultado do `--verify`. `127.0.0.1`, caminho imprevisível, só GET, confere o `Host`, CSP sem script; fica no ar 30 min ou até Ctrl+C |
| `envguard home [--scan <dir>]` | Não | Home local da aplicação (§4.2): estado do dispositivo, índice de projetos, auditoria, recuperação e recipients, configuração. Ações que exigem liberação abrem um pedido próprio |
| Exportar (pela home ou pelo editor) | **Sim**, sempre com autenticação completa | Baixa um ou mais arquivos decifrados num zip, cifrado com senha (padrão) ou em texto puro (doc 01 §10.8) |
| `envguard config` | Não | Mostra a configuração do dispositivo |
| `envguard config reauth <duração>` | **Sim**, sempre com autenticação completa | Muda a janela sem reautenticação (doc 01 §10.7); 0 = a cada solicitação; máximo 12 h |

### 4.1 Configuração pela página local (`envguard setup` sem argumentos)

Mesmas proteções da página de aprovação: `127.0.0.1` com porta aleatória, caminho imprevisível, anti-CSRF em todo POST, CSP sem script e sem recurso externo, `no-store`, e encerramento em 10 minutos ou ao concluir. Passos:

1. **Escolher o método e a janela.** "Login Google do EnvGuard" só aparece habilitado nos binários oficiais (cliente embutido) e com o Google acessível. "App autenticador" está sempre disponível. O campo "Reautenticar depois de" começa em 0 ("a cada solicitação"); só aceita os valores da lista (doc 01 §10.7).
2. **Google:** login OIDC com PKCE e `nonce` aleatório; exige `email_verified`. A conta entra na lista de permitidas. "Adicionar outra conta" faz outro login (`prompt=select_account`) na mesma página. O dispositivo é salvo com `allow_missing_auth_time` (S7).
   **App autenticador:** a chave TOTP (160 bits, gerada no início) aparece como QR em SVG embutido e, sob demanda, em texto. O dispositivo só é salvo depois que um código válido do app é digitado.
3. **Chave de recuperação:** opcional. Gravada em `~/recuperacao-envguard.txt` (`0600`, sem sobrescrever); a página mostra só o caminho, nunca o conteúdo.
4. **Pronto:** resumo e o próximo passo (`envguard init`).

A auditoria registra `setup` com o método, a chave pública e os e-mails (Google). A chave TOTP nunca sai do arquivo do dispositivo: não vai para o terminal, a auditoria nem o log.
| `envguard eventlog install` | Não (exige administrador) | Windows: registra a fonte `EnvGuard`; cada evento da auditoria passa a ser copiado para o log Application |

### 4.2 Home e índice de projetos (`envguard home`)

Mesmas proteções do `log --web`: `127.0.0.1` com porta aleatória, caminho imprevisível, `Host` conferido, CSP sem script externo, `no-store`; POST só com anti-CSRF; fica no ar 30 minutos ou até Ctrl+C. A home **não libera nada sozinha**: "Abrir no editor", "Exportar", recipients e `config reauth` criam um pedido próprio, com `origin_heuristic=home`, e passam pela aprovação normal. `setup` e `eventlog install` continuam só no terminal.

- **De onde vem o índice, sem estado novo:** dos caminhos dos eventos `init`, `encrypt` e `requested` da auditoria, mais as pastas que o usuário varrer (`--scan` ou o campo da página; ignora `node_modules` e `.git` e não segue symlinks). A lista é montada a cada abertura e nada é guardado. Um caminho que não existe mais aparece como "não encontrado"; um caminho forjado na auditoria só gera uma linha a mais.
- **O que a tabela mostra:** projeto, arquivo, remote, número e nomes das variáveis (já legíveis no `.env.enc`, R16), estado do `check` (`.env` em texto puro, `.env.enc` não commitado, `.gitignore` incompleto) e último uso segundo a auditoria. **Nunca valores**, nem mascarados. Só o cabeçalho e os nomes de cada `.env.enc` são lidos.
- **Seleção e zip:** o usuário marca arquivos na tabela e clica em "Baixar zip…"; a seleção vive só no formulário. O zip é organizado por projeto (`<projeto>/.env`, `<projeto>/.env.staging`) e segue o doc 01 §10.8.

- **Revisão de QA (19/12/2026):** no `envguard log`, o comando aparece como o shell lê, com aspas simples, e um argumento com caractere de controle no formato `$'…'`; cada evento ocupa uma linha. O último uso "exportado" só conta depois do download (evento `exported`).

Saem: `import` (virou `init`/`encrypt`) e `keys` (os nomes já são legíveis no `.env.enc`).

## 5. Editor visual

A opção mais simples é a **mesma página local** do fluxo de aprovação. Não precisa de app desktop.

```
envguard edit  →  navegador: página do pedido  →  login Google  →  editor
```

```
┌─ EnvGuard · projeto-x · .env.enc ───────────────────────────┐
│  DB_HOST       [ ••••••••••••  👁 ]              [🗑]        │
│  DB_PASSWORD   [ ••••••••••••  👁 ]  alterada    [🗑]        │
│  API_KEY       [ ••••••••••••     ]  será removida [↺]      │
│  [+ nova variável]                                          │
│                                     [Cancelar]  [Salvar]    │
└─────────────────────────────────────────────────────────────┘
```

- **Tecnologia:** um HTML com CSS e JS puro, embutido no binário. Sem framework e sem recurso externo. Desenho validado no Figma ("EnvGuard — Editor (validação)").
- **Política de segurança da página (CSP):** só roda o script embutido, liberado pelo seu hash SHA-256 (`script-src 'sha256-…'`). Nada de script inline extra, handlers em atributos, imagens ou conexões (`default-src 'none'`). Exceção do doc 06 §29.8 (aprovada em 20/12/2026): `connect-src 'self'`, só para o `POST …/prazo` do botão "Mais 10 minutos", feito pelo comportamento `mais-tempo` do `internal/webui`; o `editor.js` continua sem `fetch`. O formulário só envia para a própria página. A página de aprovação continua sem nenhum script.
- **Valores mascarados por padrão.** O olho mostra e esconde um valor por vez, sem recarregar a página.
- **Remover pede confirmação.** A linha fica marcada como "será removida" e pode ser desfeita até salvar.
- **Adicionar variável** cria uma linha sob demanda (até 200 por edição). O rodapé resume as alterações; "Salvar" fica desativado sem alterações ou com nome vazio, inválido ou repetido. O servidor repete essas validações.
- **Salvar:** a CLI cifra só os valores alterados ou novos, preserva a ordem e os comentários, grava o `.env.enc` e encerra o servidor. Nenhum `.env` é criado.
- **Sessão:** a página vale para uma edição; fechar ou salvar encerra tudo.
- **Baixar:** o botão abre a aprovação de exportação (`op=export`) só com este arquivo, com os mesmos formatos e a mesma autenticação completa do doc 01 §10.8. Aprovar a edição não aprova a exportação.

## 6. `.gitignore`

Muitos templates de `.gitignore` têm `.env*` ou `.env.*`, padrões que **também ignoram o `.env.enc`**. O `init` garante:

```gitignore
.env
.env.*
!.env.enc
!.env.*.enc
```

## 7. Riscos novos e alterados

| # | Risco | Mitigação | Residual |
|---|---|---|---|
| R12 (reduzido) | `.env` em texto puro commitado | O `.env` continua no `.gitignore` e o `init`/`encrypt` o remove do disco. O hook com `check` bloqueia commit de `.env` ou de valor sem cifra no `.env.enc`. `check` no CI como segunda barreira | O hook não vem no clone (`envguard hook install` em cada cópia). Quem já fez push de `.env` em texto puro precisa rotacionar os segredos |
| R15 (novo) | **Substituição de valor:** qualquer um com as chaves públicas, inclusive o agente, consegue cifrar um valor e trocar uma linha (ex.: apontar `API_URL` para um servidor do atacante) | A página de aprovação lista as variáveis alteradas em relação ao último commit e avisa se o `.env.enc` tem alterações não commitadas | Uma troca commitada pelo agente passa sem aviso. Evolução: MAC do arquivo com segredo compartilhado entre os recipients (modelo do sops) |
| R16 (descartado) | Metadados expostos: nomes e quantidade de variáveis | Nenhuma necessária: os nomes já estão no código versionado (`process.env.STRIPE_SECRET_KEY`, `os.getenv(...)`), então o `.env.enc` não revela nada que quem lê o repositório já não saiba | Desprezível: só variáveis que não aparecem no código (usadas por ferramentas, ou sobras) |
| R18 (novo) | `.env` em texto puro recriado no disco (você cola variáveis, ou uma ferramenta gera) e fica lá | `envguard check` acusa `.env` presente; `run` avisa na aprovação que existe um `.env` em texto puro no projeto | Até ser convertido, ele fica legível pelo agente, como hoje |
| R19 (novo) | Texto puro exportado pelo navegador | Ver doc 01 §4 e §10.8 | O arquivo baixado fica fora do controle do EnvGuard |
| R20 (novo) | Exportação em lote com um único gesto | Ver doc 01 §4 e §10.8 | Com o Google, X7 (doc 03) |

O risco do app ler valores cifrados (R17 da versão anterior) **deixa de existir**: o app nunca encontra o `.env.enc` pelo nome padrão e recebe só as variáveis injetadas.

## 8. Impacto nos documentos anteriores

| Documento | Item | Passa a ser |
|---|---|---|
| 01 | D6 (arquivo inteiro) | Por valor (§2) |
| 01 | §8.1 `recipients.txt` | Recipients no cabeçalho do `.env.enc` |
| 02 | P1 (layout `.envguard/`) | `.env.enc` na raiz do projeto, versionado |
| 02 | P4 (`import` remove o original) | Mantido, agora no `init`/`encrypt` |
| 02 | §3–§4 (layout e comandos) | §3–§4 deste doc |
| 03 | F3, F4, F9, T1 | Ajustar: `init` gera `.env.enc`; `keys` sai |

**Novos testes:**
- T25: o hook bloqueia commit com `.env` rastreado ou com valor sem cifra no `.env.enc`.
- T26: `check` no CI falha nos mesmos casos e quando o `.env.enc` está ignorado.
- T27: `init` em `.env` com comentários, aspas, `export` e valores de várias linhas: todos os valores fazem ida e volta e o `.env` é removido.
- T28: a página de aprovação lista as variáveis alteradas desde o último commit.
- T29: `encrypt` junta variáveis novas sem login e sem alterar os valores existentes.
- T30: `init` com `.gitignore` contendo `.env*` adiciona as exceções e o `.env.enc` passa a ser rastreável.

## 9. Decisões (todas aceitas conforme a recomendação)

| | Decisão | Decidido |
|---|---|---|
| V1 | Cifra por valor, nomes legíveis | **Sim**: o nome já está no código, então não há custo de segurança |
| V2 | Recipients no cabeçalho do `.env.enc` | **Sim** |
| V3 | Chave + config OIDC em um único arquivo embrulhado | **Sim** |
| V4 | Auditoria continua como arquivo de log (não é base de dados) | **Sim** (requisito 7 da especificação inicial) |
| V5 | Editor visual = página local após o login | **Sim** |
| V6 | Hook de pre-commit + `check` para CI no MVP | **Sim** |
| V7 | Cifrar todos os valores (inclusive não secretos, como `PORT`) | **Sim**: mais simples, sem lista de exceções |
| V8 | `init`/`encrypt` removem o `.env` após converter | **Sim**: com o `.env` no disco, o agente continua lendo tudo |
