# 05 — Revisão: cofre local, usuário único

> Status: **aprovada e implementada em 2026-12-15** (C1–C12 aceitas conforme a recomendação; ajustes da implementação no §15). **Substitui** o local do `.env.enc` definido no doc 04 (§1 itens 1–2, §3) e o modelo de recipients compartilhados. O formato do arquivo (doc 04 §2) não muda.

## 1. O que muda e por quê

Pedido do autor (15/12/2026):
1. **O EnvGuard é de usuário único.** Compartilhar segredos com outras pessoas enfraquece a proposta: o modelo de ameaça é o agente de IA na *sua* máquina, com os *seus* privilégios (doc 01 §0). Times precisam de um gerenciador de segredos com servidor, fora do escopo.
2. **O repositório do projeto deixa de ser o lugar do `.env.enc`.** Ele passa a morar num **cofre local**, uma pasta do usuário criada no `setup`.
3. **O cofre é um repositório git**, com remote privado opcional. O EnvGuard faz o commit de cada alteração e o push quando há remote, por uma tela própria.
4. **Numa máquina nova**, você informa o remote, o cofre é clonado e os projetos são religados às pastas locais.

```
antes (04):  projeto/.env.enc          (versionado no repositório do projeto)
depois (05): <cofre>/github.com/voce/api/.env.enc   (versionado no repositório do cofre)
             projeto/.env.enc          (opcional, compatibilidade)
```

**O que melhora:**
- Nada do EnvGuard vai para o repositório do projeto: nem nomes de variáveis, nem recipients, nem cifra no histórico (que, se a chave vazar um dia, fica decifrável para sempre).
- Funciona em repositórios que não são seus (cliente, código aberto), onde não dá para commitar um `.env.enc`.
- O cofre é o índice: a home lista o cofre, sem depender só da auditoria e de varredura.
- O mesmo usuário em várias máquinas (Windows e WSL, notebook) sincroniza por um único repositório privado.

**Precedente:** o `pass` (password-store) usa o mesmo modelo há anos: um arquivo cifrado por segredo, num repositório git, commit a cada alteração e sincronização por remote privado.

## 2. Onde fica o cofre

| Sistema | Padrão |
|---|---|
| Windows | `%LOCALAPPDATA%\envguard\cofre` |
| Linux / WSL | `${XDG_DATA_HOME:-~/.local/share}/envguard/cofre` |
| macOS | `~/Library/Application Support/envguard/cofre` |

`ENVGUARD_VAULT` troca o local, como `ENVGUARD_DEVICE` e `ENVGUARD_AUDIT`. O Windows e o WSL têm **cada um o seu clone** do cofre, sincronizados pelo remote. Apontar o WSL para o cofre do Windows (`/mnt/c/...`) não é suportado: perde o `0600`, é lento e mistura dois dispositivos num mesmo diretório de trabalho. Para o mesmo usuário, o setup do WSL oferece **usar o mesmo cofre do Windows deste computador** (doc 06 §20.3): continua sendo um clone próprio, do mesmo remote.

## 3. Identidade de um projeto no cofre

Cada arquivo do cofre tem um caminho derivado do projeto, igual em qualquer máquina:

```
<cofre>/<host>/<dono>/<repo>/<caminho no projeto>.enc
<cofre>/github.com/americofreitasjr/envguard/.env.enc
<cofre>/github.com/americofreitasjr/envguard/api/.env.staging.enc
<cofre>/local/<nome>/.env.enc          (projeto sem remote)
```

- **Com remote:** o `origin` do projeto, normalizado: sem esquema, usuário e `.git`; `git@host:dono/repo` vira `host/dono/repo`; host em minúsculas. Clones em pastas diferentes (Windows `C:\src\api`, WSL `~/src/api`) caem na mesma entrada.
- **Sem remote:** `local/<nome>`, com o nome escolhido no `init` (padrão: nome da pasta). A ligação com a pasta é guardada por máquina (§7).
- O caminho dentro do projeto é relativo à raiz do git, com links resolvidos dos dois lados (como `projects.RelPath`).

## 4. Qual arquivo vale

Para `run`, `edit`, `encrypt`, `recipients` e `check` num projeto:

1. Se existe `.env.enc` **no projeto**, ele vale (compatibilidade com o doc 04).
2. Senão, vale o arquivo do cofre correspondente (§3).
3. Se existem os dois, o `check` e a página de aprovação avisam: "há duas versões; use `envguard vault move` para ficar só com o cofre".

O `init` passa a gravar **no cofre** por padrão. Quem quiser o modelo do doc 04 usa `init --no-cofre` (C4).

## 5. Git do cofre

O cofre é um repositório git criado no `setup` (`git init`). O EnvGuard chama o `git` instalado; nenhuma dependência nova.

**Commit automático.** Toda operação que grava no cofre (`init`, `encrypt`, salvar no `edit`, `recipients add/remove`, `vault move`) termina com:
- `git add -- <arquivos que a própria operação gravou>` (nunca `git add -A`);
- `git commit -m "<operação> <host/dono/repo>/<caminho>"`. A mensagem tem só a operação e o caminho, **nunca valores nem nomes de variáveis**.
- `run` não grava, então não commita.

**Mudança feita fora do EnvGuard (adulteração).** Antes de cada operação, o EnvGuard confere se o arquivo do cofre está igual ao último commit. Se não estiver (alguém ou algum agente editou o arquivo), a página de aprovação mostra em vermelho "o arquivo do cofre foi alterado fora do EnvGuard" com as variáveis alteradas, e o commit automático **não** inclui essa alteração. Isso substitui o aviso do doc 04 (R15), que vinha do git do projeto.

**Remote.** Opcional e privado. A URL fica **no arquivo do dispositivo** (embrulhado, como a config OIDC), não só no `.git/config` do cofre: o EnvGuard sempre passa a URL explicitamente (`git push <url> HEAD`, `git fetch <url>`). Assim, um agente que troque o remote no `.git/config` não desvia o push nem o pull. Mudar o remote é uma operação de `config` e **sempre autentica** (doc 01 §10.7).

**Credenciais.** As do próprio git (credential helper, chave SSH, `gh auth`). O EnvGuard não pede, não guarda e não repassa token nenhum.

**Push.** Depois de cada commit, se houver remote, com tempo limite curto. Se falhar (sem rede, sem permissão), a operação **não falha**: a tela mostra "N alterações não enviadas" e o próximo commit tenta de novo.

**Pull.** Não acontece a cada `run` (lento, e quebraria sem rede). Acontece:
- ao abrir a home e no botão **Sincronizar**;
- em `envguard ssh` sem nome, e quando `ssh`, `run` ou `edit` não acham aqui o servidor, o projeto ou o ambiente pedido (doc 06 §64, 29/12/2026);
- antes de um `edit` (para não editar uma versão velha). **Exceção da home** (teste da rc.11, 20/12/2026): editar pela home não sincroniza antes nem espera o repositório; a fila do git da home já sincroniza ao abrir, no **Sincronizar** e depois de cada gravação, e um conflito aparece no Cofre (doc 06 §25.8). O `edit` no terminal continua sincronizando antes.

Estratégia: `fetch`; se der para avançar direto, avança; se as duas máquinas commitaram, rebase. Como o formato tem um valor por linha, mudanças em variáveis diferentes se juntam sozinhas. **Se a mesma variável mudou nas duas máquinas, o EnvGuard aborta o rebase, não resolve sozinho** e mostra quais arquivos e variáveis estão em conflito; você escolhe pelo editor qual valor fica.

## 6. Tela "Cofre" na home

Nova página da home (doc 04 §4.2), sem valores:
- local do cofre, último commit, alterações não enviadas, se está atrás do remote;
- **Conectar remote:** campo da URL, botão que testa (`git ls-remote`) e grava (pede autenticação, como todo `config`);
- **Sincronizar:** pull + push;
- aviso permanente quando **não há remote**: "se perder este computador, perde os arquivos do cofre; a chave de recuperação sozinha não basta".
- lista de entradas do cofre e a pasta ligada a cada uma nesta máquina (§7).

**Revisão de QA (19/12/2026).**

- **Procurar** aceita `~`, exige uma pasta que exista e recusa o disco inteiro (`/`, `C:\`, `/mnt`, `/mnt/<letra>`). Tem um prazo de 3 s, somado entre as pastas procuradas, e um limite de 20.000 pastas; mostra o que achou até ali e quantos projetos do cofre têm pasta lá. A home guarda as 5 últimas pastas procuradas e o resultado de cada busca por 5 minutos, só os caminhos e só em memória (não é estado novo); uma nova busca da mesma pasta nesse prazo usa o resultado guardado. O caminho digitado em "Ou informe o caminho" vale no lugar da pasta sugerida.
- **Dar acesso** recusa a chave de recuperação e uma chave que já abre todos os arquivos ("essa chave já tem acesso ao cofre"); **Tirar acesso** recusa a chave de recuperação (trocá-la é em Configuração → Recuperação → Criar outra chave de recuperação) e uma chave que não abre nenhum arquivo ("essa chave não tem acesso ao cofre"). Tudo antes da aprovação e sem gravar o nome; vale também para `recipients add|remove --cofre`.
- **Criar outra chave de recuperação:** o resultado diz onde ficou a chave nova e, se houver chaves de recuperação antigas em Downloads ou na pasta pessoal (conferidas só pelo nome), pede para apagá-las: a anterior não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do cofre.
- **Chave de recuperação registrada no repositório (quarta rodada, 19/12/2026).** O `computadores.json` vem do repositório e não é assinado: quem escreve no repositório (ou um computador que já tem acesso) pode pôr ali, na entrada `"recuperacao"`, qualquer chave. A chave registrada só vale, para não ser listada como computador em **Computadores com acesso** e para **Tirar acesso** a recusar como recuperação, enquanto a recuperação **própria** deste computador não abre os arquivos do cofre, a mesma regra do `adoptVaultRecovery` (doc 06 §17, item 2); e só quando ela mesma abre todos os arquivos. Com a recuperação própria abrindo os arquivos, a do repositório é ignorada. Assim, um computador com acesso não consegue se esconder da lista nem escapar do Tirar acesso gravando a própria chave como recuperação. Ligado ao R13 (a chave de recuperação é um recipient a mais) e ao R34 (o que vem do repositório do cofre não é confiável por si). Teste: T128 (`TestVaultRecoveryCannotHideComputer`). Residual: num computador novo, que ainda não adotou a recuperação, a chave registrada vale; ela só é aceita se abrir todos os arquivos, o que só os computadores do dono conseguem fazer.
- **Conectar o repositório publica a chave de recuperação (quarta rodada, 19/12/2026).** Ao conectar o repositório (Conectar na página Cofre ou `envguard vault remote <url>`), o computador já grava a chave pública de recuperação na entrada `"recuperacao"` do `computadores.json` e a envia junto. Antes, ela só era registrada ao abrir a home de novo ou ao dar acesso, e um segundo computador configurado nesse meio-tempo mostrava a recuperação como um computador "Sem nome", com **Tirar acesso** (achado B9 do manual). Teste: T130 (`TestVaultRemotePublishesRecovery`).
- **Sincronização:** o conflito continua na página e no Início até ser resolvido. Depois de um Sincronizar com erro, o repositório aparece como "sem resposta" e o envio como "não conferido" até um Sincronizar dar certo, e o Início mostra um item pendente. A coluna "Pasta neste computador" lista todas as pastas do projeto.

## 7. Máquina nova e ligação de projetos

1. `envguard setup` (método de aprovação, como hoje). Na mesma página: **"Já tenho um cofre"** → URL do remote → clone. No WSL de um Windows que já tem o EnvGuard com repositório privado, a opção recomendada é **"Usar o mesmo cofre do Windows deste computador"**: o endereço vem do Windows e o pedido de acesso abre já preenchido na home do Windows (doc 06 §20.3).
2. **Dar acesso ao dispositivo novo.** Os arquivos do cofre ainda não estão cifrados para a chave nova. A tela mostra a chave pública e duas saídas:
   - numa máquina que já lê: `envguard recipients add <chave> --cofre` (cifra de novo todo o cofre, um commit, push);
   - sem outra máquina: o mesmo comando aqui, com `--identity recuperacao.txt`.
3. **Ligar projetos.** A home varre as pastas que você indicar e liga cada projeto cujo remote bate com uma entrada do cofre: **sem estado novo**, a ligação é recalculada a cada varredura.
4. Projetos `local/<nome>` (sem remote) precisam de ligação manual: escolher a pasta na home. Essa ligação é **estado local por máquina**, num arquivo pequeno ao lado da auditoria (`ligacoes.json`: entrada → pasta). Não tem segredo. É uma exceção à regra "home sem estado novo" (C7). A segunda, aprovada pelo autor em 17/12/2026 (doc 06 §22.3), é o `padroes.json`, também ao lado da auditoria: pasta deste computador → nome do arquivo que `run` e `edit` usam sem tag. Também não tem segredo e não vai para o cofre. Desde o doc 06 §24 (18/12/2026), os dois saem: as pastas e os padrões vão para o registro de projetos no cofre (`projetos.json`, uma seção assinada por computador), e os arquivos antigos são apagados depois da migração.

## 8. Migração do doc 04

`envguard vault move [arquivo]` (ou o botão na home):
1. copia o `.env.enc` do projeto para o cofre e faz o commit no cofre;
2. pergunta se pode tirar o `.env.enc` do projeto (`git rm`), deixando você commitar no projeto;
3. lembra que o arquivo continua no **histórico** do repositório do projeto: se o repositório não é só seu, trate como exposto (rotacione os segredos quando puder).

Sem migração, nada quebra: o `.env.enc` do projeto continua valendo (§4).

## 9. O que fica em cada lugar

| Onde | O quê |
|---|---|
| Projeto | Nada do EnvGuard (ou o `.env.enc` antigo, por compatibilidade). O `.env` continua no `.gitignore` e não existe no disco |
| Cofre (repositório git do usuário) | Os `.env.enc`, no formato do doc 04 §2: nomes legíveis, valores cifrados, recipients = **seus dispositivos + chave de recuperação** |
| Remote do cofre (privado) | O mesmo conteúdo do cofre |
| Dispositivo: arquivo único embrulhado | Chave age + config de aprovação + **URL do remote do cofre** |
| Dispositivo: auditoria | `audit.jsonl` (+ Event Log), como hoje |
| Dispositivo: ligações | `ligacoes.json`, só para projetos sem remote (§7) |
| Dispositivo: ambiente padrão | `padroes.json`, pasta → arquivo usado sem tag (doc 06 §22.3) |

## 10. Comandos novos e alterados

| Comando | Autentica | O que faz |
|---|---|---|
| `envguard init [arquivo]` | Não | Cifra para o **cofre** (§3) e faz o commit; `--no-cofre` grava no projeto (modelo do doc 04) |
| `envguard vault status` | Não | Local, remote, último commit, pendências, conflito |
| `envguard vault sync` | Não | Pull + push (§5) |
| `envguard vault remote <url>` | **Sim** | Grava a URL no dispositivo |
| `envguard vault clone <url>` | Não | Máquina nova: clona o cofre (o `setup` também oferece) |
| `envguard vault move [arquivo]` | Não | Migra um `.env.enc` do projeto para o cofre (§8) |
| `envguard recipients add/remove --cofre` | Sim | Aplica a todo o cofre (substitui `--all <dir>` no caso comum) |
| `run`, `edit`, `encrypt`, `check` | como hoje | Resolvem o arquivo pela §4 |

## 11. Riscos novos e alterados

| # | Risco | Mitigação | Residual |
|---|---|---|---|
| R15 (alterado) | Substituição de valor no arquivo cifrado | Aviso de "alterado fora do EnvGuard" a partir do git do cofre; o commit automático não inclui alterações de fora (§5) | Uma troca que o agente **commite** no cofre passa sem aviso, como no doc 04. Evolução: MAC do arquivo |
| R16 (reavaliado) | Metadados: nomes de variáveis | Saem do repositório do projeto | Ficam no remote privado do cofre (R21) |
| R21 (novo) | **O remote do cofre revela metadados:** quais projetos e clientes você tem (pelos caminhos), nomes de variáveis, quando mudaram | Remote privado; aviso na tela de conectar | Quem tiver acesso ao remote vê a lista; os valores continuam cifrados |
| R22 (novo) | **Perder o cofre:** sem remote, perder a máquina leva os arquivos junto | Aviso permanente na home; o `setup` oferece conectar um remote | Sem remote, a chave de recuperação sozinha não recupera nada |
| R23 (novo) | **Desvio do remote:** o agente troca o remote no `.git/config` para puxar valores dele ou empurrar para um repositório dele | A URL vale a do arquivo do dispositivo e é passada explicitamente; mudar exige autenticação (§5) | O agente pode rodar `git push` por conta própria para outro lugar: entrega só cifra (R1) |
| R24 (novo) | Conflito de sincronização sobrescreve um valor | Rebase abortado em conflito; nunca resolve sozinho (§5) | Você escolhe o valor errado no editor |
| R25 (novo) | Ligação manual aponta a entrada errada para uma pasta (projeto sem remote) | A aprovação mostra a entrada do cofre e a pasta | Erro humano na ligação |

O compartilhamento entre pessoas sai do escopo: o `--recipient` e o `recipients add` continuam funcionando (são o mecanismo dos seus próprios dispositivos), mas a documentação não orienta a dar acesso a outras pessoas.

## 12. Testes novos (doc 03)

- T54: `init` sem `.env.enc` no projeto grava no cofre no caminho da §3 (remote SSH e HTTPS normalizados para a mesma entrada) e faz um commit cuja mensagem não contém nomes nem valores.
- T55: `run` e `edit` num projeto sem `.env.enc` usam o arquivo do cofre; com os dois, vale o do projeto e há aviso.
- T56: arquivo do cofre alterado fora do EnvGuard: a aprovação mostra o aviso e as variáveis; o commit seguinte não inclui a alteração.
- T57: com remote, cada commit faz push; push que falha não falha a operação e aparece como pendente.
- T58: remote trocado no `.git/config`: push e pull continuam indo para a URL do dispositivo.
- T59: duas máquinas mudam variáveis diferentes: o sync junta; mudam a mesma: aborta e aponta o conflito, sem alterar nada.
- T60: máquina nova: clone, `recipients add --cofre` numa máquina antiga, sync; a nova lê. Com `--identity` da recuperação, sem máquina antiga.
- T61: `vault move` copia, commita no cofre e só remove do projeto com confirmação.
- T62: varredura de canário (T1) também no cofre, no `.git` do cofre e nas mensagens de commit.

## 13. Decisões (todas aceitas conforme a recomendação)

| | Decisão | Decidido |
|---|---|---|
| C1 | Usuário único; compartilhar entre pessoas fora do escopo | **Sim** |
| C2 | `.env.enc` no cofre local por padrão | **Sim** |
| C3 | Cofre é repositório git, remote privado opcional | **Sim** |
| C4 | `.env.enc` no projeto continua valendo (compatibilidade) e tem precedência; `init --no-cofre` mantém o modelo antigo | **Sim** |
| C5 | Identidade do projeto = remote normalizado + caminho; sem remote, `local/<nome>` | **Sim** |
| C6 | Commit automático só dos arquivos da operação; push automático se houver remote | **Sim** |
| C7 | `ligacoes.json` por máquina só para projetos sem remote (exceção à regra "home sem estado novo"). Segunda exceção, aprovada em 17/12/2026: `padroes.json` por máquina, com o ambiente padrão de cada pasta (doc 06 §22.3). Substituídas em 18/12/2026 pelo `projetos.json` no cofre (doc 06 §24) | **Sim** |
| C8 | URL do remote no arquivo do dispositivo, passada explicitamente; mudar autentica | **Sim** |
| C9 | Pull na home, no Sincronizar e antes do `edit`; nunca no `run` | **Sim** |
| C10 | Conflito na mesma variável: abortar e mostrar, nunca resolver sozinho | **Sim** |
| C11 | Windows e WSL com clones próprios do cofre, sincronizados pelo remote | **Sim** |
| C12 | Telas (home "Cofre", setup "Já tenho um cofre", ligação de projetos) validadas no Figma antes do código | **Sim** |

## 14. Impacto nos documentos anteriores

| Documento | Item | Passa a ser |
|---|---|---|
| 00/01 | Escopo | Usuário único (C1) |
| 01 | R15, R16 | §11 deste doc; novos R21–R25 |
| 02 | Arquitetura "um binário" | Mantida: o git do cofre é o `git` instalado, chamado pela CLI |
| 04 | §1 itens 1–2, §3 (`.env.enc` versionado no projeto) | Cofre (§2–§4, §9); projeto vira compatibilidade |
| 04 | §4.2 home | Ganha a página "Cofre" e a ligação de projetos |
| 03 | T1 | Inclui o cofre e o `.git` dele (T62) |
| CLAUDE.md | Decisão "Formato: `.env.enc` versionado" | "`.env.enc` no cofre local (repositório git do usuário); no projeto só por compatibilidade" |
| README e site | "versionado no repositório", guia "mais de uma pessoa" | Cofre local; guia só para os seus dispositivos |

## 15. Notas da implementação (15/12/2026)

O que mudou em relação ao texto acima, ao implementar:

1. **Junção por variável, não `rebase`.** O git junta por linha e acusa conflito quando duas linhas vizinhas mudam, mesmo em variáveis diferentes. O `sync` faz a junção a três vias por variável (base, daqui, remote), comparando o texto cifrado de cada valor, e grava um commit de merge. A regra do §5 continua: variáveis diferentes se juntam; a mesma variável dos dois lados para tudo e nada é alterado. Mudança de recipients de um lado, com o arquivo alterado dos dois, também é conflito, para não misturar valores cifrados para listas de chaves diferentes.
2. **Resolver o conflito escolhendo o lado.** Em vez de abrir o editor com as duas versões (tela 4 do Figma), a página Cofre e o `envguard vault sync --manter aqui|remote` ficam com os valores de um lado **só para as variáveis em conflito**. A escolha é feita sobre o texto cifrado: nada é decifrado. Para conferir um valor antes, o editor continua disponível (pede aprovação).
3. **`vault clone` grava o remote com aprovação.** O clone em si não autentica; gravar a URL no dispositivo é um `config` e pede login ou código (C8). No `setup`, a URL vai junto na criação do dispositivo, que já é o momento confiável.
4. **`envguard vault link local/<nome> [pasta]`** faz pelo terminal a ligação manual do §7; a home faz o mesmo pela página "Ligar projeto".
5. **`init --nome <nome>`** escolhe o `local/<nome>` de um projeto sem remote; um nome já ligado a outra pasta é recusado.
6. **Commits independentes do git do usuário:** autor `EnvGuard`, sem assinatura e sem hooks; o remote é chamado com `GIT_TERMINAL_PROMPT=0` (nunca espera senha) e credenciais embutidas numa URL são ocultadas nas mensagens.
7. **O `check` avisa** (não falha) quando o projeto e o cofre têm o mesmo arquivo, e confere também os arquivos do projeto no cofre.
8. **Dispositivo configurado antes do cofre** (atualização): o `setup` continua recusando um dispositivo existente e indica o caminho. `envguard vault remote <url>` (ou Conectar na página Cofre) cria o cofre e o envia, se o remote está vazio, ou o traz do remote, se já tem arquivos. Um cofre criado aqui ainda sem arquivos é trocado pelo do remote no `sync`, em vez de acusar "sem histórico em comum".
9. **Dar acesso pela home:** num computador que ainda não lê arquivos do cofre, a página Cofre mostra a chave pública dele e os passos. Num que já lê, o cartão "Dar acesso a outro computador" recebe a chave e roda `recipients add <chave> --cofre` (aprovação, recifra, um commit e push). A chave é validada antes, e a do próprio computador é recusada.
