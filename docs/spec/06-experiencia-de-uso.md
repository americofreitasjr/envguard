# 06 — Experiência de uso: avaliação e plano

> Status: **aprovada em 15/12/2026**, com as recomendações do §7 (1: sim; 2: opção (a); 3: manter 30 minutos com aviso; 4: substituída pela 5; 5: sim) e com os modais do §8. As seções 9–12 (README, atualização, desinstalação) foram acrescentadas e aprovadas em 15/12/2026, com as recomendações do §12 (6: assinar; 7: (b); 8: sim; 9: a ordem proposta). O §13 (reavaliação funcional e decisão 10) foi aprovado em 15/12/2026. Não muda garantias (G1–G4) nem riscos (R1–R18). F1 implementada em 15/12/2026, exceto a revisão uma a uma de todas as mensagens de erro (princípio 4), que segue junto com a F2. F2–F4 e o §13 implementados em 15/12/2026: home com 5 itens e lista de verificação, Proteger um projeto, Exportar e Remover em modais, Cofre por estados com computadores com nome, aprovação com a pergunta primeiro, setup em três passos com "Perdi meu computador", Configuração pela home, atualização assinada (novo risco R26 no doc 01, testes T63–T65 no doc 03), desinstalação pela home, console reduzido (`envguard` abre a home ou o setup; os comandos retirados avisam por duas versões) e README curto com `docs/uso.md`, `docs/instalacao.md` e `docs/seguranca.md`. Ficam abertos: trocar o método de aprovação e as contas pela home (§13.2-9), o caminho do JSON do cliente OAuth na página do setup (decisão 5) e a F5 (validação com pessoas). O §14 (enviar arquivos .env pelo navegador) foi aprovado e implementado em 16/12/2026, sem a caixa de colar (decisão 11: não, por enquanto). O §15 (tags de ambiente e "A organizar") foi aprovado e implementado em 16/12/2026, com as recomendações das decisões 12 a 15 (falta a recuperação do §15.8, feita com o autor). O §16 (excluir arquivos protegidos) foi aprovado e implementado em 16/12/2026, com as recomendações das decisões 16 a 18.

## 1. Por que este documento

As funções entraram uma a uma, cada uma pensada a partir da segurança: setup, init, cofre, remote, recipients, recuperação, janela, exportação. Todas fazem sentido isoladas. Juntas, porém, a ferramenta mostra ao usuário o **modelo interno** (chaves age, recipients, repositório git do cofre, entrada `local/<nome>`, residual X5) em vez das **tarefas** dele: proteger um projeto, rodar o app, usar outro computador, recuperar após uma perda.

Este documento avalia a experiência no console e na web, jornada por jornada, e propõe um plano em fases. O objetivo é que o EnvGuard não nasça com fama de complexo. A segurança não pode piorar: toda melhoria abaixo mantém a aprovação por operação e as regras do CLAUDE.md.

Método: leitura da ajuda (`internal/cli/help.go`), de todas as mensagens da CLI, das telas `homepage.html`, `setup.html`, `approve.html`, do README, e execução dos comandos num computador não configurado.

## 2. Diagnóstico geral

| # | Problema | Onde aparece |
|---|---|---|
| D1 | **Conceitos demais antes do primeiro uso.** Para rodar o primeiro `npm run dev`, a pessoa decide: método de aprovação, janela de reautenticação, cofre novo ou existente, endereço do remote, chave de recuperação e onde guardá-la. | setup, README |
| D2 | **Vocabulário interno na interface.** "recipients", "recifrar", "identidade age", "entrada do cofre", "residual X5", "spike S7", "auth_time", "heurística", "hash do pedido". | CLI, home, aprovação |
| D3 | **Vocabulário inconsistente.** dispositivo / computador / máquina; remote / repositório privado; "execute" / "rode"; "erro: uso:" / "erro: use:". | todas as mensagens |
| D4 | **Dois modelos convivem.** `.env.enc` no projeto (doc 04) e no cofre (doc 05), com precedência do projeto, `--no-cofre`, `vault move`, aviso de "duas versões". Para quem começa agora, o modelo antigo só confunde. | init, aprovação, home |
| D5 | **Web e console sem divisão clara.** Algumas páginas agem (Cofre), outras só mostram e mandam ao terminal (Recuperação, Configuração), sem critério visível. | home |
| D6 | **Jornadas importantes não têm caminho.** "Perdi o computador", "trocar o método de aprovação", "adicionar outro e-mail" e "tirar um computador" não têm fluxo próprio; dependem de combinar comandos. | CLI, home |
| D7 | **Falta o "onde estou e o que falta".** Não há um comando ou tela que diga o estado e o próximo passo. `envguard` sem argumentos só mostra a ajuda, mesmo num computador sem setup. | CLI, home |

## 3. Achados por jornada

Severidade: **A** impede ou confunde a tarefa principal; **M** gera dúvida ou passo a mais; **B** acabamento.

### J1. Instalar e configurar o primeiro computador

| Sev | Achado | Proposta |
|---|---|---|
| A | O passo 1 do setup junta três decisões: método de aprovação, janela de reautenticação e cofre (novo/existente + URL). A janela é escolhida antes de a pessoa entender o que é aprovar. | Passo 1 só com o método. Janela fica 0 por padrão e sai do setup (muda-se depois em Configuração). Cofre vira um passo próprio, com "novo" pré-selecionado e a URL só ao escolher "já tenho". |
| A | O setup recusa um computador já configurado. A home (Configuração) diz `envguard setup # refaz a configuração`, o que é falso. | Corrigir o texto já. Depois, permitir mudar método e contas por `config`/home (J6). |
| M | As mensagens do setup por terminal citam "spike S7", "auth_time" e "residual X5" (`cli.go` ~264). | Trocar por uma frase: "A aprovação vale pelo clique na página local. Não deixe automação de navegador do agente no perfil logado no Google." |
| M | A chave de recuperação é gravada num caminho e a pessoa precisa movê-la. Não há confirmação de que fez isso, e a home continua mostrando "Registrada" mesmo com o arquivo ainda no disco. | Na tela final e na home: "A chave ainda está em <caminho>" enquanto o arquivo existir (só checagem de existência, sem ler). |
| B | "Passo 1 de 4" conta passos que não aparecem para todos (contas só no Google). | Contar só os passos do caminho escolhido. |

### J2. Proteger um projeto (`init`)

| Sev | Achado | Proposta |
|---|---|---|
| M | O resultado mistura o que foi feito com avisos (hook, .gitignore, cofre sem remote, sem recuperação) e às vezes não fecha com o próximo passo. | Saída padrão de 3 blocos: **Feito** (lista curta), **Atenção** (no máximo 2 avisos, por prioridade), **Próximo passo** (um comando: `envguard run -- <seu comando>`). |
| M | `--no-cofre`, `--recipient` e `encrypt` aparecem na ajuda como se fossem do dia a dia. | Mover para "avançado" (§5, F2). |
| B | `envguard vault` num computador sem setup diz que "o envguard init cria", mas o init falha sem setup. | Mensagens condicionais ao estado: sem setup, todo comando aponta primeiro para `envguard setup`. |

### J3. Uso diário (`run`, `edit`, aprovação)

| Sev | Achado | Proposta |
|---|---|---|
| A | A página de aprovação é vista várias vezes por dia e lista 9 campos com o mesmo peso: operação, diretório, projeto, git remote, git, host/usuário, origem "(heurística, não confiável)", hash. A pergunta real — *foi você que pediu isto, neste projeto?* — se perde. | Hierarquia: título com a pergunta, o **comando** grande, o **projeto** (nome + pasta) e, se houver, **um** alerta de risco em destaque. O resto vai para "Detalhes do pedido" recolhido. Alertas de risco (arquivo alterado fora do EnvGuard, comando inesperado) nunca ficam recolhidos. |
| M | "Operação: run" repete o título; "Origem" com "(heurística, não confiável)" gera desconfiança sem dizer o que fazer. | Remover a linha "Operação"; "Origem" vai para os detalhes, com a frase "Quem pediu, segundo o sistema (pode ser imitado)". |
| B | O terminal mostra só a URL. Quem não vê o navegador abrir não sabe que precisa ir lá. | "Aguardando sua aprovação no navegador… (abra: <url>)", e ao final "Aprovado." ou "Negado." numa linha. |

### J4. Cofre e remote

| Sev | Achado | Proposta |
|---|---|---|
| A | A página Cofre tem até 8 blocos ao mesmo tempo (sem acesso, configurar, sem remote, conectar, estado, varrer, tabela, dar acesso) e notas longas. | A página passa a ter **um estado principal por vez**, na ordem: (1) não há cofre → escolher; (2) este computador não lê → passos de acesso; (3) conflito → escolher lado; (4) sem remote → conectar; (5) normal → estado, tabela e ações secundárias. As notas explicativas vão para um "Como funciona" recolhido. |
| M | Projetos e Cofre têm tabelas parecidas (arquivo, pasta, estado) com colunas diferentes. A pessoa não sabe qual abrir. | Projetos = "meus projetos" (uso, aviso, editar, exportar). Cofre = sincronização, remote e computadores com acesso. A coluna "Pasta nesta máquina" do Cofre passa a ser um estado na tabela de Projetos ("pasta não encontrada → procurar"). |
| M | "Entrada do cofre", "ligar", `local/<nome>` são termos internos. | "Projeto sem repositório git" e "Escolher a pasta deste projeto". |

### J5. Segundo computador e perda do computador

| Sev | Achado | Proposta |
|---|---|---|
| A | **Perdi o computador** não tem fluxo: é preciso saber encadear `setup` → `vault clone` → `recipients add <minha chave> --cofre --identity <arquivo>` → `vault sync`. É a jornada em que a pessoa está mais nervosa. | Opção no passo do cofre do setup: **"Recuperar com a chave de recuperação"** (URL do remote + arquivo da chave). O setup clona, dá acesso a este computador usando a chave de recuperação (com aprovação) e lembra de tirar o computador perdido. Comando equivalente: `envguard recovery restore`. |
| M | Os computadores com acesso aparecem só como chaves `age1…`. Para tirar um computador perdido, a pessoa precisa saber qual chave é qual. | Mostrar "Computadores com acesso" com um nome legível (ver decisão §7-2) e botão "Tirar acesso", que pede aprovação. |
| M | Dar acesso pela home funciona, mas a outra ponta mostra o comando `recipients add` como caminho principal em alguns textos (setup concluído, card "Já tenho um cofre"). | Todos os textos apontam primeiro para "no outro computador: envguard home → Cofre → Dar acesso a outro computador"; o comando fica como alternativa. |
| B | O card "Dar acesso" diz que a chave aparece em "Configuração", mas a página Configuração não mostra a chave deste computador. | Mostrar a chave pública em Configuração (com botão copiar) e corrigir o texto. |

### J6. Configuração e manutenção

| Sev | Achado | Proposta |
|---|---|---|
| A | Não dá para trocar Google → app autenticador, adicionar um e-mail ou rever a janela sem apagar o dispositivo. | `envguard config` vira o lugar das mudanças (método, contas, janela, remote), todas com autenticação completa; a página Configuração da home ganha os mesmos botões. |
| M | A página Recuperação e recipients só manda comandos `--all <pasta>`, que dependem de saber onde estão os projetos. Com o cofre, `--cofre` resolve tudo. | Botão "Incluir a chave de recuperação em todos os arquivos" (pede aprovação); `--all` some dos textos. |
| M | `recipients list` fora de um projeto devolve erro do Go em inglês (`open .env.enc: no such file or directory`). | Erros de arquivo sempre traduzidos e com o próximo passo. |

### J7. Home: navegação e permanência

| Sev | Achado | Proposta |
|---|---|---|
| M | 6 itens no menu, um deles "Recuperação e recipients". | Menu: **Início, Projetos, Cofre, Auditoria, Configuração**. A recuperação vira seção de Configuração; os computadores com acesso ficam no Cofre (J4). |
| M | O Início mostra selos como "fecha o X5" e "log --verify". | Trocar por uma **lista de verificação** com o próximo passo: computador configurado · chave de recuperação fora do computador · cofre com remote · auditoria íntegra. Cada item pendente tem um botão. |
| B | A home fecha em 30 minutos e pede Ctrl+C; quem abriu pelo atalho não entende quando a página para de responder. | Aviso visível 2 minutos antes e página "A home foi encerrada; rode envguard home para abrir de novo" (ver decisão §7-3). |

## 4. Princípios para as próximas telas e mensagens

1. **Tarefa antes de conceito.** Títulos e botões dizem o que a pessoa quer fazer ("Usar outro computador"), não o mecanismo ("Adicionar recipient").
2. **Um vocabulário.** Glossário abaixo, usado igual na CLI, na web e no README. Códigos da spec (X5, S7, R7, G2) nunca aparecem na interface.
3. **Uma ação principal por tela**, com o botão primário único.
4. **Toda mensagem de erro diz o que aconteceu e o que fazer**, em uma linha, com o comando ou o botão. Formato: `erro: <o que houve>. <o que fazer>: <comando>`.
5. **Paridade web/console.** Toda tarefa do dia a dia pode ser feita nos dois. Onde a web não age (setup inicial, Event Log), ela mostra o comando com botão de copiar e diz por quê.
6. **Divulgação progressiva.** Detalhes técnicos ficam recolhidos; alertas de risco nunca.
7. **Sempre um próximo passo.** Toda saída de sucesso termina com o que fazer a seguir, quando houver.

### Glossário proposto

| Usar | Em vez de |
|---|---|
| computador | dispositivo, máquina |
| computadores com acesso | recipients, destinatários |
| chave deste computador | chave pública age, recipient do dispositivo |
| repositório privado do cofre | remote (no texto corrido; "remote" fica nos comandos) |
| projeto sem repositório git | entrada `local/<nome>` |
| escolher a pasta do projeto | ligar |
| cifrar de novo | recifrar |
| exportar | baixar cópia, exportação |
| proteger um projeto | init, encrypt (no texto para o usuário) |
| arquivo da chave de recuperação | identidade age |
| login ou código | autenticação completa (no texto para o usuário) |

## 5. Plano em fases

Cada fase é entregável sozinha e mantém os testes existentes. Telas novas passam antes pelo Figma (arquivo do editor, página nova), como nas fases anteriores.

### F1 — Correções e linguagem (rápido, sem mudança de comportamento)

- Corrigir textos falsos: "envguard setup refaz a configuração"; "a chave aparece em Configuração" (e mostrar a chave lá); `vault` sem setup.
- Tirar X5, S7, `auth_time`, "heurística" e "hash" da interface; aplicar o glossário em CLI, home, setup, aprovação e README.
- Padronizar erros (princípio 4): uma passada em todas as mensagens de `internal/cli`, traduzindo erros do sistema de arquivos e do git.
- Teste: um teste de mensagens que falha se a saída da CLI ou dos templates contiver `X5`, `S7`, `recipient` (fora de `recipients` como nome de comando) ou erros em inglês conhecidos.

### F2 — Orientação: "onde estou e o que falta"

- `envguard` sem argumentos abre a home (decisão 5). Sem setup, abre o setup.
- Console reduzido ao essencial (decisão 5): ajuda só com os comandos que ficam; os retirados avisam e apontam para a home por duas versões, e depois saem.
- Início da home com a lista de verificação (J7) e menu com 5 itens.
- Saída do `init` e do `run` no formato Feito / Atenção / Próximo passo (J2, J3).

### F3 — Telas que ficam no caminho

- Página de aprovação com hierarquia nova (J3). É a tela mais vista e a que mais pesa na percepção de complexidade.
- Página Cofre por estados (J4) e separação Projetos × Cofre.
- Setup com passos separados e janela fora do primeiro passo (J1).
- Modais na home onde hoje há troca de página (§8).

### F4 — Jornadas que faltam

- **Recuperar após perda** no setup e em `envguard recovery restore` (J5).
- **Computadores com acesso** com nome e "Tirar acesso" (J5), conforme a decisão §7-2.
- **Mudar a configuração** sem refazer o setup: método, contas, janela, remote (J6).
- Incluir a chave de recuperação em todos os arquivos com um botão (J6).

### F5 — Validação com pessoas

- Roteiro com 5 tarefas, cronometradas, com 3 a 5 desenvolvedores que nunca usaram o EnvGuard, só com credenciais fictícias: (1) instalar e configurar; (2) proteger um projeto Node e rodar `npm run start:dev`; (3) mudar um valor; (4) usar um segundo computador; (5) simular a perda do primeiro computador.
- Critério proposto para sair do beta (somar ao doc 03 §5): as tarefas 1–3 sem ajuda em até 10 minutos no total; as tarefas 4–5 só com a home e o README, sem perguntar ao autor.

## 6. O que não muda

- A aprovação por operação, a autenticação completa para configuração e exportação, e nenhuma sessão persistida.
- Nenhum valor de segredo em saída, log ou tela fora do editor e da exportação pedida no navegador.
- Nenhuma dependência nova. As melhorias são de texto, template e fluxo de comandos existentes.

## 7. Decisões para o autor

1. **Aposentar o modelo do `.env.enc` no projeto para quem começa agora?** Proposta: `--no-cofre` e `vault move` continuam funcionando, mas saem da ajuda principal e da home (só aparecem quando há um `.env.enc` no projeto). O aviso "duas versões" continua.
2. **Nome dos computadores.** Para "Computadores com acesso" mostrar "Notebook do trabalho" em vez de `age1…`, é preciso guardar um nome por chave. Opções: (a) um arquivo `computadores.json` no próprio cofre (sem segredo, sincronizado, alterado só com aprovação), o que é um estado novo; (b) só o nome do host, mostrado quando a chave é deste computador, sem estado novo, e as outras chaves continuam como `age1…` com os 8 primeiros caracteres. Recomendação: (a), porque a jornada "perdi o computador" depende de saber qual chave tirar.
3. **Home que expira em 30 minutos.** Manter (é o que limita a exposição da página local) e melhorar o aviso, ou aumentar quando aberta pelo atalho do Windows. Recomendação: manter 30 minutos com aviso e página de encerramento.
4. **`envguard` sem argumentos mostrando o estado.** Ler o dispositivo para mostrar o estado não pede aprovação nem decifra nada. Recomendação: sim. *Substituída pela decisão 5: sem argumentos, abre a home.*
5. **A home como único lugar de configuração** (pedido do autor, aprovado em 15/12/2026). O console fica com o que precisa de terminal: `envguard` (abre a home ou o setup), `run`, `init` (depende da pasta atual; passa a juntar variáveis num arquivo existente, no lugar do `encrypt`), `edit`, `check` e `hook` (git e CI), `eventlog` (pede administrador no Windows), `version` e `help`. Saem do console, ficando só na home: `setup` com opções, `config`, `recipients`, `recovery`, `vault`, `log` e `encrypt`. O código das operações continua (a home já chama as mesmas funções), então os testes continuam valendo; só a entrada pelo terminal some. Cada comando retirado funciona por duas versões com um aviso que aponta a página da home, e depois sai. O setup por terminal com cliente OAuth próprio (`--client-file`, para quem compila do código-fonte) passa para a página do setup, que aceita o caminho do JSON. A página continua servida pela CLI em `127.0.0.1`: um app instalável (PWA) reabriria a decisão "sem app desktop nem daemon" do doc 02 e fica para depois.

Com as decisões, a ordem sugerida é F1 → F2 → F3 → F4, com F5 rodando sobre o resultado de F3.

## 8. Modais na home

Pedido do autor: hoje algumas ações levam a outra página e voltam pelo botão Voltar ("Ligar a uma pasta", por exemplo). Um modal mantém a pessoa no contexto da tabela e é um padrão familiar.

**Onde usar.** Ações curtas com um formulário ou uma confirmação: escolher a pasta de um projeto, dar acesso a outro computador, tirar acesso, conectar o repositório do cofre, varrer uma pasta, incluir a chave de recuperação em todos os arquivos, escolher o lado num conflito, e confirmar ações que mudam algo (mover para o cofre).

**Onde não usar.**
- **Aprovação:** continua numa aba própria, servida pelo processo que pediu. Ela é a fronteira de segurança: a home nunca a exibe dentro de si (a CSP já proíbe moldura, `frame-ancestors 'none'`).
- **Editor e exportação:** páginas próprias, com aprovação própria.
- **Setup:** é um passo a passo, e cada passo já ocupa a tela.
- **Tabelas e auditoria:** conteúdo longo fica na página.

**Como, sem script.** A home não roda JavaScript (CSP `default-src 'none'`, sem `script-src`), e isso deve continuar. *(Revisto no §25: a home pode rodar os scripts do pacote único, liberados pelo hash; os modais continuam sem script.)* O modal usa o seletor CSS `:target`: o botão é um link `#dar-acesso`, o modal é um bloco com esse id que fica visível só quando é o alvo, e fechar é um link `#` (o botão Voltar do navegador também fecha). O formulário dentro do modal envia normalmente; o resultado volta à mesma página com a mensagem. Os modais com dados que dependem de uma busca (pastas encontradas na varredura) abrem pelo endereço com parâmetros, `?entrada=…#ligar`, e a página já vem com o modal aberto.

**Acessibilidade.** Título do modal como `h2` com `id` ligado por `aria-labelledby`, `role="dialog"`, o primeiro campo com `autofocus` quando o modal vem aberto do servidor, e um link "Cancelar" visível. Sem script, o foco não fica preso no modal; é aceitável para formulários curtos.

**Primeiros candidatos.** "Ligar a uma pasta" (hoje uma página), "Dar acesso a outro computador" e "Conectar repositório" (hoje cartões grandes no meio da página Cofre). Tirar esses cartões da página é também o que permite a página Cofre por estados (J4).

## 9. README

**Problema.** O README tem 363 linhas e mistura públicos: quem quer entender o que é, quem quer instalar, quem compila do código-fonte, quem quer o modelo de ameaças. No GitHub, a pessoa precisa rolar por pré-release, cliente OAuth próprio, tabela de ataques, lista de 16 comandos e 70 linhas de desinstalação manual antes de achar o que procura.

**Proposta.** O README responde só a três perguntas, em até ~120 linhas: *o que é*, *como começo*, *é seguro?*

1. **O que é** — uma frase, uma imagem ou o vídeo curto, e três tópicos (o agente não lê o `.env`; cada uso é aprovado por você; os valores ficam cifrados num cofre seu).
2. **Começar em 3 passos** — instalar (um comando por sistema), `envguard` (abre a configuração no navegador), `envguard init` e `envguard run -- npm run dev`. Exemplo de `package.json` em 6 linhas.
3. **Como funciona** — cinco tópicos e uma figura do fluxo pedido → aprovação → comando.
4. **O que protege e o que não protege** — cinco linhas, com link para o detalhe.
5. **Links** — guia de uso, instalação e desinstalação, segurança, Node.js, contribuir, licença.

O resto vai para `docs/`, cada arquivo para um público: `docs/uso.md` (dia a dia, cofre, outro computador, exportação), `docs/instalacao.md` (manual, pré-lançamento, cliente OAuth próprio, código-fonte, desinstalação manual), `docs/seguranca.md` (tabela de ataques X1–X7 e garantias; os códigos da spec ficam aqui, não no README), e o `docs/node.md` que já existe.

Regras: o glossário do §4 vale para o README; cada bloco de comando tem no máximo 3 linhas; nada de `<details>` no caminho principal. O README é reescrito **depois** da redução do console (decisão 5), porque a lista de comandos muda.

## 10. Atualização pela home

**Pedido do autor.** Verificar e instalar uma versão nova com um clique, de forma visual.

**Proposta.**
- **Verificar:** a página Configuração mostra a versão instalada e o botão **Verificar atualização**. A consulta vai ao GitHub (lista de releases) só quando a pessoa clica ou ao abrir a home (decisão 7). Uma versão de teste (com hífen) segue as versões de teste; uma estável, só as estáveis.
- **Atualizar:** botão **Atualizar para vX.Y.Z**, que pede **login ou código** (como mudar a configuração: troca o programa que protege os segredos). *Desde 27/12/2026, não pede (§50).* A home baixa o binário do sistema, confere o hash no `SHA256SUMS` e a **assinatura** (decisão 6), troca o executável e mostra "Atualizado. Feche e abra a home de novo". O executável anterior fica como `envguard.old` para voltar atrás.
- **Windows:** o executável em uso não pode ser apagado; ele é renomeado para `envguard.old.exe` e o novo é gravado no lugar. No WSL e no Windows há dois binários; cada home atualiza o seu e diz qual é.
- **Onde a home não pode gravar** (pasta sem permissão, instalado por gerenciador de pacotes no futuro): mostra o comando de instalação para copiar.
- **Nada em segundo plano:** sem serviço, sem tarefa agendada (doc 02).

**Segurança.** Hoje o instalador confere o hash, mas o `SHA256SUMS` vem do mesmo release que o binário: protege contra arquivo corrompido, não contra um release adulterado. Um agente local já pode trocar o binário (doc 01 §0, capacidades do agente), então a atualização não abre risco local novo; o risco novo é a **rede**: quem controlar o release ou a conexão entrega um binário que lê todos os segredos na próxima aprovação. Por isso a atualização automática só deve aceitar um binário **assinado** com uma chave do projeto cuja parte pública vai embutida no binário em uso (Ed25519 da biblioteca padrão do Go, sem dependência nova e sem criptografia própria). Isso precisa entrar no doc 01 (novo risco) e no doc 03 (testes: assinatura inválida recusada, hash divergente recusado, versão mais antiga recusada).

## 11. Desinstalação pela home

**Pedido do autor.** Desinstalar sem copiar 70 linhas de comandos.

**Proposta.** Página Configuração → **Desinstalar**, com duas opções:

1. **Remover só o programa.** Apaga o executável e os atalhos; mantém a chave deste computador, o cofre e a auditoria. Reinstalar continua de onde parou.
2. **Remover tudo deste computador.** Também apaga a configuração (a chave), o cofre local, as ligações e a auditoria.

Antes da opção 2, uma **lista de verificação** que bloqueia o botão até ser lida: chave de recuperação fora do computador; cofre com repositório privado em dia (ou exportação feita); outro computador com acesso, se houver. Ela oferece **Exportar antes** (fluxo de exportação existente) e **Tirar o acesso deste computador do cofre** (a chave sai dos arquivos). A opção 2 pede login ou código e a digitação de "remover".

**Projetos.** A home lista os projetos conhecidos que ainda usam o EnvGuard e diz o que fazer em cada um: tirar o `envguard run --` dos scripts (a home não edita o `package.json`), e remover o hook de pre-commit do EnvGuard (botão, porque sem o programa o hook faria todo commit falhar). Proposta complementar: o hook passa a avisar e deixar o commit seguir quando o `envguard` não existe mais.

**Limites.** O Event Log do Windows pede administrador e fica como comando para copiar. O repositório remoto do cofre e o acesso do Google são apagados pela pessoa, com os links. No Windows, o executável em uso é apagado depois que a home fecha (um comando agendado para o fim do processo). O README mantém só o caminho manual curto, em `docs/instalacao.md`.

**Revisão de QA (19/12/2026).**

- **Ordem das aprovações:** com "Tirar também o acesso deste computador", a desinstalação é aprovada primeiro e a retirada do acesso (segunda aprovação) vem depois. Negada ou expirada qualquer uma das duas, nada é removido: o computador nunca fica com o EnvGuard instalado e sem acesso. A segunda aprovação só é pedida se a chave deste computador ainda abre algum arquivo, e o pedido leva a marca `este-computador` depois da chave, para a página dizer "Tirar o acesso deste computador".
- **Acesso tirado antes de apagar:** a chave sai dos arquivos do cofre e do `computadores.json`, e o cofre é enviado ao repositório na hora (esperando o envio em segundo plano da home, §25.2). O cofre local só é apagado depois de confirmar que não ficou nada por enviar; se o envio falhar, nada é removido.
- **"Remover tudo"** também apaga o `home.log` (e o `home.log.old`), a chave do `home --fechar` (`home-controle-<porta>`, §27.12) e a pasta de estado vazia; no Windows, o `home.log` em uso sai depois que a home fecha. Tira o hook de pre-commit do EnvGuard (só o que tem a marca `# envguard-hook`) de todos os projetos que a auditoria cita, inclusive os que saíram do cofre; os scripts do `package.json` continuam listados para a pessoa.
- **Página final:** diz "Pode fechar esta janela." ou "Pode fechar esta aba.", sem citar o terminal.

## 12. Decisões novas para o autor

6. **Assinar os releases** com uma chave Ed25519 do projeto (secret do GitHub Actions; a pública embutida no binário). Sem assinatura, a atualização pela home fica só em "verificar e mostrar o comando". Recomendação: assinar; é o que torna o botão Atualizar seguro.
7. **Quando verificar atualização.** (a) só no clique; (b) também ao abrir a home, sem guardar estado. A consulta revela ao GitHub o IP e que você usa o EnvGuard. Recomendação: (b), com o aviso na página e uma opção para desligar na configuração.
8. **Hook tolerante sem o programa.** Quando o `envguard` não existe, o hook avisa e deixa o commit seguir, em vez de falhar. Recomendação: sim; a proteção do hook depende do programa instalado de qualquer forma.
9. **Ordem.** Recomendação: F1 (feita) → F2 com a redução do console e o README → F3 (telas no Figma, com modais e as páginas de atualização e desinstalação) → F4 (jornadas, atualização assinada e desinstalação).
   *Ajustada pelo autor em 15/12/2026: o Figma vem primeiro, com todas as telas de F2, F3 e F4 numa página "Experiência de uso (doc 06)" do arquivo do editor. Depois da aprovação das telas: redução do console, home e páginas, atualização assinada e desinstalação. O README fica por último, com os comandos finais e imagens das telas aprovadas.*

## 13. Reavaliação funcional das telas (15/12/2026)

Antes da avaliação do autor, as telas do Figma foram conferidas jornada por jornada: o ciclo fecha? a ação respeita a segurança? que estado ficou sem desenho? Cada achado passou por três regras de **simplicidade**: um estado só aparece quando se aplica; toda escolha já vem com o padrão seguro marcado; caso raro se resolve com um campo, não com uma tela nova. Aprovado pelo autor em 15/12/2026.

### 13.1 Decisão 10: "Proteger um projeto" no lugar do `init` e do `encrypt`

Com o cofre central, o `init` só dependia do terminal para saber a pasta. A home passa a ter um fluxo único, **Proteger um projeto**: escolher a pasta, ver o que será feito (variáveis que serão cifradas, `.env` que será apagado, `.gitignore`, hook de pre-commit) e confirmar. O mesmo fluxo cobre o projeto novo (o antigo `init`), as variáveis novas coladas num `.env` (o antigo `encrypt`) e o `.env` em texto puro achado num projeto (o "Como resolver" vira **Proteger**). Sem `.env`, oferece começar do `.env.example`. Não pede aprovação: cifrar não revela nada (igual ao `init` de hoje).

`envguard init` continua como **atalho**: abre a home nesse fluxo, com a pasta atual escolhida. Há uma implementação só. O `encrypt` sai (decisão 5). O hook passa a ser instalado pelo Proteger; `check` e `hook` ficam no console porque quem os usa é o git e a CI.

Caminho comum resultante: instalar → `envguard` (configurar em 2 passos) → **Proteger um projeto** → `envguard run --` nos scripts.

### 13.2 Achados e o que fazer

**Segurança**

1. **Dar acesso pode ser usado pelo agente**: ele abre a home, cola a chave dele e dispara a aprovação. A aprovação de dar acesso mostra a chave com o final em destaque ("Confira o final da chave: …a7k3") e diz "Só autorize se você acabou de colar a chave do seu outro computador". O nome digitado não vale como prova.
2. **A recuperação expõe a chave de recuperação** (o pendrive ligado a um computador novo). O fluxo de recuperar tem a caixa **"Trocar a chave de recuperação" já marcada** e termina mostrando os computadores com acesso, com o perdido em destaque para **Tirar acesso**.
3. **O que pede aprovação fica explícito.** Pedem login ou código: dar e tirar acesso, repositório do cofre, método, contas, intervalo sem novo código, desinstalação, exportação (a atualização deixou de pedir em 27/12/2026, §50). Não pedem: sincronizar, escolher a pasta, procurar projetos, proteger um projeto, criar cofre, verificar atualização ao abrir a home.

**Jornadas que não fechavam**

4. **Proteger um projeto novo**: decisão 10.
5. **Tirar um projeto do EnvGuard** (projeto encerrado): **Remover do cofre**, com aprovação e "Exportar antes".
6. **`.env` em texto puro**: botão **Proteger** (decisão 10).
7. **Exportar**: botão **Exportar…** em Projetos abre um modal para escolher arquivos e formato (cifrado com senha, padrão; ou texto puro).
8. **Nome deste computador**: vem preenchido com o nome do host no último passo do setup; muda só quem quiser. Chaves antigas sem nome aparecem como "Sem nome · age1…", com **Dar nome**.
9. **Trocar o método de aprovação**: modal que confirma com o método atual e cadastra o novo.
10. **Atualização**: a home reabre sozinha na versão nova e diz qual executável atualizou (Windows ou WSL). Desde 20/12/2026, a versão nova abre na mesma janela e a home anterior encerra (§29.2, decisão 62). O executável anterior fica guardado; voltar atrás é manual e está na documentação, sem botão.
11. **Desinstalar**: caixa "Tirar o acesso deste computador do cofre" (marcada em "Tudo deste computador") e uma tela final antes de a página sair do ar.

**Estados que faltavam**

12. Home encerrada: aviso 2 minutos antes e página de encerramento (decisão 3).
13. Cofre: conflito, sem rede ou envio falhou, e sem cofre (atualizou de versão anterior).
14. Projetos: "alterado fora do EnvGuard", "modelo antigo" (com **Mover para o cofre**) e acesso parcial.
15. Início: item "este computador ainda não lê o cofre", pendências primeiro e o estado **Tudo certo**.
16. Aprovação: login Google; dentro do intervalo sem novo código (só o clique); textos de exportação e de mudança de configuração.
17. Configuração: contas (modo Google) e Event Log do Windows (estado e comando para copiar).

**Decisões pequenas**

18. **Chave de recuperação ainda no disco**, sem estado novo: o setup grava sempre no mesmo lugar (`Downloads/recuperacao-envguard.txt`) e a home confere se o arquivo ainda está lá.
19. **Duas homes**: `envguard` com a home aberta abre a mesma aba, sem subir outro servidor.
20. **Vocabulário**: "Exportar" é o único nome do fluxo de baixar valores (entra no glossário do §4).


**Revisão de QA (19/12/2026).**

- `envguard init` num projeto já protegido e sem `.env` avisa no terminal e não abre a home. Sem opções, num projeto a proteger, a home separada (§27.7) abre direto em **Proteger um projeto** (opção interna `--inicio`, fora da ajuda).
- **Perdi meu computador (item 2):** ao terminar, a home abre no **Cofre** (Computadores com acesso), onde fica o próximo passo: tirar o acesso do computador perdido.

## 14. Enviar arquivos .env pelo navegador (aprovado e implementado, 16/12/2026)

> Status: **aprovado e implementado em 16/12/2026**, com as telas da página "Enviar arquivos (doc 06 §14)" do Figma e a recomendação da decisão 11 (sem caixa de colar, por enquanto). Na implementação, o destino é um campo com sugestões dos projetos conhecidos (sem script) e o botão **Conferir** mostra a situação de cada arquivo antes de proteger.

Hoje o **Proteger um projeto** só lê o `.env` que já está na pasta do projeto. Quem recebeu os valores por outro caminho (um arquivo baixado, vários `.env` de um projeto, um `.env` para cada projeto) precisa antes copiá-los para cada pasta. A proposta é escolher **um ou vários arquivos** no navegador e dizer para onde vai cada um.

**Fluxo** (no modal Proteger um projeto, segunda forma: "Enviar arquivos"):

1. **Escolher os arquivos**: campo de arquivo com seleção múltipla. Também aceita arrastar e soltar, recurso nativo do navegador que dispensa script.
2. **Para onde vai cada um**: uma linha por arquivo, com o nome, a contagem de variáveis (sem nomes e sem valores) e o destino. O destino é um projeto da lista ou uma pasta digitada. O nome do arquivo protegido já vem preenchido: `.env` vira `.env.enc` e `.env.production` vira `.env.production.enc`. Num mesmo projeto, cada arquivo de origem gera seu próprio arquivo protegido. Se o destino já tem esse arquivo, a linha diz "juntar: N novas, M substituídas", a mesma regra do Proteger de hoje. Um arquivo que não é `.env` válido aparece com o erro e fica de fora.
3. **Proteger N arquivos**: cifra e grava no cofre. Também faz o `.gitignore` e instala o hook de cada pasta, como o Proteger de hoje. Não pede aprovação: cifrar não revela nada. A auditoria registra arquivo, destino e contagem, nunca valores.
4. **Final**: avisa que os arquivos originais continuam onde estavam, porque o navegador não informa nem apaga o caminho de origem. Lista os nomes, com o aviso "apague-os (por exemplo, da pasta Downloads)".

**Regras de segurança** (novo risco R27, doc 01):

- Os valores ficam **só na memória** da CLI. O envio é lido em fluxo, sem o armazenamento temporário em disco que a biblioteca padrão usa para arquivos grandes. Há limite de tamanho por arquivo e de número de arquivos.
- Entre o passo 1 e o 3, o envio fica guardado na memória com um identificador aleatório. Ele é descartado ao proteger, ao cancelar, depois de 10 minutos ou quando a home encerra. Nada vai para o disco em texto puro.
- Valem as mesmas proteções das ações da home: token CSRF, `Host` conferido e página só em `127.0.0.1`.
- A página nunca devolve valores: a tela do passo 2 mostra só contagens.

**O que não muda:** o caminho pela pasta (`envguard init` e Proteger) continua igual. O upload é uma segunda forma de entrada, não substitui a primeira.

**Decisão 11 para o autor:** permitir também **colar** o conteúdo de um `.env` (uma caixa de texto) no lugar do arquivo. Recomendação: não por enquanto. Colar deixa o valor na área de transferência, e o upload já cobre o caso.

## 15. Tags de ambiente e "A organizar" (aprovado em 16/12/2026)

> Status: **aprovado e implementado em 16/12/2026**, com as recomendações das decisões 12 a 15 (12: (a); 13: sim; 14: pedir a tag; 15: sim) e com as telas da página "Tags e A organizar (doc 06 §15)" do Figma. Nasceu do primeiro uso real do §14. Ao enviar `dev.env` e `prd.env` do mesmo projeto, os dois foram para o mesmo `.env.enc`, e o segundo substituiu os valores do primeiro. A v0.2.1 já recusa isso. Também ficou claro que escolher a pasta de cada arquivo logo no envio atrapalha.

**Ideia.** O nome do arquivo deixa de ser o que importa. Cada arquivo protegido ganha uma **tag** (o ambiente: `dev`, `prd`, `cliente-x`). O comando passa a ser `envguard run dev -- nest start`, que usa o arquivo com a tag `dev` do projeto, seja qual for o nome dele. No envio, o arquivo é cifrado na hora e, se ainda não tiver projeto, vai para **"A organizar"**. A pasta é escolhida depois, com calma.

### 15.1 Nome original e tag

- **O nome original é mantido**: `dev.env` é guardado como `dev.env.enc`, `prd.env` como `prd.env.enc` e `.env.production` como `.env.production.enc`. Num projeto, o nome só precisa ser único. Ele não precisa mais seguir o padrão `.env*`.
- **Tag**: texto livre de 1 a 32 caracteres, com letras minúsculas, números, `-` e `_` (maiúsculas viram minúsculas, espaço e outros caracteres são recusados). Cada arquivo tem no máximo uma tag. Num mesmo projeto, duas tags não se repetem.
- **Sugestão automática**, que você pode trocar. A busca é feita no nome, separado por `.`, `-` e `_`:

  | Palavra no nome | Tag sugerida |
  |---|---|
  | `dev`, `develop`, `development`, `desenv` | `dev` |
  | `hml`, `homolog`, `homologacao`, `stg`, `stage`, `staging` | `hml` |
  | `prd`, `prod`, `production`, `producao` | `prd` |
  | `qa`, `test`, `teste`, `testing` | `test` |
  | `local` | `local` |
  | nenhuma (`.env`, `api.env`) | sem tag (é o arquivo padrão do projeto) |

- **Onde a tag fica.** Numa linha de comentário logo depois do cabeçalho do arquivo protegido: `# envguard:tag dev`. A tag viaja com o arquivo (cofre, outros computadores, git) e não cria estado novo. Versões anteriores tratam a linha como comentário e continuam lendo o arquivo (conferido: o formato do doc 04 preserva comentários). A tag não é segredo nem prova nada: a segurança continua na aprovação (ver §15.4).

### 15.2 Enviar sem escolher a pasta

1. **Escolher os arquivos**: igual ao §14.
2. **Conferir**: uma linha por arquivo, com o nome original, a contagem de variáveis, a **tag** (campo de texto já preenchido com a sugestão) e o **projeto**, que agora é **opcional** (campo com sugestões, como hoje). O botão é **Guardar N arquivos**.
3. **Guardar**: cada arquivo é cifrado **na hora**. Se tem projeto, vai para a pasta desse projeto no cofre. Se não tem, vai para `a-organizar/` no cofre, com o nome original. Nada é juntado sem você ver: um arquivo com o mesmo nome no destino gera a pergunta da §15.3.
4. **Final**: igual ao §14 (apagar os originais). Mostra também quantos foram para "A organizar".

O envio deixa de esperar 10 minutos na memória entre os passos 1 e 3, porque cifra no próprio passo 1. A tela 2 passa a editar arquivos já cifrados (tag e projeto). Os valores ficam em texto puro na memória só durante a requisição que recebe o envio. Isso reduz o R27.

### 15.3 "A organizar" e ligar a um projeto

- **Projetos** ganha um bloco **A organizar (N)** acima da lista. Cada linha mostra o nome, as variáveis (contagem), a tag e o botão **Ligar a um projeto…**. Esse botão abre um modal com o campo da pasta (com sugestões) e a tag (editável).
- **Ligar** move o arquivo dentro do cofre (de `a-organizar/` para a pasta do projeto), com commit, sem decifrar nada.
  - Se o projeto já tem um arquivo **com o mesmo nome**, o modal oferece duas saídas: **guardar com outro nome** ou **juntar**. Juntar mostra antes "N novas, M substituídas" e só junta com confirmação.
  - Se o projeto já tem um arquivo **com a mesma tag**, o modal pede outra tag.
- Na lista de Projetos, cada arquivo mostra a tag como etiqueta. **Trocar tag…** abre um modal com o campo da tag. Não pede aprovação, porque não revela valores. A auditoria registra a troca (`tag`: de, para).
- Arquivos antigos, sem tag, aparecem como "sem tag". O "Trocar tag…" já vem com a sugestão do nome (`.env.production` → `prd`).
- "A organizar" fica no cofre, então aparece nos outros computadores ligados a ele.

**Revisão de QA (19/12/2026).**

- **Ligar** não vem com projeto escolhido: é preciso marcar um projeto ou **Projeto novo**. No **Conferir**, a pasta do projeto novo é conferida na própria linha e aceita `~`. Em "Projeto novo, numa pasta…" (Ligar e Conferir), a pasta não pode ser a de um projeto que já existe nem uma subpasta dela: o arquivo vai para esse projeto, escolhido na lista. Um caminho que é um arquivo responde "… não é uma pasta". As regras de pasta do seletor (§24.12) valem também aqui.
- **Nome do arquivo:** ao guardar num projeto, o arquivo leva o nome com que foi enviado, não o sufixo `-2` de A organizar; se o projeto já tem esse nome, o arquivo fica em A organizar. A tela final nomeia o projeto pelo nome. Se nenhum arquivo enviado é válido, ela diz "Nada foi guardado" e oferece **Enviar outros arquivos**.
- **Padrão no Conferir:** com o registro (§24.5), um por projeto, não por pasta.
- **Pendência:** o Início mostra "N arquivos em A organizar" (singular com 1), com link para Projetos. A organizar é um bloco recolhível, aberto com até 3 arquivos ou durante uma busca.

### 15.4 Usar pela tag

- `envguard run dev -- nest start` e `envguard edit dev` procuram, no projeto da pasta atual (cofre e pasta do projeto, com a precedência do doc 05 §4), o arquivo com a tag `dev`.
  - **Nenhum arquivo:** erro que lista as tags existentes ("este projeto tem: dev, prd").
  - **Mais de um:** erro que lista os arquivos, e você corrige na home.
- `envguard run -- cmd`, sem tag, continua usando o `.env.enc`. Se ele não existir e o projeto tiver arquivos com tag, o erro sugere `envguard run <tag>`. A CLI não escolhe sozinha (decisão 14). **Revisto pelo §22 (17/12/2026):** antes do `.env.enc` vale o arquivo marcado como padrão da pasta.
- `-f arquivo` continua valendo para escolher pelo nome.
- **A página de aprovação mostra a tag ao lado do arquivo** ("Arquivo: prd.env.enc · tag prd"). Um agente que trocasse a linha da tag poderia fazer o `run dev` usar os valores de produção. A defesa é a mesma de hoje: a aprovação mostra o arquivo de verdade antes de liberar (novo risco R28, doc 01).
- No `package.json`, os scripts ficam assim: `"dev": "envguard run dev -- nest start --watch"`.

### 15.5 Reconhecer arquivos protegidos pelo conteúdo

Hoje a home, o `check` e a varredura só reconhecem nomes `.env*.enc`. Com nomes livres, passa a valer **qualquer arquivo `*.enc` cuja primeira linha é o cabeçalho do EnvGuard**. Só o cabeçalho é lido, com o limite de tamanho de hoje.

O `.gitignore` que o EnvGuard escreve continua cobrindo `.env` e `.env.*`. Quando a proteção é feita a partir de um arquivo em texto puro dentro da pasta do projeto com outro nome (por exemplo, `init dev.env`), o nome desse arquivo também é acrescentado. Modelos (`.env.example` e afins) continuam versionáveis (v0.2.1).

### 15.6 Testes novos (doc 03)

- **T69:** tag sugerida a partir do nome e trocada pelo usuário. Tag inválida (espaço, acento, mais de 32 caracteres) é recusada. Tag repetida no projeto é recusada.
- **T70:** envio sem projeto vai cifrado para "A organizar". Ligar a um projeto move o arquivo sem decifrar. O conflito de nome pergunta antes de juntar. Nenhum arquivo temporário é criado e nenhum valor aparece na página nem na auditoria.
- **T71:** `run dev` usa o arquivo com tag `dev`. Sem arquivo com a tag, ou com dois, há erro que lista as opções. `run` sem tag não escolhe sozinho.
- **T72:** a página de aprovação mostra a tag e o arquivo. Uma tag trocada à mão no arquivo aparece na aprovação (R28).

### 15.7 Decisões para o autor

- **12. Onde guardar a tag.** (a) Linha `# envguard:tag` dentro do arquivo cifrado. (b) Um arquivo de tags no cofre. Recomendação: **(a)**, que não cria estado, viaja com o arquivo e é compatível com versões anteriores.
- **13. Cifrar já no envio**, com "A organizar" para quem não tem projeto, em vez de esperar na memória até escolher a pasta (§14). Recomendação: **sim**.
- **14. `run` sem tag e sem `.env.enc`.** Usar o único arquivo do projeto, se só houver um, ou pedir a tag sempre. Recomendação: **pedir a tag**, porque uma escolha implícita pode usar os valores de produção sem querer. *Revisão (§22, 17/12/2026): a CLI continua sem escolher sozinha, mas segue o padrão que o usuário marcou para a pasta (§22.2).*
- **15. Trocar tag pela home sem aprovação.** Recomendação: **sim**, porque não revela valores. A proteção está na página de aprovação, que mostra a tag e o arquivo usados.

### 15.8 Recuperação dos arquivos juntados na v0.2.0 (fora do código)

Os projetos em que o `prd.env` substituiu o `dev.env` têm a versão anterior no histórico do cofre. Depois de implementado o §15, ela é restaurada como `dev.env.enc` (tag `dev`), e a atual é renomeada para `prd.env.enc` (tag `prd`). Isso é feito com o autor, arquivo por arquivo, sem decifrar nada.

## 16. Excluir arquivos protegidos (aprovado em 16/12/2026)

> Status: **aprovado e implementado em 16/12/2026**, com as recomendações das decisões 16 a 18 (16: sim; 17: sim; 18: permitir com aviso) e com as telas da página "Excluir arquivos (doc 06 §16)" do Figma. Nasceu do uso real: para reimportar com tags, foi preciso excluir vários `.env.enc`, e a home só tinha **Remover do cofre**, que tira o projeto inteiro.

**Ideia.** Excluir um ou vários arquivos protegidos pela home, sem mexer no resto do projeto, com uma aprovação para o lote.

### 16.1 Onde

- **Na linha do arquivo** (Projetos): **Excluir…**, ao lado de Trocar tag. Abre o modal com aquele arquivo já marcado.
- **Vários de uma vez**: botão **Excluir…** ao lado de Exportar…, com a mesma lista de caixas do Exportar, todas **desmarcadas** (excluir nunca vem pré-selecionado). Busca e filtros da página valem para a lista.
- **A organizar**: cada linha ganha **Excluir…**, para descartar um envio que não serve.

**Revisão de QA (19/12/2026).** A busca de Projetos vale também para A organizar (nome ou tag) e para a lista do **Excluir**. Com o filtro "Com aviso", A organizar não aparece. O Excluir mostra quantos arquivos estão marcados, e a linha de um projeto do registro mostra o nome do projeto.

### 16.2 Confirmação e aprovação

1. O modal lista os arquivos marcados (projeto, nome, tag, contagem de variáveis) e diz, para cada um, o que acontece:
   - **no cofre**: sai do cofre com commit e envio ao remote. As versões anteriores ficam no histórico do cofre (recuperáveis);
   - **na pasta do projeto** (modelo antigo): o arquivo é apagado; só volta se estiver no git do projeto. O modal avisa quando não está.
2. Um campo pede para digitar a quantidade de arquivos ("excluir 3"), como proteção contra clique por engano. Com um só arquivo, basta o botão.
3. **Excluir N arquivos** abre a aprovação, com **autenticação completa** (como Remover do cofre e Exportar; nunca pela janela sem reautenticação). A página de aprovação mostra a lista de arquivos e tags.
4. Depois de aprovado: os arquivos saem, há um commit no cofre ("excluir N arquivos") e a auditoria registra `deleted` com caminho, tag e onde estava. Nada é decifrado.
5. A tela final diz quantos saíram e lembra: **para reimportar, use Enviar arquivos**.

O arquivo excluído some da lista (vira "não existe mais", escondido por padrão).

### 16.3 Fora do escopo

- Recuperar pela home um arquivo excluído (fica no histórico do git do cofre; uma tela de recuperação seria outra proposta).
- Excluir pela CLI. A exclusão é só pela home, como Remover do cofre (doc 06 §13: console reduzido ao essencial).

### 16.4 Testes novos (doc 03)

- **T73:** excluir um arquivo do cofre pela linha: sai do cofre com commit, os outros arquivos do projeto ficam, a auditoria registra `deleted`; nenhum valor na página nem na auditoria.
- **T74:** excluir vários (cofre, pasta do projeto e A organizar) com uma aprovação; sem a confirmação digitada, ou com a aprovação negada ou expirada, nada é excluído.
- **T75:** pedido de exclusão vindo de outro `Host` ou sem token CSRF é recusado; arquivo fora do cofre e fora dos projetos do índice é recusado.

### 16.5 Decisões para o autor

- **16. Aprovação.** Autenticação completa a cada exclusão. Recomendação: **sim**, porque excluir é destrutivo, mesmo recuperável pelo histórico.
- **17. Confirmação digitada** ("excluir N") para mais de um arquivo. Recomendação: **sim**.
- **18. Arquivos na pasta do projeto** (modelo antigo, sem histórico no cofre). Recomendação: **permitir, com aviso** quando o arquivo não está no git do projeto.

## 17. Correções do teste do manual (16/12/2026)

O teste do [manual funcional](../manual/README.md) achou quatro falhas de gravidade alta no uso com mais de um computador. As correções não mudam garantias; o item 2 cria um caminho novo de entrada (o repositório) e por isso tem a regra abaixo.

1. **Dar acesso chega ao repositório (A1).** Quando o envio de um commit da home é recusado porque o outro computador enviou antes (o nome dele no setup, por exemplo), o EnvGuard junta as mudanças como o Sincronizar e envia de novo. Um conflito de valores continua parando tudo, sem alterar nada. O `computadores.json` é juntado nome a nome; quando os dois lados mudam o mesmo nome, fica o deste computador.
2. **Uma chave de recuperação por cofre (A2).** O setup "Já uso o EnvGuard em outro computador" não cria chave de recuperação: a do primeiro computador vale para o cofre inteiro. O `computadores.json` guarda a chave pública dela (`"recuperacao"`), gravada ao dar acesso, ao criar outra chave e ao recuperar o cofre. Um computador só passa a usar essa chave quando a dele não abre os arquivos do cofre **e** a do repositório já abre todos eles. Alguém que só escreve no repositório não consegue cifrar os arquivos existentes para uma chave sua, e portanto não consegue impor a chave de recuperação.
3. **A recuperação não aparece como computador (A3).** Com a chave adotada, o computador novo deixa de listá-la como "Sem nome" com "Tirar acesso".
4. **Aprovação da chave nova (A4).** "Criar outra" pede a aprovação "Trocar a chave de recuperação", que diz que nenhum outro computador ganha acesso; antes, ela usava o texto de "Dar acesso".

Cofres de antes da v0.4.1 não têm a entrada: o computador cuja chave de recuperação abre todos os arquivos a grava ao sincronizar na abertura da home.

Testes: `TestVaultGrantFromHome` (A1 a A3, cofre antigo sem a entrada, inclusive a chave do repositório que não abre o cofre), `TestSyncTwoMachines`, `TestMergeNames`, `TestExistingVault`, `TestApprovePageNewRecovery`.

Os achados de gravidade média e baixa também foram corrigidos (sem efeito em garantias):

- **A5.** "Conectar repositório" faz as mesmas verificações antes da aprovação (endereço válido, não é o atual), e uma falha depois dela aparece no aviso do Cofre.
- **A6, A7.** O bloco "Comando" da aprovação aparece só no `run`; nas outras operações, a página mostra quem pediu. "Remover do cofre" lista os arquivos que saem.
- **A8.** Sem códigos da especificação na exportação; o teste de jargão passa a recusar qualquer código (`X7`, `R12`, `T40`…).
- **A9.** Tipos de evento e campos da auditoria em português; o resumo do pedido diz a operação, e o Início e a coluna "Último uso" usam os mesmos nomes.
- **A10 a A12.** O aviso de conflito cita o botão "Tentar de novo"; o erro do git mostra a linha que diz o que falhou; "Pedido negado" não repete a palavra.
- **A13.** Recarregar a página da exportação depois do download confirma o arquivo e a hora.
- **A14.** Os links "Trocar tag…" seguem o estilo da página e não quebram; "Último uso" não quebra.
- **A15.** As pastas de Procurar continuam na busca enquanto a home está aberta (só em memória).

Testes: `TestApprovePageNoInternalCommand`, `TestGitErrorLine`, `TestNoJargonInUserText`, `TestExport…` (recarregar depois do download).

## 18. Janela de aplicativo (aprovado em 17/12/2026)

> Status: **aprovado em 17/12/2026, com as recomendações das decisões 19 a 22** (19: sim; 20: sempre o Edge no Windows; 21: perfil compartilhado entre Windows e WSL; 22: sim). Implementado em 17/12/2026 (pacote `internal/appwindow`; ajustes da implementação no §18.10). Issue [#7](https://github.com/americofreitasjr/envguard/issues/7). Telas na página "Janela de aplicativo (doc 06 §18)" do Figma. Testado em 17/12/2026: o Edge do Windows, aberto pelo WSL em modo aplicativo e com um perfil novo, mostrou a página direto, sem barra de endereço, sem abas e sem tela de boas-vindas.

**Ideia.** Hoje a home e as aprovações abrem numa aba do navegador padrão, e o EnvGuard parece um site. Abrir tudo numa **janela própria**, sem barra de endereço nem abas, dá cara de aplicativo e tira as páginas do alcance das extensões do navegador do dia a dia.

### 18.1 Como abre

- **Toda página que o EnvGuard abre** vai para a janela: home, aprovação, editor, exportação, auditoria e setup. É o mesmo ponto do código de hoje (`release.DefaultOpenBrowser`).
- **Modo aplicativo** do navegador: `--app=<endereço>`, com `--user-data-dir=<perfil do EnvGuard>`, `--no-first-run`, `--no-default-browser-check` e um tamanho inicial (`--window-size=1100,760`).
- **Navegador:**
  - **Windows e WSL:** o Edge, que vem em todo Windows. Sem ele, o Chrome.
  - **Mac e Linux:** o primeiro que existir entre Chrome, Chromium e Edge.
  - **Nenhum, ou falha ao abrir:** o navegador padrão, como hoje, com um aviso ("abrimos no navegador padrão; a janela própria precisa do Edge ou do Chrome").
- **Pelo WSL:** o binário do WSL chama o `msedge.exe` do Windows, e o perfil fica do lado do Windows.
- **Uma janela por página.** Uma aprovação aberta pela home vem numa janela nova, que fecha sozinha ou pode ser fechada depois de aprovar. Os textos "abriu numa nova aba" passam a "abriu numa nova janela".
- **Uma home só** (§13.3): o atalho do menu Iniciar clicado de novo, com a home aberta, abre outra janela da mesma home.

### 18.2 Perfil do EnvGuard

- Pasta própria do navegador, separada do perfil do dia a dia:
  - Windows e WSL: `%LOCALAPPDATA%\EnvGuard\navegador`, **a mesma para a instalação do Windows e a do WSL**;
  - Mac: `~/Library/Application Support/EnvGuard/navegador`;
  - Linux: `~/.local/share/envguard/navegador`.
- **Sem extensões:** o perfil nasce vazio, e o EnvGuard não instala nada nele.
- **Login com o Google só na primeira vez:** o navegador guarda a sessão do Google nesse perfil, e as aprovações seguintes voltam a ser um clique. Novo login só quando o Google expira a sessão. Com o app autenticador, nada muda.
- Quem guarda a sessão do Google é o navegador, como no perfil normal hoje. O EnvGuard continua sem guardar sessão, token ou aprovação, e cada pedido segue amarrado pelo `nonce` (G1, G2).

### 18.3 Aparência

- **Ícone:** o escudo do EnvGuard como ícone de todas as páginas, embutido na página (sem arquivo externo). É ele que aparece no título da janela e na barra de tarefas. Conferir o CSP: hoje `img-src` é `'none'`; se o navegador aplicar o CSP ao ícone, liberar só `data:` para ele.
- **Barra de título:** na cor do EnvGuard, com `<meta name="theme-color">`. No teste, ela veio azul-clara, do tema do Edge.
- **Título:** "EnvGuard" e o nome da página ("EnvGuard · Projetos", "EnvGuard · Aprovar run").

### 18.4 Configuração

Nova seção **Janela** na Configuração da home:

- **Abrir o EnvGuard em:** "janela própria" (padrão) ou "navegador padrão". Muda na hora, sem aprovação, porque não muda quem pode liberar os segredos (como "Verificar ao abrir a home"). Fica no arquivo do dispositivo e na auditoria (`config`).
- **Limpar a janela:** apaga o perfil do EnvGuard (sai da conta Google nessa janela e esquece o tamanho). Útil para trocar de conta. Não pede aprovação.

### 18.5 Segurança

- **Melhora:** extensões de agente no navegador do dia a dia (ex.: Claude in Chrome) não alcançam o perfil do EnvGuard. Isso dificulta o X5 no caminho mais comum, mesmo com o Google logado.
- **Não fecha o X5:** um agente que roda comandos pode abrir o navegador com o mesmo perfil e controlá-lo por automação (`--remote-debugging-port`). O app autenticador e a passkey (#6) continuam sendo o que fecha o X5. Atualizar a linha do X5 no doc 01 §10.3 e no doc 03.
- **A pasta do perfil** tem as permissões das outras pastas do EnvGuard. O **Desinstalar → tudo** (§11) apaga a pasta; o "só o programa" mantém.
- **Sem dependência nova:** o EnvGuard só monta a linha de comando do navegador.

### 18.6 Fora do escopo

- Ícone na bandeja e avisos de aprovação (#8).
- Janela embutida (webview): descartada; o Google recusa login OAuth dentro dela, e o modo aplicativo já dá a mesma cara.
- Instalar a home como PWA.

### 18.7 Testes novos (doc 03)

- **T76:** com Edge ou Chrome disponível, home e aprovação abrem com `--app`, o perfil do EnvGuard e `--no-first-run` (teste do comando montado, com um navegador falso). Pelo WSL, o perfil é a pasta do Windows.
- **T77:** sem navegador compatível, ou com falha ao abrir, a página abre no navegador padrão e o aviso aparece.
- **T78:** "navegador padrão" na Configuração volta ao comportamento de hoje; a mudança fica na auditoria, sem valores.
- **T79:** "Limpar a janela" apaga só o perfil; "Desinstalar → tudo" apaga o perfil; "só o programa" mantém.
- **T24 (atualizado):** um agente por extensão no navegador do dia a dia não vê a página de aprovação aberta no perfil do EnvGuard.

### 18.8 Decisões para o autor

- **19. Padrão.** Janela própria ligada para todos, com a opção de voltar ao navegador padrão. Recomendação: **sim**.
- **20. Navegador no Windows.** Sempre o Edge (presente em todo Windows), com o Chrome só se faltar o Edge; ou respeitar o navegador padrão quando ele for Chrome. Recomendação: **sempre o Edge**, para o comportamento ser igual em todo computador.
- **21. Perfil compartilhado** entre a instalação do Windows e a do WSL. Recomendação: **sim**: um login do Google só.
- **22. "Limpar a janela"** na Configuração. Recomendação: **sim**.

### 18.9 Manual

Depois de implementar: refazer as telas do manual (`docs/manual/img`) que mostram a home e as aprovações no navegador, e atualizar o texto que diz "abre no navegador" e "nova aba". Documentar a seção Janela da Configuração.

### 18.10 Ajustes da implementação

- **Um ponto só:** `appwindow.Open` monta a linha de comando; a CLI passa por ele em todas as páginas (home, aprovação, auditoria, setup). Editor e exportação abrem na mesma janela da aprovação.
- **Aviso de queda para o navegador padrão:** uma linha no terminal e um aviso na página de aprovação, na do setup e na seção Janela da Configuração.
- **Limpar com a janela aberta:** a própria home costuma estar na janela, então a limpeza não é recusada: espera todas as janelas do EnvGuard fecharem (enquanto a home roda no terminal) e então apaga a pasta. Se o terminal fechar antes, nada é apagado e basta clicar de novo. Aceito pelo autor em 17/12/2026, no lugar da recusa da proposta. "Desinstalar → tudo" com a janela aberta não apaga o perfil e diz para apagar depois.
- **Em uso:** no Windows e no WSL, o navegador mantém o arquivo `lockfile` do perfil aberto; no Mac e no Linux, vale o `SingletonLock`.
- **Perfil e auditoria:** a escolha fica em `default_browser` no arquivo do computador; mudar e limpar entram na auditoria como `config` (`app_window`, `app_window_cleared`).
- **CSP:** `img-src data:` em todas as páginas, só para o ícone embutido. Títulos "EnvGuard · <página>".
- **Testes:** `ENVGUARD_BROWSER_PROFILE` troca a pasta do perfil (testes e ensaios), para nunca tocar o perfil real.
- **Falha depois de abrir (18/12/2026):** um navegador que parecia aberto (passou de 1 s) e sai com erro em até 20 s manda a página para o navegador padrão, com o mesmo aviso. Antes, o pedido se perdia sem aviso.

## 19. Avisos de aprovação (aprovado em 17/12/2026)

> Status: **aprovado em 17/12/2026, com as recomendações das decisões 23 a 28; implementado em 17/12/2026** (detalhes em §19.12). Pendentes: o teste num Ubuntu com área de trabalho e o clique real no aviso. Issue [#8](https://github.com/americofreitasjr/envguard/issues/8). Spike S11 ([`docs/spikes/S11-bandeja.md`](../spikes/S11-bandeja.md)). Telas na página "Avisos de aprovação (doc 06 §19)" do Figma.

**Ideia.** Quando um pedido feito no terminal precisa de aprovação (o `npm run dev` de um projeto, um agente rodando `envguard run`), o Windows mostra uma notificação do EnvGuard, com o nome e o logo do aplicativo no topo, como as do Claude. Quem estava em outra janela fica sabendo, e o aviso fica guardado na central de notificações.

O S11 mostrou que isso **não precisa de bandeja nem de processo residente**: basta o EnvGuard estar registrado como aplicativo no Windows (o atalho do menu Iniciar com um identificador próprio), e o `envguard` que faz o pedido mostra a notificação na hora. A decisão "sem daemon" do doc 02 fica como está.

### 19.1 Quando avisa

- **Pedidos que nascem no terminal:** `run` e `edit`, de uma pessoa ou de um agente.
- **Não avisa** o que nasce na home (exportar, excluir, conectar o cofre…): quem pediu está olhando para a tela.
- **Um aviso por pedido**, mostrado junto com a janela de aprovação, que continua abrindo como hoje (na janela própria do §18).
- **Onde:** Windows, WSL e Linux com área de trabalho (§19.6). No Mac, fica como está (decisão 28).

### 19.2 O que o aviso mostra

- **Topo:** "EnvGuard", com o logo (vem do registro do aplicativo).
- **Título:** "Pedido de aprovação".
- **Texto:** "<projeto> pede os valores de <arquivo> (tag <tag>)" e, na segunda linha, a operação ("run · nest start --watch", "edit"). Só nomes, nunca valores.
- **Logo no corpo** (`appLogoOverride`), como aprovado no spike.
- O texto é montado com escape de XML: um nome de projeto com `<` ou `&` não muda o aviso.

### 19.3 O clique no aviso e o fim da aprovação

A janela de aprovação abre como hoje. O aviso serve para chamar a atenção de quem está em outra tela ou longe do computador (decisão 25):

- **Clicar no aviso abre o pedido numa janela nova** (a janela do §18). Se a primeira ainda estiver aberta, ficam duas do mesmo pedido; qualquer uma serve, e a outra mostra o resultado.
- **Como:** o aviso leva o endereço da página de aprovação daquele pedido. O clique chama o EnvGuard por um link próprio, `envguard:`, registrado no Windows junto com o atalho (§19.4). Esse link faz uma única coisa: abrir um endereço `http://127.0.0.1:<porta>/…` no formato das páginas de aprovação, e só se essa página responder que o pedido ainda espera. Qualquer outro endereço, ou um pedido que já terminou, não abre nada. O link não aprova, não recebe outro parâmetro e não abre páginas de fora.
- **O clique nunca aprova nada:** a aprovação continua na página, com o gesto de sempre.

**A janela se fecha sozinha ao terminar.** Testado no Edge em modo aplicativo (17/12/2026): a página só consegue fechar a própria janela se não tiver trocado de endereço desde que abriu. Por isso:

- **App autenticador e passkey:** "Autorizar" e "Negar" enviam a resposta sem trocar de página (um script curto, liberado no CSP da página de aprovação só pelo hash). A página mostra "Autorizado" ou "Negado" por 2 s e fecha a janela. Sem script, o formulário de hoje continua funcionando, e a janela fica aberta com o resultado.
- **Google:** o login sempre passa pela página do Google, então a janela não consegue se fechar. A página final mostra "Pronto. Pode fechar esta janela." e o resultado, como hoje.
- O terminal mostra o resultado nos dois casos.

### 19.4 Registro no Windows

- **Instalação no Windows:** o `install.ps1` grava no atalho "EnvGuard" do menu Iniciar (que já existe) o identificador do aplicativo (`AppUserModelID = EnvGuard`) e o ícone do escudo. O **Desinstalar** (§11) já apaga o atalho.
- **O que fica registrado:** o atalho com o identificador e o link `envguard:` (em `HKCU\Software\Classes\envguard`, sem administrador). O **Desinstalar** (§11) apaga os dois.
- **Windows e WSL instalados juntos:** os dois usam o mesmo registro, o da instalação do Windows. Um pedido feito no terminal do WSL mostra o mesmo aviso, com o mesmo nome e logo, e o clique abre a página pelo `envguard.exe` (a porta de `127.0.0.1` é a mesma dos dois lados). Nada a fazer no WSL.
- **Só o WSL instalado:** a seção **Avisos** da Configuração oferece **Ligar avisos do Windows**, que cria o atalho e o link do lado do Windows, apontando para `wsl.exe envguard`. De quebra, ganha o atalho da home no menu Iniciar. Com a instalação do Windows presente, esse botão não aparece.
- **Desligar avisos** na mesma seção: os pedidos param de avisar; o atalho fica.
- **Mostrar um aviso** (aviso de teste): mostra um aviso de exemplo, sem pedido nenhum, para conferir que o Windows deixa o EnvGuard avisar (o modo Não perturbar, por exemplo, segura os avisos).
- Ligar e desligar mudam na hora, sem aprovação (não mudam quem libera os segredos), e ficam na auditoria (`config`).

### 19.5 Como mostrar (decisão 24)

- **PowerShell** (recomendado): o `envguard` chama `powershell.exe -NoProfile -EncodedCommand …` com o XML do aviso, pelo interop no WSL. ~1 s no spike, em paralelo com a abertura da janela, então não atrasa a aprovação. Não grava arquivo.
- **APIs do Windows direto em Go** (WinRT por `golang.org/x/sys/windows`): sem PowerShell, mas só funciona no `envguard.exe` do Windows; o binário do WSL teria de chamar o `.exe` de qualquer forma.
- **Falhou** (PowerShell bloqueado por política da empresa, interop desligado, atalho ausente): nenhum aviso, nenhum erro na tela; o fluxo segue igual. Uma linha no `--verbose`, se houver.

### 19.6 Linux sem Windows

Quem usa o EnvGuard num Linux com área de trabalho (Ubuntu, Fedora, com GNOME, KDE e outras) tem o mesmo aviso, pelo sistema de notificações do próprio Linux.

- **Como mostrar:** o comando `notify-send`, que vem com as áreas de trabalho comuns, com o nome "EnvGuard" e o ícone do escudo. Sem dependência nova no binário.
- **O clique:** mais simples que no Windows. O `envguard` que fez o pedido continua rodando enquanto espera a aprovação; ele mostra o aviso com o botão **Abrir pedido** (`notify-send --action … --wait`) e, se a pessoa clicar, abre a página na janela do §18. Não há link registrado no sistema: quando o pedido termina, o processo sai e um clique tardio não faz nada.
- **Versões antigas** do `notify-send` (sem `--action`, como a do Ubuntu 22.04): o aviso aparece sem o botão e termina com "A janela de aprovação está aberta."
- **Registro:** o `install.sh` grava o ícone em `~/.local/share/icons/hicolor/128x128/apps/envguard.png` e um lançador `~/.local/share/applications/envguard.desktop`, que abre a home. Quem usa Linux ganha também o atalho da home no menu de aplicativos, como no Windows. O Desinstalar apaga os dois.
- **Padrão:** ligado quando o `notify-send` existe. A seção **Avisos** da Configuração é a mesma da tela 3 (Desligar, Mostrar um aviso), sem o botão do WSL.
- **Sem área de trabalho** (servidor, SSH, contêiner): sem `notify-send` ou sem sessão gráfica, nenhum aviso e nenhum erro, como hoje.
- **No WSL** vale o caminho do Windows (§19.4), mesmo que o WSL tenha um sistema de notificações próprio: quem olha a tela vê o Windows.
- **Não testado ainda:** não há Linux com área de trabalho neste ambiente. A implementação começa por um teste curto num Ubuntu (aviso, botão e ícone).

### 19.7 Segurança

- **O aviso não aprova nada** e não tem valores: só projeto, arquivo, tag e operação, que a página de aprovação já mostra.
- **Aviso falso (novo risco R30):** qualquer programa do usuário pode mostrar uma notificação com o nome do EnvGuard e, nela, mandar a pessoa para uma página falsa. O aviso falso não precisa do link `envguard:`: um programa local já consegue abrir o que quiser. A defesa real é o método de aprovação: com o **app autenticador**, uma página falsa pode pedir o código e repassá-lo; com a **passkey** (#6), não, porque a assinatura cobre a origem exata da página. Registrar no doc 01 (R30) e no doc 03.
- **Link `envguard:` chamado por uma página da internet:** o navegador pergunta antes de abrir. Mesmo com o sim, o link só abre uma página de aprovação de um pedido que está esperando neste computador, e o endereço dela tem uma parte aleatória que uma página de fora não conhece. O pior caso é abrir de novo uma aprovação que a própria pessoa pediu.
- **Endereço guardado na central de notificações:** o endereço da aprovação fica no aviso até a pessoa limpá-lo. Ele só vale enquanto o pedido espera e não libera nada sozinho (falta o gesto ou o código). Não é sessão nem autorização guardada.
- **Sem bandeja, pipe ou porta nova:** as defesas do S11 para o processo residente não são necessárias.

### 19.8 Fora do escopo

- **Bandeja:** descartada (decisão 23). O atalho do menu Iniciar com a janela do §18 já é o lançador.
- Aprovar pelo aviso (botões "Aprovar"/"Negar" na notificação): o gesto forte precisa da página.
- Avisos no Mac (decisão 28).

### 19.9 Testes novos (doc 03)

- **T80:** o XML do aviso escapa nomes com `<`, `&` e aspas; o texto tem só projeto, arquivo, tag e operação, nunca valores.
- **T81:** sem Windows, sem atalho registrado, com PowerShell falhando ou com os avisos desligados, não há aviso nem erro, e o pedido segue normal.
- **T82:** `run` e `edit` pelo terminal avisam; operações iniciadas na home não avisam.
- **T83:** o `install.ps1` grava o identificador no atalho e registra o link; **Ligar avisos do Windows** (só WSL) faz o mesmo e não aparece com a instalação do Windows presente; o aviso de teste não cita projeto nenhum; o Desinstalar remove o atalho e o link.
- **T84:** o link `envguard:` recusa qualquer endereço fora de `http://127.0.0.1` no formato da aprovação, recusa um pedido que já terminou e nunca aprova.
- **T85:** com o app autenticador, a janela de aprovação se fecha depois de Autorizar ou Negar; com o Google, mostra "Pode fechar esta janela"; sem script, o formulário funciona e a janela fica com o resultado.
- **T86:** no Linux com `notify-send`, o pedido mostra o aviso com o botão Abrir pedido; o clique depois do fim do pedido não abre nada; sem `notify-send` ou sem sessão gráfica, nada acontece e o pedido segue normal; no WSL, o aviso vai pelo Windows.

### 19.10 Decisões para o autor

- **23. Sem bandeja.** Avisos pelo aplicativo registrado, e a bandeja sai da #8. Recomendação: **sim**.
- **24. Como mostrar.** PowerShell ou WinRT direto. Recomendação: **PowerShell**, igual para Windows e WSL.
- **25. O clique.** Abre o pedido numa janela nova pelo link `envguard:`, restrito a aprovações que estão esperando; a janela se fecha sozinha ao terminar, quando o método permite. Combinado com o autor em 17/12/2026.
- **26. Quando avisar.** Só pedidos vindos do terminal. Recomendação: **sim**.
- **27. Padrão.** Ligado quando a instalação do Windows existe, valendo também para o WSL; só com o WSL, depois do **Ligar avisos do Windows**; no Linux, quando o `notify-send` existe. Recomendação: **sim**.
- **28. Mac.** Fica sem aviso por enquanto: o aviso simples do Mac não tem clique, e o completo pede um aplicativo assinado. Recomendação: **sim**, com issue separada se fizer falta.

### 19.11 Manual

Depois de implementar: um caso de uso "Avisos de aprovação no Windows", com a tela do aviso e a seção Avisos da Configuração.

### 19.12 Implementação (17/12/2026)

- **Pacote `internal/notify`:** monta o aviso (título "Pedido de aprovação", "<projeto> pede os valores de <arquivo> (tag <tag>)" e a operação), sem caracteres de controle nem de direção, com escape de XML. No Windows e no WSL, um script do PowerShell (passado em `-EncodedCommand`; o XML vai dentro em base64) confere que o atalho "EnvGuard" existe **e** tem o identificador `EnvGuard`, acrescenta o logo do corpo (o `.png` ao lado do ícone do atalho) e mostra o aviso. No Linux, `notify-send`; a versão sem `--action` é detectada pela saída de `--help`. O aviso roda em paralelo com a abertura da página e termina com o pedido.
- **Clique:** o aviso leva `envguard:http://127.0.0.1:<porta>/a/<parte aleatória>`. O subcomando interno `envguard __abrir` aceita só esse formato (também com `localhost`, trocado por `127.0.0.1`), pergunta à página `GET …/estado` (resposta `{"esperando":true|false}`, nada sobre o pedido) e só então abre a página com a função de abertura de sempre. No Linux, o processo do pedido faz a mesma conferência antes de abrir.
- **Fechar a janela:** `approve.js`, liberado no CSP por `script-src 'sha256-…'` e `connect-src 'self'`, envia Autorizar e Negar por `fetch` (cabeçalho `X-EnvGuard: fetch`); a resposta JSON diz `autorizado`, `negado`, `tentar` (código errado, a página fica) ou `continuar` (o editor do `edit`). A função `envguardDecide(ação, campos)` e o `writeDecision` do Go são o ponto que a passkey (§21) reaproveita.
- **Ícone:** o binário traz o escudo (128×128). Os instaladores o gravam com o subcomando interno `envguard __icone png|ico <arquivo>`, sem baixar nada a mais.
- **Registro no Windows:** o bloco "seção 19" do `install.ps1` (o arquivo continua só ASCII) grava o ícone, o identificador no atalho (`IPropertyStore`, `PKEY_AppUserModel_ID`) e o link `envguard:` com `"<envguard.exe>" __abrir "%1"`. **Ligar avisos do Windows** (só WSL sem o EnvGuard do Windows) grava o mesmo pelo PowerShell, com o ícone em `%LOCALAPPDATA%\EnvGuard`, o atalho abrindo a home por `wsl.exe -d <distribuição> -e <envguard> home` e o link chamando `wsl.exe … __abrir "%1"`. O código C# do identificador é o mesmo nos dois (um teste confere).
- **Configuração:** `no_approval_notice` no arquivo do computador (padrão: ligados); ligar e desligar gravam `config` na auditoria.
- **Desinstalar:** no Windows, apaga o atalho, o link e os ícones ao lado do executável; no WSL, só o registro feito por Ligar avisos do Windows; no Linux, o ícone e o `envguard.desktop`.
- **Testado no Windows 11 (WSL), com identidade de teste** (`EnvGuard.Teste`, atalho e link `envguard-teste:` removidos no fim; `internal/notify/manual_test.go`): registro em ~2 s, aviso em ~1,6 s, os dois avisos na central de notificações, nenhum aviso sem o registro, e o link entregou o endereço exato ao comando. A página de aprovação, num Chrome sem tela: o script roda com o CSP, o código errado fica na página, Autorizar e Negar mostram o resultado e a aba se fecha.
- **Não verificado:** o clique no aviso pela pessoa (o caminho do link foi testado chamando o link direto), o Desinstalar real no Windows, e o Linux com área de trabalho (T86).
- **Clique pela pessoa (18/12/2026):** no primeiro teste real, o clique no aviso e o Win+R em `envguard:…` mostraram "Obter um aplicativo para abrir este 'envguard' link", com o registro certo e o link funcionando pelo `Start-Process`. Causa provável: o Windows não soube do link novo. O `install.ps1`, o **Ligar avisos do Windows** e o **Desinstalar** passam a avisar o Windows da mudança (`SHChangeNotify(SHCNE_ASSOCCHANGED)`). A confirmar com o autor.

## 20. Onde instalar: Windows, WSL e Linux (aprovado em 17/12/2026)

> Revisado pelo §44 (24/12/2026): no mesmo computador, o Windows configura o WSL com uma aprovação. O que está aqui vale para quem configura o WSL à parte.

> Status: **aprovado em 17/12/2026, com as recomendações das decisões 29 a 32; implementado em 17/12/2026** (§20.2 a §20.5 e o teste S12, [`docs/spikes/S12-wsl-windows.md`](../spikes/S12-wsl-windows.md)). O que ficou de fora está no §20.11. Telas na página "Onde instalar (doc 06 §20)" do Figma.

**Problema.** Quem usa Windows com WSL não sabe se instala num lado, no outro ou nos dois, e nada no produto explica. O README lista os dois comandos sem dizer quando usar cada um; o manual trata "outro computador" como um notebook novo; a home não diz em qual instalação a pessoa está; e o setup do WSL não percebe que o Windows do mesmo computador já tem o EnvGuard. Na revisão desta seção apareceu também um defeito: as duas instalações usam a mesma porta fixa da home (47613) e, com a rede do WSL espelhada, uma pode abrir a home da outra (§20.5).

### 20.1 A regra

**Instale onde os seus projetos rodam.** Para o EnvGuard, o Windows e o WSL do mesmo computador são dois computadores: cada um tem a sua instalação, a sua chave e a sua cópia do cofre, sincronizadas pelo repositório privado (doc 05). Isso não muda: o WSL é tão confiável quanto o que roda nele (doc 01 §7), e uma chave só para os dois juntaria o lado menos protegido ao mais protegido.

| Onde você roda os projetos | Instale em | Configure |
|---|---|---|
| Só no Windows (PowerShell, VS Code do Windows) | Windows | `envguard`, primeiro computador |
| Só no WSL | WSL | `envguard`, primeiro computador |
| Nos dois | Windows **e** WSL | o primeiro que instalar é o primeiro computador; o outro usa **o mesmo cofre do Windows deste computador** (§20.3) |
| Linux ou Mac | nele | `envguard`, primeiro computador |

Instalar só no Windows não vale para o WSL, e vice-versa: o `npm run dev` do WSL chama o `envguard` do Linux.

### 20.2 Instalar

- **README e site:** o passo "1. Instale" ganha a tabela do §20.1, em forma curta: "Usa Windows e WSL? Instale nos dois."
- **`install.ps1`**, no fim: se o computador tem WSL, "Seus projetos também rodam no WSL? Instale lá também:" com o comando do `install.sh`.
- **`install.sh` dentro do WSL**, no fim: "Este é o WSL. Para projetos do Windows, instale também no Windows:" com o comando do `install.ps1`. Se o EnvGuard do Windows já está instalado, diz isso e lembra o próximo passo (`envguard`, que oferece o mesmo cofre).
- Como saber: WSL pela variável `WSL_DISTRO_NAME`; EnvGuard do Windows pelo `envguard.exe` em `%LOCALAPPDATA%\Programs\envguard` (lido pelo `/mnt/c` ou pela interop). Nenhum dado é copiado.

### 20.3 Setup do segundo lado

No passo 2 do setup ("Onde ficam seus segredos"), quando o outro lado do mesmo computador já tem o EnvGuard configurado com repositório privado, aparece primeiro e recomendado:

**Usar o mesmo cofre do Windows deste computador** (ou "do WSL", no setup do Windows).

1. O setup pergunta ao outro lado, pela interop, só o que é público: o endereço do repositório do cofre e o nome do computador. Nada de chave ou segredo.
2. Cria a chave deste lado, como hoje, e clona o cofre.
3. Pede o acesso ao outro lado: a home do Windows abre em **Cofre → Dar acesso a outro computador** com a chave do WSL já colada e o nome sugerido ("DEV-2024 · WSL (Ubuntu)"). A aprovação é a de sempre, com o final da chave destacado. Sem copiar e colar.
4. Volta ao setup do WSL, que sincroniza e termina.

- **Cofre sem repositório privado:** a opção aparece desabilitada, com "Para usar o mesmo cofre nos dois lados, ligue o repositório privado no Windows primeiro" e o caminho. Apontar o WSL para a pasta do cofre do Windows continua sem suporte (doc 05 §2).
- **Precisa de teste antes (S12):** o setup do WSL chamar o `envguard.exe` para ler o endereço do cofre e pedir a abertura da home do Windows. Se a interop falhar, a opção some e vale o caminho de hoje ("Já uso o EnvGuard em outro computador").

### 20.4 Saber onde está

- **Nome da instalação:** "DEV-2024 · Windows", "DEV-2024 · WSL (Ubuntu)", "notebook · Linux", "MacBook · Mac". O nome do computador vem do sistema; a distribuição, de `WSL_DISTRO_NAME`.
- **Na home:** abaixo da marca, na barra lateral, em todas as páginas.
- **No título da janela** (§18): "EnvGuard · Início · WSL (Ubuntu)". Só quando há mais de uma instalação no computador; com uma só, fica como no §18.
- **Na aprovação:** a linha "Pasta" mostra o lado ("WSL (Ubuntu) · ~/src/api-pagamentos").
- **No aviso** (§19): "api-pagamentos (WSL Ubuntu) pede os valores de …". Os avisos do WSL caem na central de notificações do Windows, então o WSL sempre se identifica; os do Windows, do Linux e do Mac não levam lado.
- **No Cofre:** a lista de computadores com acesso sugere esses nomes ao dar acesso.

### 20.5 Uma home por instalação

Hoje, Windows e WSL usam a mesma porta fixa (47613). Com a rede espelhada do WSL, o `127.0.0.1` é o mesmo nos dois lados, então `envguard` no WSL, com a home do Windows aberta, pede a ela para abrir a página, e abre a home errada. (A confirmar no teste; com a rede NAT, a porta do WSL não é alcançável do Windows e o problema não aparece.)

- **Correção:** cada lado tem a sua porta (Windows 47613, WSL 47614), e a resposta do "abra de novo" passa a incluir a instalação; se não for a mesma, a nova home abre a sua própria página.
- O atalho do menu Iniciar abre a home do Windows. Com os dois lados instalados, o setup do WSL oferece um segundo atalho, **"EnvGuard (WSL Ubuntu)"**, que abre a home do WSL (decisão 31).

### 20.6 Manual e documentação

- **Manual:** um caso de uso novo, "Windows com WSL", com a tabela, a instalação nos dois lados e o setup do segundo lado, com telas. "Outro computador" passa a apontar para ele quando o outro computador é o WSL.
- **README:** a tabela curta no passo 1. **Site:** a mesma tabela na seção de instalação.
- **§18 e §19** passam a remeter a esta seção nos pontos que dependem dela (perfil compartilhado da janela, avisos do WSL pelo Windows, atalho).

### 20.7 Fora do escopo

- Uma chave só para Windows e WSL (§20.1).
- Uma home que mostre os dois lados juntos.
- Mac com Windows (máquina virtual) e Linux com máquinas virtuais: valem como computadores separados, pela regra do §20.1.

### 20.8 Testes novos (doc 03)

- **T87:** `install.ps1` com WSL presente e `install.sh` dentro do WSL mostram a orientação do outro lado; fora do WSL, o `install.sh` não fala de Windows.
- **T88:** o setup do WSL com o EnvGuard do Windows configurado oferece "Usar o mesmo cofre do Windows deste computador"; o pedido de acesso chega à home do Windows com a chave e o nome preenchidos; nenhuma chave privada ou segredo passa entre os lados; sem repositório privado, a opção explica o porquê.
- **T89:** Windows e WSL com as duas homes abertas: cada `envguard` abre a sua; uma home não aceita o "abra de novo" da outra instalação.
- **T90:** o nome da instalação aparece na barra lateral, no título da janela (com dois lados), na aprovação e no aviso.

### 20.9 Decisões para o autor

- **29. A regra.** Windows e WSL continuam computadores separados, com chave própria. Recomendação: **sim**.
- **30. Setup do segundo lado.** "Usar o mesmo cofre do Windows deste computador", com o pedido de acesso aberto no outro lado, depois do teste S12. Recomendação: **sim**.
- **31. Atalho do WSL.** Com os dois lados, um segundo atalho "EnvGuard (WSL Ubuntu)". Recomendação: **sim**.
- **32. Portas.** Uma porta por lado e a instalação na resposta do "abra de novo". Recomendação: **sim**, e corrigir antes das outras partes, por ser defeito.

### 20.10 Manual

O caso de uso "Windows com WSL" é parte desta entrega, não um passo posterior: a seção só fecha com o manual e o README atualizados.

### 20.11 Notas da implementação (17/12/2026)

- **Portas (§20.5):** Windows, Linux e Mac 47613; WSL 47614. O pedido e a resposta do "abra de novo" levam a instalação (`windows`, `wsl:<distro>`, `linux`, `darwin`); uma home só reabre para a própria instalação e responde à outra com recusa, e a nova home abre a sua página. `ENVGUARD_HOME_PORT` troca a porta num ambiente isolado, como `ENVGUARD_DEVICE`. T89.
- **Porta reserva (teste da rc.12, 21/12/2026):** quando a porta fixa não aceita escuta e ninguém responde nela (porta reservada pelo sistema, como no Windows com a rede espelhada do WSL, §29.13), a instalação usa a porta reserva: Windows, Linux e Mac 23613; WSL 23614; instalação de teste 23615/23616; controle 100 acima. Ficam fora das faixas que os sistemas distribuem sozinhos (Linux 32768–60999, Windows 49152–65535). Cada processo olha uma vez (`instance.PickPort`), e todos chegam à mesma porta, então o "abra de novo", o `home --fechar` e o Atualizar funcionam. Uma porta ocupada por outra home continua sendo a porta usada (abre de novo nela). T209.
- **Nome da instalação (§20.4):** na barra lateral da home e na linha "Pasta" da aprovação (só exibição, fora do hash do pedido). O setup sugere esse nome para o computador. **Título da janela:** só o lado WSL detecta as duas instalações (procura o `envguard.exe` em `/mnt/c/Users/*/AppData/Local/Programs/envguard`); no Windows, achar a instalação do WSL acordaria o WSL, então o título fica como no §18. T90.
- **Instaladores (§20.2):** um bloco próprio no fim de cada script. O `install.ps1` usa `wsl.exe -l -q` (sucesso e alguma distribuição). O `install.sh`, só com `WSL_DISTRO_NAME`, descobre o `%LOCALAPPDATA%` por `cmd.exe /c echo %LOCALAPPDATA%` e `wslpath`. T87.
- **Mesmo cofre (§20.3):** comandos internos, fora da ajuda: `__info-publica` (instalação, nome, se está configurado e o remote sem usuário ou senha), `__dar-acesso <chave pública> <nome>` (pede à home da própria instalação que abra `/cofre?chave=…&nome=…#dar-acesso`; sem home aberta, abre uma numa janela de console própria) e `__home-em <caminho>`. A home só preenche o modal com uma chave pública bem formada; dar o acesso continua exigindo o clique e a aprovação. Se a interop falha (o S12 viu o socket de interop travar numa sessão longa, com 10 s de espera), a opção some. T88.
- **Fora desta entrega:** o segundo atalho "EnvGuard (WSL Ubuntu)" (decisão 31); o lado no título da janela do Windows; o caminho inverso (setup do Windows usando o cofre do WSL); sincronizar sozinho depois da aprovação no Windows (o setup termina pedindo **Sincronizar** na home do WSL); as remissões do §18 e do §19 a esta seção; as telas do manual.

- **Revisão de QA (19/12/2026):** a linha **Pasta** e o **Computador** dos detalhes da aprovação usam o nome dado ao computador no setup, o mesmo da home ("Notebook da Ana · /home/ana/…"; "Notebook da Ana · DEV-2024 / ana"), e o título da janela também; sem nome, ficam com o da instalação ("DEV-2024 · Linux"). Num `run` fora da raiz do projeto, **Pasta** mostra onde o comando roda e **Pasta do projeto**, a raiz. A home usa o mesmo nome na barra lateral e no título das páginas.

## 21. Aprovar com passkey (aprovado em 17/12/2026)

> Status: **aprovado e implementado em 17/12/2026** (notas no §21.11). Testes manuais com o autor pendentes. Issue [#6](https://github.com/americofreitasjr/envguard/issues/6). Spike S10 ([`docs/spikes/S10-passkey.md`](../spikes/S10-passkey.md)). Telas na página "Passkey (doc 06 §21)" do Figma. As quatro perguntas da issue foram respondidas pelo autor em 17/12/2026 (§21.9).

**Ideia.** Um terceiro método de aprovação, ao lado do login Google e do app autenticador: **passkey** (WebAuthn). A pessoa clica em **Aprovar com Windows Hello** e confirma com a digital, o rosto ou o PIN, numa janela do próprio sistema. No spike, 6 a 8 s, contra 10 a 15 s do código do app. Sem servidor: a página local verifica a assinatura.

### 21.1 Tipos de passkey

A pessoa escolhe quais usar; pode cadastrar mais de uma.

| Tipo | Como aprova | Tempo no S10 |
|---|---|---|
| **Este computador** | Windows Hello (digital, rosto ou PIN), Touch ID no Mac | 6–8 s |
| **Celular** | escaneia o QR da página com o celular e confirma nele (Android pareado pode avisar sem QR) | 17–21 s (iPhone) |
| **Chave física** | toca na YubiKey ou similar | a medir |

### 21.2 Cadastrar (pela home, depois do setup)

- O setup continua como está: app autenticador (recomendado) ou Google. A passkey não entra no setup.
- Depois, o **Início** sugere, uma vez: **"Aprovar mais rápido com Windows Hello"** (ou Touch ID, no Mac), com **Cadastrar** e **Agora não**.
- Na **Configuração → Aprovação**, a linha **Passkeys** lista as cadastradas (tipo, nome, quando foi cadastrada) com **Cadastrar outra** e **Remover**, e o seletor **Preferida na aprovação**.
- **Cadastrar exige o método já configurado:** o código do app autenticador ou o login do Google, uma vez, antes de chamar a WebAuthn. É o que impede um agente de cadastrar a própria passkey, o único ataque que deu certo no S10. O modal de cadastro pergunta o tipo (este computador, celular, chave física) e um nome.
- **Remover** pede o mesmo. Remover a última passkey volta a aprovação para o método anterior.
- O app autenticador (ou o Google) continua configurado: é o caminho alternativo quando a passkey não está à mão.

### 21.3 Aprovar

A página de aprovação, com passkey cadastrada:

- **Botão principal:** a preferida ("Aprovar com Windows Hello", "Aprovar com o celular", "Aprovar com a chave física").
- **Outros botões**, menores, para as outras passkeys cadastradas, e o link **"Usar o código do app"** (ou "Entrar com o Google").
- **Negar** como hoje.
- Cada botão pede ao navegador só as credenciais daquele tipo (no S10, sem esse filtro, o Windows Hello respondia por todas).
- **Desafio:** o hash do pedido, como o `nonce` do Google. Uma assinatura vale para um único pedido.
- **Verificação do usuário obrigatória** (`userVerification=required`): sem digital, rosto, PIN ou toque, não aprova.
- **Origem exata:** a assinatura só vale se feita na página de aprovação daquele pedido (`http://localhost:<porta do pedido>`). Uma página falsa em outra porta é recusada (S11).
- A página usa um script curto, liberado no CSP pelo hash, para chamar o navegador; o envio da resposta é o mesmo do §19.3, e a janela se fecha sozinha ao terminar.
- **Endereço `localhost`:** a WebAuthn não aceita `127.0.0.1`. Com passkey, a página de aprovação abre em `http://localhost:<porta>`; o restante continua em `127.0.0.1`. O login do Google não muda (a página com passkey não usa o Google).

### 21.4 Só PIN

O EnvGuard não consegue saber se a pessoa usou digital, rosto ou PIN. Com PIN, a confirmação é digitada no mesmo computador onde o agente roda.

- Aceito, com aviso. No cadastro do tipo **Este computador**: "Com digital ou rosto, um agente não consegue aprovar. Só com PIN, a proteção é menor que a do app autenticador: um programa que descubra o seu PIN pode aprovar."
- O mesmo aviso, em uma linha, na Configuração, ao lado da passkey do computador.

### 21.5 Sem novo código por um tempo

A opção da Configuração (doc 01 §10.7) vale igual para a passkey: depois de uma aprovação, `run` e `edit` dispensam a digital, o rosto ou o PIN durante o tempo escolhido, e continuam pedindo o clique em Autorizar. Padrão 0. O texto da opção passa a dizer "sem novo código ou passkey por".

### 21.6 Guardar e auditar

- **No arquivo do computador**, embrulhado como a chave TOTP: o ID e a chave pública de cada passkey, o tipo, o nome e a data. Nada de sessão, token ou assinatura.
- **Auditoria:** `method=passkey` com o tipo (`computador`, `celular`, `chave`) e o nome; cadastro e remoção como `config`. Nunca a assinatura nem o ID completo.

### 21.7 Segurança e mudanças nos outros documentos

- **X5 fecha** com digital, rosto, celular ou chave física: a confirmação acontece numa janela do sistema ou num aparelho fora do alcance da automação do navegador. Com só PIN, fica o risco do §21.4.
- **Página falsa** (R30, §19.7): com passkey, uma página falsa não consegue usar a assinatura (origem exata). É a melhor defesa contra o aviso falso.
- **Doc 01:** §10.9 novo (passkey como método); risco **R31** (só PIN: o PIN digitado no mesmo computador; residual aceito com o aviso); R30 ganha a defesa da origem exata; X5 atualizado.
- **Doc 02:** dependência nova `github.com/go-webauthn/webauthn`, com justificativa: verificar CBOR, COSE e as assinaturas à mão seria criptografia própria. Versão fixada e conferida no `go.sum`.
- **Doc 03:** X5 e T24 atualizados; testes novos abaixo. O E2 continua como evolução separada: a passkey é o gesto de aprovação, não troca a chave de software.

### 21.8 Testes novos (doc 03)

- **T91:** cadastrar uma passkey sem o código do app (ou o login) é recusado; com ele, cadastra; um agente que chama a WebAuthn direto na página não consegue cadastrar.
- **T92:** aprovar com uma assinatura de outro pedido, de outra origem (porta), sem verificação do usuário ou de uma credencial não cadastrada é recusado.
- **T93:** cada botão pede só as credenciais do seu tipo; o preferido é o botão principal; "Usar o código do app" continua funcionando.
- **T94:** com o tempo "sem novo código" ligado, a segunda aprovação dispensa a passkey e pede o clique; com 0, pede sempre.
- **T95:** remover a última passkey volta ao método anterior; o arquivo do computador e a auditoria não têm assinatura nem sessão.
- **Testes manuais:** digital (o leitor não estava disponível no S10), chave física, Touch ID no Mac, Android pareado.

### 21.9 Decisões (respondidas pelo autor em 17/12/2026)

- **33. Celular.** A pessoa decide: pode cadastrar passkey do computador, do celular e chave física, e escolher a preferida.
- **34. Só PIN.** Aceito, com aviso no cadastro e na Configuração.
- **35. Setup.** A passkey não entra no setup; a home sugere depois, e o cadastro pede o método já configurado.
- **36. Tempo sem novo código.** Vale igual ao app autenticador.

### 21.10 Manual

Depois de implementar: caso de uso "Aprovar com passkey" (cadastrar, aprovar, remover) e as telas da aprovação e da Configuração. *Feito no texto em 17/12/2026 (UC-34); as telas ainda não foram feitas (o manual avisa).*

### 21.11 Implementação (17/12/2026)

- **Pacotes.** `internal/passkey` monta as opções e verifica as respostas com `github.com/go-webauthn/webauthn` v0.18.2 (RP `localhost`, origem única `http://localhost:<porta>`, `userVerification=required`, atestação `none`). `internal/release` tem o `Passkey` (aprovação) e a continuação `RegisterPasskey` (cadastro); `internal/cli/passkey.go` liga tudo à home. Nenhuma verificação à mão: CBOR, COSE, flags e assinatura são da biblioteca.
- **Servidor e endereço.** O servidor continua escutando só em `127.0.0.1`; com passkey, a página abre em `http://localhost:<porta>`. O link `envguard:` do aviso (§19.3) passou a abrir o endereço como veio (`localhost` ou `127.0.0.1`); a consulta `…/estado` continua indo a `127.0.0.1`. Se `localhost` resolver primeiro para `::1`, o navegador tenta `127.0.0.1` em seguida; não foi testado no Windows.
- **Página de aprovação.** Um botão por tipo, com as passkeys daquele tipo; o tipo da preferida é o botão principal. O script é o mesmo `approve.js` (hash no CSP), que agora também chama `navigator.credentials.get`/`create` e envia a resposta pelo mesmo `envguardDecide`. **"Usar o código do app"** fica na mesma página (recolhido); **"Entrar com o Google"** encerra a página da passkey e abre a do login em `127.0.0.1`, como hoje. Passkey e código dividem as 3 tentativas; cancelar a janela do sistema não gasta tentativa.
- **Cadastro.** O modal da home pergunta tipo e nome; a nova janela pede o método configurado e, na mesma janela, mostra a página de cadastro (com o aviso do PIN para "Este computador"). Com o app autenticador, a página do código já abre em `localhost`; com o Google, a volta do login redireciona para `localhost`. A página de cadastro só existe depois da aprovação (caminho aleatório, anti-CSRF próprio, 5 minutos). Pedidos com `op` próprios: `passkey-add` e `passkey-remove`.
- **Diferenças da proposta:**
  - **Preferida:** em vez de um seletor, **Usar como preferida** em cada passkey (sem script). Não pede aprovação (não muda quem pode aprovar) e fica na auditoria (`config` com `passkey_preferred`). A primeira cadastrada é a preferida; remover a preferida passa o botão principal para a primeira que sobrar.
  - **O que fica no arquivo do computador**, além de ID, chave pública, tipo, nome e data: os transportes, as flags de backup e o AAGUID que o autenticador informou (a biblioteca confere que a flag de backup não muda), e o identificador de usuário da WebAuthn (`passkey_user`, aleatório, criado no primeiro cadastro). Nada disso é segredo. O contador de assinaturas não é atualizado a cada aprovação (seria gravar o arquivo a cada `run`); passkeys sincronizadas usam 0.
  - **"Agora não"** do Início fica no arquivo do computador (`no_passkey_hint`), sem aprovação.
  - O texto da página de confirmação dentro do tempo sem novo código ("Sem novo código ou login até …") não mudou; a opção da Configuração passou a se chamar "Sem novo código ou passkey por".
  - Sem comando de terminal para passkeys: tudo pela home.
- **Auditoria.** `approved` com `method=passkey`, `passkey_kind`, `passkey_name`, `auth_time` e `nonce`; `config` com `passkey_added`, `passkey_removed` ou `passkey_preferred` e o nome. Sem ID nem assinatura. A aprovação com passkey abre o tempo "sem novo código" como o código e o login (`lastFullAuth`).
- **Testes.** Sem navegador: `internal/passkey/passkeytest` é um autenticador de software só para testes (chave P-256 de teste, CBOR da própria go-webauthn), que responde às opções da página como o navegador responderia. T91–T95 no doc 03. Ficam para o teste manual com o autor: Windows Hello (digital e PIN), celular (iPhone e Android pareado), chave física, Touch ID e `localhost` resolvendo para `::1`.
- **Dicas na aprovação (20/12/2026, teste da rc.10):** depois do PIN do Windows Hello, o navegador mostrava o QR do celular para uma passkey do computador. Cada botão de aprovação passa a levar a mesma dica do cadastro (`client-device`, `hybrid` ou `security-key`) e só os transportes do tipo (computador: `internal`; celular: `hybrid`; chave física: os gravados, sem esses dois). As dicas só orientam o navegador; a verificação da assinatura não muda.

## 22. Projetos agrupados e ambiente padrão (aprovado em 17/12/2026)

> Status: **aprovado e implementado em 17/12/2026**, com o padrão marcado vencendo o `.env.enc`. Issues [#4](https://github.com/americofreitasjr/envguard/issues/4) e [#5](https://github.com/americofreitasjr/envguard/issues/5). Telas na página "Projetos e padrão (doc 06 §22)" do Figma. As perguntas das issues foram respondidas pelo autor em 17/12/2026 (§22.8).

**O que é um projeto.** Para o EnvGuard, projeto é **a pasta deste computador** onde o VS Code ou o terminal está aberto e o `npm run` roda. É ela que decide qual arquivo o `envguard run` usa. Dois clones do mesmo repositório em pastas diferentes são dois projetos.

### 22.1 Projetos agrupados (#4)

Hoje, cada arquivo protegido ocupa uma linha, repetindo o nome e a pasta do projeto. Proposta:

- **Uma linha por pasta**, com o nome e o caminho uma vez só, o resumo das tags (`dev · hml · prd`) e quantos arquivos.
- **Os arquivos embaixo**, um por linha: nome, tag, selo **padrão** (§22.2), variáveis, estado, último uso e as ações (Editar, Trocar tag…, Usar como padrão, Excluir…).
- **Aberto até 3 arquivos**; com 4 ou mais, recolhido, mostrando o resumo das tags. Sem script (`<details>`).
- **Ordem dos arquivos:** pela tag, numa ordem conhecida (`dev`, `hml`, `stg`, `prd`), depois as outras em ordem alfabética, por último os sem tag.
- **Busca e "Com aviso"** continuam por arquivo: a pasta aparece quando algum arquivo dela combina, mostrando só esses arquivos.
- **Arquivos do cofre sem pasta neste computador** (projeto ligado em outro computador, ou ainda não ligado aqui) ficam num grupo no fim, **"Sem pasta neste computador"**, com **Escolher a pasta** como hoje.
- O **Excluir…** e o **Exportar…** do topo listam os arquivos agrupados da mesma forma. "A organizar" continua separado.

### 22.2 Ambiente padrão (#5)

Marcar, por pasta, qual arquivo o `run` e o `edit` usam quando vêm sem tag.

- **Onde marcar:** em Projetos, **Usar como padrão** no arquivo; ao proteger ou enviar arquivos; e na página **Conferir: tag e projeto**. Um padrão por pasta.
- **Como aparece:** o selo **padrão** ao lado da tag, em Projetos e na aprovação ("Arquivo: dev.env.enc · tag dev · padrão").
- **`envguard run -- cmd` sem tag**, nesta ordem:
  1. o arquivo marcado como padrão desta pasta;
  2. senão, o `.env.enc`, se existir (como hoje; aparece com o selo **padrão** quando nada foi marcado);
  3. senão, o erro de hoje, que passa a dizer também "ou marque um padrão em Projetos".
- **`envguard run <tag>`** e **`-f arquivo`** sempre vencem o padrão.
- **`envguard edit` sem tag** segue a mesma ordem.
- **A decisão 14 muda:** a CLI continua sem escolher sozinha, mas passa a seguir uma escolha explícita do usuário.

### 22.3 Onde fica o padrão

É configuração deste computador, não segredo: fica num arquivo pequeno ao lado da auditoria, **`padroes.json`** (pasta → nome do arquivo), escrito de forma atômica com `0600`, como o `ligacoes.json` (doc 05 §7). Não vai para o cofre nem para os outros computadores. A regra "único estado novo: `ligacoes.json`" (doc 05, C7) ganha esta segunda exceção, aprovada pelo autor.

- Padrão de um arquivo que não existe mais (excluído, renomeado): ignorado, e a home mostra o aviso na pasta.
- **Desinstalar → tudo** apaga o `padroes.json`.

### 22.4 Trocar o padrão

- **Sem aprovação:** muda na hora, como trocar a tag, e fica na auditoria (`config`, com pasta, arquivo antigo e novo; sem valores).
- **Alerta na próxima aprovação:** se o arquivo que o `run` sem tag vai usar é diferente do último usado nesta pasta, a página de aprovação destaca: **"O padrão desta pasta mudou desde o último uso: era dev.env.enc, agora prd.env.enc."** Calculado da auditoria, sem estado novo.

### 22.5 Segurança

- **Risco novo R32:** um programa que escreva no `padroes.json` troca o padrão de `dev` para `prd`, e o `npm run dev` passa a receber os valores de produção. Defesa: a aprovação mostra o arquivo, a tag e o selo padrão de verdade, e destaca a troca desde o último uso (§22.4). **Residual aceito:** quem aprova sem ler. É o mesmo raciocínio do R28 (tags).
- Com a janela "sem novo código" ligada, o clique em Autorizar continua sendo pedido, e o alerta aparece nele.
- Registrar no doc 01 (R32), no doc 05 (C7, segunda exceção) e no doc 03.

### 22.6 Fora do escopo

- Padrão compartilhado entre computadores (pelo cofre): o autor preferiu configuração local.
- Mudar onde os arquivos ficam no cofre (continua `<projeto>/<arquivo>.enc`).

### 22.7 Testes novos (doc 03)

- **T96:** Projetos agrupa por pasta deste computador; dois clones do mesmo repositório aparecem separados; arquivos sem pasta aqui ficam em "Sem pasta neste computador"; aberto até 3 arquivos; busca e "Com aviso" filtram por arquivo.
- **T97:** `run` e `edit` sem tag usam o padrão marcado; sem marca, o `.env.enc`; sem os dois, o erro com a sugestão; `run <tag>` e `-f` vencem o padrão.
- **T98:** o `padroes.json` não tem valores; padrão de arquivo inexistente é ignorado com aviso; Desinstalar → tudo o apaga.
- **T99:** trocar o padrão fica na auditoria; a aprovação seguinte mostra o alerta "o padrão mudou desde o último uso"; sem troca, não mostra.

### 22.8 Decisões (respondidas pelo autor em 17/12/2026)

- **37. Projeto.** É a pasta deste computador.
- **38. Aberto ou recolhido.** Aberto até 3 arquivos.
- **39. Onde fica o padrão.** Arquivo local (`padroes.json`), fora do cofre.
- **40. Trocar o padrão.** Sem aprovação, na auditoria, com alerta na aprovação seguinte.
- **41. `edit` sem tag.** Usa o mesmo padrão (padrão da proposta, para `run` e `edit` se comportarem igual).

### 22.9 Manual

Depois de implementar: refazer a tela 19 (Projetos) e o caso de uso de tags com o padrão; acrescentar "Usar um ambiente padrão" ao caso de uso do `run`. *Feito no texto em 17/12/2026; as telas ainda não foram refeitas (o manual avisa).*

### 22.10 Implementação (17/12/2026)

- **A pasta** de cada arquivo é a pasta onde o `run` o encontra: a pasta do próprio arquivo (num monorepo, `loja/api` é uma pasta à parte de `loja`) ou, para arquivos do cofre, a pasta do projeto neste computador. Um projeto do cofre com dois clones aqui aparece nos dois.
- **Usar como padrão** está em Projetos (em cada arquivo que ainda não é o padrão) e na coluna **Padrão** de "Conferir: tag e projeto" (um por pasta, e só com o projeto escolhido). No "Proteger um projeto" pela pasta não há a opção: ele cria o `.env.enc`, que já é o padrão quando nada foi marcado.
- **Não há "desmarcar"**: para voltar ao `.env.enc`, marque-o como padrão.
- A auditoria registra a troca como `config` com `default_folder`, `from` e `to` (só nomes). O pedido de `run`/`edit` sem tag leva `by_default` e, quando o arquivo mudou, `default_was`, que alimentam o alerta da próxima vez.
- Padrão de arquivo inexistente: a home mostra o aviso na pasta, e a CLI avisa no terminal e segue para o `.env.enc`.

- **Revisão de QA (19/12/2026), subpastas:** sem `-f`, numa subpasta do projeto sem arquivos próprios, `run` e `edit` usam os arquivos da pasta mais próxima acima, até a pasta do projeto. Nessa subpasta, `-f` e `edit <arquivo>` com nome relativo também procuram na pasta do projeto, e a marca de padrão vale como lá. Um nome que não existe cita o projeto e os arquivos dele.
- **Revisão de QA (19/12/2026), mensagens da CLI:** `envguard run` confere se o comando existe antes de pedir aprovação ("erro: comando não encontrado: X; nada foi pedido", código 127). Negado aparece como "erro: pedido negado." (com o motivo quando não foi o clique em Negar). Opção desconhecida: "erro: opção desconhecida: --x" e a ajuda do comando. `--version` e `-v` valem como `version`. Plurais sem "(s)"; as mensagens do cofre dizem "repositório privado", nunca "remote"; quando o acesso muda, aparece "<arquivo>: acesso atualizado (N chaves com acesso)".

## 23. Instalação de teste ao lado da principal (aprovado em 18/12/2026)

> Status: **aprovado e implementado em 18/12/2026** (v0.5.0-rc.3). Issue [#12](https://github.com/americofreitasjr/envguard/issues/12). Tela na página "#12 · Instalação de teste ao lado da principal" do Figma. Pedido do autor em 18/12/2026: testar cada versão candidata (RC) no próprio computador **sem** trocar a instalação que cuida dos projetos de verdade. Vale já para os testes da v0.5.0, que ficam pausados até a rc.3.

**O problema.** Hoje o computador tem uma instalação só. Testar uma RC é trocar a versão da operação: um erro da RC atinge os projetos de verdade, e voltar para a versão anterior pode falhar, porque a RC pode gravar configurações novas (passkey, padrões). Um "canal de RC" escolheria só qual versão a instalação única segue, e não resolve isso.

**A proposta.** Duas instalações independentes no mesmo computador, que não compartilham nada:

| | Principal (operação) | Teste |
|---|---|---|
| Comando | `envguard` | `envguard-rc` |
| Versão | a última oficial | a mais nova, RC ou oficial |
| Chave do computador | `envguard` (como hoje) | `envguard-rc` |
| Cofre, auditoria, `ligacoes.json`, `padroes.json`, perfil da janela | pastas `envguard` | pastas `envguard-rc` |
| Porta da home (Windows / WSL) | 47613 / 47614 | 47615 / 47616 |
| Link dos avisos | `envguard:` | `envguard-rc:` |
| Atalho, ícone e nome nos avisos | EnvGuard | EnvGuard RC |
| Instalador | `install.ps1` / `install.sh` | `install-rc.ps1` / `install-rc.sh` |

### 23.1 Como o programa sabe qual é

Pelo nome do próprio executável: `envguard-rc` (ou `envguard-rc.exe`) é a instalação de teste; qualquer outro nome é a principal. É o mesmo binário do release; só o instalador muda o nome. Assim o clique num aviso, o atalho e a atualização pela home continuam na instalação certa, sem variável de ambiente.

### 23.2 Instalador de teste

- `install-rc.ps1` e `install-rc.sh` vão em todo release, ao lado dos instaladores de hoje. Eles instalam a versão **mais nova**, contando as RCs (pela lista de releases do GitHub), com a mesma conferência do hash.
- Link fixo: `…/releases/latest/download/install-rc.sh` (e `.ps1`). Ele só passa a existir quando sair uma versão oficial com esses arquivos (a v0.5.0); até lá, a página, o manual e os scripts usam o arquivo do `main` (`https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.sh`), que acha a versão mais nova. A página tem a seção **Versão de teste** (24/12/2026).
- Windows: `%LOCALAPPDATA%\Programs\envguard-rc\envguard-rc.exe`, atalho "EnvGuard RC", link `envguard-rc:`, pasta no PATH. Linux/WSL: `~/.local/bin/envguard-rc` e `envguard-rc.desktop`.
- A dica "instale também do outro lado" aponta para o instalador do mesmo tipo.
- `ENVGUARD_VERSION` continua valendo nos dois, para fixar uma versão.

### 23.3 Na tela

- Uma **faixa "Versão de teste"** no topo da home, do setup e da página de aprovação, com a versão; o título da janela e o nome no aviso são "EnvGuard RC". O título também traz o nome da instalação ("EnvGuard RC · DEV-2024 · WSL (Ubuntu) · Início"), na principal também (issue #17, 18/12/2026). A ideia é nunca confundir qual instalação está pedindo a aprovação.
- O setup da instalação de teste avisa: **use dados de teste e um repositório de cofre separado**, nunca o da instalação principal.
- No WSL, "Usar o mesmo cofre do Windows" liga a instalação de teste do WSL à **de teste** do Windows.

### 23.4 Atualizar e desinstalar

- A atualização pela home da instalação de teste segue a versão mais nova, RC ou oficial; a principal continua só com versões oficiais (regra de hoje, pelo hífen da versão, passa a valer também pelo nome da instalação).
- **Desinstalar** pela home remove só a própria instalação. A principal nunca é tocada pela de teste, e vice-versa.

### 23.5 Segurança

- Nenhuma garantia muda: cada instalação tem a própria chave, o próprio cofre e a própria auditoria, com as mesmas regras.
- **Risco novo R33:** confundir as duas instalações e aprovar na errada, ou ligar a de teste ao cofre de verdade. Defesa: faixa "Versão de teste" e nome "EnvGuard RC" em toda tela e aviso, portas e links diferentes, e o aviso do setup. **Residual aceito:** quem usa dados de verdade na instalação de teste assume o risco da RC.
- Registrar no doc 01 (R33) e no doc 03.

### 23.6 Fora do escopo

- Mais de duas instalações, ou instalação de teste com outro nome.
- Copiar dados da principal para a de teste (dá para exportar pela home e importar na de teste, se a pessoa quiser).
- Um link de RC fora do GitHub (o site só é publicado a partir do `main`).

### 23.7 Testes novos (doc 03)

- **T100:** com o executável chamado `envguard-rc`, chave, cofre, auditoria, `ligacoes.json`, `padroes.json`, perfil da janela, porta, link, atalho e nome nos avisos são os da instalação de teste; com `envguard`, os de hoje.
- **T101:** `install-rc.sh` e `install-rc.ps1` instalam a versão mais nova contando RCs, conferem o hash e não tocam na instalação principal; a dica do outro lado aponta para o instalador de teste.
- **T102:** a home, o setup e a aprovação da instalação de teste mostram a faixa "Versão de teste"; os da principal, não.
- **T103:** a atualização da instalação de teste oferece RCs; a da principal, não.
- **T104:** Desinstalar → tudo na instalação de teste não apaga nada da principal (e vice-versa).

### 23.8 Decisões (respondidas pelo autor em 18/12/2026)

- **42. Nome.** `envguard-rc` (comando) e "EnvGuard RC" (atalho e avisos).
- **43. A instalação principal agora.** Fica sem instalação até a v0.5.0 oficial; até lá, só a de teste, com dados de teste.

### 23.9 Implementação (18/12/2026)

- `internal/instance` decide pela base do nome do executável (`envguard-rc` ou `envguard-rc.exe`, sem diferenciar maiúsculas). Os pacotes de chave, auditoria, cofre, janela, avisos, instalação e atualização pegam dele os nomes, as pastas e as portas.
- Pastas da instalação de teste: `envguard-rc` no lugar de `envguard` (ou `EnvGuard`) em cada caminho de hoje, por exemplo `%LOCALAPPDATA%\envguard-rc\cofre` e `~/.config/envguard-rc/device`.
- A faixa entra por um embrulho dos servidores locais (`instance.Mark`): só respostas HTML, sem `Content-Disposition`; downloads e JSON passam intactos. Na instalação principal o embrulho nem é aplicado.
- Os instaladores `install.sh` e `install.ps1` servem as duas instalações; `install-rc.*` só escolhem a versão (a primeira da lista do GitHub que já traz o `install-rc`) e chamam o `install.*` da mesma versão com `ENVGUARD_INSTALACAO=teste`. A dica do outro lado leva a mesma versão quando ela foi fixada (antes apontava sempre para a última oficial).
- O release passa a ter 12 arquivos (os dois `install-rc`), e as notas de pré-lançamento indicam a instalação de teste.
- A origem do Event Log do Windows continua "EnvGuard" nas duas.

## 24. Projetos com nome, pastas por máquina e registro no cofre

> Status: **aprovado e implementado em 18/12/2026** (decisões 44–50 no §24.11; notas da implementação no §24.12). Issues [#15](https://github.com/americofreitasjr/envguard/issues/15) (modelo e registro no cofre) e [#16](https://github.com/americofreitasjr/envguard/issues/16) (seletor de pastas). Telas na página "#15 · Projetos com nome, pastas por máquina e arquivos por tag" do Figma. Reabre as decisões 37 (projeto é a pasta) e 39 (padrão local), e as exceções ao C7 do doc 05 (`ligacoes.json` e `padroes.json`).

**Problema.** Hoje o projeto é a pasta deste computador (decisão 37), e o que liga um arquivo do cofre a uma pasta fica espalhado e local: o remote git (recalculado a cada varredura), o `ligacoes.json` (projetos sem remote) e o `padroes.json` (ambiente padrão), em cada instalação. Windows e WSL do mesmo computador, ou dois computadores, não sabem o que o outro ligou: cada um liga de novo, e aparecem "não encontrado aqui", "Sem pasta neste computador" e padrões diferentes em cada lado.

**Objetivo (autor).** Uma base única no cofre, igual para todas as máquinas: não importa onde o executável roda, todos leem e gravam o mesmo registro, e cada um procura nele a sua máquina.

### 24.1 Modelo

```
Projeto "Loja"                 ← nome escolhido pela pessoa
├─ Pastas, por máquina
│   ├─ DEV-2024 · Windows        C:\Users\ana\source\loja
│   ├─ DEV-2024 · WSL (Ubuntu)   /home/ana/source/loja
│   └─ Notebook · Linux          /home/ana/src/loja
└─ Arquivos, por tag (como hoje)
    ├─ padrão   .env.enc
    └─ staging  .env.staging.enc
```

- **Projeto:** um identificador fixo (gerado, nunca mostrado) e um **nome** que a pessoa escolhe e pode trocar. Dois clones do mesmo repositório passam a ser **um projeto com duas pastas**.
- **Máquina:** cada instalação (Windows, WSL, Linux, Mac), identificada pela **chave pública dela** (a mesma do `computadores.json` do cofre) e mostrada pelo nome ("DEV-2024 · WSL (Ubuntu)").
- **Pasta:** um caminho numa máquina. Uma máquina pode ter várias pastas do mesmo projeto (dois clones), e o mesmo arquivo serve a todas.
- **Arquivos:** os `.enc` do projeto no cofre, com a tag de hoje (doc 06 §15) e um **padrão** do projeto (§24.5).

### 24.2 O registro no cofre

Fica no repositório do cofre, ao lado dos arquivos, e vai junto no commit e no push de sempre:

Um único arquivo, `<cofre>/projetos.json`, com duas partes:

```
projetos   nome de cada projeto e os arquivos dele (com tag e padrão), compartilhados por todas as máquinas
maquinas   uma seção por máquina (pela chave dela): as pastas daquela máquina, pasta → projeto
```

- **Cada máquina só escreve a sua seção** em `maquinas`; a parte `projetos` é a mesma para todas.
- **Gravar:** baixa o cofre, aplica a mudança, faz o commit e o push (como hoje).
- **Conflito** (outra máquina gravou entre o baixar e o push, caso raro com um usuário só): por dentro, o EnvGuard descarta o próprio commit e baixa o cofre de novo, sem nada para a pessoa fazer. Ela só vê um alerta de erro: "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo." Nada é juntado por conta própria e nada da outra máquina se perde.
- **Só nomes e caminhos**, nunca valores. O cofre já é um repositório privado da pessoa; os caminhos passam a ir para ele (antes ficavam só no computador).
- O `ligacoes.json` e o `padroes.json` deixam de existir depois da migração (§24.8). O C7 do doc 05 volta a não ter exceções locais.

### 24.3 Integridade

Ameaça nova: quem consegue escrever no repositório do cofre (um token do GitHub vazado, por exemplo) edita o registro e liga a pasta de um projeto a outro arquivo, por exemplo o de produção.

- **Cada máquina assina a sua seção de `maquinas`** com uma chave de assinatura própria (Ed25519 da biblioteca padrão do Go, como a atualização assinada do R26; nada de criptografia própria). A chave privada fica no arquivo do dispositivo, embrulhada como a chave age.
- **O `run` desta máquina só confia na assinatura desta máquina:** o mapeamento pasta → projeto que ele usa é o da seção dela, conferido com a chave dela. Seção desta máquina alterada ou sem assinatura: o `run` para e a home pede para conferir e regravar (com aprovação).
- As seções de **outras** máquinas servem só para mostrar ("este projeto também está no Notebook"), nunca para decidir o que o `run` daqui usa.
- Cada projeto da parte `projetos` (nome, tag, padrão) também leva a assinatura de quem gravou por último, conferida com as chaves do `computadores.json`. Conferência falha: a home avisa e a aprovação destaca o arquivo e a tag, como o R28 e o R32 já fazem.

### 24.4 Qual arquivo o `run` usa

1. A máquina é a desta instalação.
2. A pasta é a mais específica da seção desta máquina que contém a pasta atual (num monorepo, `loja/api` vence `loja`).
3. O projeto é o daquela pasta. O arquivo é o da tag pedida (`envguard run <tag>`), senão o padrão do projeto.
4. **Transição:** sem pasta no registro, vale a regra de hoje (o `.env.enc` no projeto e o remote git), e a home oferece **Adicionar esta pasta ao projeto**.

A página de aprovação passa a mostrar **projeto, pasta e arquivo**: "Loja · /home/ana/source/loja · staging (.env.staging.enc)".

### 24.5 Padrão

- **Por projeto**, gravado no projeto, em `projetos.json`: o mesmo em todas as pastas e máquinas (decisão 39 muda).
- Trocar o padrão continua sem aprovação, fica na auditoria, e a aprovação seguinte destaca a troca (§22.4).

### 24.6 Telas

- **Projetos:** um bloco por projeto, com o nome. Dentro, duas partes:
  - **Pastas:** as desta máquina primeiro, com **Adicionar pasta…** (seletor do §24.7) e **Remover**; as de outras máquinas aparecem apagadas, só para informação;
  - **Arquivos:** por tag, com o selo padrão e as ações de hoje (Editar, Trocar tag…, Usar como padrão, Excluir…).
- **Renomear projeto** no cabeçalho do bloco. **Juntar com outro projeto…** para unir dois que a migração separou.
- **Proteger um projeto** pergunta o nome (sugestão: o nome do repositório ou da pasta) e já registra a pasta desta máquina.
- **Cofre** continua mostrando os arquivos e os computadores com acesso; a coluna "Pasta neste computador" vem do registro.
- O título de cada janela já diz a máquina (issue #17).

### 24.7 Seletor de pastas (#16)

Substitui o caminho digitado em **Adicionar pasta…**, **Procurar a pasta** e **Proteger um projeto**:

- Um modal que lista as **pastas** de uma pasta, começando pela pasta pessoal. Clicar numa pasta entra nela; o caminho no topo ("migalhas") volta a qualquer nível; **Escolher esta pasta** confirma.
- Atalhos no topo: a pasta pessoal e, no WSL, as pastas do Windows (`/mnt/c/Users/<você>`); no Windows, as unidades (`C:`, `D:`).
- Pastas que são repositório git aparecem com o selo **git** e o remote; a pasta que já é de um projeto aparece com o nome dele.
- **Sem script:** cada clique é um link para a mesma página com a pasta nova (`?em=…`), servida pelo próprio programa. Só lista nomes de pastas (sem arquivos, sem pastas ocultas); nada é lido dos arquivos.
- O campo de texto continua lá, recolhido em "Colar um caminho", para quem prefere.

### 24.8 Migração

Na primeira abertura da versão nova, em cada máquina, com uma tela de conferência antes de gravar:

- Cada entrada do cofre (`github.com/dono/repo`, `local/<nome>`) vira **um projeto**, com o nome do repositório ou o nome local.
- As pastas desta máquina vêm do que a home já sabe: o `ligacoes.json`, as pastas varridas cujo remote bate e as pastas da auditoria.
- O padrão vem do `padroes.json` (se duas pastas do mesmo projeto tinham padrões diferentes, a tela pede para escolher um).
- Projetos com o mesmo repositório em Windows e WSL caem no mesmo projeto (mesma entrada do cofre). O que não casar pode ser unido depois com **Juntar com outro projeto…**.
- Os arquivos `.enc` **não mudam de lugar** no cofre (§24.11, decisão 48).
- O `ligacoes.json` e o `padroes.json` são apagados só depois que o registro foi gravado e enviado.
- Não aparece num computador configurado já na versão nova com o cofre de outro (sem `ligacoes.json` nem `padroes.json`, e com todos os projetos do cofre no registro): ali não há nada a migrar, e as pastas vêm de **Ligar** (achado 2 das telas da v0.5.0-rc.11).

### 24.9 Segurança

- **Risco novo R34:** alteração do registro no repositório do cofre para ligar uma pasta a outro arquivo. Defesa: §24.3 (assinatura por máquina, e o `run` só confia na da própria máquina) e a aprovação mostrando projeto, pasta e arquivo. **Residual:** quem aprova sem ler, como no R28 e no R32.
- **Risco novo R35:** o seletor de pastas mostra os nomes das pastas do computador na página local. Defesa: a página é a mesma home (token na URL, CSRF, `127.0.0.1`), só lista nomes de pastas e não segue links para fora da pasta escolhida. **Residual aceito:** um programa que já controla o navegador vê os nomes das pastas, o que ele já veria no disco.
- O R32 (troca do padrão) passa a valer também para o `projetos.json`, com a mesma defesa.
- Nenhuma garantia (G1–G4) muda: o registro não tem valores, e a liberação continua por operação.
- Atualizar o doc 01 (R34, R35, R32), o doc 05 (§3, §7, §9 e C7) e o doc 03.

### 24.10 Testes novos (doc 03)

- **T105:** o registro (`projetos.json`) tem projetos, pastas por máquina e arquivos com tag; não tem valores; cada máquina só escreve a sua seção; gravação com conflito no push desfaz o commit local, não junta nada e a home pede para refazer.
- **T106:** `run` acha o projeto pela pasta mais específica desta máquina e usa a tag pedida ou o padrão do projeto; sem pasta no registro, vale a regra de hoje.
- **T107:** arquivo desta máquina alterado ou sem assinatura: o `run` para, e a home pede para conferir; arquivos de outras máquinas nunca decidem o `run` daqui.
- **T108:** a migração cria um projeto por entrada do cofre, traz as pastas e o padrão, e só apaga o `ligacoes.json` e o `padroes.json` depois de gravar.
- **T109:** o seletor de pastas lista só pastas (sem arquivos, sem ocultas), navega sem script e escolhe a pasta; no WSL mostra as pastas do Windows.
- **T110:** a aprovação mostra projeto, pasta e arquivo; renomear e juntar projetos ficam na auditoria (só nomes).

### 24.11 Decisões (aprovadas em 18/12/2026)

- **44. O que é um projeto.** Aprovado: **um nome escolhido pela pessoa, com pastas em várias máquinas** (muda a decisão 37).
- **45. Um JSON ou vários.** **Decidido pelo autor (18/12/2026): um JSON único** (`projetos.json`), com uma seção por máquina assinada por ela. Conflito no push é raro (um usuário só): o EnvGuard descarta a gravação por dentro e a pessoa só vê um alerta de erro pedindo para fazer de novo.
- **46. Assinatura.** Aprovado: **sim, Ed25519 por máquina**, com o `run` confiando só na assinatura da própria máquina (§24.3).
- **47. Padrão.** Aprovado: **por projeto** (muda a decisão 39). Alternativa: por pasta, como hoje, mas no registro.
- **48. Onde ficam os `.enc` no cofre.** Aprovado: **não mudam de lugar** (`github.com/dono/repo/…`, `local/<nome>/…`); o registro aponta para eles. Alternativa: mover para `projetos/<id>/…`, mais organizado, com uma migração maior.
- **49. Migração.** Aprovado: **automática na primeira abertura, com tela de conferência antes de gravar**.
- **50. Seletor de pastas.** Aprovado: **começar na pasta pessoal, sem pastas ocultas, com o campo de colar caminho recolhido**.

### 24.12 Notas da implementação

- **Pacote `internal/registry`:** o `projetos.json` (`versao`, `projetos`, `maquinas`). Projeto: `nome`, `entrada` (a pasta do cofre com os arquivos), `padrao` e, depois de juntado, `juntado_em`. Máquina (pela chave age dela): `nome`, `chave` (Ed25519 pública), `pastas` (pasta → projeto) e `assinatura`.
- **Chave de assinatura:** uma semente Ed25519 nova no arquivo do dispositivo (`sign_key`), criada no setup ou na primeira vez que a máquina grava o registro. O `run` confere a seção desta máquina com a chave do dispositivo, nunca com a que está escrita no arquivo.
- **Resolução:** um único ponto (`projectEntry`) consulta o registro antes do remote git e do `ligacoes.json`, então `run`, `edit`, Trocar tag, Excluir e Exportar seguem o registro. Seção alterada: `run` e `edit` param com o aviso, e a home oferece **Conferir e gravar de novo** (aprovação com autenticação completa, que lista as pastas).
- **Gravação:** sincroniza, aplica a mudança, assina, grava, faz o commit e sincroniza de novo. Se o `projetos.json` mudou aqui e no remote, a sincronização fica com a versão do remote e a home mostra "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo." (decisão 45).
- **Juntar com outro projeto:** move os arquivos do outro projeto para a entrada deste dentro do cofre, sem decifrar; um nome repetido para antes de mudar qualquer coisa. O projeto juntado fica com `juntado_em`, para as pastas das outras máquinas o seguirem até cada uma gravar de novo.
- **Migração:** o aviso aparece em Projetos quando esta máquina ainda não tem seção ou ainda tem `ligacoes.json`/`padroes.json`. O `ligacoes.json` e o `padroes.json` são apagados depois que o registro foi gravado no cofre local (o envio ao remote pode ficar para depois: o registro local já vale).
- **Seletor de pastas:** mostra o selo **git**, mas não o remote (seria um `git` por pasta listada). Links e pastas ocultas ficam de fora; no máximo 300 pastas por nível.
- **Ligar a um projeto** (A organizar) escolhe o projeto pelo nome, com **Projeto novo** para uma pasta deste computador; um projeto sem pasta aqui recebe o arquivo direto no cofre. No **Cofre**, a coluna Projeto mostra o nome, com a entrada embaixo.
- **Proteger um projeto** ganhou **Escolher a pasta…** e ainda não pergunta o nome: o projeto nasce com o nome do repositório ou da pasta, e **Renomear** troca depois.
- **Enviar arquivos → Conferir: tag e projeto** (19/12/2026): o projeto de cada arquivo também é escolhido pelo nome, numa lista, com **Escolher depois** (A organizar) e **Projeto novo, numa pasta…**, que mostra o campo da pasta (CSS `:has()`; sem ele, o campo fica sempre visível). O **Padrão** usa a pasta do projeto neste computador; projeto sem pasta aqui não pode ser padrão. Sem projetos no registro, continuava o campo da pasta. Substituído pelo §59 em 28/12/2026.

- **Revisão de QA (19/12/2026):**
  - **Seletor:** não aceita como pasta de projeto a raiz, a pasta pessoal nem as pastas acima delas (nem `/mnt/c/Users` ou `C:\`), nem uma pasta que tenha dentro pastas de outros projetos: tudo abaixo delas cairia no projeto. O botão **Escolher** some e o servidor também recusa. Links e pastas ocultas não abrem nem pelo endereço (`?em=`) nem por **Colar um caminho** (R35), a não ser os do caminho até a pasta pessoal e os do nível de topo do sistema (por exemplo `/tmp` e `/var` no macOS). **Colar um caminho** aceita `~`. Se a pasta já é de outro projeto neste computador, o seletor avisa ("Esta pasta já é de X. Se escolher, ela sai de X e o `envguard run` nela passa a usar os arquivos de Y") e o botão vira **Tirar de X e escolher**; sem essa confirmação, o servidor recusa. Na linha de um projeto sem pasta aqui, **Escolher a pasta** abre o seletor de Adicionar pasta.
  - **Nomes:** dois projetos não podem ter o mesmo nome (sem diferença de maiúsculas), porque Ligar e Conferir escolhem pelo nome. Um projeto criado sem repositório (Proteger, Ligar, Conferir, Usar como padrão) recebe o nome da pasta como ela é, com espaços e acentos; a entrada no cofre continua sanitizada (`local/<nome>`). No Cofre, o modal Remover, o resultado de Remover e o "Último" do cartão Auditoria usam o nome do projeto; a entrada no cofre só aparece embaixo quando não é `local/…`.
  - **Juntar:** só um padrão fica. Fica o do projeto que recebe (o marcado ou o `.env.enc`); o do juntado só passa quando o que fica não tem nenhum. O modal e a mensagem final dizem qual arquivo continua padrão e qual deixou de ser usado sem tag. A auditoria grava os caminhos novos (`files`) e os antigos (`moved_from`), e o índice da home lista o arquivo pelo caminho novo. O conflito de nomes diz "exclua um deles antes de juntar (Excluir… na linha do arquivo)".
  - **Remover do cofre** tira o projeto do `projetos.json`, junto com os projetos juntados nele e as pastas deste computador. Nos outros computadores, as pastas apontam para um projeto que não existe mais e são ignoradas. Ligar a mesma pasta de novo não muda nada nem grava na auditoria.
  - **Modais de projeto:** um erro em Renomear, Juntar ou Adicionar pasta mantém o modal aberto, com o que foi digitado e o erro dentro dele, sem repetir o erro no topo.
  - **Lista:** com busca ou filtro, os projetos sem arquivo que combine não aparecem; sem resultado, "Nenhum arquivo com esses filtros.". Sem filtro, um projeto sem arquivos mostra "Nenhum arquivo neste projeto…" em vez de uma tabela vazia.

## 25. Salvar sem esperar o repositório e scripts da home

> Status: **aprovado e implementado em 18/12/2026** (decisões 51–53; notas no §25.8). Issue [#18](https://github.com/americofreitasjr/envguard/issues/18). Telas na página "#18 · Salvar sem esperar e indicador de carregamento" do Figma. Revê o "Como, sem script" do §6.

### 25.1 Problema

Cada gravação pela home (Renomear, Juntar, Ligar, Usar como padrão, Adicionar pasta, Trocar tag) espera o repositório do cofre duas vezes: traz o que mudou antes e envia depois. Leva alguns segundos, mais no Windows. Na janela de aplicativo (§18) não há aba com o ícone girando, então a tela parece travada e convida a clicar de novo.

### 25.2 Envio em segundo plano

- A home grava, faz o commit no cofre deste computador e responde na hora. O envio ao repositório entra numa fila do processo da home e roda logo depois, um de cada vez; vários pedidos seguidos viram um envio só.
- Antes de gravar, a home não espera o repositório: ela trabalha sobre o último estado trazido (ao abrir, ao sincronizar, ou pelo último envio).
- **Conflito no registro (decisão 45):** se o envio achar o `projetos.json` mudado dos dois lados, fica a versão do repositório e a mudança daqui é descartada, como hoje. O alerta "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo." aparece na próxima tela da home.
- **Falha de rede:** o commit fica no cofre deste computador e o Cofre mostra "N pendente(s)", como já acontece; vai no próximo envio.
- **Fora da home** (`run`, `edit`, `init` no terminal) nada muda: o processo termina logo, então o envio continua no fim do comando.
- Ao fechar a home, ela espera o envio em andamento terminar, até o limite do `git`.

### 25.3 Scripts da home num ponto só

- **Pacote `internal/webjs`:** os scripts ficam em arquivos `.js` dentro do pacote, embutidos no binário (`go:embed`). Na inicialização, o pacote junta os arquivos numa ordem fixa num único script e calcula o hash SHA-256. O CSP das páginas que o usam ganha `script-src 'sha256-…'` e nada mais: só esse script roda.
- **Comportamentos:** cada arquivo registra um comportamento com um nome (`EG.comportamento("gravando", fn)`). O HTML liga o comportamento por atributo (`data-eg="gravando"` ou um atributo próprio, como `data-eg-gravando="Gravando…"`). O núcleo (`nucleo.js`, cerca de 30 linhas) procura os atributos ao carregar a página e chama cada comportamento uma vez por elemento.
- **Regras, conferidas por teste:**
  - a página funciona sem script: o comportamento só melhora o que já funciona com HTML (formulários continuam postando);
  - nenhum script inline nas páginas, nem `onclick`, `eval`, `new Function`, `innerHTML` com texto de fora, ou origem externa;
  - `connect-src` só quando um comportamento precisar de `fetch`, e só `'self'`;
  - um teste lista os arquivos `.js`, confere que cada um registra um comportamento e que nenhum usa o que está proibido.
- **Onde vale:** home, setup e editor podem usar o pacote. A janela de aprovação continua com o `approve.js` próprio (§19) e pode migrar depois, sem mudar o que ela faz.

### 25.4 Primeiro comportamento: "Gravando…"

- Ao enviar um formulário que grava (todo `method="post"` da home), o botão clicado mostra um círculo girando e o texto "Gravando…" (ou o do atributo, por exemplo "Procurando…", "Juntando…"), e os botões do formulário ficam desabilitados até a resposta. Isso evita o clique duplo.
- Ao voltar pelo navegador, a página volta ao normal (evento `pageshow`).
- Sem script, o botão funciona como hoje, sem indicador.
- O mesmo vale para os links que demoram, como **Procurar**, marcados com o atributo.

### 25.5 Riscos

- **R18 (a home como canal):** um nome malicioso que escapasse do `html/template` ainda não roda, porque o CSP só aceita o hash do pacote. O risco fica como hoje.
- **Envio atrasado:** entre o clique e o envio, outro computador não vê a mudança. Sem impacto de segurança: o `run` de cada computador só confia na sua própria seção (§24.3).

### 25.6 Testes

- **T111:** salvar pela home responde sem esperar o repositório (repositório remoto lento no teste); o envio acontece depois; dois salvamentos seguidos viram um envio.
- **T112:** conflito no registro durante o envio em segundo plano descarta a mudança e mostra o alerta na tela seguinte.
- **T113:** o CSP da home tem só o hash do pacote; o HTML não tem script inline; os arquivos `.js` não usam o que é proibido.
- **T114:** sem script, todos os formulários da home funcionam; com script, o indicador aparece no envio e some ao voltar.

### 25.7 Decisões (aprovadas em 18/12/2026)

- **51. Envio em segundo plano na home.** Aprovado: **sim**, com o alerta de conflito na tela seguinte. Alternativa: continuar esperando o repositório, só com o indicador.
- **52. Scripts na home.** Aprovado: **sim, só pelo pacote único com hash**, sempre como melhoria de algo que funciona sem script. Alternativa: continuar sem script.
- **53. Onde o pacote vale.** Aprovado: **home, setup e editor**; a aprovação fica com o `approve.js` por enquanto.

### 25.8 Notas da implementação

- **Envio:** `internal/cli/sender.go`. Na home, o `regUpdate` não traz o repositório antes de gravar e o `commitVault` não envia: os dois pedem um envio (`kick`), que espera 300 ms para juntar gravações seguidas e roda `Sync` (traz, junta e envia). Uma trava única serializa o `git` da página e do envio (gravar e fazer o commit de um lado, sincronizar do outro), inclusive na sincronização ao abrir e no **Sincronizar**. O alerta vai para `homepage.Server.Notice`, lido uma vez na próxima página.
- **Scripts:** `internal/webjs` com `js/00-nucleo.js` (registra e liga os comportamentos) e `js/10-gravando.js`. O CSS do indicador vem do mesmo pacote (`webjs.Style`). Home e setup usam só o pacote; o editor tem dois hashes no CSP, o do `editor.js` dele e o do pacote. O `TestScriptRules` proíbe `eval`, `new Function`, `innerHTML`, `document.write`, atributos `on…`, `fetch` e endereços externos; o `fetch` entra quando um comportamento precisar, com `connect-src 'self'`.
- **Gravando…:** vale para todo formulário `method="post"` dentro do `<body data-eg="gravando">` e para os `GET` marcados. Uma resposta que não troca de página solta o botão depois de 20 s.

- **Revisão de QA (19/12/2026):**
  - **Resposta das ações:** uma ação da home que deu certo responde com redirecionamento 303 para a página, com o aviso guardado em memória por até 2 minutos e mostrado uma vez (recarregar não repete o formulário). Com erro, responde com a página (400) e reabre o modal com o que foi digitado (Conectar, Dar acesso, Ligar, Trocar tag, Excluir, Remover tudo).
  - **Comportamento `atual`** (`js/15-atual.js`): recarrega a página da home quando ela volta do cache de voltar do navegador. As páginas continuam com `Cache-Control: no-store`.
  - **Comportamento `acompanhar`** (`js/50-acompanhar.js`): as operações aprovadas numa janela própria, iniciadas pela Configuração (Criar outra chave de recuperação, Sem novo código por, Desinstalar), mostram o resultado uma vez na próxima página da home ("…" ou "A última operação (…) não foi concluída: …"). Com script, a página recarrega quando a pessoa volta à janela da home enquanto a operação está aberta, mas não com um modal aberto, com um campo em foco ou logo depois de abrir ou fechar uma seção. Sem script, recarregar mostra o resultado.
  - **Página não encontrada:** `webui.WriteNotFound` é a página 404 comum, em português e sem script, usada pela home, pelo setup e pelo servidor da aprovação.

- **Revisão (20/12/2026): duas filas.** Decisão do autor: "nada na tela deveria consultar o git diretamente; o git deveria entrar nessa fila de eventos". Substitui a trava única descrita acima, que fazia a gravação esperar o envio (até o limite do `git`, com a rede parada).
  - **Fila de eventos:** uma ação da home grava os arquivos (registro, `.env.enc`, `computadores.json`), registra um evento e responde na hora (303). Ela não roda git e não espera a rede.
  - **Fila do git** (`internal/cli/sender.go`, `gitQueue`): um único worker, a única parte da home que roda git. Cada rodada pega a fila inteira: um commit para todos os eventos, uma sincronização (traz, junta, envia), e então refaz o retrato que as páginas leem. Depois espera 2 s (`gitRoundInterval`); o que chega nesse meio-tempo vai na rodada seguinte. A primeira rodada é a sincronização ao abrir.
  - **Rede sem trava:** trazer e enviar (`vault.Repo.Fetch` e `Push`) não seguram a trava das gravações; só o commit e a junção no cofre (`Join`) seguram, e são curtos. O que foi gravado até o commit da rodada entra nele.
  - **Retrato:** o estado do cofre (último commit, pendentes, o que está para trazer, alterado fora do EnvGuard) e o que o índice pergunta ao git sobre cada repositório (raiz, remote, não commitado, ignorado, pasta dos hooks) são perguntados pelo worker e publicados de uma vez (`gitinfo.Book`). As páginas montam a tela com os arquivos e esse retrato. Uma página com retrato mais velho que o intervalo, ou com uma pergunta ainda sem resposta, pede uma rodada e mostra o que tem; antes da primeira resposta, o valor é neutro (sem pendente, sem remote, a pasta com `.git` como raiz). Uma mudança feita fora da home (`envguard run`, `edit` no terminal) aparece depois de uma rodada.
  - **Ações que precisam do git:** Sincronizar, Proteger, Criar o cofre, Levar para o cofre e testar o endereço em Conectar repositório rodam na fila do git. A página espera até 10 s; passando disso, responde "A operação continua…" e o resultado aparece uma vez na página seguinte (`homepage.ErrLater`, `Server.Later`, `Server.SyncDone`). As ações que gravam a partir do que o git diz sobre uma pasta (Usar como padrão, Ligar, Trocar tag, Adicionar pasta) usam o retrato e, sem resposta ainda, perguntam pela fila em vez de adivinhar. As operações com aprovação (dar e tirar acesso, remover do cofre, editar, exportar, desinstalar) também passam pela fila: o commit vira evento e o que o pedido de aprovação pergunta ao git sobre o projeto roda no worker.
  - **Conflito no registro (decisão 45):** igual. A rodada que acha o `projetos.json` mudado dos dois lados fica com a versão do repositório e deixa o alerta para a próxima página.
  - **Fechar:** a home espera a rodada em andamento (até o limite do `git`) e faz uma última rodada com o que estiver na fila.
  - **Fora da home** nada muda: `run`, `edit` e `init` no terminal fazem o commit e o envio no fim do comando.
  - **Revisão adversarial (20/12/2026):** o commit de uma ação rodada pela fila (Proteger, Levar para o cofre, Conectar) não era enviado quando nada mais pedia envio; agora vai na mesma rodada, e um commit que chega tarde numa rodada sem envio fica para a seguinte. Um commit que chega depois de a fila terminar (home fechando) é feito na hora. As ações que precisam de uma resposta do git agora (Proteger, os detalhes de um pedido de aprovação) não esperam o intervalo: rodam assim que o worker está livre; antes, cada pergunta do pedido esperava até 2 s, e montar o pedido de 3 arquivos levava 10 s. Resíduo conhecido: uma ação que grava a partir do git e ainda não tem a resposta (uma pasta nunca vista pela home) espera a rodada em andamento, inclusive a rede.
  - **Testes:** T142 a T155 (doc 03). Antes, com 3 projetos e repositório: 6 chamadas ao git no Início e no Cofre e 32 em Desinstalar, e Renomear com o envio parado levava 20 s; agora nenhuma chamada nas páginas e nas ações, e Renomear leva poucos milissegundos.

- **Revisão (teste da rc.11, 20/12/2026): o pedido não espera o git.** Abrir o editor pela home com o projeto numa pasta do WSL (`\\wsl.localhost\…`) ainda ficava em "Abrindo…": a rc.11 já juntava as perguntas do pedido numa rodada só, mas o pedido esperava essa rodada (e, nela, cada git na pasta do WSL é lento), e editar sincronizava antes quando a última sincronização tinha mais de 1 min. Diretriz do autor: "navegação no projeto sempre o json, git na fila".
  - **Na home, o pedido usa os detalhes de git que a fila guardou na última rodada; sem eles, vai sem esses detalhes e nunca espera o git.** A fila guarda em memória (nunca no disco), por pasta com `.git`, a raiz, o remote, o último commit e os arquivos não commitados, e o conteúdo dos `.enc` do último commit (um `git ls-tree` e um `git cat-file --batch`, só quando o commit muda), para a comparação "alterado fora do EnvGuard". O cofre é perguntado na rodada (na primeira, antes da rede; depois, quando a rodada fez commit ou sincronizou, ou o último commit mudou); as pastas dos projetos deste computador (registro e ligações) e as que um pedido pediu, na pista local, uma por vez, no máximo a cada 30 s. `request.NewWith`, `NewBatchWith` e `SetProjectWith` recebem as respostas (`request.Git`); `New`, `NewBatch` e `SetProject` continuam perguntando ao git na hora, para o terminal. Vale para editar, exportar, excluir, remover do cofre, dar ou tirar acesso e desinstalar pela home. O que muda na aprovação está no doc 01 §4 (estado do Git na aprovação pedida pela home).
  - **A home não sincroniza antes de editar** (doc 05 §5): a fila já sincroniza ao abrir, no Sincronizar e depois de cada gravação; um conflito aparece no Cofre.
  - **Continuam esperando a fila, de propósito:** testar o endereço em Conectar repositório (precisa da rede antes da aprovação); Sincronizar, Proteger, Criar o cofre e Levar para o cofre (gravam a partir do git, até 10 s, depois "A operação continua…"); as ações que gravam a partir do que o git diz sobre uma pasta nunca vista (Usar como padrão, Ligar, Trocar tag, Adicionar pasta), que perguntam pela pista local em vez de adivinhar; e o que roda depois da aprovação (tirar o acesso, desinstalar).
  - **Testes:** T206 a T208 (doc 03).

## 26. Setup: só os campos da opção escolhida

> Status: **aprovada e implementada em 19/12/2026** (decisão 54: esconder). Issue [#13](https://github.com/americofreitasjr/envguard/issues/13). Telas na página "#13 · Setup: mostrar só os campos da opção escolhida" do Figma.

### 26.1 Problema

No passo 2 do setup ("Seus segredos"), os campos aparecem com qualquer opção marcada. O **Endereço do repositório do cofre** aceita texto com "Primeiro computador" marcado, e o setup o ignora; a única pista é a dica "Só para as duas últimas opções". **Onde está a chave de recuperação** e **Trocar a chave de recuperação depois** aparecem dentro de "Perdi meu computador" mesmo sem essa opção marcada. Quem configura pela primeira vez fica na dúvida se precisa preencher. Visto no teste da v0.5.0-rc.4 no Windows.

### 26.2 Proposta

- **Endereço do repositório:** aparece só com "Já uso o EnvGuard em outro computador" ou "Perdi meu computador", logo abaixo das opções. A dica perde o "Só para as duas últimas opções" e fica "Usa as credenciais do seu git; nenhum token é pedido nem guardado."
- **Chave de recuperação** e **Trocar a chave**: só com "Perdi meu computador" marcado.
- **Sem script:** CSS `:has()`, como o `.opt:has(> input:checked)` que a página já usa. Num navegador sem `:has()`, a página fica como hoje, e a dica antiga volta (o texto "Só para as duas últimas opções" aparece só quando o `:has()` não existe, por `@supports not selector(:has(*))`).
- **Ao marcar uma opção que pede o endereço,** o campo já aparece preenchido com o que foi digitado antes (o servidor devolve o valor em caso de erro, como hoje).
- **Servidor:** igual. Ignora o endereço em "Primeiro computador" e em "Usar o mesmo cofre", e ignora a chave de recuperação fora de "Perdi meu computador".

### 26.3 Testes

- **T115:** o HTML do passo 2 marca o endereço e a chave de recuperação com as classes que o CSS esconde, e o CSS tem as regras `:has()` (teste do pacote `setup`); no navegador, com "Primeiro computador" os campos não aparecem, com "Já uso" aparece só o endereço e com "Perdi" aparecem os três; o endereço digitado com "Primeiro computador" continua ignorado.

### 26.4 Decisões (para aprovar)

- **54. Esconder ou desabilitar.** Recomendado: **esconder** (o campo some); alternativa: deixar à vista, apagado e desabilitado.

### 26.5 Notas de implementação

- **HTML:** no passo 2 (`internal/setup/setup.html`, estado `vault`), o rótulo do endereço ganhou a classe `so-repo`, e o campo da chave de recuperação e a caixa "Trocar a chave" ganharam `so-perdi`. Nenhum campo mudou de lugar nem de nome.
- **CSS:** dentro de `@supports selector(:has(*))`, `.so-repo` e `.so-perdi` ficam escondidos (`display:none !important`, para vencer o `style` em linha da caixa) e voltam com `form:has(input[name=cofre][value=existente]:checked)` ou `…[value=perdi]:checked` (endereço) e `…[value=perdi]:checked` (chave e troca). Sem `:has()`, nada se esconde.
- **Dica:** "Só para as duas últimas opções. " ficou num `<span class="so-sem-has">`, escondido por padrão e mostrado só com `@supports not selector(:has(*))`; o resto da dica é sempre "Usa as credenciais do seu git; nenhum token é pedido nem guardado."
- **Servidor:** igual. O campo escondido continua sendo enviado; o servidor já ignorava o endereço em "Primeiro computador" e "Usar o mesmo cofre" e a chave fora de "Perdi".
- **T115:** `TestVaultStepShowsOnlyChosenFields` (pacote `setup`) confere as classes, as regras `:has()`, a dica e que o endereço e a chave enviados com "Primeiro computador" são ignorados (o cofre novo é criado sem endereço). A conferência no navegador (com "Primeiro computador" nada aparece, com "Já uso" só o endereço, com "Perdi" os três) foi feita no Chrome sem interface; falta no Edge/WebView do Windows.

- **Revisão de QA (19/12/2026):**
  - **Passo 1:** o app autenticador vem primeiro, marcado e com o selo "Recomendado"; o Login Google vem em segundo, sem selo. Sem o cliente oficial no binário, ou com o Google sem resposta, a opção Google aparece desabilitada com o motivo. Nenhuma opção desabilitada leva selo.
  - **Passo 2:** os erros aparecem sem detalhe técnico: "Não achei a chave de recuperação em <caminho>.", "Este arquivo não é uma chave de recuperação do EnvGuard.", "Não foi possível acessar o repositório do cofre. Confira o endereço e se o git deste computador tem acesso a ele.", "Esse repositório ainda não tem um cofre. Se este é o seu primeiro computador, escolha Primeiro computador.". As mensagens da chave de recuperação no terminal seguem a mesma regra.
  - **Passo 3:** deixar o nome vazio mantém o nome sugerido (o da instalação, §20.4).
  - **Um setup por instalação:** enquanto a página de configuração está aberta, ela também escuta na porta fixa da home, com o protocolo do §20.5. Um segundo `envguard` (ou `envguard setup`) da mesma instalação reabre essa página e sai com código 0. Se o computador for configurado em outra janela, esta mostra "Este computador já está configurado", não salva nada e termina; o terminal diz "Este computador foi configurado em outra janela; nada foi salvo nesta." (código 1).
  - **Fim:** a página diz que a home abre em seguida (em "Perdi meu computador", primeiro a aprovação que devolve o cofre, depois a home, no Cofre) e a home abre no mesmo processo. A página não manda voltar ao terminal. Os instaladores indicam `envguard` como próximo passo, não `envguard setup`.

## 27. Experiência v0.6: visual único, aprovação na mesma janela e sem terminal

> Status: **aprovada e implementada em 19/12/2026** (decisões 55 a 59 com as recomendações; 58: `envguardw.exe`). Issue [#14](https://github.com/americofreitasjr/envguard/issues/14). Telas na página "#14 · Experiência de uso v0.6" do Figma. Os bugs da revisão da rc.4 (largura, erro da edição na home, Procurar em modal) já foram corrigidos na v0.5.0-rc.5; esta seção trata do resto da issue. Usa o pacote de scripts do §25.

### 27.1 Problema

- **Cada página tem o seu CSS:** home, setup, aprovação, cadastro de passkey, editor, exportação e auditoria repetem cores, botões, campos e tabelas, cada uma do seu jeito (sete blocos `<style>`, de 11 a 154 linhas). Uma correção de layout numa não chega às outras, e as telas parecem de programas diferentes.
- **Janelas que se perdem:** Editar, Exportar e as ações do Cofre começam na home, mas a aprovação abre noutra janela. Depois de aprovar, a pessoa fica com duas ou três janelas do EnvGuard e não sabe qual é a home.
- **Nomes que não respondem:** em Projetos, "▸ nomes" lista as variáveis, mas clicar num nome não faz nada. A expectativa, vista no teste, é editar aquela variável.
- **Terminal aberto junto, no Windows:** o atalho roda `cmd.exe /c envguard home`, e a janela do terminal fica aberta enquanto a home está aberta; fechá-la por engano fecha a home.
- **No WSL, o comando prende o terminal:** `envguard` abre a home e o terminal fica ocupado até ela fechar.

### 27.2 Visual único

- O pacote do §25 vira **`internal/webui`**, com dois tipos de arquivo embutidos: `css/` (estilos) e `js/` (comportamentos). `webui.Style()` junta os estilos numa ordem fixa; `webui.Script()` e o hash continuam como no §25.
- **`css/00-base.css`:** variáveis (cores, raio, sombra, fonte, espaçamento), tipografia, `.btn` e as variantes, `.tag`, campos, `.opt`, tabelas, modais, avisos (`.err-msg`, `.warnbox`), cartão e as regras por largura (menu recolhido abaixo de 900 px, tabelas com rolagem, modal com `max-width: calc(100vw - 32px)`).
- **`css/10-gravando.css`:** o indicador do §25.
- Cada página mantém só o que é dela (por exemplo, a grade da home ou o leiaute do editor), depois do bloco comum.
- Todas as páginas locais usam o pacote: home, setup, aprovação, cadastro de passkey, editor, exportação e auditoria. O `approve.js` da aprovação vira um comportamento do pacote (`aprovar`), sem mudar o que faz.

### 27.3 Aprovação na mesma janela (para o que começa na home)

- Ao clicar em Editar, Exportar ou numa ação do Cofre que pede aprovação, a home **leva a própria janela** à página de aprovação, em vez de abrir outra.
- Como: a ação roda no processo da home, como hoje; a home pega o endereço da aprovação no momento em que ela seria aberta (em vez de abrir a janela) e responde com um redirecionamento para ele.
- **A aprovação continua sendo servida pelo processo que pediu,** com o mesmo `nonce`, a mesma página e o mesmo clique por operação (G1, G2). Só muda a janela.
- **Volta:** quem sabe o endereço de volta é o processo, nunca um parâmetro da página (sem redirecionamento aberto). Depois de Autorizar ou Negar, a página vai para o editor (Editar) ou volta para a home com o resultado ("Exportado", "Negado"). O editor, ao salvar ou cancelar, também volta para a home.
- **Pedidos do terminal** (`envguard run`, `edit` no terminal) não mudam: abrem a própria janela, que se fecha sozinha (§19).

### 27.4 Nomes das variáveis que abrem a edição

- Em "▸ nomes", cada nome vira um botão: **Editar** aquele arquivo, com o editor já na variável clicada (rolada até ela e com o valor em foco depois da aprovação).
- O nome vai no pedido como `chave`; é só um nome, nunca um valor (já aparece na página e na auditoria).
- Sem script, funciona igual (é um botão de formulário).

### 27.5 Modais melhores com script

Comportamento `modal` do pacote, só quando há script: **Esc** e clique fora fecham; o primeiro campo ganha foco ao abrir; o foco volta ao botão que abriu ao fechar; `Tab` não sai do modal. Sem script, os modais continuam com `:target` e o ✕.

### 27.6 Sem terminal no Windows

- O release passa a ter também **`envguardw.exe`**: o mesmo código, compilado como aplicativo de janela (`-H windowsgui`, como o `pythonw.exe`). Ele não abre console.
- O atalho do menu Iniciar e o link dos avisos (`envguard:`, §19) chamam o `envguardw.exe`. O `envguard.exe` continua sendo o comando do terminal.
- Sem console, os erros aparecem numa caixa de mensagem do Windows (`MessageBoxW`, pelo `golang.org/x/sys/windows`), e o resto vai para um arquivo de registro ao lado da auditoria (`home.log`, sem valores, como todo o resto).
- O `envguardw.exe` só abre a home, o setup e os avisos; qualquer outro comando responde com a caixa de mensagem "Use o envguard no terminal para este comando".
- **Atualização e desinstalação** cuidam dos dois arquivos. O instalador baixa os dois e confere os dois no `SHA256SUMS`; a atualização assinada (R26) cobre os dois.

### 27.7 A home fecha com a janela

- Quando a home abre na janela de aplicativo (§18), ela acompanha o processo dessa janela (perfil próprio) e **fecha quando a janela fecha**, depois de terminar o envio do cofre em andamento (§25).
- Se a janela de aplicativo não abriu e a home foi para o navegador padrão, nada muda: ela fica aberta pelo tempo de hoje (30 minutos, com o aviso na barra lateral).
- **No WSL, no Linux e no macOS,** com a janela de aplicativo aberta, o `envguard` devolve o terminal: a home continua num processo separado (o mesmo programa, `home --janela`), que fecha com a janela. A mensagem no terminal diz onde a home está e como fechar ("Feche a janela do EnvGuard para encerrar").

### 27.8 Riscos

- **R18 (a home como canal):** a aprovação na mesma janela não dá à home poder de aprovar. A página continua sendo do processo que pediu, numa outra porta (outra origem), e o CSP impede que uma emoldure a outra. O endereço de volta é fixo no processo.
- **Novo executável:** `envguardw.exe` entra no `SHA256SUMS` e na assinatura da atualização, como o `envguard.exe`. Um atalho trocado por outro programa já era possível antes; nada muda nisso.
- **Processo da home sem terminal:** quem quiser fechar sem a janela usa o Gerenciador de Tarefas (Windows) ou `envguard home --fechar` (fecha a home aberta, pelo mesmo controle de instância do §20).

### 27.9 Testes

- **T116:** todas as páginas locais usam o CSS do pacote; nenhuma redefine as variáveis comuns; em 420, 900 e 1280 px nada sai da tela (bateria no navegador).
- **T117:** Editar e Exportar pela home levam a mesma janela à aprovação e de volta à home; Negar volta à home com "Negado"; o endereço de volta não vem da página.
- **T118:** clicar num nome em "▸ nomes" abre o editor naquela variável depois da aprovação; sem script, funciona como botão.
- **T119:** com script, Esc fecha o modal, o foco vai ao primeiro campo e volta ao botão; sem script, os modais funcionam com `:target`.
- **T120:** o release tem `envguardw.exe`, compilado como aplicativo de janela; o atalho e o link dos avisos apontam para ele; outros comandos nele mostram a caixa de mensagem.
- **T121:** a home aberta na janela de aplicativo fecha quando a janela fecha; no WSL, o `envguard` devolve o terminal; no navegador padrão, fica o tempo de hoje.

### 27.10 Decisões (para aprovar)

- **55. Visual único.** Recomendado: **sim, pacote `internal/webui` com CSS e scripts**, todas as páginas locais.
- **56. Aprovação na mesma janela.** Recomendado: **sim, para o que começa na home**; pedidos do terminal continuam na janela própria.
- **57. Nomes que abrem a edição.** Recomendado: **sim**, com o editor na variável clicada.
- **58. Sem terminal no Windows.** Recomendado: **`envguardw.exe`** (segundo executável, mesmo código, sem console). Alternativa: o mesmo `envguard.exe` abrindo minimizado e soltando o console (pisca na barra de tarefas). Muda a decisão "um único binário" do doc 02: continua um código só.
- **59. A home fecha com a janela e devolve o terminal.** Recomendado: **sim**, só quando a janela de aplicativo abriu; com o navegador padrão, como hoje.

### 27.11 Notas de implementação (telas)

Esta parte cobre o §27.2 (visual único), o §27.4 (nomes que abrem a edição) e o §27.5 (modais). A aprovação na mesma janela (§27.3), o `envguardw.exe` (§27.6) e a home que fecha com a janela (§27.7) ficaram com outra parte.

- **Pacote `internal/webui`** (antes `internal/webjs`): embute `js/*.js` e `css/*.css`. `webui.Style()` junta os CSS por nome (`00-base.css`, `10-gravando.css`); `webui.Script()`, `webui.Source()` e `webui.CSP()` continuam como no §25; `webui.Funcs()` dá `egScript` e `egStyle` aos modelos. A constante `CSS` do §25 virou `css/10-gravando.css`.
- **`css/00-base.css`:** variáveis (cores da home, raios, sombras, fonte), tipografia, `.btn` e variantes (`primary`, `danger`, `ghost`, `:disabled`), `.linkbtn`, `.tag`, campos (`input` de texto, senha, busca, número e `select`, com o foco da home), `.field`, `.hint`, `.opt` (o rádio marcado destaca a opção, sem pular de tamanho), tabelas, `.card`, `.solo` (página de um cartão só: setup, aprovação, passkey), `.logo`, avisos (`.alert`, `.ok-msg`, `.err-msg`, `.warnbox`), modais (`.modal` por `:target` ou `.open`, `.box` com `max-width: calc(100vw - 32px)`, e `dialog`), a moldura com menu lateral (`.app > aside`, `.app > main`) e as regras por largura: abaixo de 900 px o menu vira uma faixa no alto, as tabelas rolam na horizontal e os cartões e modais encolhem as margens. Antes, o menu da home recolhia abaixo de 760 px.
- **Páginas:** as sete (home, setup, aprovação, cadastro de passkey, editor, exportação e auditoria) começam o `<style>` com `{{egStyle}}` e mantêm só as regras delas, sem `:root` e sem definir variável. Os nomes das variáveis de cada página foram trocados pelos comuns (o setup usava `--ink`, `--teal`, `--err`; o editor, `--danger`, `--amber`, `--green`) e os valores vieram da home: alguns tons mudaram um pouco (o cinza do texto secundário do setup, o laranja dos avisos da aprovação, o fundo da aprovação e da passkey, agora o mesmo da home) e os botões passaram a ter 38 px de altura em todas as páginas. Avisos repetidos viraram as classes comuns: `.warn` e `.err` da aprovação e da passkey, `.band` e `.err` da exportação, `.err` e `.info` do editor. Ficaram com nome próprio o que tem teste ou sentido só ali: `.note` do setup, `.danger` e `.note` da aprovação, e o alerta de texto puro da exportação (`.plainalert`, antes `.alert`, que agora é o aviso comum). Na auditoria, Filtrar e Limpar usam `.btn primary` e `.btn`, e os botões do filtro ficam alinhados com os campos.
- **Aprovação:** o `approve.js` virou o comportamento `aprovar` (`js/30-aprovar.js`), ligado com `data-eg="aprovar"` no cartão da aprovação e do cadastro de passkey, com o mesmo comportamento (envio por `fetch`, código errado na mesma página, passkey, janela que se fecha). O `innerHTML = ""` virou a remoção dos filhos, e a função global `envguardDecide` ficou interna ao comportamento. O CSP das duas páginas passou a ter o hash do pacote (`approveScriptHash = webui.Source()`), com `connect-src 'self'` como antes. O `TestScriptRules` aceita `fetch` só nos arquivos de `webui.FetchFiles` (só o `aprovar`) e passou a proibir também `XMLHttpRequest`, `WebSocket`, `EventSource` e `sendBeacon`; o CSP comum (home, setup) não tem `connect-src`, então um `fetch` ali é bloqueado.
- **Modais (§27.5):** comportamento `modal` (`js/20-modal.js`), ligado no `<body>` da home junto com o Gravando… (`data-eg="gravando modal"`; o núcleo já aceitava uma lista separada por espaço). Com um modal aberto: Esc e clique fora fecham; aberto por `:target`, o hash sai com `location.hash = ""` e `history.replaceState`, sem recarregar e devolvendo a rolagem; aberto pelo servidor (`.open`), fecha como o ✕ (que leva à página sem o modal). O foco vai ao campo com `autofocus` ou ao primeiro campo (sem campo, à caixa do modal), volta ao link que abriu ao fechar, e Tab e Shift+Tab giram dentro do modal. Com script, o ✕ e os links `#` dentro do modal fecham sem rolar a página para o topo. Só a home tem modais `.modal`; o editor continua com o `<dialog>` dele.
- **Nomes (§27.4):** cada nome em "▸ nomes" é um `<button type="submit" form="ed-G-R" name="chave">`, ligado a um formulário escondido por linha (fora do formulário da lista, porque formulários não se aninham) com o CSRF e `editar=<arquivo>`: o POST é a mesma ação de Editar, mais `chave`. Os botões só aparecem quando o Editar aparece; senão, os nomes continuam como texto. O servidor passa a chave adiante só se `envfile.ValidKey` aceitar (a mesma regra do `.env`); senão, o editor abre no topo. O texto do botão durante o envio é "Abrindo…". Revisão de 19/12/2026: o Gravando… procurava os botões ocupados só dentro do formulário, e esses nomes ficam fora dele; ao soltar o formulário (limite ou volta pelo cache do navegador), ele passou a procurar na página os botões cujo `form` é aquele formulário.
- **Chave até o editor:** o `homepage.Server.Edit` continua recebendo uma string só, porque o `runHome` (que liga a home à CLI) ficou com a outra parte do §27. Por isso a home junta arquivo e chave com uma quebra de linha (`homepage.EditTarget`) e o `editFromHome` separa (`homepage.SplitEditTarget`); nem o caminho validado nem um nome válido têm quebra de linha (um caminho com quebra de linha é recusado no Editar). Quando o `runHome` mudar para o §27.3, o melhor é trocar isso por um parâmetro próprio. Daí em diante a chave segue como parâmetro do processo: `editWith(…, key)` → `editor.Session.Key`. O editor marca a linha (`.row.target`) e põe `autofocus` no valor dela, que o navegador rola até a vista e foca; depois de um erro ou de salvar, o foco não volta para lá.
- **Testes:** T116 em `TestPagesUseCommonStyle` (pacote `webui`, lê os sete HTML e o fragmento da auditoria: o `<style>` começa com `{{egStyle}}`, ninguém define `:root` nem variável, e toda variável usada existe no bloco comum); T119 em `TestModalBehavior` (regras do `20-modal.js`) e `TestModalsWorkWithoutScript` (home: comportamento ligado, `:target` e ✕ em todo modal); T118 em `TestNamesOpenTheEditor` (home), `TestEditorOpensAtKey` (editor) e `TestEditFromHomeOpensAtKey` (da home ao editor no processo). Dois testes que liam a página da aprovação com um único `Read` ou procuravam uma palavra na página inteira passaram a ler tudo e a olhar só o HTML (o script do pacote tem comentários).
- **Conferência no navegador:** as páginas foram renderizadas com dados fictícios e abertas no Chrome sem interface em 420, 900 e 1280 px: nenhuma passa da largura da janela (home em Início, Projetos, Cofre, Configuração, Auditoria e com modal aberto; setup, aprovação, passkey, editor e exportação). O comportamento dos modais foi exercitado lá (Esc, clique fora, ✕, Tab, foco de volta). Falta repetir no Edge/WebView do Windows, com a home de verdade; o manual e o Figma não foram refeitos.

- **Revisão de QA (19/12/2026), editor:**
  - **Resumo:** as alterações são a diferença entre os nomes e valores antes e depois de salvar. Uma variável que só muda de nome, para um nome novo no arquivo, conta como uma "renomeada" no rodapé e na página de resultado ("1 alteração · 1 renomeada"; "Renomeada A → B"); o terminal e a auditoria continuam listando como adicionada mais removida. Um nome que sai e volta (renomear X e adicionar outro X) com outro valor conta como alterada; trocar dois nomes entre si conta como duas alteradas e preserva as duas variáveis. Cada variável mantém a sua linha no arquivo, e renomear sem mudar o valor mantém o valor cifrado.
  - **Cabeçalho:** quando a CLI informa o projeto (`editor.Session.Project`), o título e o subtítulo mostram "projeto · arquivo · N variáveis", e o contador acompanha a edição.
  - **Enter e descartar:** Enter num campo não envia o formulário (o primeiro botão é um botão oculto e desativado). Cancelar e "Baixar…" com alterações não salvas pedem confirmação ("Descartar as alterações?" / "Baixar sem salvar?"); sem alterações, seguem direto. Sair, recarregar ou fechar com alterações faz o navegador perguntar (`beforeunload`). Os modais do editor fecham com Esc e com clique fora. A linha nova vazia não mostra selo.
  - **Tempo:** a página avisa dois minutos antes de fechar ("A edição fecha às HH:MM. Salve antes disso, ou as alterações se perdem."). Ao fechar, diz "A edição fechou por tempo e nada foi salvo." com **Voltar à home** (na janela da home) e desativa o Salvar. Um envio que chegue depois do prazo não grava e recebe a mesma explicação.
- **Revisão de QA (19/12/2026), exportação:**
  - A página abre com o foco na senha, e Enter baixa (o primeiro botão é um Baixar oculto); Enter nunca cancela.
  - **Comportamento `baixar`** (`js/40-baixar.js`, o mesmo CSP das outras páginas com script, sem `fetch`, sem ler valores): ao baixar, Baixar e Cancelar ficam desativados e a página diz "Baixado. O arquivo está em Downloads. Volte à home para ver o resultado."; **Voltar à home** continua ativo. Sem script, nada muda na página; recarregar ou clicar de novo mostra "<arquivo> foi baixado às HH:MM. Ele está em Downloads e não pode ser baixado de novo.", com **Voltar à home** na janela da home.
  - As páginas do fim ("Exportação cancelada…", "… foi baixado às HH:MM", "Voltando à home…") usam o cartão do visual único. Pelo editor, a aprovação e o arquivo baixado levam o nome do projeto (`loja-api.env.age`).
  - O **Último uso** do índice só mostra "exportado" depois do download (evento `exported`); um pedido negado, cancelado ou expirado não conta. O modal Exportar diz "num único zip".
  - Nenhuma garantia (G1–G4) nem risco (R1–R18) muda.
- **Revisão de QA (19/12/2026), modais:** nos modais abertos pelo servidor, com a página recarregada (`?param#id`), o foco vai para o primeiro campo depois do carregamento; sem campo visível, para a caixa do modal.

### 27.12 Notas de implementação (distribuição e processo)

Itens §27.6 e §27.7 (o resto do §27 tem notas próprias).

- **`envguardw.exe` no release:** o `release.yml` compila, para Windows amd64 e arm64, também `envguardw-windows-<arq>.exe`, com `-ldflags "-H windowsgui -X main.windowMode=1"` sobre os mesmos `-X` do `envguard.exe`. Os dois entram no `SHA256SUMS` (e, por ele, na assinatura da atualização, R26) e no atestado de origem. Instalado, chama-se `envguardw.exe`; na instalação de teste (§23), `envguardw-rc.exe`, que o `internal/instance` também reconhece como de teste.
- **Modo janela (`internal/winmode`):** roda só `envguard` sem argumentos, `home` (com as opções, inclusive `--fechar`), `setup` sem opções e `__abrir` (o link dos avisos, §19.3). O resto responde "Use o envguard no terminal para este comando." (`envguard-rc` na instalação de teste). Tudo o que iria para o terminal vai para `home.log`, na pasta da auditoria, com data e hora, permissão `0600`; acima de 1 MB, começa de novo e guarda o anterior como `home.log.old`. A caixa de mensagem (`MessageBoxW`) aparece só quando o comando termina com erro: mostra as últimas linhas `erro:` (até cinco) ou, sem elas, aponta o `home.log`. Erros que a página já mostra durante a home não abrem caixa. Os programas de console que o EnvGuard chama (git, PowerShell, `cmd.exe`) recebem `CREATE_NO_WINDOW` só em modo janela, para não piscar um terminal a cada envio do cofre.
- **Instalador:** o `install.ps1` baixa os dois arquivos e confere os dois no `SHA256SUMS`; o atalho (menu Iniciar e, se pedido, área de trabalho) chama `envguardw.exe home` direto e o link `envguard:` chama `envguardw.exe __abrir`. Uma versão fixada anterior ao §27.6 (sem `envguardw` no `SHA256SUMS`) instala como antes, com o atalho pelo `cmd.exe`, e apaga um `envguardw.exe` de outra versão que estivesse na pasta.
- **Registro:** `notify.WindowsRegistration` monta o atalho e o link de uma instalação do Windows e aponta para `envguardw.exe` quando ele existe ao lado do `envguard.exe`. A atualização pela home usa isso para refazer o atalho do menu Iniciar e o link de instalações feitas antes do §27.6 (só quando o atalho e o ícone do `install.ps1` existem); o atalho da área de trabalho dessas instalações continua pelo `cmd.exe` até reinstalar.
- **Atualização e desinstalação:** a atualização baixa e confere os dois arquivos contra o mesmo `SHA256SUMS` assinado e troca os dois juntos; se a troca do segundo falhar, o primeiro volta (`update.InstallAll`). Numa instalação sem `envguardw.exe`, a atualização o acrescenta. Os dois anteriores ficam como `envguard.old.exe` e `envguardw.old.exe`. A desinstalação lista e remove os dois e os `.old`, qualquer que seja o que roda a home.
- **WSL sem terminal (revisão de 19/12/2026, pedido do autor: o terminal não deve aparecer ao usar o app):** não há `envguardw` no Linux, mas o WSL da Microsoft Store traz o `wslg.exe` (`C:\Program Files\WSL\wslg.exe`), o `wsl.exe` compilado como programa de janela. Com ele, o atalho que o "Ligar avisos do Windows" grava chama `wslg.exe -d <distro> -e <envguard> home --janela` (a home em primeiro plano nessa sessão escondida, escrevendo no `home.log` e fechando com a janela; a sessão do WSL fica viva enquanto a home roda) e o link `envguard:` chama `wslg.exe … __abrir "%1"`. Sem o `wslg.exe` (WSL antigo, embutido no Windows), continua o `cmd.exe` → `wsl.exe`, com um terminal. A atualização pela home do WSL refaz o atalho e o link quando foi este WSL que os gravou, como a do Windows faz com o `envguardw.exe`. Falta conferir num Windows real o `wslg.exe` com `-e`.
- **Home aberta pelo setup do WSL (§20.3, revisão de 19/12/2026):** o `__dar-acesso` do Windows abria a home num console próprio (`CREATE_NEW_CONSOLE`). Agora, com o `envguardw.exe` ao lado, abre por ele, sem console (`__home-em` passou a ser permitido no modo janela); sem ele, continua o console próprio.
- **Atalho antigo corrigido ao abrir a home (revisão de 19/12/2026):** quem atualiza é o programa antigo, que pode não saber refazer o atalho (rc.6 → rc.7 no Windows; qualquer versão anterior a esta no WSL; `install.sh` e `brew upgrade` nunca mexem nele). Por isso a home, ao abrir, lê o atalho do menu Iniciar (e o da área de trabalho, no Windows) e, se ele ainda passa pelo `cmd.exe` e esta instalação pode abrir sem terminal (`envguardw.exe` ao lado, ou `wslg.exe` num registro feito por este WSL), refaz o atalho e o link pelo PowerShell, escondido. A leitura é do arquivo `.lnk`, sem rodar nada; o PowerShell só roda quando há o que refazer. O registro também passa a atualizar o atalho da área de trabalho, quando existe. Falta conferir num Windows real.
- **Pontos a conferir no Windows (revisão de 19/12/2026):** a home do WSL aberta pelo `wslg.exe` não tem console e chama `cmd.exe` e `powershell.exe` pela interop (pastas do Windows, avisos); se a interop der um console a esses programas, uma janela pisca. Com o navegador padrão em vez da janela própria, a home do WSL aberta pelo atalho roda escondida e encerra no tempo de hoje (30 minutos) ou com `envguard home --fechar`.
- **Desinstalar no Windows (correção de 19/12/2026):** o apagamento adiado do executável em uso esperava com `timeout /t 5`, que sai na hora quando a entrada não é um console; o `del` falhava com o programa ainda aberto. Agora espera com `ping -n 11 127.0.0.1` (cerca de 10 s).
- **A home fecha com a janela:** com a janela de aplicativo escolhida e um navegador compatível encontrado, a home consulta o perfil da janela (`appwindow.InUse`) a cada 3 s e encerra depois de duas consultas seguidas sem janela (um navegador que reinicia não fecha a home), esperando o envio do cofre em andamento (§25.2). O perfil é o mesmo de todas as janelas do EnvGuard: uma janela de aprovação aberta mantém a home viva. Se a página caiu no navegador padrão (`appwindow.FellBack`) ou a janela não apareceu no primeiro minuto, vale o tempo de hoje (30 minutos). Com a janela, o limite da página passa a 12 h, só como teto. Revisão de 19/12/2026: antes de fechar (janela fechada, `--fechar`, limite de tempo, atualização), a home espera também a operação em andamento (dar acesso, tirar acesso, remover do cofre, que recifram e gravam depois da aprovação), até 3 minutos (`homepage.Server.ActionWait`), e só então o envio do cofre; a página continua servida nesse meio-tempo e o terminal (ou o `home.log`) diz que ela está esperando. Antes, o `os.Exit` interrompia a operação no meio, com parte dos arquivos recifrada e sem commit. Uma aprovação ainda não decidida também é esperada, até o próprio prazo dela (2 minutos) ou o limite. Ctrl+C continua encerrando na hora.
- **Terminal devolvido:** no WSL, no Linux e no macOS, `envguard` e `envguard home` (sem `init`, que continua no terminal) relançam o próprio programa como `home --janela`, numa sessão própria (`appwindow.Detach`), e voltam ao terminal com o nome da instalação, o caminho do `home.log` (onde a home separada escreve), "Feche a janela do EnvGuard para encerrar." e o comando para fechar. Se a home já está aberta, só a reabre, como no §20.5. No Windows, o `envguard.exe home` num terminal continua preso a ele, mas fecha com a janela.
- **`envguard home --fechar`:** o pacote `homepage` ficou fora desta parte, então o pedido não passa pela porta fixa do §20.5: a home escuta também numa porta de controle ao lado da fixa (porta da home + 100: 47713 a 47716), com as mesmas regras (só `127.0.0.1`, cabeçalho próprio que uma página não envia, e a instalação no pedido e na resposta), em `internal/instance`. Pode migrar para a porta fixa quando o `homepage` mudar.
- **Chave da porta de controle (revisão de 19/12/2026):** o `127.0.0.1` é comum a todas as contas do computador, então só o cabeçalho e a instalação deixavam outra conta (troca rápida de usuário, RDP) fechar a home, e um programa que ocupasse a porta antes podia fazer o `--fechar` dizer que a home ia fechar. Agora a home, ao abrir a porta de controle, grava uma chave aleatória de 32 bytes em `home-controle-<porta>`, na pasta da auditoria, com permissão `0600` (no Windows, a pasta da conta em `%LOCALAPPDATA%`), e apaga o arquivo ao fechar (só se ainda for a chave dela). O `--fechar` lê a chave e manda um desafio aleatório com a assinatura HMAC-SHA256 (`crypto/hmac`) do pedido; a home confere em tempo constante e responde com a assinatura da resposta, que o `--fechar` confere antes de dizer que a home vai fechar. A chave nunca vai no pedido, então quem ocupar a porta não a aprende nem imita a resposta. É um estado novo em disco, só enquanto a home está aberta, sem valor de segredo do `.env`. A porta de controle só abre na home que serve a página (`homepage.Server.Started`), não num segundo `envguard` que só a reabriu; se ela não abre (porta ocupada, arquivo que não grava), a home registra o aviso no terminal ou no `home.log`.
- **Para as telas (outra parte):** o rodapé da home ("encerra às …", "Fechar o terminal encerra a home") vem do `homepage.html` e não mudou aqui; com a janela, a hora mostrada é a do teto de 12 h. Revisão de 19/12/2026: a home começa sempre com o tempo de hoje (30 minutos, também na mensagem "A página fica disponível por …") e só passa ao teto de 12 h quando a janela aparece (`windowWatch.expire` → `homepage.Server.SetExpires`, que também move o prazo interno da página). Se a página cai no navegador padrão depois de a janela ter aparecido, a hora volta ao tempo de hoje contado da abertura, que é quando a home encerra; se a janela não aparece, a hora fica a de hoje. Antes, nesses casos a página mostrava as 12 h e encerrava aos 30 minutos sem aviso.
- **Testes (T120, T121):** `cmd/envguard` (argumentos do build no `release.yml` e subsistema de janela do executável compilado para Windows), `internal/winmode` (comandos permitidos, `home.log`, caixa de mensagem), `internal/instance` (nomes dos dois executáveis, porta de controle), `internal/notify` (registro e `install.ps1`), `internal/update` (os dois arquivos, recusa de um adulterado, volta em caso de falha), `internal/cli` (comandos em modo janela, alvos da atualização, desinstalação dos dois, acompanhamento da janela com relógio simulado, terminal devolvido e `--fechar`). Ficam para o teste manual no Windows: o atalho sem terminal, a caixa de mensagem, a atualização dos dois arquivos e a home fechando com a janela (inclusive se o Edge, em segundo plano, segura o perfil).

- **Revisão de QA (19/12/2026):**
  - **Mensagens ao abrir:** a home escreve o endereço e quanto tempo fica aberta, em palavras ("30 minutos", "12 horas"). A home separada (`home --janela`) já começa dizendo que está na janela (rodapé "Fechar esta janela encerra a home", prazo de 12 h) e só volta ao tempo de hoje se a janela não aparece no primeiro minuto ou se a página caiu no navegador padrão antes de a janela aparecer. Depois que a janela aparece, só o fechamento dela encerra a home: abrir outra página no navegador padrão (por exemplo, depois de "Usar o navegador padrão") não tira a home da janela. Ctrl+C só é citado quando a saída é um terminal. Com a home já aberta, o terminal diz "a home já estava aberta; abri de novo na janela do EnvGuard" (ou "no navegador").
  - **Encerramento:** a tela final diz o prazo real ("por até 30 minutos" ou "por até 12 horas" na janela própria).

### 27.13 Notas de implementação (mesma janela)

Item §27.3 (o resto do §27 tem notas próprias no §27.11 e no §27.12).

- **Janela emprestada (`homepage.Window`, em `internal/homepage/window.go`):** Editar (inclusive pelo nome da variável), Exportar e as ações do Cofre que pedem aprovação (conectar o repositório, dar acesso, tirar acesso, remover do cofre) recebem a janela da home. As funções do `homepage.Server` mudaram de assinatura: `Edit(w, arquivo, chave)`, `Export(w, arquivos)`, `VaultConnect`, `VaultGrant`, `VaultRevoke` e `VaultRemove` recebem a `*Window` e devolvem o resultado para a home (texto, erro). A chave do §27.4 virou parâmetro próprio, como o §27.11 sugeria; `EditTarget` e `SplitEditTarget` saíram.
- **Do lado da CLI (`internal/cli/homelend.go`):** a ação roda numa cópia do `App` com `lend` (a janela emprestada). O `openPage`, por onde passa toda página que o EnvGuard abre, entrega o endereço à `Window.Open` em vez de abrir a janela; se a home já não espera, abre como antes. Os quatro métodos (`TOTP`, `OIDC`, `Confirm`, `Passkey`, e o login alternativo da passkey) ganharam `Back func(endereçoDaAprovação) string`, ligado a `App.backFor`.
- **"Redirecionamento" é uma página, não um 303:** o `form-action 'self'` do CSP da home bloqueia, nos navegadores Chromium, o redirecionamento de um POST para outra porta. A resposta ao clique é uma página curta ("Abrindo a aprovação…") com `<meta http-equiv="refresh" content="0;url=…">` e o link "Abrir a aprovação"; o refresh não é envio de formulário e não depende de script. Conferido no Chrome sem interface com o mesmo CSP: o 303 não chega à outra porta; a página com refresh chega.
- **Espera:** o clique espera a página de aprovação até 30 s (antes dela vêm a atualização do cofre e a descoberta do provedor do login). Passado isso, a resposta é a de antes ("…abriu numa nova janela"), a janela deixa de estar emprestada e a página, quando vier, abre numa janela própria. Um erro antes da aprovação (arquivo não encontrado, por exemplo) responde o próprio clique, como antes. Revisão de 19/12/2026: se o navegador abandona o clique (outro item do menu, recarregar), a home percebe pelo contexto da requisição, encerra o empréstimo e a aprovação abre numa janela própria (a que já tinha sido entregue sem chegar à janela vai para `Server.OpenBrowser` e perde a volta); vale também para a `/volta` abandonada. Antes, a página ia para uma conexão morta e a ação ficava presa até expirar. O "Gravando…" passou a soltar o formulário em 35 s, depois dos 30 s dessa espera (`TestGravandoOutlastsApprovalWait`).
- **Volta:** o endereço é o `/volta` da home, montado pela home a partir do próprio endereço (`http://127.0.0.1:<porta>/h/<token>/volta`); a `Window` só o devolve para uma página que foi para a janela dela, e o `release` só aceita um endereço local (`release.LocalPage`: http, 127.0.0.1 ou localhost, com porta e caminho). Nada vem da página nem do pedido; um campo `volta` enviado é ignorado (testado).
- **Depois da decisão:** a resposta JSON de Negar, Autorizar (sem continuação), "Entrar com o Google" e erro traz `volta`; o comportamento `aprovar` faz `location.replace(volta)` em vez de fechar a janela (navegar por script não é limitado pelo CSP). Sem script, a página de resultado ganha `<meta http-equiv="refresh" content="1;url=…">`, o link "Voltar à home" e perde o "Pode fechar esta janela" (`writeResultPageBack`); vale também para o retorno do login Google. Autorizar na edição continua indo ao editor (mesma origem).
- **`/volta`** (GET, com a mesma checagem de Host): espera até 10 s o fim da ação e redireciona (303 de GET, mesma origem) para a página dela, Projetos ou Cofre, que mostra o resultado uma vez: "Negado." (Negar), "Negado: <motivo>." (outras recusas), a última linha da edição ("Salvo …", "Edição cancelada; nada foi alterado.", "Nenhuma alteração."), "Exportado …" ou "Exportação cancelada; nada foi baixado.", e frases fixas para o Cofre ("Repositório conectado ao cofre.", "Acesso dado. No outro computador, clique em Sincronizar.", "Acesso tirado. …", "<projeto> saiu do cofre."). Erros aparecem como "A última operação não foi concluída: …". Se a ação passa dos 10 s (recifrar muitos arquivos, por exemplo), a home mostra "A operação continua…" e o resultado aparece na próxima página. Um resultado que termina sem ninguém na `/volta` também fica para a próxima página (substitui o `lateErr` e o `startCheck`).
- **Editor:** `editor.Session.Back` vem de `Window.Handed()`; Salvar, Cancelar e "Nada alterado" terminam numa página que volta sozinha (refresh de 1 s e link), com "A home mostra o mesmo resumo, só com nomes." no lugar de "Pode fechar esta janela". O Exportar de dentro do editor continua abrindo a aprovação numa janela própria (a cópia do `App` usada nele não tem a janela emprestada), para não tirar o editor da tela.
- **Exportação (diferente do §27.3):** a resposta do download é o próprio arquivo, então a página não pode voltar sozinha depois de baixar. Com `export.Session.Back`, a página ganha o botão "Voltar à home" (POST `…/voltar`, com CSRF): antes do download, cancela como o Cancelar; depois, só volta. Cancelar também volta à home. O resultado ("Exportado …") aparece na home ao voltar. Revisão de 19/12/2026: o fim da exportação derruba o servidor da aprovação, onde a página é servida, então o botão depois do download batia numa porta fechada. Com `Back`, a exportação agora só termina quando "Voltar à home" é clicado ou dois minutos depois do download (`Session.BackAfter`), o que vier primeiro; nesse meio-tempo a página continua servida e a home fica com a operação em andamento. A auditoria é gravada antes do download, como antes. Sem `Back` (terminal, editor), termina com o download, como antes.
- **Passkey e "Entrar com o Google":** a página da passkey volta para a `/volta` ("O login abre nesta janela."); a janela continua emprestada até a ação terminar, e a `/volta` leva a mesma janela à página do login quando ela abre.
- **Fora do escopo:** as ações de Configuração que pedem aprovação (intervalo, passkeys, chave de recuperação, atualização, desinstalar, regravar o registro) continuam abrindo uma janela própria, porque o §27.3 cita só Editar, Exportar e o Cofre. Pedidos do terminal (`run`, `edit`) não têm janela emprestada: a página abre na própria janela e se fecha sozinha (§19), sem `volta`. Os avisos do §19 continuam só para o terminal.
- **Texto da home:** o modal Exportar diz "Pede a autenticação completa nesta janela"; as mensagens "…numa nova janela" ficaram para quando a aprovação demora e cai na janela própria.
- **R18:** a home não ganha poder de aprovar: a `Window` só leva, dentro do processo, o endereço que a própria ação abriria; a aprovação é a mesma página, na porta da ação, com o mesmo `nonce`, CSRF e clique. A `Window.Open` recusa endereço que não seja página local.
- **Testes (T117):** `TestSameWindowFromHome` (cli, de ponta a ponta com a página real do app autenticador: Editar responde com a página que leva à aprovação e nenhuma janela abre; o `volta` do formulário é ignorado; Negar volta à home com "Negado."; Autorizar vai ao editor na variável clicada e Cancelar volta à home; `envguard edit` no terminal abre a própria janela, sem `volta`), `TestHomeLendsItsWindow` e `TestHomeWindowTimeout` (homepage: página com refresh e link, CSP com `form-action 'self'`, volta fixada pela home, resultado uma vez, login na mesma janela, fim do empréstimo, espera esgotada), `TestSameWindowGoesBack` e `TestSameWindowOnlyWhenHanded` (release: JSON com `volta`, página sem script com refresh, endereço não local recusado, sem a home nada muda), `TestExportGoesBackToHome` (export) e `TestEditorResultGoesBack` (editor). Os testes antigos da home passaram para as assinaturas novas.
- **Falta conferir à mão:** no Edge/Chrome da janela de aplicativo do Windows, com a home de verdade, o login Google dentro da janela da home, a passkey seguida de "Entrar com o Google" e a exportação (botão "Voltar à home" depois do download). O manual e o Figma não foram refeitos.

- **Revisão de QA (19/12/2026), operação aberta:** a home faz uma operação por vez. Enquanto uma operação iniciada nela estiver aberta (aprovação sem decisão, editor ou exportação ainda abertos), toda página da home mostra "Operação aberta: <o quê> (esperando a aprovação | já aprovada)", com o projeto ("editar painel-web · .env.enc"), até quando ela se encerra sozinha (estimativa: 2 min para a aprovação, 10 min para o editor ou a exportação), o link **Voltar à operação aberta** (a aprovação; depois de aprovada, o editor ou a exportação no mesmo endereço) e o botão **Cancelar essa operação**. Cancelar encerra o contexto da ação (`Window.Context`): a aprovação deixa de valer, o editor e a exportação fecham, nada é liberado nem gravado, e o resultado da ação não aparece na home; depois da aprovação, a mensagem é "Editor fechado…" ou "Exportação encerrada…". Se a ação não terminar em 5 s, a home é liberada mesmo assim e a página antiga se encerra no prazo dela. O estado vem do `/estado` da aprovação (o mesmo do clique no aviso, §19). As operações de Configuração, com janela própria, dizem qual operação está aberta e têm **Voltar à operação aberta** (`Server.OwnWindow`), mas não **Cancelar**, porque a ação não tem contexto: a home diz para aprovar ou negar lá. T123.
- **Revisão de QA (19/12/2026), página de aprovação:**
  - **Pedido da home, na janela dela:** o bloco escuro é "PEDIDO", com a operação, o arquivo e o projeto ("Editar dev.env.enc · loja-api") e a linha "pedido pela home, nesta janela". O rodapé diz "Negar volta para a home." e há o link "← Voltar para a home (sem aprovar)", que nega (POST com CSRF) e volta com "Negado.". O endereço de volta continua vindo só do processo (`release.LocalPage`), levado na página como `data-volta`. Os pedidos que começam numa página têm a origem "home do EnvGuard" ou "editor do EnvGuard", e o `cwd` da auditoria é a pasta do projeto (ou vazio).
  - **Prazo:** a página recebe `data-expira` (segundos que faltam). Quando acaba, o script mostra "Pedido expirado. O tempo para responder acabou. Nada foi liberado." e, na janela da home, **Voltar à home**; a home mostra "A última operação não foi concluída: pedido expirou sem resposta". Sem servidor (o `fetch` falhou): "Este pedido já foi respondido ou expirou.", sem "Veja o terminal".
  - **Pedido já decidido:** abrir a página de novo ou clicar de novo responde 409 "Pedido encerrado / Este pedido já foi respondido." (JSON com resultado `encerrado`); o formulário não volta.
  - **Negado:** a página diz o motivo ("Código do app autenticador incorreto (3 tentativas). Nada foi liberado."); o clique em Negar mostra só "Nada foi liberado." (`release.ReasonUser`).
  - **Textos:** o título é "Aprovar <operação>" (edição, exportação, uso dos segredos, mudança de configuração…), e Detalhes > Operação usa o mesmo nome; termos internos (`edit`, `export`, `update`) não aparecem. A lista de arquivos mostra "projeto · arquivo · tag" e os caminhos completos ficam em Detalhes > Caminhos; o fato "No cofre" saiu. O comando do `run` mostra cada argumento entre aspas simples quando precisa. A desinstalação tem título próprio ("Desinstalar o EnvGuard deste computador (remover tudo | só o programa)"). Mudanças de configuração mostram o que mudam: "ENDEREÇO DO REPOSITÓRIO" (senha escondida) ou "SEM NOVO CÓDIGO OU LOGIN POR" e o novo tempo; o intervalo 0 aparece como "A cada pedido". Endereço desconhecido no servidor da aprovação responde "Página não encontrada" (404). Na edição pela home aparecem "Salvo <projeto> · <arquivo>" e, na aprovação, Projeto e Pasta.
  - **Testes** em `internal/release/page_test.go`: `TestApprovePageCommandArgs`, `TestApprovePageOperationName`, `TestApprovePagePlurals`, `TestApprovePageFileLabel`, `TestApprovePageUninstall`, `TestApprovePageConfigChange`, `TestApprovePageBackLink`, `TestDenyText`, `TestApprovePageAfterDecision`.
- **Revisão de QA (19/12/2026), quarta rodada:**
  - **Pedidos da home em janela própria:** as aprovações pedidas pela home que abrem numa janela própria (mudar o intervalo, excluir, recuperar e, quando a janela da home não serve, as do Cofre) levam a origem `home do EnvGuard`. A página mostra o bloco escuro **PEDIDO POR** "home do EnvGuard" e, nos detalhes, **Quem pediu** "home do EnvGuard (informado pelo sistema; pode ser imitado)". O pedido não tem pasta: **Diretório** vem vazio. A origem continua sendo heurística (R11): ela não dá à home poder de aprovar.
  - **Rótulo do arquivo:** `request.FileRef` ganhou `Label`, o nome do arquivo para a pessoa, montado pela CLI com o nome **atual** do projeto ("site-institucional · .env.enc") ou "A organizar · dev-2.env.enc". A página de aprovação usa o rótulo nas listas e no título (`refLabel`) e, sem ele, o `fileLabel` do caminho, como antes. O terminal (recuperação) e a auditoria usam o mesmo nome. Teste: `TestRefLabelUsesCLILabel`. O campo novo entra no evento `requested` da auditoria; a conferência da cadeia, que lê os campos como mapa e os reordena, calculava outro hash para esses eventos ("Auditoria inválida: linha N: hash não confere", achado B10 do manual). Corrigido: os campos são normalizados para a forma lida antes do hash (doc 04 §3, T129).
  - **Procurar:** a home guarda o resultado de cada pasta procurada por 5 minutos, só em memória (doc 05 §6). A primeira busca numa pasta grande leva alguns segundos, dentro do limite de 3 s e 20.000 pastas; nesse prazo, a página do Cofre abre na hora e não busca de novo.
  - **Desinstalar → tudo pela janela do EnvGuard:** a pasta da janela própria (perfil do navegador) está em uso enquanto a janela está aberta. A desinstalação deixa a pasta para o fim, a mensagem final diz "A pasta da janela do EnvGuard sai quando você fechar esta janela.", e a pasta é removida quando a home fecha com a janela (`finishProfile`, tentativas por alguns segundos); se não der, o terminal diz qual pasta apagar.
  - **Chave de recuperação do repositório:** regra no doc 05 §6 (quarta rodada) e T128.
- **Rede de testes (19/12/2026), textos:**
  - **Palavras do método configurado** (`release.MethodWords` e `release.MethodAsk`): "código" (app autenticador) ou "login" (Google), com " ou passkey" quando há uma. A confirmação dentro do intervalo diz "Sem novo código até HH:MM: você se autenticou há pouco." (ou "login", "código ou passkey"); antes dizia sempre "código ou login". O terminal (`config reauth`) diz "sem novo código por 15 minutos" ou "novo código a cada pedido"; nos eventos antigos do log diz "nova autenticação", porque o método pode ter mudado. A ajuda de `vault remote` e de `config reauth` cita o método deste computador, ou "a autenticação completa" antes do setup (lê o arquivo do dispositivo só para isso, sem gravar). A Configuração da home diz "Depois de aprovar com o código do app (ou o login, ou a passkey), run e edit pedem só o clique em Autorizar."
  - **Operação cancelada:** a auditoria grava `error` "cancelada na home" (Cancelar essa operação, com a janela da home emprestada) ou "cancelada no terminal" (Ctrl+C), não mais "context canceled". O log ainda traduz os eventos antigos ("context canceled" aparece como "cancelada na home").
  - **Auditoria:** conectar o repositório aparece no resumo (Último do Início e log) como "conectar o repositório do cofre", não só "configuração". O campo `merged` tem rótulo por tipo de evento: "somado a um arquivo com o mesmo nome" no organizar e "alterações dos dois lados combinadas" na sincronização (antes, "juntado" nos dois, confundido com Juntar projetos).
  - **Auditoria ocupada:** se outro processo do EnvGuard segura a auditoria por mais de 10 s, a operação para com "a auditoria está ocupada por outro processo do EnvGuard; tente de novo" (doc 04 §3).
  - **Telas:** as do manual com esses textos (confirmação dentro do intervalo) ainda são da versão anterior; o manual avisa.

## 28. Homebrew e Scoop

> Status: **aprovada e implementada em 19/12/2026** (decisão 60: sim; notas no §28.1). Issue [#3](https://github.com/americofreitasjr/envguard/issues/3). Sem telas.

- **Instalar e atualizar com um comando:** `brew install americofreitasjr/tap/envguard` (macOS e Linux) e `scoop bucket add envguard https://github.com/americofreitasjr/scoop-bucket` + `scoop install envguard` (Windows).
- **Gerador:** `cmd/releasepkg` (Go, sem dependência nova) lê o `SHA256SUMS` do release e escreve `Formula/envguard.rb` (darwin e linux, amd64 e arm64, `test do` com `envguard version`) e `bucket/envguard.json` (windows amd64 e arm64, `hash`, `bin` como `envguard.exe`, e também `envguardw.exe` se o §27.6 for aprovado; `checkver` e `autoupdate`).
- **Job novo no `release.yml`**, depois de publicar o release: roda o gerador e faz o push nos dois repositórios com o secret `PACKAGES_TOKEN`. Ignora pré-lançamentos (tag com hífen) e, sem o secret, termina com um aviso, sem falhar o release.
- **Pré-requisitos do autor** (fora do código): criar os repositórios públicos `americofreitasjr/homebrew-tap` e `americofreitasjr/scoop-bucket`, e um token *fine-grained* só com **Contents: Read and write** nesses dois, cadastrado como `PACKAGES_TOKEN`.
- **README e `docs/instalacao.md`:** Homebrew e Scoop como alternativa aos scripts, com a nota de que o pacote chega na versão estável seguinte.
- **T122:** o gerador, com um `SHA256SUMS` de exemplo, produz a fórmula e o manifesto esperados (hash e endereço de cada plataforma, versão sem o `v`); falta de uma plataforma é erro.
- **60. Publicar já o job.** Recomendado: **sim**; ele só publica depois que os repositórios e o token existirem.

### 28.1 Notas de implementação

- **Gerador:** `go run ./cmd/releasepkg -sums SHA256SUMS -version vX.Y.Z -base <endereço dos downloads> -formula Formula/envguard.rb -scoop bucket/envguard.json`. Ele exige os oito arquivos do release (`envguard-{darwin,linux}-{amd64,arm64}`, `envguard-windows-{amd64,arm64}.exe` e `envguardw-windows-{amd64,arm64}.exe`, do §27.6) e, se faltar algum, para com a lista do que falta. Aceita as linhas do `sha256sum` com ou sem `*` e grava o hash em minúsculas; a versão vai sem o `v`.
- **Fórmula:** `on_macos`/`on_linux` com `on_intel`/`on_arm`, cada um com `url` e `sha256`; `bin.install Dir["envguard-*"].first => "envguard"`; `test do` confere a versão em `envguard version`. A descrição está em português.
- **Manifesto do Scoop:** por arquitetura (`64bit`, `arm64`), `url` com os dois executáveis renomeados no download (`#/envguard.exe`, `#/envguardw.exe`) e `hash` dos dois; `bin` com os dois; `checkver` pelo GitHub; `autoupdate` com o mesmo padrão de endereço (`v$version`) e o hash lido do `SHA256SUMS` do release. O Scoop não cria o atalho do menu Iniciar nem o link `envguard:` dos avisos; o `docs/instalacao.md` diz isso e indica o `install.ps1` para quem quer os dois.
- **Job `pacotes`:** depois do job que publica; pula tags com hífen; sem `PACKAGES_TOKEN`, termina com `::warning::` e sucesso. Com ele, baixa o `SHA256SUMS` do release com `gh`, clona `homebrew-tap` e `scoop-bucket` do mesmo dono com o token, roda o gerador e faz o commit "envguard X.Y.Z" (como `github-actions[bot]`) e o push; se nada mudou, não faz commit.
- **Atualizar pelo gerenciador:** quem instala pelo Homebrew ou pelo Scoop deve atualizar por eles; o **Atualizar** da home não é bloqueado no código, e o `docs/instalacao.md` orienta a não usá-lo nesse caso.
- **Testes:** T122 em `cmd/releasepkg` (fórmula e manifesto a partir de um `SHA256SUMS` de exemplo, cada plataforma faltando, linhas inválidas, gravação dos dois arquivos) e um teste que confere que o `release.yml` compila os nomes que o gerador exige e tem o job com as regras acima.

## 29. Aprovar sem ficar preso

> Status: **aprovado em 20/12/2026** (decisões 61 a 64 conforme a recomendação). Issue [#20](https://github.com/americofreitasjr/envguard/issues/20). Atritos 1–6, 9 e 46 (`docs/atritos.md`, "Decisões do autor"). Telas na página "#20 · Aprovar sem ficar preso" do Figma.

### 29.1 Problema

- **Janela própria ainda em quatro lugares:** a Configuração (intervalo sem novo código, cadastrar e remover passkey, chave de recuperação nova, incluir a recuperação), Excluir, Desinstalar e "Regravar" (Projetos) aprovam numa janela nova. A home só mostra o resultado quando a pessoa volta a ela.
- **Operação aberta sem saída:** essas operações não têm "Voltar à operação aberta" nem "Cancelar" (o `OwnWindow` do §27.13 nunca é chamado). O Excluir nem diz qual operação está aberta, e o Regravar não pega a trava.
- **Texto errado ao negar:** "Nada foi liberado" aparece também para exclusão, configuração e desinstalação.
- **Dois botões iguais:** "Negar" e "← Voltar para a home (sem aprovar)" fazem a mesma coisa.
- **Código já usado:** o app autenticador recusa com "Código incorreto ou já usado" e gasta uma das 3 tentativas; quem faz duas operações seguidas espera até 30 s sem saber por quê.
- **Perdi meu computador:** três janelas em sequência (setup, aprovação, home).
- **Editor:** fecha em 10 min, sem como estender; o que foi digitado se perde.
- **Depois de exportar:** a home fica presa até o clique em "Voltar à home" (ou 2 min).

### 29.2 Mesma janela para o resto da home

- Passam para a janela emprestada do §27.3 (`lend` e `withHomeWindow`): **intervalo sem novo código, cadastrar passkey, remover passkey, chave de recuperação nova, incluir a recuperação, Excluir, Desinstalar e Regravar**.
- A volta é fixa no processo, como no §27.3: a Configuração volta para `/configuracao`, Excluir e Regravar para `/projetos`, Desinstalar para `/desinstalar`.
- **Cadastrar passkey:** o código (ou a passkey atual) aprova na mesma janela; depois, a mesma janela vai para a página de cadastro (em `localhost`, §21) e, no fim, volta à Configuração. O processo guarda a volta (`/configuracao`); a página de cadastro não recebe nem repassa endereço nenhum.
- **Desinstalar:** a página de resultado aparece na mesma janela; a home encerra depois de mostrá-la (§34).
- **Atualizar também aprova na mesma janela (decisão 62, mudada em 20/12/2026):** a aprovação vem na janela da home, como nos outros itens da Configuração. Depois da instalação, **a versão nova abre na mesma janela e o processo antigo encerra**:
  - o processo antigo solta a porta fixa (§20.5) e a porta de controle do `home --fechar` (§27.8) e inicia a versão nova separada dele (`home --janela --seguir-atualizacao`; no Windows, o `envguardw.exe`). Ele passa à versão nova um código de uso único (32 bytes aleatórios) pela entrada padrão, nunca em argumento, variável de ambiente ou arquivo;
  - a versão nova não abre janela. Ela pega a porta fixa e atende nela, uma vez só e por até 2 minutos, `GET /seguir/<código>`, que vai (303) para a Configuração do seu endereço secreto com o aviso "Atualizado para vX.Y.Z". Depois avisa "pronto" ao processo antigo e acompanha a janela como a home separada do terminal (§27.7);
  - com o "pronto" (prazo de 30 s), a volta da aprovação passa a levar a janela a `http://127.0.0.1:<porta fixa>/seguir/<código>`, e qualquer página do endereço antigo mostra "Atualizado para vX.Y.Z. Abrindo a versão nova nesta janela…" e vai para lá sozinha (`meta refresh`, sem script). O processo antigo encerra quando a janela vai para lá, ou em 2 minutos, depois de esperar a fila do git (§25.8). Ele nunca espera o processo novo, e assim não prende o executável anterior (`*.old.exe` no Windows);
  - se ninguém seguir em 2 minutos, a versão nova abre a própria janela, para nunca ficar sem home;
  - sem o "pronto", o processo antigo pega de volta as duas portas e continua sendo a home, com o erro na Configuração ("a versão X foi instalada, mas não abriu…").
- A home presa ao terminal (o `envguard.exe home` num terminal do Windows sem o `envguardw.exe`, ou Linux sem área de trabalho) segue o mesmo caminho: a versão nova fica separada do terminal (registro em `home.log`), e o terminal volta com uma mensagem que diz como fechá-la (`envguard home --fechar`).
- Com isso, nenhuma operação da home aprova mais numa janela própria; o `OwnWindow` sai.

### 29.3 Operação aberta: o que faltava

- Toda operação da home pega a trava, inclusive Regravar.
- A barra diz o nome de toda operação ("excluir 2 arquivos", "trocar o intervalo sem novo código").
- "Cancelar essa operação" vale para todas as que usam a janela emprestada, inclusive Atualizar desde 20/12/2026 (decisão 62).

### 29.4 Texto ao negar e ao expirar, por operação

| Operação | Ao negar ou expirar |
|---|---|
| run, edit, export | "Nada foi liberado." (como hoje) |
| Excluir | "Nada foi excluído." |
| Configuração, acesso ao cofre, recuperação, Regravar | "Nada mudou." |
| Desinstalar | "Nada foi removido; o EnvGuard continua instalado." |
| Atualizar | "Nada mudou; a versão instalada continua." |

O texto vem da operação do pedido, no servidor (`denyText`) e num atributo da página que substitui também o texto fixo de prazo esgotado do script ("…Nada foi liberado."); a home mostra "Negado." na volta, como hoje.

### 29.5 Um botão só para negar

- Quando a aprovação veio da home (tem volta), o botão se chama **"Negar e voltar"** e o link "← Voltar para a home (sem aprovar)" sai. O rodapé diz "Se não foi você, negue."
- Sem volta (pedido do terminal), continua "Negar".
- Nenhum dos dois é o botão padrão do Enter (R11).

### 29.6 Código já usado

- O casamento do código passa a ser separado do controle de uso: um código que bate (com a tolerância de ±1 passo de hoje) com o **último passo usado**, lido da auditoria, responde "já usado", não gasta tentativa e **nunca aprova**, por mais vezes que seja repetido. Um passo mais antigo conta como código errado.
- Resposta: **"Este código já foi usado. Aguarde o próximo código (N s)."** Com script, N conta até zero e o campo limpa. Se o código é de um passo anterior ao último usado: "Digite o código que aparece agora no app."
- Código errado continua gastando tentativa, e 3 errados negam o pedido (doc 01 §10.6). Cada código continua valendo uma vez.
- Vale também para o código usado como alternativa à passkey (§21). O doc 01 §10.6 passa a dizer isso.
- **Por que não enfraquece:** dizer que o código já foi usado só revela que ele valeu num passo que já passou; ele não aprova nada (decisão 64).

### 29.7 O setup continua na mesma janela

- **Setup em segundo plano:** como a home do §27.7, o setup aberto a partir de um terminal roda num processo próprio em segundo plano (`setup --janela`), e o terminal volta na hora com "EnvGuard: a configuração abriu na janela do EnvGuard." Setup e home passam a ser **o mesmo processo**, separado do terminal (§30.5).
- **A porta fixa nunca fica livre:** o setup entrega à home, no mesmo processo, o *listener* já aberto da porta fixa (§20.5), sem fechar e reabrir. O servidor do setup só para depois de a home estar ouvindo. Enquanto isso, o `/abrir` da porta fixa responde "a configuração está terminando; tente em alguns segundos" (um código próprio, diferente do da home), e outro `envguard` não abre um segundo setup nem uma segunda home.
- **No fim de todo setup**, a página final espera o endereço da home desse processo e redireciona a mesma janela para ela (sem script, por `meta refresh` para uma rota do setup que espera). O endereço secreto da home nunca sai do processo.
- **Perdi meu computador:** o redirecionamento vai para um endereço **de uso único**, gerado pelo processo, que começa a ação "Abrir o cofre com a chave de recuperação" como um clique (a mesma janela vai à aprovação, com autenticação completa, como hoje) e volta ao Cofre com o resultado e o próximo passo: "Agora tire o acesso do computador perdido", com o botão Tirar acesso na linha dele. Recarregar mostra o Cofre sem começar de novo.
- Ficam uma janela e uma aprovação (decisão 61). O nonce, a página e o clique continuam do processo que pede (G1, G2).
- A janela que a home acompanha (§27.7) é a que o setup abriu, no mesmo processo.

### 29.8 Mais 10 minutos no editor

- O aviso de 2 minutos ganha o botão **"Mais 10 minutos"**. O servidor do editor refaz o prazo para 10 minutos a partir de agora e devolve os segundos restantes; a página reagenda o aviso e o fim.
- **Teto:** no máximo 3 extensões (cerca de 34 minutos no total). Depois, o botão some e o aviso diz "Este é o prazo final; salve antes." Estender depois de salvar, cancelar ou expirar é recusado.
- Não é uma aprovação nova nem um token: a sessão aprovada é a mesma (G2). Os valores ficam mais tempo na tela, por pedido da pessoa.
- **CSP do editor:** ganha `connect-src 'self'` (só a própria porta do editor), para o botão funcionar sem recarregar a página e sem perder o que foi digitado (decisão 63; doc 04 §5 atualizado junto). O `fetch` fica só num comportamento novo do pacote `internal/webui` (`mais-tempo`, em `FetchFiles`), só para `POST …/prazo` com CSRF e o cabeçalho `X-EnvGuard: fetch`, sem corpo com valores; o `editor.js` continua proibido de usar `fetch` (`TestScriptRules`).
- A barra da home passa a usar o prazo real do editor, em vez de "aprovação + 10 min".

### 29.9 Depois de exportar, a home volta sozinha

- O servidor da exportação termina logo depois de mandar o arquivo, e a operação da home se encerra na hora.
- A página mostra "Download iniciado. Voltando à home…" e vai sozinha para a home em 3 segundos (tempo para o navegador receber o arquivo).
- O botão "Voltar à home" passa a ser um link (GET) para a volta da home, fixada pelo processo, e não um POST para a exportação: funciona com o servidor da exportação já encerrado, com ou sem script. Recarregar depois do download leva à home.
- A home mostra o resultado guardado na operação (o evento `exported`), nunca o que vem na URL: voltar sem ter exportado não mostra "Exportado".
- O prazo de 2 minutos depois do download (`BackAfter`) sai.

### 29.10 Riscos

- **G1, G2 e R18:** a janela emprestada não dá à home poder de aprovar (§27.8). O cancelamento só encerra o contexto.
- **Mais tempo no editor:** valores decifrados ficam mais tempo na memória e na tela, até cerca de 34 minutos. O pedido é da pessoa, na própria página aprovada.
- **Código já usado:** sem ganho para quem tenta adivinhar; os 3 erros continuam negando.
- **Setup e home na mesma porta:** a porta fixa passa do setup para a home pelo mesmo *listener*, sem ficar livre nem por um instante; outro programa não consegue ocupá-la para receber o endereço da home (o golpe do R30).
- **Atualizar na mesma janela (decisão 62, mudada em 20/12/2026):** ao contrário do setup, a porta fixa fica livre por um instante, entre o processo antigo soltá-la e o novo pegá-la (são dois processos). Um programa que a ocupasse nesse instante receberia a janela com o `/seguir/<código>`, que não serve para mais nada, e poderia mostrar uma página própria nela, como no R30; o endereço secreto da home nova nunca sai do processo novo, e a aprovação continua na página do processo que pede (G1, G2). Sem a porta, a versão nova não sobe e a antiga continua sendo a home. O código de seguir vale uma vez, por até 2 minutos, só por GET e com o Host `127.0.0.1:<porta fixa>`.

### 29.11 Testes

T156 a T163 (doc 03); T205 para a atualização na mesma janela (decisão 62, mudada em 20/12/2026).

### 29.12 Decisões (para aprovar)

- **61. Setup e "Perdi meu computador" na mesma janela.** Recomendado: **sim**, o setup segue para a home na mesma janela, e a aprovação da recuperação acontece nela. A proposta do atrito era aprovar na janela do setup; isto vai um passo além, porque a janela também vira a home.
- **62. Atualizar continua em janela própria**, com "Voltar à operação aberta". Recomendado: **sim**. **Mudada pelo autor em 20/12/2026 depois do teste da rc.10** ("sempre abre nova versão e a antiga permanece aberta"): Atualizar aprova na janela da home, a versão nova abre na mesma janela e o processo antigo encerra (§29.2).
- **63. Editor com `connect-src 'self'` e no máximo 3 extensões.** Recomendado: **sim**. Alternativa: recarregar a página com o formulário, o que perde o estado do editor.
- **64. Código já usado não gasta tentativa.** Recomendado: **sim**.

### 29.13 Notas de implementação

- **Setup em segundo plano (§29.7):** vale onde a home já roda separada do terminal (§27.7: WSL, Linux e macOS com a janela de aplicativo). Sem a janela de aplicativo, o setup continua no terminal até o §30.5; mesmo assim, setup e home ficam no mesmo processo e a janela segue para a home.
- **Porta fixa:** o processo abre a porta fixa uma vez (`instance.Fixed`) e só troca quem responde: o setup, depois "a configuração está terminando" (código `envguard-terminando`, 503), depois a home. Se a porta já estiver ocupada por outro processo, o setup volta ao comportamento anterior (pede a quem está nela para reabrir).
- **Página final:** espera a home por até 60 s em `…/seguir`. Se a home não abrir, a página diz como abri-la pelo atalho ou com `envguard`. A home que segue o setup não abre janela própria.
- **Perdi meu computador:** se a janela do setup fechar antes de seguir, o endereço de uso único continua valendo. Abrir a home de novo (atalho ou `envguard`) vai para ele e começa a recuperação, para que ela nunca se perca. Depois de usado, a reabertura volta ao comportamento normal.
- **"Tirar acesso na linha dele":** o resultado no Cofre diz o próximo passo ("em Computadores com acesso, use Tirar acesso na linha dele"), mas a linha do computador perdido não ganha destaque.
- **Atualizar na mesma janela (§29.2, decisão 62 mudada em 20/12/2026):** `homepage/follow.go` (lado da página: `LetGoFixed`, `TakeFixedAgain`, `Follow`, `Followed`, `/seguir/<código>` na porta fixa, só GET, confere o Host, 404 para código errado ou já usado) e `cli/homefollow.go` (lado do processo: `handOver`, `startFollower`, `readFollowToken`). A espera pela aprovação do Atualizar vai a 90 s (o download e a assinatura vêm antes) e a volta espera até 60 s (a versão nova sobe antes de a janela ir para ela). Se a aprovação abrir numa janela própria por ter passado do prazo, a home pede para recarregar a página depois de aprovar; a página recarregada vai para a versão nova. A home antiga só conta como seguida uma navegação (GET sem o cabeçalho `X-EnvGuard`); um `fetch` de script não a encerra. Sem porta fixa (só nos testes), a home antiga encerra e pede para abrir o EnvGuard de novo. O endereço secreto da home nova não sai do processo novo; o código de seguir não aparece em log nem na auditoria. Testes: T205. Falta conferir no Windows (troca do `envguardw.exe` com a home aberta, duas atualizações seguidas) e no WSL com a janela de aplicativo.
- **Atualizar sem porta fixa (teste da rc.12, 21/12/2026):** com a rede espelhada do WSL (`networkingMode=mirrored`), o Windows reserva para o WSL um bloco de portas em que nenhum programa do Windows escuta e ninguém responde (no computador do autor, 44620–48715, que contém 47613–47616 e as portas de controle 47713–47716). A home do Windows ficava sem porta fixa, e o Atualizar encerrava a home antiga sem ter para onde levar a janela, que mostrava uma página que não carrega. Correções: a porta reserva (§20.11); a versão antiga passa a porta fixa à nova na mesma linha do código de uso único (`<código> <porta>`; a linha só com o código, das versões anteriores, continua valendo), e a nova escuta exatamente nela; sem porta fixa, a home antiga não encerra: diz "Feche esta janela e abra o EnvGuard de novo para usar a versão nova" e fecha com a janela. A atualização para a rc.13 ainda roda o código da rc.12, que encerra a home; o fluxo na mesma janela vale da rc.13 em diante. T209.
- **Recarregar depois do download (§29.9):** com script, a página já foi para a home 3 s depois do envio, e recarregar mostra a home. Sem script, a página da exportação continua na janela e o servidor dela já terminou (como pede o mesmo item), então recarregar não chega a lugar nenhum; o caminho é o link "Voltar à home", que funciona com o servidor encerrado.

## 30. Primeiro uso e terminal

> Status: **aprovado em 20/12/2026** (decisões 65 a 67 conforme a recomendação). Issue [#21](https://github.com/americofreitasjr/envguard/issues/21). Atritos 11–23 e 47. Telas na página "#21 · Primeiro uso e terminal" do Figma.

### 30.1 Já feito (conferir no teste)

- **Proteger** redireciona depois do envio; recarregar não repete (commit c2aabe2).
- **Instalador** diz `envguard`, não `envguard setup` (3dc7430).
- **A home abre sozinha no fim do setup** (6a59917); o §29.7 a leva para a mesma janela.
- **`init` num projeto já protegido** avisa no terminal (062e176); o §30.13 completa.

### 30.2 Instalador: PATH

- Sem a pasta de instalação no PATH (`~/.local/bin`, ou `ENVGUARD_INSTALL_DIR`), o `install.sh` pergunta: **"Acrescentar ~/.local/bin ao PATH no ~/.bashrc? [s/N]"** (`~/.zshrc` para zsh). A pergunta lê de `/dev/tty`, porque a entrada do `curl … | sh` é o próprio script, e só aparece se a saída é um terminal e o `/dev/tty` abre; sem resposta em 30 s, vale N.
- Com "s", acrescenta uma linha com a pasta de instalação e uma marca por instalação (`# EnvGuard` ou `# EnvGuard RC`, §23), só se ainda não houver, e diz "Abra um novo terminal".
- Com `ENVGUARD_NO_MODIFY_PATH=1` (como no `install.ps1`), não pergunta e mantém o aviso.
- O "Próximo passo" mostra o caminho completo (`~/.local/bin/envguard`) quando a pasta não está no PATH.
- O Desinstalar remove só a linha com a marca da própria instalação, e só se não sobrar outro executável do EnvGuard naquela pasta (decisão 65). Antes, guarda uma cópia do arquivo como estava (`~/.bashrc.envguard-antes`, nunca sobrescrita) e grava o novo conteúdo num arquivo temporário da mesma pasta, trocado de uma vez; uma falha deixa o arquivo como estava (issue #30, T217). A suíte de testes falha se mexer nos arquivos de início do shell da pasta pessoal real.

### 30.3 Nome da conta no app autenticador

- A conta passa a ser o nome da instalação (§20.4): `EnvGuard:DEV-2024 · WSL (Ubuntu)`. Na instalação de teste (§23), o emissor e o prefixo passam a ser "EnvGuard RC" (hoje são "EnvGuard" nas duas).
- A página diz: "No app, procure a conta **DEV-2024 · WSL (Ubuntu)**, do emissor EnvGuard." (cada app mostra emissor e conta do seu jeito).
- Só muda para quem configura de novo; a chave do app não muda.

### 30.4 Repositório privado no próprio setup

- Em "Primeiro computador", o campo do repositório aparece como **opcional**: "Repositório privado para a cópia do cofre (pode ficar para depois)".
- Validação, antes de concluir: o repositório precisa estar **vazio**, ou seja, sem nenhuma ref no `ls-remote` (um repositório só com outras branches também é recusado). Um com cofre recebe "Esse repositório já tem um cofre: escolha Já uso o EnvGuard em outro computador"; um com outro conteúdo, "Esse repositório já tem conteúdo; use um repositório vazio só para o cofre." No primeiro computador ainda não há projetos conhecidos, então "vazio" é a regra que vale. O git roda no processo do setup, num trabalhador único fora do tratamento da página (§25.8), e nada é enviado antes de concluir.
- Conecta depois de criar a chave de recuperação, para a cópia já levar a recuperação, sem aprovação extra: é a primeira gravação do endereço, como em "Já uso o EnvGuard" (decisão 66). Trocar depois continua pedindo aprovação (doc 01 §10.7).
- Se o envio falhar, o computador fica configurado, e a home mostra o envio pendente com "Tentar de novo".

### 30.5 `envguard init` e o atalho sem prender o terminal

- Sem janela de aplicativo, a home (e o setup, §29.7) passa a rodar em segundo plano também no Linux, no WSL e no macOS (o mesmo `home --janela` do atalho); no Windows, pelo `envguardw.exe` (§27.6).
- O terminal mostra: "EnvGuard: a home abriu no navegador. Ela se encerra às HH:MM, pelo botão Encerrar a home ou com envguard home --fechar." e volta (decisão 67).

### 30.6 Botão "Encerrar a home"

- Quando a home não tem terminal nem janela própria, o rodapé diz "127.0.0.1 · encerra às HH:MM" e mostra o botão **Encerrar a home** (POST com CSRF, sem aprovação).
- Encerrar espera a operação aprovada em andamento e o envio do cofre, como fechar a janela (§27.12), e mostra "A home foi encerrada. Para abrir de novo: envguard."
- Com terminal, o rodapé continua "Fechar o terminal encerra a home".

### 30.7 Depois de agir: comando e nomes certos

- **Depois de Proteger:** uma caixa curta com o título "**loja-api** protegido", um bloco copiável `cd ~/src/loja-api && envguard run -- <comando>` e os avisos em linhas separadas (por exemplo, "O cofre ainda não tem cópia fora deste computador. Conectar repositório").
- **Exemplos com a tag real:** o resultado do Enviar, o `init` e a dica do Proteger usam a tag do arquivo (`envguard run prd -- …`), ou nenhuma quando é o arquivo padrão. Nenhum texto sugere uma tag que o projeto não tem (R28).
- **Nome do projeto em vez de `local/…`:** "Copiado para o cofre", "o cofre já tem…" e "Ligado: …" passam a usar o nome do projeto.

### 30.8 `envguard run` fora de um projeto

- **Pasta pessoal ou raiz:** "erro: esta é a sua pasta pessoal, não a pasta de um projeto. Entre na pasta do projeto: cd <pasta> && envguard run -- <comando>" (na raiz, "esta é a raiz do sistema"; teste da rc.14)
- **Pasta com `.env` ainda não protegido:** "erro: o .env desta pasta ainda não está protegido. Proteja com envguard init (abre a home em Proteger) e rode de novo."
- **Só `.env.example`:** o mesmo, citando o modelo.
- **O resto:** a mensagem de hoje. O EnvGuard só confere se o arquivo existe; não lê o `.env` (G3).

### 30.9 Chave de recuperação: abrir a pasta e apagar daqui

- **Setup, passo 3:** botões **Abrir a pasta** (abre a pasta no gerenciador de arquivos; no WSL, pelo `explorer.exe`) e **Já guardei: apagar daqui** (confirmação "Você copiou a chave para fora deste computador?"). Apagar só atinge o arquivo que o setup acabou de criar; o caminho vem do servidor, nunca do formulário.
- **Home:** o item do Início "Tire a chave de recuperação deste computador" e a Configuração ganham os mesmos dois botões. A home só apaga um arquivo comum (sem links) em `~/Downloads` ou na pasta pessoal, com o nome da chave, cuja chave pública, **derivada da chave secreta do arquivo** (não do comentário), é a da recuperação atual (§33.5). Nunca o caminho dado em "Perdi meu computador" (por exemplo, o pendrive).
- Apagar remove o arquivo, mas não sobrescreve o disco; o texto não promete mais do que isso.

### 30.10 Setup lembra o código já verificado

- Voltar do passo 2 para o 1 e escolher o app de novo leva direto ao passo 2, com "Código do app já verificado". Escolher o Google descarta a verificação. Vale enquanto o setup está aberto (10 min).

### 30.11 `run`, `edit` e `init` com o setup aberto

- Em vez de "ainda não foi configurado", esses três reabrem a página do setup aberta e dizem: "EnvGuard: a configuração deste computador está aberta; abri a página de novo. Conclua lá e rode o comando outra vez." Os outros comandos continuam com a mensagem de hoje.

### 30.12 WSL antigo

- Em Configuração → Avisos, quando o WSL não tem `wslg.exe`: "Este WSL é a versão antiga, que vem com o Windows: o atalho EnvGuard abre a home junto com uma janela de terminal. Para abrir sem terminal, rode no PowerShell `wsl --update` e abra a home de novo (o atalho se refaz sozinho)."

### 30.13 Terminal: erros curtos

- **Comando desconhecido:** só "erro: comando desconhecido: x" e "Ajuda: envguard help" (código 2).
- **`init` com qualquer erro do plano** (projeto já protegido, inclusive só com arquivos de tag; pasta inválida; `.env` ilegível): a frase no terminal, código 1, sem abrir a home. Um projeto só com arquivos de tag conta como protegido: "este projeto já está protegido (prd, dev). Para usar: envguard run prd -- <comando>".

### 30.14 Testes

T164 a T175 (doc 03).

### 30.15 Decisões (para aprovar)

- **65. Instalador pergunta do PATH** (padrão N) e o Desinstalar remove a linha marcada. Recomendado: **sim**.
- **66. Repositório no setup sem aprovação extra**, por ser a primeira gravação do endereço. Recomendado: **sim**.
- **67. Sem janela de aplicativo, a home roda em segundo plano e devolve o terminal**, com "Encerrar a home" na página. Recomendado: **sim**. Muda o §27.7 ("no navegador padrão, como hoje").

### 30.16 Notas de implementação

- **Linux sem área de trabalho** (§30.5): fora do WSL, sem `DISPLAY` nem `WAYLAND_DISPLAY`, a home continua presa ao terminal, como antes. Sem navegador para mostrar a página, rodar à parte deixaria uma home que ninguém vê nem encerra pelo botão.
- **Repositório do Primeiro computador** (§30.4): "vazio" é sem nenhuma ref no `ls-remote`. Para separar as duas mensagens, um repositório com `main` tem o último commit dessa branch buscado (profundidade 1) num repositório temporário, apagado em seguida: é um cofre se a raiz só tem os arquivos do cofre (`LEIA-ME.txt`, `projetos.json`, `computadores.json`, `ligacoes.json`, `.gitattributes`) e as pastas só têm arquivos `.enc`. Sem `main` (só outras branches), é "outro conteúdo". O setup grava o endereço com o dispositivo e cria o cofre local; o primeiro envio é o da home ao abrir (o mesmo de "Tentar de novo"), já com a chave de recuperação. Um repositório que recebeu algo entre a validação e o envio faz o envio falhar, e a home mostra o envio pendente.
- **Chave de recuperação** (§30.9): o Início e os botões só tratam o arquivo cuja chave pública é a recuperação atual deste computador (`~/Downloads` ou a pasta pessoal); apagar não grava evento na auditoria (o doc 04 não prevê um).
- **Desinstalar e o PATH** (§30.2): a linha removida é exatamente a que o instalador escreve (`export PATH="<pasta>:$PATH" # EnvGuard` ou `# EnvGuard RC`), no `~/.bashrc` e no `~/.zshrc`; uma linha editada à mão fica.

## 31. Projetos e envio

> Status: **aprovado em 20/12/2026** (decisões 68 e 69 conforme a recomendação). Issue [#22](https://github.com/americofreitasjr/envguard/issues/22). Atritos 24–28, 32 e 34. Telas na página "#22 · Projetos e envio" do Figma.

### 31.1 Busca e cartões recolhidos

- **Recolhidos:** os cartões dos projetos vêm fechados, salvo durante uma busca ou um filtro, ou quando há um projeto só (decisão 69).
- **Filtrar ao digitar:** com script, a lista filtra enquanto a pessoa digita, abre os cartões que batem e esconde os outros; a URL guarda `?q=`. Sem script, a busca continua com Enter, como hoje (§25.3). O que o script compara são nomes já mostrados na página (projeto, pasta, arquivo, variáveis), nunca valores.
- **O nome dado em Renomear** também é buscado.
- Projetos sem resultado já somem desde a v0.5.0-rc.5; a contagem "N de M" acompanha o filtro.

### 31.2 "Adicionar arquivo…" no cartão

- O cartão do projeto ganha **Adicionar arquivo…**, que abre o envio já com o projeto: título "Adicionar arquivos a **loja-api**", sem as abas.
- O projeto vai num campo logo depois do CSRF; o servidor confere que ele existe.
- Em Conferir, o projeto já vem escolhido; a pessoa confere a tag e guarda. São 4 passos (Adicionar arquivo… → escolher → Continuar → Guardar).

### 31.3 Depois de salvar no editor

- A home mostra uma frase: **"Salvo em loja-api (.env.prd): 1 alterada, 1 nova. Reinicie o comando para usar os valores novos."** Só nomes e contagens.
- A busca e o filtro da página continuam: a volta da janela emprestada leva `q` e `filtro`, guardados no servidor junto com a operação (sem redirecionamento aberto, §27.3).
- No terminal, a linha completa de hoje continua.

### 31.4 Pasta do projeto novo pelo seletor

- Em Conferir, "Projeto novo…" mostra **Escolher a pasta…**, que guarda o que já foi digitado nas linhas, abre o seletor de pastas (§24.7) e volta ao Conferir com a pasta escolhida. "Colar um caminho" continua.
- Valem as recusas do seletor: raiz, pasta pessoal, pasta que contém outros projetos.
- Desde 28/12/2026, o Conferir só pede o ambiente; o projeto vem depois do envio (§59).
- A ajuda vira uma linha ("Tag: o ambiente (dev, prd…) usado em `envguard run <tag>`."), com o resto em "Mais sobre tag e padrão".

### 31.5 Apagar o original depois do envio

- Ao receber cada arquivo, antes de zerar o conteúdo, o servidor guarda só o hash (SHA-256) e o tamanho.
- Na tela Feito, procura o arquivo em `~/Downloads` e, no WSL, só na pasta Downloads do usuário do Windows atual (pelo `%USERPROFILE%`, como o `install.sh` descobre o `%LOCALAPPDATA%`). O nome usado é só o último componente do nome enviado, sem `..` nem separadores. Só arquivo comum (sem links), do mesmo tamanho. Lê de novo para a memória (até 256 KB), compara o hash e zera o buffer.
- O hash e o tamanho ficam no envio em memória e saem com ele (10 minutos, ou ao encerrar a home, R27).
- Se bater: "**dev.env** ainda está em Downloads, com o mesmo conteúdo. [Apagar]" (POST com CSRF; o servidor confere o hash de novo antes de apagar). A auditoria registra um evento novo, `original_removed`, só com o caminho (doc 04 §3 atualizado junto).
- Se não achar (outra pasta, nome trocado pelo navegador), o aviso de hoje continua.
- Apagar não sobrescreve o disco; o texto não promete mais do que isso. Atualiza o R27 (decisão 68).

### 31.6 Último uso: aberto × editado

- O "Último uso" passa a contar só o que aconteceu: **"aberto"** quando a edição foi aprovada e fechada sem salvar, **"editado"** quando salvou. Pedido negado, cancelado antes de aprovar ou expirado não conta.
- O mesmo para `run`: só o aprovado conta.
- É só leitura da auditoria (pelo `RequestID`); os eventos existentes não mudam (G4). Auditorias antigas continuam mostrando "editor".

### 31.7 `.env` esquecido na pasta do projeto

- O aviso ".env em texto puro" passa a olhar **a pasta do projeto neste computador** (as pastas registradas), não a pasta do cofre.
- Conta `.env` e `.env.*` que não sejam `.enc` nem modelos (`.env.example`, `.env.sample`, `.env.template`); sem subpastas, sem links, sem ler o conteúdo, sem git.
- O Início mostra "**.env sem proteção em loja-api**: um agente de IA consegue ler esse arquivo." com **Proteger** (para `.env`) ou "Use Adicionar arquivo… e escolha .env.local" (para os outros nomes).
- O filtro "Com aviso" e o selo da linha passam a funcionar no modelo do cofre.

### 31.8 Testes

T176 a T182 (doc 03).

### 31.9 Decisões (para aprovar)

- **68. Oferecer apagar o original**, relendo o arquivo para comparar (só na memória, zerado depois). Recomendado: **sim**.
- **69. Cartões recolhidos por padrão.** Recomendado: **sim**.

## 32. Cofre e repositório

> Status: **aprovado em 20/12/2026** (decisões 70 a 72 conforme a recomendação). Issue [#23](https://github.com/americofreitasjr/envguard/issues/23). Atritos 29–31, 36, 44 e 48. Telas na página "#23 · Cofre e repositório" do Figma.

### 32.1 Cofre só com sincronização e computadores

- A página Cofre fica com: o estado principal (sem cópia fora, sem acesso, conflito, envio pendente), Sincronizar, a faixa Repositório · Última alteração · Envio e **Computadores com acesso**.
- Saem dela a tabela "Projetos no cofre", a busca de pastas e os modais de ligar. O que era só dela vai para o cartão do projeto em Projetos: **Remover do cofre…**, **Mover para o cofre** (modelo antigo) e **Escolher a pasta** (que Projetos já tem).
- **Procurar projetos** vai para Projetos, junto da busca: "Procurar projetos em… [~/src] [Procurar]". É de lá que sai o "Ligar todas" do §35.
- Os termos "ligação manual" e `local/…` saem da interface (decisão 70).

### 32.2 "Enviando…"

- A fila do git passa a dizer quando está enviando (do fetch ao push) e quando há commit na fila. Enquanto isso, o Cofre mostra a etiqueta **"enviando"** e "Enviando ao repositório…" no lugar de "N alterações ainda não enviadas", sem "Tentar de novo".
- Com script, a página se atualiza sozinha enquanto envia; sem script, recarregar mostra o estado.
- Um commit feito no terminal (fora da home) aparece como pendente até a rodada seguinte; se a última rodada foi há menos de 4 s, a etiqueta diz "conferindo".

### 32.3 Esquecer pastas procuradas

- As pastas procuradas aparecem como etiquetas junto da busca de Projetos, cada uma com **✕** (POST com CSRF, sem aprovação), que a tira da lista e do cache da varredura.
- Continuam só na memória da home (não é estado novo).

### 32.4 Trocar o repositório, sem aceitar o de um projeto

- *(Revisto no §71: a troca passou para o Cofre.)* A Configuração ganha a seção **Repositório do cofre**, com o endereço atual e **Trocar repositório…** (ou **Conectar repositório…**, sem nenhum). O modal é o de conectar, com aprovação na mesma janela.
- **Recusas, antes da aprovação (pela fila do git), com os endereços normalizados (host, dono e nome, sem `.git`; SSH e HTTPS do mesmo repositório são iguais):**
  - o endereço de um projeto conhecido (remote de uma pasta do índice ou entrada do registro): "Esse é o repositório do projeto loja-api. Use um repositório só para o cofre.";
  - um repositório com refs mas sem `main`: "Esse repositório já tem conteúdo e não é este cofre.";
  - um `main` que não é deste cofre: a fila faz `fetch --depth 1` do `main` para uma ref temporária, aceita só se o commit já existe no cofre local, ou se a árvore é de um cofre (`projetos.json` ou `computadores.json` na raiz e só `.enc` nas pastas), e apaga a ref; senão, a mesma recusa.
- Nada é enviado ao endereço novo antes da aprovação.
- **Ordem:** o endereço novo só é gravado depois de a sincronização com ele dar certo; se falhar, o anterior continua.
- Texto: "O repositório antigo continua com as versões cifradas que já recebeu."
- **Defeito corrigido:** hoje, um repositório de projeto sem `main` parece vazio, e o cofre inteiro (cifrado, com os nomes das variáveis) seria enviado para ele (R21); e uma conexão que falha deixa o endereço novo gravado. As recusas valem também no `envguard vault remote`; no setup, vale a regra do repositório vazio (§30.4).

### 32.5 Criar repositório privado com o `gh`

- Se o `gh` (o programa de linha de comando do GitHub) está instalado e logado, o modal de conectar mostra **Criar repositório privado no GitHub**, com o nome (padrão `envguard-cofre`).
- A detecção roda uma vez, pela fila do git (`gh auth status`), e fica na memória da home.
- O nome só aceita letras, números, `.`, `_` e `-`, não começa com `-`, tem até 100 caracteres e vai depois de `--`.
- Criar roda `gh repo create --private -- <nome>`, confere com `gh repo view` que o repositório é **privado** (conferência que não vale contra um `gh` falso; a defesa é o endereço na aprovação, R37), preenche o campo com o endereço (SSH ou HTTPS, conforme o `gh`) e segue para **Testar e conectar**, que pede aprovação como hoje. Criar não grava nada no dispositivo.
- Nenhum token passa pelo EnvGuard (doc 05 §5). O `gh` é um programa externo opcional; nenhuma dependência nova (decisão 71).
- Erros do `gh` em português ("já existe um repositório com esse nome na sua conta").
- R37: o endereço aparece no campo e na aprovação antes de conectar.

### 32.6 Perguntas locais não esperam o envio

- A fila do git ganha uma **segunda faixa, só local**: perguntas sobre pastas de projeto que não usam a rede (raiz do repositório, remote, estado dos arquivos, hooks). Ela não toca o cofre e não espera a rodada.
- Assim, "Usar como padrão" ou "Adicionar pasta" numa pasta nunca vista responde em menos de 2 s, mesmo com o envio parado (decisão 72).
- Continua tudo pela fila do git: nenhuma página nem ação roda git (§25.8). O resíduo da revisão adversarial do §25.8 deixa de existir.

### 32.7 Testes

T183 a T189 (doc 03).

### 32.8 Decisões (para aprovar)

- **70. Procurar sai do Cofre e vai para Projetos.** Recomendado: **sim**.
- **71. `gh` opcional para criar o repositório.** Recomendado: **sim**.
- **72. Segunda faixa, só local, na fila do git.** Recomendado: **sim**.

### 32.9 Notas de implementação

- **§32.4, conferir o `main`:** um `fetch --depth 1` para uma ref temporária dentro do cofre deixaria o repositório do cofre raso (o git grava o commit buscado como limite do histórico), o que corta o histórico do cofre. Por isso a conferência usa o commit que o `ls-remote` informa: se ele já existe no cofre local, o repositório é deste cofre, sem buscar nada; senão, o `main` vem com profundidade 1 para um repositório temporário fora do cofre (o mesmo da regra do setup, §30.4), só a árvore é olhada, e o repositório temporário é apagado. O histórico do projeto nunca é baixado e nada é enviado ao endereço.
- **§32.1:** sem a tabela, um arquivo do cofre alterado fora do EnvGuard aparece como aviso no Cofre, com o nome do projeto.
- **§32.6:** além das perguntas das ações, a faixa local também atualiza as respostas que as páginas pedem sobre pastas de projeto; a pasta do cofre fica sempre com a rodada.
- **Conectar pela home (achado 4 das telas da v0.5.0-rc.11):** o que a conexão grava no cofre (o nome deste computador, a chave de recuperação) entra numa rodada da fila que ainda não conhece o endereço, porque o computador só grava o endereço depois da aprovação. Gravado o endereço, a conexão pede uma sincronização na rodada seguinte, que envia esse commit: o Cofre fica em dia sem **Tentar de novo**.
- **Resultado numa página que recarrega sozinha (achado 3 das telas da v0.5.0-rc.11):** o resultado de uma ação aparece uma vez, mas uma página com "Enviando…", "Conferindo o envio…" ou a espera do acesso recarrega sozinha e o perderia (o resultado da recuperação sumia com o envio que ela começa). Nessas páginas, ele fica para a próxima, até uma que não recarrega.

## 33. Exportar e recuperar

> Status: **aprovado em 20/12/2026** (decisões 73 a 75 conforme a recomendação). Issue [#24](https://github.com/americofreitasjr/envguard/issues/24). Atritos 35, 37, 38 e 39. Telas na página "#24 · Exportar e recuperar" do Figma.

### 33.1 "Exportar…" no arquivo e no projeto

- Cada linha de arquivo e cada cartão de projeto ganham **Exportar…**, que abre o modal de exportação marcando só aquele arquivo ou os arquivos daquele projeto. O "Exportar…" do topo continua com tudo marcado.
- Um arquivo só sai como exportação de um arquivo: a aprovação diz "Exportar os segredos de loja-api · .env.prd".

### 33.2 Um arquivo, sem zip

- Exportar **um** arquivo gera o arquivo direto: `loja-api.env.prd.age` (cifrado) ou `loja-api.env.prd.txt` (texto puro). O nome nunca é `.env` (doc 01 §10.8).
- Vários arquivos continuam num zip, com nomes `loja-api/.env.prd` e `A organizar/<nome>`, sem caminhos do cofre.

### 33.3 Gerar senha

- Na escolha do formato, **Gerar senha** preenche os dois campos com uma senha forte (100 bits, em grupos: `k7m2q-9xw4f-…`) e a mostra uma vez, com **Copiar**.
- Com script, a senha sai do `crypto.getRandomValues` do navegador; sem script, um botão gera no servidor (`crypto/rand`) e devolve a página com ela, com `Cache-Control: no-store`.
- **Copiar** põe a senha na área de transferência e a limpa depois de 30 s quando o navegador deixa; a página avisa: "Outros programas deste computador podem ler a área de transferência; cole a senha e copie outra coisa em seguida."
- A senha nunca vai para log, auditoria nem resposta posterior (decisão 74).

### 33.4 O envio aceita o arquivo exportado

- No envio (Proteger → Enviar arquivos e Adicionar arquivo…), um campo opcional: **"Senha, se for um arquivo exportado pelo EnvGuard"**.
- **Ordem das partes do envio:** `csrf`, `projeto` (§31.2), `senha`, depois os arquivos; uma senha depois de um arquivo é recusada.
- O servidor reconhece a exportação pelo cabeçalho do age (não pelo nome), decifra com a senha **só na memória**, abre o zip na memória quando houver, e cada `.env` segue o fluxo de hoje (cifra, guarda, zera).
- **Limites:** o `.age` exportado tem limite próprio (20 × 256 KB mais o cabeçalho), separado do limite por `.env`; fator de custo do scrypt no máximo o que o EnvGuard usa (18); no zip, no máximo 20 entradas de 256 KB cada, lidas com limite (contra zip-bomba). O nome de cada arquivo é o último componente, e a primeira pasta do zip vem como sugestão de projeto no Conferir.
- Uma exportação em texto puro de vários arquivos (zip sem age) não é aceita: "Este é um zip em texto puro; descompacte e envie os arquivos."
- Erro sem valor nenhum: "Senha errada, ou o arquivo não é uma exportação do EnvGuard."
- Quem recebe não precisa de outro programa (decisão 73). Novo risco R36.

### 33.5 Chave de recuperação anterior

- O dispositivo passa a guardar o caminho do arquivo da chave atual (não é segredo). A home distingue a chave atual ("ainda está em …") das anteriores pela chave pública **derivada da chave secreta do arquivo** (não pelo comentário).
- "Anterior" é só uma chave pública que esta instalação já registrou como recuperação (eventos `recovery_created` da auditoria), nunca "qualquer outra": a chave da instalação de teste (§23) ou de outro cofre não é tocada.
- Depois de criar outra chave, e na Configuração enquanto houver uma anterior em Downloads ou na pasta pessoal: "**Chave anterior em ~/recuperacao-envguard.txt.** Ela não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do repositório. [Apagar a chave anterior]".
- Apagar só atinge arquivos comuns (sem links) com o nome da chave, nessas duas pastas, com uma chave anterior desta instalação. O modal de criar corrige o texto: "A antiga deixa de abrir os arquivos de agora, mas ainda abre as versões antigas no histórico."
- É o mesmo mecanismo do "Já guardei: apagar daqui" do §30.9.

### 33.6 Colar a chave em "Perdi meu computador"

- O campo vira **"A chave de recuperação: o caminho do arquivo ou a chave colada"**, sem eco: a página nunca devolve o que foi colado, nem num erro. O campo tem `autocomplete=off`, a página `Cache-Control: no-store`, e o script limpa o campo antes de enviar a página seguinte.
- Com `AGE-SECRET-KEY-1` no texto, o setup lê a chave (com ou sem as linhas de comentário) e exige que ela seja de recuperação; senão, trata como caminho, como hoje.
- A chave é lida do corpo do formulário como bytes (sem `FormValue`) e passa à ação "Abrir o cofre com a chave de recuperação" (§29.7) como valor em memória, no mesmo processo, nunca entre processos. Ela é descartada (a referência sai e os bytes são zerados) quando essa ação termina: aprovada, negada, expirada ou cancelada. Nunca vai para o resultado, a auditoria ou o disco.
- Trocar a chave depois continua marcado por padrão. Novo risco R38 (decisão 75).

### 33.7 Testes

T190 a T196 (doc 03).

### 33.8 Decisões (para aprovar)

- **73. O envio aceita o arquivo exportado**, decifrando só na memória. Recomendado: **sim**.
- **74. Gerar senha.** Recomendado: **sim**.
- **75. Colar a chave de recuperação.** Recomendado: **sim**.

### 33.9 Notas de implementação

- **§33.6, chave de computador recusada:** a página do setup só confere o repositório com `ls-remote`; o cofre só chega depois de salvar. Por isso a página confere que o texto tem uma só chave e que ela é uma chave X25519 válida, e a recusa da chave de um computador (a deste ou uma que o cofre lista em `computadores.json`, fora a de recuperação) acontece ao abrir o cofre, antes de pedir aprovação, com a mensagem "esta é a chave de um computador, não a chave de recuperação". A mesma conferência vale para o caminho do arquivo.
- **§33.6, descarte:** além do fim da ação, a chave colada é zerada quando o setup termina sem entregá-la, quando o passo é enviado de novo e quando a home do setup fecha sem ter começado a ação.
- **§33.4, ordem:** as partes são lidas na ordem em que chegam; um `.env` antes da senha faz a senha ser recusada, e um `.age` antes da senha é recusado na hora, pedindo a senha no campo de cima. O `.age` enviado entra como "original" na tela Feito (§31.5), com Apagar, se ainda estiver em Downloads.
- **§33.3, formato:** a senha usa o base32 de Crockford em minúsculas (32 símbolos, sem i, l, o e u): 20 símbolos de 5 bits, em 4 grupos de 5.
- **§33.5, apagar:** "Apagar a chave anterior" apaga de uma vez todas as chaves anteriores desta instalação achadas em Downloads e na pasta pessoal; um arquivo com a chave atual e uma anterior juntas não é apagado. Ao abrir o cofre em "Perdi meu computador", só a chave nova (quando trocada) é registrada; a chave usada para abrir nunca vira "anterior".

## 34. Desinstalar num pedido só

> Status: **aprovado em 20/12/2026** (decisões 76 e 77 conforme a recomendação). Issue [#25](https://github.com/americofreitasjr/envguard/issues/25). Atritos 7, 40 e 42. Telas na página "#25 · Desinstalar num pedido só" do Figma.

### 34.1 Uma aprovação para desinstalar e tirar o acesso

- Com "Tirar também o acesso deste computador do cofre" marcado, a desinstalação vira **um pedido só**: "Desinstalar o EnvGuard deste computador e tirar o acesso dele ao cofre". A página de aprovação mostra as duas ações, o final da chave e os arquivos do cofre que serão recifrados.
- É uma operação declarada, amarrada ao nonce e ao hash do pedido (G1, G2): um clique aprova exatamente isso. **Autenticação completa sempre** (código, passkey ou login): a janela sem novo código não vale, e a confirmação sem código é recusada (doc 01 §10.7). A auditoria grava um `requested`, um `approved`, `reencrypted` e `uninstalled` com o mesmo pedido (G4) (decisão 76).
- **Ordem:** recifrar sem a chave → tirar o nome do computador → enviar ao repositório → só então remover.
- Aprova na mesma janela (§29.2); a página de resultado aparece nela.

### 34.2 Se o envio falhar, nada muda

- Hoje, se o envio falha depois da retirada, os arquivos locais do cofre já foram recifrados sem a chave deste computador, e ele fica instalado sem abrir o cofre.
- Passa a ser, tudo pela fila do git:
  - antes de recifrar, a fila guarda o HEAD do cofre;
  - se o envio falhar, faz um fetch e confere o repositório: se ele **já tem** a retirada (o servidor aceitou e a resposta se perdeu), a retirada fica, e só a remoção do programa não acontece ("O acesso deste computador foi tirado, mas o EnvGuard não foi removido; desinstale de novo para terminar.");
  - se não tem, volta ao HEAD guardado **só se** todos os commits depois dele forem da retirada (recifrar, nome do computador e a junção da sincronização); com outro commit no meio (por exemplo, um `run` no terminal), não mexe e avisa;
  - voltando, grava um evento `reverted` ligado ao mesmo pedido (G4) e diz: "O acesso deste computador não foi tirado e nada foi removido: o repositório do cofre não respondeu. Confira a conexão e desinstale de novo." (decisão 77)

### 34.3 Remover todos os hooks

- Com dois ou mais projetos com hook, a seção ganha **Remover todos os hooks** (sem aprovação, como o "Remover hook" de cada linha).
- Resultado: "3 hooks removidos." e, se houver, "Não foi possível: <pasta>: <motivo>".
- Texto: "O hook impede o commit de um .env por engano; sem ele, essa proteção sai."
- Só sai hook com a marca do EnvGuard; o de outra ferramenta fica.

### 34.4 Tirar o acesso também ao remover só o programa

- "Remover só o programa" ganha a mesma caixa, **desmarcada**: "Tirar também o acesso deste computador do cofre". Em "Remover tudo", ela continua marcada.
- Marcada em "só o programa", o texto final diz: "O programa saiu, e este computador não abre mais o cofre. Para voltar, reinstale e, em outro computador, use Cofre → Dar acesso a este computador (a chave dele continua a mesma)."
- **Windows e WSL:** "Fica com você" diz: "O EnvGuard do Windows continua instalado e com acesso ao cofre. Para tirar o acesso dele, desinstale por lá, ou use Cofre → Tirar acesso aqui."
- Sem repositório, a caixa não aparece, e a página diz por quê: "Sem repositório do cofre, não há acesso a tirar de outro lugar."

### 34.5 Testes

T197 a T200 (doc 03).

### 34.6 Decisões (para aprovar)

- **76. Um pedido só para desinstalar e tirar o acesso.** Recomendado: **sim**. Muda a revisão de QA do §11 ("duas aprovações").
- **77. Desfazer a retirada local se o envio falhar.** Recomendado: **sim**.

## 35. Segundo computador e WSL

> Revisado pelo §44 (24/12/2026): no mesmo computador, o Windows configura o WSL com uma aprovação. O que está aqui vale para quem configura o WSL à parte.

> Status: **aprovado em 20/12/2026** (decisões 78 e 79 conforme a recomendação). Issue [#26](https://github.com/americofreitasjr/envguard/issues/26). Atritos 43 e 45. Telas na página "#26 · Segundo computador e WSL" do Figma.

### 35.1 O pedido de acesso sai depois do nome

- No setup do WSL com "Usar o mesmo cofre do Windows", o pedido ao Windows sai no fim do passo 3, depois de a pessoa escolher o nome do computador. O Windows recebe o nome escolhido.

### 35.2 Esperar o acesso e sincronizar sozinho

- O setup segue para a home do WSL na mesma janela (§29.7), no mesmo processo em segundo plano, aberta no Cofre: "**Esperando o acesso do Windows (DEV-2024 · Windows).** Na home do Windows, confira o final da chave e clique em Dar acesso. Esta página continua sozinha."
- Enquanto este computador não lê o cofre, a fila do git sincroniza a cada 5 segundos, por até 10 minutos. Com script, a página se atualiza sozinha. Depois do prazo, fica o botão Sincronizar.
- Quando o acesso chega: "Pronto: este computador já abre o cofre." e, se houver projetos sem pasta aqui, a página vai para Projetos com o **Ligar todas** (§35.3) aberto.
- Ficam: o código do setup do WSL (a conta dele no app) e o do Windows para dar acesso, e nenhuma volta ao WSL depois do setup (decisão 78). Dar acesso continua exigindo o clique e a aprovação no Windows (G1, G2).

### 35.3 Ligar todas

- **Procurar projetos em…** (Projetos, §32.1) sugere a pasta: a primeira que existir entre `~/src`, `~/source`, `~/projetos`, `~/code` e `~/repos`, ou a pasta-mãe das pastas do projeto no outro computador (`C:\Users\ana\source\loja` → `~/source`).
- O resultado é uma lista **projeto → pasta → por quê**:
  - "mesmo repositório" (o remote lido aqui bate com o do projeto): marcado;
  - "mesmo nome da pasta no outro computador" ou "mesmo nome do projeto": **sempre desmarcado** (decisão 79). Esses dados vêm de outras seções do registro, que quem escreve no repositório do cofre pode forjar (R34); a pessoa confere e marca.
- Uma pasta nunca aparece em duas propostas. Valem as recusas do seletor (raiz, pasta pessoal, pasta que contém outros projetos, pasta de outro projeto).
- **Ligar N projetos** grava tudo de uma vez no registro (uma gravação, um commit pela fila), com um evento de auditoria por pasta. Não decifra nada nem pede aprovação, como ligar uma pasta hoje; o `run` continua mostrando projeto, pasta e arquivo na aprovação (R25, R34).
- Vale para qualquer computador novo, não só o WSL.

### 35.4 Testes

T201 a T204 (doc 03).

### 35.5 Decisões (para aprovar)

- **78. Esperar o acesso na home do WSL**, sincronizando sozinho. Recomendado: **sim**. Era o "fora desta entrega" do §20.11.
- **79. Propostas que não vêm do remote lido aqui vêm sempre desmarcadas.** Recomendado: **sim**.

## 36. Renomear arquivo e nome de modelo no envio (issue #28)

> Status: **implementado em 21/12/2026**, a pedido do autor, no teste da rc.13. Telas na página "#28 · Renomear arquivo e nome de modelo no envio" do Figma.

**Origem.** O autor enviou pela home um `.env.example` com segredos de verdade. O arquivo virou `.env.example.enc`, e o `run` sem tag não o achou. Na home não havia como renomear o arquivo: a saída era excluir e enviar de novo.

### 36.1 Renomear…

- **Onde:** na linha do arquivo em Projetos, ao lado de **Trocar tag…**. Aparece só para arquivos no cofre. Um arquivo do modelo antigo, na pasta do projeto, usa antes **Mover para o cofre**.
- **Modal:** "Renomear `<nome>`", com o campo **Nome novo**, já preenchido com o nome atual sem `.enc`. A home acrescenta o `.enc`.
- **Recusa** (o modal reabre com o motivo e o que foi digitado):
  - nome inválido (vazio, com `/` ou `\`, ou com mais de 120 caracteres);
  - nome de modelo (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`): "esse nome é de arquivo modelo, que o EnvGuard trata como exemplo sem segredos; escolha outro, como .env";
  - nome que o projeto já tem: "o projeto já tem `<nome>`; escolha outro nome". Nunca sobrescreve.
- **Efeito:**
  - o arquivo muda de nome no cofre, com o conteúdo cifrado e a tag iguais;
  - há um commit no cofre ("renomear") e envio ao repositório pela fila;
  - a auditoria registra `rename` com o caminho, o nome antigo e o novo;
  - se o arquivo era o padrão do projeto (ou da pasta, sem registro), o padrão passa para o nome novo.
- **Aprovação:** não pede, como Trocar tag (decisão 15) e Usar como padrão (§22.4), porque não revela valores. A aprovação do `run` continua mostrando o arquivo usado. Se o padrão mudou de nome, ela mostra o aviso de padrão trocado desde o último uso.
- **Mensagem:** "`<antigo>` agora se chama `<novo>`." Quando o nome novo é `.env.enc`, acrescenta: "envguard run -- <comando>, sem tag, usa este arquivo."

### 36.2 Nome de modelo no envio

- Na tela **Conferir: tag e projeto**, um arquivo com nome de modelo ganha o aviso "**.env.example é nome de arquivo modelo.** Se tem segredos, guarde com outro nome." e o campo **Guardar como**.
- O campo vem preenchido com `.env`. Vazio, o arquivo fica com o nome enviado, como a pessoa decidiu.
- O nome vale quando o arquivo vai para um projeto. Sem projeto, o arquivo fica em A organizar com o nome enviado e, depois de ligado, usa **Renomear…**.
- Um nome inválido ou outro nome de modelo é recusado na própria linha, antes de guardar.

### 36.3 Testes

T210 a T212 (doc 03).

### 36.4 Decisões

- **80. Renomear sem aprovação**, como Trocar tag. Adotado.
- **81. Guardar como `.env` por padrão** para nome de modelo no envio, com o campo editável. Adotado.

## 37. Arquivo que troca variáveis do sistema (issue #29)

> Status: **implementado em 21/12/2026**, a pedido do autor, no teste da rc.13. A tela é o aviso na aprovação, no mesmo formato do aviso de padrão trocado (§22.4); não foi desenhada à parte no Figma.

**Origem.** Um `envguard run prd -- tsx watch …` falhou com erro de sintaxe do Node 12. O `run` acrescenta as variáveis do arquivo ao ambiente do terminal, e as do arquivo vencem. Um `PATH` dentro do arquivo troca qual programa roda, sem aviso.

### 37.1 O que muda

- **Variáveis do sistema:** `PATH`, `PATHEXT`, `COMSPEC`, `HOME`, `SHELL`, `BASH_ENV`, `ENV`, `NODE_OPTIONS`, `NODE_PATH`, `PYTHONPATH`, `PYTHONHOME`, `PYTHONSTARTUP`, `RUBYOPT`, `RUBYLIB`, `PERL5OPT`, `PERL5LIB`, `JAVA_TOOL_OPTIONS`, `_JAVA_OPTIONS` e as que começam com `LD_` ou `DYLD_`. No Windows a comparação ignora maiúsculas, como o sistema.
- **No terminal**, antes da aprovação: "EnvGuard: prd.env.enc troca PATH do terminal; o comando vai usar o valor do arquivo."
- **Na aprovação**: "**Este arquivo troca `PATH` do terminal.** O comando vai usar o valor do arquivo, e isso pode mudar qual programa roda (por exemplo, outra versão do Node). Se não esperava, clique em Negar e tire a variável do arquivo."
- **No pedido**: os nomes entram em `system_vars`, que faz parte do hash aprovado e da auditoria.
- Só os nomes, nunca os valores. O aviso não bloqueia: trocar `NODE_OPTIONS` de propósito continua possível.
- Vale para o `run`. O `edit` não executa nada e não avisa.

### 37.2 Testes

T213 (doc 03).

### 37.3 Decisões

- **82. Avisar sem bloquear.** Adotado. Bloquear quebraria quem usa `NODE_OPTIONS` de propósito; o aviso na aprovação deixa negar.

## 38. Correções do teste da rc.14 (21/12/2026)

O teste da rc.14 em ambiente isolado (três áreas, dados fictícios) achou três erros e vários textos. Os atritos foram para o `docs/atritos.md`.

- **Proteger com `.env` antigo no segundo computador.** O plano agora diz quantas variáveis do `.env` da pasta são novas e quantas substituem valores do cofre, pelos nomes (que não são cifrados), antes de qualquer mudança. Com substituição, o modal mostra os nomes e uma caixa a marcar; sem ela, a home recusa ("o .env desta pasta troca o valor de NEXT_PUBLIC_API no cofre; marque a troca para continuar, ou apague o .env antigo desta pasta"). Continua sem aprovação: cifrar não revela nada (T216).
- **Renomear o `.env.enc` sem padrão marcado.** Sem padrão marcado, o `.env.enc` é o padrão por si; ao renomeá-lo, o nome novo passa a ser o padrão marcado e `envguard run` sem tag continua funcionando (§36.1, T215).
- **Nome do computador na aprovação só com clique.** A página da aprovação sem novo código diz o nome dado no setup, como as outras (T214).
- **Textos.** Desinstalar negado diz "Negado. Nada foi removido; o EnvGuard continua instalado." (§29.4); a troca da chave de recuperação diz o mesmo nos três lugares (§33.5); a exportação cifrada manda reimportar pela home (decisão 73), com `age -d` como alternativa; a Auditoria diz "clique, sem novo código" e não mostra os argumentos internos nem o git do projeto nas operações da home; o comando "Para usar" põe aspas no nome com espaço; o erro do "Guardar como" fica embaixo do campo; o commit do cofre de um arquivo renomeado diz "renomear a → b"; mensagens de erro começam com maiúscula; `run` na raiz diz "a raiz do sistema" e, numa pasta vazia, manda criar o `.env` antes do `init`; a ajuda do `init` não promete escolher a tag no modal.

## 39. App EnvGuard: janela própria nos três sistemas, aprovação simples e celular (issues #27 e #19)

Proposta de 21/12/2026, a partir do spike S13 (`docs/spikes/S13-wails.md`) e de duas impressões do autor. **Aprovada pelo autor em 21/12/2026 (decisões 80–85).** Revisa três decisões do doc `02`: "sem app desktop", "sem servidor" e "aprovação na página local". Riscos novos R39–R41 no doc 01; testes T219–T236 no doc 03.

### 39.1 Não existe mais "home": existe o app

- Para quem usa, o EnvGuard é **um app**. A palavra "home" sai de todo texto que a pessoa vê (páginas, terminal, avisos, manual, site). No lugar dela, vale "o EnvGuard" ou o nome da tela ("Início", "Projetos", "Cofre", "Configuração").
  - Exemplos: "Voltando à home…" vira "Voltando ao EnvGuard…"; "a home já estava aberta; abri de novo" vira "o EnvGuard já estava aberto; trouxe a janela para a frente"; "Para fechar por aqui: envguard home --fechar" vira "Para fechar pelo terminal: envguard --fechar".
- `envguard` sem argumentos abre o app, como hoje. O comando explícito passa a ser `envguard app` (e `envguard app --fechar`, também como `envguard --fechar`). `envguard home` sai de vez, sem período de aviso, porque o EnvGuard está em beta (decisão do autor, 21/12/2026); quem digitar recebe "comando desconhecido" com a sugestão `envguard app`. Scripts, atalhos e o instalador passam a chamar `envguard app`.
- O glossário do doc 06 troca "home" por "app". O `TestNoJargonInUserText` passa a recusar "home" (com exceção de caminhos como `/home/...`).
- **Notas de implementação (21/12/2026):** `envguard app` é o comando; `envguard --fechar` também fecha. `home` ainda é aceito só quando não vem de uma pessoa: o atalho sem terminal de uma versão anterior (`envguardw.exe home`, `wslg … home --janela`) e a versão anterior que passa a vez depois de atualizar (`home --janela --seguir-atualizacao`). Os atalhos passam a gravar `app`, e o EnvGuard refaz sozinho, ao abrir, o atalho que ainda chama `home`. O arquivo de registro continua `home.log` (é um caminho). Telas do manual com "home" no nome do arquivo ficam como estão até serem refeitas.

### 39.2 Janela própria com Wails (Windows, Linux e macOS)

- **O que muda:** a janela do EnvGuard deixa de ser o Edge/Chrome em modo app (§18) e passa a ser uma janela própria, feita com o Wails v2 (WebView2 no Windows, WebKit no macOS, WebKitGTK no Linux). A página continua a mesma, servida em `127.0.0.1` com token (§18, §27); a janela só a mostra.
- **Sem ponte com o Go:** o app não expõe nenhuma função do Go às páginas. O que a página faz continua indo por HTTP para o servidor local, como hoje. O programa fala com a janela só pelo lado dele (título, trazer para a frente, fechar, abrir outra página).
- **Navegação presa:** a janela só abre `http://127.0.0.1:<porta do EnvGuard>/…`. Qualquer outro endereço (links externos, documentação, GitHub) abre no navegador padrão.
- **Uma janela por instalação.** Abrir o EnvGuard de novo traz a janela para a frente. Fechar a janela encerra o app, como hoje (§27.7).
- **Páginas de aprovação:** abrem na mesma janela quando a operação começou nela (§27.3). As que vêm do terminal (`run`, `edit`) abrem numa janela pequena própria, que **fecha sozinha** depois de aprovar ou negar (S13: `window.close()` não fecha no Wails; quem fecha é o programa).
- **Sem a janela:** se o sistema não tem o motor da janela (Linux sem `webkit2gtk`), o EnvGuard abre no navegador padrão e diz por quê, com o comando para instalar.
- **Build (decisão 86):** a janela é um **programa à parte**, `envguard-janela` (`envguard-janela.exe` no Windows), instalado ao lado do `envguard`, nos três sistemas. O `envguard` e o `envguardw.exe` continuam sem CGO e sem o Wails, e rodam onde rodam hoje (CI, servidores, WSL sem as bibliotecas gráficas). O `envguard` usa o programa da janela quando ele existe e funciona; sem ele, a janela do Edge/Chrome (§18) e, por último, o navegador padrão. O programa da janela é compilado um por sistema: Windows sem CGO, Linux e macOS com CGO, nas máquinas de cada sistema na CI. Ele fica num módulo Go próprio (`janela/`), para a dependência do Wails não entrar no `envguard`.
- **Instalador:** no Linux, confere `libwebkit2gtk-4.1` e avisa com o comando para instalar; não instala sozinho.
- **Notas de implementação (22/12/2026):** o programa da janela está em `janela/main.go` (módulo próprio, Wails v2.17.4, compilado por `scripts/build-janela.sh` com as tags `desktop,production` e, no Linux, `webkit2_41`); as regras que dá para testar sem janela estão em `internal/appwindow/janela.go`. Fica assim:
  - **Ordem:** o `envguard` procura `envguard-janela` (ou `envguard-rc-janela`) na pasta dele; sem ele, ou se ele não abrir (no Linux, sem a WebKitGTK), vale o §18 (Edge/Chrome e, por último, o navegador padrão). No WSL o programa da janela não é usado (§39.3).
  - **Endereços:** a janela abre `http` em `127.0.0.1` **ou `localhost`** com porta, e não só a porta do app: a aprovação que começa no app (§27.3) e a página da passkey (§21, em `localhost`) usam outras portas. Endereços de fora são recusados na partida. O Wails v2 não deixa desviar a navegação para o navegador; como as páginas não têm links externos, o único caminho para fora é o login do Google, e ele é desviado pelo servidor: a janela abre o endereço com `?janela=1`, a página responde com um cookie de marca (`envguard_janela`, sem valor secreto, só muda onde o login abre), e o servidor, ao ver a marca, abre o login no navegador padrão. Na configuração (setup), a configuração continua naquela página do navegador.
  - **Uma janela por servidor de página:** o Wails `SingleInstanceLock` com a porta do endereço; abrir o app de novo traz a janela para a frente.
  - **Fechar:** a janela confere a porta da página a cada segundo e fecha duas conferências depois de o servidor parar. Isso fecha a janela da aprovação depois da decisão e a do app quando ele fecha pelo terminal.
  - **O app acompanha a janela** por arquivos `janela-<pid>.pid` numa pasta ao lado do perfil do §18 (no Windows, o arquivo fica aberto e não pode ser apagado; no Linux e no macOS, conta o processo vivo). **Limpar a janela** apaga essa pasta também.
  - **Distribuição:** o release traz `envguard-janela-<sistema>-<arquitetura>`, no `SHA256SUMS` assinado. O Windows é compilado no job do release; Linux e macOS, no job `janela`, na máquina de cada sistema. Se uma máquina faltar, o release sai sem a janela daquele sistema. O instalador, a atualização pelo app e a desinstalação cuidam do programa da janela.
  - **Ícone (27/12/2026):** no Windows, vem dos recursos `janela/icone_windows_<arquitetura>.syso`, feitos por `go run ./cmd/iconesyso` a partir de `janela/icone/`. No Linux, a janela leva o ícone e usa o nome do atalho da instalação dela (`envguard` ou `envguard-rc`), que é como a barra do Ubuntu o acha no Wayland. No macOS falta: sem um `.app`, o Dock mostra o ícone genérico.
  - **Testado no Windows (22/12/2026, daqui pelo WSL):** a janela carrega a página do endereço com a marca e fecha um segundo depois de o servidor parar. Falta o teste do autor (aprovação real, trazer para a frente, Linux e macOS).

### 39.3 WSL: a janela é do Windows

- Com o EnvGuard instalado no Windows, o do WSL **não abre janela**. Ele pede ao app do Windows que mostre a sua página: o app do Windows abre uma janela "EnvGuard · WSL (Ubuntu)" apontando para `127.0.0.1:<porta do WSL>` (a rede espelhada leva o Windows ao WSL; S13 P1b).
- **Como o WSL avisa o Windows:** o app do Windows escuta numa porta fixa de controle (fora da faixa que o Windows reserva para o WSL). O WSL manda o endereço da página (com token), assinado com uma chave que o app do Windows gravou numa pasta que o WSL lê (`\\wsl.localhost` no sentido inverso não serve; a chave fica em `%LOCALAPPDATA%\EnvGuard`, lida pelo WSL em `/mnt/c/...`). O app do Windows só abre endereços `http://127.0.0.1:` com a porta da instalação do WSL que registrou.
- **Sem o app do Windows aberto, ou sem resposta em 3 s:** o terminal diz "Abra o EnvGuard no Windows, ou abra este endereço no navegador: <endereço>" e nunca diz que abriu o que não abriu (atrito de 21/12/2026).
- Nada disso depende da ligação WSL→Windows (`cmd.exe`, `wslview`): a ligação caída de 21/12/2026 deixa de quebrar o EnvGuard.
- **Notas de implementação (22/12/2026):**
  - **Porta:** a de controle do app do Windows (a do `--fechar`, 47713; 47715 no EnvGuard RC), com o caminho `/janela`. A chave fica em `%LOCALAPPDATA%\EnvGuard\janela-wsl` (o WSL lê em `/mnt/c/…`), gravada quando o app do Windows abre e apagada quando ele fecha.
  - **Pedido:** traz a instalação (`wsl:Ubuntu`), o endereço e um desafio novo, assinados com a chave (HMAC-SHA256); a resposta também é assinada e só diz "abri" se a janela abriu. O app do Windows abre só `http` em `127.0.0.1` ou `localhost` com porta, numa janela "EnvGuard · WSL (Ubuntu)".
  - **Qualquer porta local, não só a do app do WSL:** a aprovação que começa no terminal do WSL (`run`, `edit`) tem porta própria, a cada pedido. Quem garante que o pedido é da mesma pessoa é a assinatura, não a porta.
  - **App do Windows fechado:** sem a chave (o app do Windows não está aberto), o WSL faz como antes (Edge do Windows pela ligação WSL→Windows, §18). Assim ninguém precisa deixar o app do Windows aberto para usar o WSL. Com a chave, mas sem resposta em 3 s, o terminal mostra o endereço e não diz que abriu.

### 39.4 Página de aprovação: um botão

- **Tela principal:** "Foi você que pediu isto?", uma linha com o que se aprova (por exemplo, "Rodar o anexos-gateway (dev) neste computador"), **um botão** com o método padrão ("Aprovar com Windows Hello", "Aprovar com o celular", "Digitar o código do app autenticador") e **Negar**. Os detalhes do pedido continuam recolhidos.
- **"Usar outro método":** link discreto, abaixo dos botões. Leva a uma segunda tela com os métodos configurados que funcionam aqui, cada um com uma linha de explicação. Escolher um faz dele o método deste pedido (não muda o padrão).
- **Padrão indisponível:** se o método padrão não funciona neste computador ou nesta janela (passkey do computador no WSL, celular sem pareamento), a página já abre na lista, com uma linha dizendo por quê.
- **Escolher o padrão:** em Configuração → Como aprovar, entre os métodos configurados. Sem escolha, vale a ordem: passkey do computador, celular, app autenticador, login Google.
- O código do app autenticador continua sendo digitado na própria página; só deixa de aparecer junto dos outros.
- **Notas de implementação (21/12/2026):** a escolha fica em Configuração → Como aprovar (antes "Aprovação"): **Usar como padrão** ao lado de cada passkey (o antigo "Usar como preferida") e ao lado do código do app ou do login Google; o arquivo deste computador ganha `default_method` (vazio = passkey). A lista é a mesma página com `?metodo=lista`, sem script; escolher um método é `?metodo=<método>`. O script da página só abre a lista sozinho quando o padrão é a passkey deste computador e o navegador não a oferece. Sem passkey, a página continua com um método só (o código ou o login), como antes; o celular (§39.5) entra na mesma lista.

### 39.5 Aprovar pelo celular (opcional)

- **O que é:** um método a mais. O pedido chega como aviso no celular; a pessoa toca, vê o que está aprovando e confirma com Face ID ou digital. O celular assina o hash do pedido com uma passkey (WebAuthn), conferida no computador com o `go-webauthn` (como §21).
- **App do celular:** uma página instalada na tela de início (PWA), servida pelo site do projeto, sem loja de aplicativos. No iPhone, só funciona instalada na tela de início (S13).
- **Retransmissor da pessoa:** o caminho de volta, do celular para o computador, passa por um retransmissor na conta da própria pessoa (um worker gratuito da Cloudflare), nunca por um servidor do EnvGuard. A Configuração guia a criação, com o código do worker pronto. O retransmissor guarda cada mensagem por 5 minutos, até 4 KB, aceita envio só da página do EnvGuard e apaga ao entregar.
- **Pareamento:** em Configuração → Como aprovar → Celular, o EnvGuard mostra um QR com o endereço da página, o retransmissor e um desafio aleatório. O celular cria a passkey e a inscrição de aviso e manda de volta pelo retransmissor. O cadastro é uma mudança de configuração e exige aprovação pelo método já configurado (como §21). No celular, o primeiro pareamento tem telas próprias: aberto pelo QR no navegador, ensina a instalar na tela de início; o app instalado lê o QR de novo pela câmera (no iPhone, o app e o Safari não dividem dados), mostra o computador e a conta com o botão "Parear" (passkey e permissão de avisos), espera a aprovação no computador e diz "Celular pareado". Aberto pelo ícone sem pedido, mostra "Nenhum pedido agora".
- **No celular, a tela do pedido** é uma tela de autenticação, centralizada e só com o essencial: o logo do EnvGuard, um cadeado, "Liberar os segredos?" (ou a operação), o projeto em letras grandes, o ambiente e o computador numa linha, o botão "Aprovar" com cadeado (que pede Face ID ou digital) e "Não fui eu". Sem código para comparar (o autor aprovou sem conferir no S13). Se o computador tiver mais de um pedido aberto, o celular mostra todos e a pessoa escolhe.
- **Quando falha:** sem resposta até o pedido expirar, nada é liberado; a página do computador continua aberta e oferece "Usar outro método".
- **Em todo pedido**, o computador também abre a página de aprovação: o celular nunca é o único caminho.
- **Notas de implementação (22/12/2026):**
  - **Pacote `internal/phone`:** cliente do retransmissor (GET busca e apaga; POST com a origem da página), pareamento, envio do aviso (`webpush-go`, aprovado no S13) e conferência das assinaturas com o `go-webauthn`, com o RP `americofreitasjr.github.io` e a origem exata da página. A passkey do celular é de um tipo novo (`app-celular`), separada das passkeys do §21, que são de `localhost`.
  - **App do celular:** `internal/phone/web/` (HTML, CSS, script e *service worker* sem biblioteca, CSP estrita), embutido no binário e publicado pelo workflow de Pages em `/envguard/celular/` (só no `main`; até a v0.7.0-rc.9 o workflow também rodava nas tags `v*`, mas o ambiente `github-pages` só aceita o `main` e nenhuma dessas publicações aconteceu). **R40, diferente do previsto:** em vez de "publicação só por release assinado", o computador compara, antes de parear, cada arquivo publicado com o que está no binário; diferente ou ausente, o pareamento não começa. Com isso, uma versão antiga deixa de parear quando a página publicada muda (aprovar continua funcionando).
  - **Retransmissor:** `internal/phone/relay/worker.js` (substituído pelo `relay/worker.js`, §49), mostrado em Configuração → Como aprovar → Celular com o passo a passo da Cloudflare (nome fixo `envguard-retransmissor`, KV `RELAY`); a pessoa cola só o subdomínio. Aceita POST só da origem da página, guarda 5 minutos, até 4 KB, apaga ao entregar.
  - **Chaves dos avisos:** feitas pelo celular, uma vez, e entregues no pareamento a cada computador (ficam no arquivo do computador, junto do celular). Assim a mesma inscrição serve a vários computadores; elas só mandam avisos a esse celular e não aprovam nada.
  - **Pareamento (a ordem mudou no §45):** a Configuração pede o retransmissor; a aprovação usa o método já configurado (passkey do computador, código ou login, nunca um celular); depois, a página mostra o QR (`rsc.io/qr`, SVG) e o código de 8 caracteres (`<subdomínio> XXXX-XXXX`). O QR leva o endereço da página com o retransmissor e o código depois do `#` (nunca chegam ao site). O celular lê o código, cria a passkey (Face ID ou digital, verificação obrigatória), liga os avisos (dois toques: o iPhone pede um gesto para cada um) e responde; o computador confere e grava. A câmera lê o QR só onde o navegador tem `BarcodeDetector` (Android); no iPhone, digita-se o código, que a tela do Safari mostra antes de instalar.
  - **Aprovação:** com celular pareado, a página de aprovação ganha o método "Celular". O aviso sai quando o celular é o método mostrado (padrão, ou sem passkey neste computador) ou quando a pessoa o escolhe em "Usar outro método"; com a passkey do computador como padrão, o celular não é chamado à toa. A página espera em `…/estado`, que passa a trazer a decisão; o servidor só encerra depois que a página leu a decisão (ou em 3 s). "Não fui eu" nega o pedido ("negado no celular"); uma resposta sem assinatura só pode negar. Aviso que não chega a nenhum celular deixa a página com os outros métodos.
  - **Auditoria:** a aprovação fica como passkey do tipo `app-celular`, com o nome do celular; o pareamento e a remoção como `config` (`phone_added`, `phone_removed`).
  - **Fora desta versão:** a tela de pedidos abertos no celular mostra os que chegaram por aviso; o computador não lista os pedidos para o celular. Testes com iPhone e Android reais e com a Cloudflare de verdade ficam com o autor.

### 39.6 Riscos (doc 01)

- **R39 · Janela própria (§39.2, §39.3).** Uma página carregada na janela pode tentar falar com o programa. Mitigação: nenhuma função do Go exposta; navegação só para a porta da instalação; mensagens de `chrome.webview`/WebKit ignoradas; o pedido do WSL ao app do Windows é assinado e só abre `127.0.0.1` na porta registrada. Residual: um programa que já controla a conta da pessoa (fora do alvo A2+A3).
- **R40 · Página do celular (§39.5).** A página instalada no celular decide o que a pessoa vê antes de assinar; uma página adulterada no site poderia mostrar um pedido e assinar outro. Mitigação: o celular assina o hash do pedido, e o computador só libera se a assinatura bate com o pedido aberto; a página mostra o que veio do computador, e a assinatura cobre exatamente esse hash; antes de parear, o computador compara a página publicada com a cópia embutida no binário (notas do §39.5). Residual: quem aprova sem ler (como R28).
- **R41 · Retransmissor (§39.5).** Fica na conta da pessoa, fora do controle do EnvGuard. Mitigação: só carrega inscrição de aviso e assinaturas, nunca valor; não consegue aprovar (não tem a passkey); se atrasa ou perde, o pedido expira e nada é liberado. Residual: o serviço do retransmissor sabe quando a pessoa aprova algo.

### 39.7 Testes (doc 03)

- **T219–T221 (§39.1):** nenhum texto para o usuário contém "home" (teste de jargão); `envguard app` abre e `envguard app --fechar` fecha; `envguard home` é recusado com a sugestão `envguard app`.
- **T222–T227 (§39.2):** a janela abre a página da instalação; links externos vão para o navegador; nenhuma função do Go aparece na página; abrir de novo traz a janela para a frente; fechar encerra; a janela de aprovação fecha sozinha; sem `webkit2gtk`, abre no navegador e explica.
- **T228–T230 (§39.3):** pedido assinado do WSL abre a janela do WSL; pedido sem assinatura ou com outra porta é recusado; sem o app do Windows, o terminal mostra o endereço e não diz que abriu.
- **T231–T233 (§39.4):** a página mostra só o método padrão; "Usar outro método" lista os configurados; padrão indisponível abre na lista.
- **T234–T237 (§39.5):** pareamento só com aprovação; assinatura de outro pedido é recusada; sem resposta, o pedido expira e nada é liberado; a página do celular publicada é a desta versão.

### 39.8 Decisões (aprovadas em 21/12/2026)

- **80.** "home" sai dos textos; o EnvGuard é um app; o comando vira `envguard app` e `envguard home` sai de vez, sem aviso, por ser beta (§39.1, decisão do autor). Recomendado: **sim**.
- **81.** Janela própria com Wails nos três sistemas, sem ponte com o Go (§39.2). Aprovado pelo autor no S13; falta aprovar os detalhes.
- **82.** O WSL pede a janela ao app do Windows por uma porta de controle assinada (§39.3). Recomendado: **sim**.
- **83.** Página de aprovação com um botão e "Usar outro método"; padrão escolhido na Configuração (§39.4). Recomendado: **sim**.
- **84.** Celular como método opcional, com retransmissor na conta da pessoa e página publicada pelo projeto (§39.5). Aprovado pelo autor no S13; falta aprovar os detalhes.
- **86.** A janela fica num programa à parte (`envguard-janela`) nos três sistemas, e não dentro do `envguard`: no Linux, um executável com a janela não abre sem a WebKitGTK, e o `envguard` precisa continuar rodando em CI, servidores e WSL (§39.2). Aprovado pelo autor em 22/12/2026.
- **85.** Ordem da leva: textos (§39.1) e página de aprovação (§39.4) primeiro, porque não dependem do Wails; depois janela (§39.2) e WSL (§39.3); celular por último (§39.5).

### 39.9 Telas

Página `#27 · App EnvGuard: janela própria, aprovação simples e celular` no Figma (desenhada em 21/12/2026): app com a janela própria; página de aprovação com um botão; "Usar outro método"; Configuração → Como aprovar (padrão e celular, com QR); tela do pedido no celular; telas do primeiro pareamento no celular.

## 40. Celular sem atrito: o app lê o QR e o celular entra no setup (issue #32)

Achado do autor no teste da rc.16: o setup dizia "Escaneie o código com o app do seu celular" (o app autenticador); ele abriu o app do EnvGuard no celular, que só pareava, e usou a câmera do iPhone, que abriu o app Senhas. Pedido: o app do celular oferece **Ler o QR** e resolve o resto, sem curva de aprendizado; o celular pode ser o método já no setup.

### 40.1 Jornada simulada (pessoa nova, Windows e iPhone)

Feita por escrito antes das telas, procurando o que a pessoa faria por instinto, nomes que colidem, prazos que vencem no meio e becos sem saída. Cada atrito achado vira uma regra das seções seguintes (entre colchetes).

1. Instala no Windows; o setup abre na janela do EnvGuard. "Como você vai aprovar": **Celular** (recomendado), **App autenticador**, **Login Google**. Escolhe Celular.
2. O setup pede o retransmissor. *Atrito:* nas versões de teste, criar o worker na Cloudflare. Aceito nas RCs; some na versão final com o retransmissor comum (decisão 88) [§40.4].
3. O setup mostra o QR: "Aponte a câmera do celular". A pessoa ainda não tem o app: a câmera do iPhone abre o Safari na página do EnvGuard, que ensina a instalar. *Atrito:* depois de instalar, ela precisa ler o QR de novo, agora pelo app (o Safari e o app não dividem dados no iPhone). A página do Safari diz isso com clareza: "Abra o EnvGuard pelo ícone novo e toque em **Ler o QR**. O QR continua na tela do computador." [§40.2]
4. Instalar e voltar leva minutos. *Atrito:* o código vencia em 5 minutos e a pessoa voltaria a um QR morto. O computador troca o QR sozinho antes de vencer, enquanto espera, sem a pessoa fazer nada [§40.3].
5. Abre o app pelo ícone: a tela inicial tem um botão só, **Ler o QR**. A câmera abre dentro do app; ao ler, vai direto para "Parear com NOTE-ANA?". *Atrito evitado:* nada de digitar retransmissor ou código; "Digitar o código" fica como link pequeno, para câmera negada [§40.2].
6. **Parear** pede Face ID; em seguida, **Ligar os avisos** pede a permissão de avisos (o iPhone exige um toque para cada uma). A tela mostra os dois passos com marca de feito, para não parecer que travou [§40.2].
7. O computador diz "Celular pareado" e segue para o passo 2 do setup, sem clique.
8. Primeiro `envguard run`: chega o aviso; tocar abre o app no pedido; **Aprovar** com Face ID; o terminal segue. *Atrito:* se o aviso não chegar (modo foco, avisos desligados), com o celular como único método não há "outro método" na página. Regras: a página do computador tem **Mandar de novo**; abrir o app pelo ícone mostra o pedido mesmo sem aviso, porque o computador também o deixa no retransmissor, num tópico do celular [§40.3].
9. Segundo computador (ou o WSL): o app já pareado mostra "Nenhum pedido agora" com **Parear outro computador**, que abre a câmera direto.
10. Celular perdido, sendo o único método: a chave de recuperação abre os segredos; o Início sugere, logo depois do setup, cadastrar também a passkey deste computador como reserva [§40.3].
11. *Colisão de nomes:* "app do celular" passa a ser só o app do EnvGuard; o código de 6 dígitos é sempre "app autenticador", com exemplos (Google Authenticator, Microsoft Authenticator, Senhas do iPhone) [§40.3].

### 40.2 O app do celular lê o QR

- **Tela inicial sem pareamento:** o logo, "Parear com o computador", um botão **Ler o QR** e, embaixo, o link **Digitar o código**.
- **Ler o QR:** a câmera abre em tela cheia dentro do app, com uma moldura e **Cancelar**. O leitor de QR é uma biblioteca em JavaScript embutida na página (jsQR, Apache-2.0), também no iPhone, onde a página não tem leitor próprio; onde houver `BarcodeDetector`, ele é usado primeiro. O QR traz o endereço da página com o retransmissor e o código depois do `#`; o app só aceita QR desse endereço.
- **Câmera negada:** "Sem acesso à câmera. Permita em Ajustes → EnvGuard, ou digite o código." e os campos aparecem.
- **Pareamento:** "Parear com NOTE-ANA?" com dois passos numerados, **1 · Criar a chave (Face ID)** e **2 · Ligar os avisos**; cada um fica com marca de feito; o botão muda de "Parear" para "Ligar os avisos".
- **Safari (antes de instalar):** "Instale o EnvGuard na tela de início" com os passos do iPhone e do Android e, no fim, "Depois, abra o EnvGuard pelo ícone novo e toque em **Ler o QR**. O QR continua na tela do computador." O código digitável aparece menor, como alternativa.

### 40.3 O celular no setup e o que muda no computador

- **Setup, passo 1:** três opções, nesta ordem: **Celular** (Recomendado: "O pedido chega como aviso no celular; você aprova com o rosto ou a digital."), **App autenticador** ("Código de 6 dígitos de um app como Google Authenticator, Microsoft Authenticator ou Senhas do iPhone.") e **Login Google**.
- **Celular no setup:** campo **Retransmissor** (com o mesmo passo a passo da Configuração, recolhido) e **Continuar**; depois, a tela do QR, igual à da Configuração, que espera o celular e segue sozinha. O setup é a primeira configuração, então o pareamento não pede aprovação (como o cadastro do código no setup de hoje).
- **Método "celular":** o arquivo do computador guarda o método `celular`. A aprovação é a página com o celular; mudanças de configuração, que sempre autenticam, aceitam o celular (é uma passkey com verificação do usuário). Sem passkey e sem outro celular, a página não tem "Usar outro método"; tem **Mandar de novo**.
- **QR que não vence:** enquanto a tela do QR estiver aberta, o computador gera outro código um pouco antes de o atual vencer e troca o QR na tela; o código lido e ainda não respondido continua valendo até o fim dos 5 minutos dele.
- **Pedido sem aviso:** além do aviso, o computador deixa o pedido no retransmissor, num tópico de cada celular (derivado do ID da passkey dele, sem dado da pessoa); o app, ao abrir, busca nesse tópico. O pedido continua só com operação, projeto, ambiente e computador.
- **Reserva:** com o celular como único método, o Início mostra "Se perder o celular, só a chave de recuperação abre os segredos. Cadastre também a passkey deste computador." com **Cadastrar** (aprovado pelo celular).
- **Textos:** "app do celular" deixa de ser usado para o app autenticador em todo o produto; `TestNoJargonInUserText` passa a conferir.

### 40.4 Retransmissor

Decisão do autor (22/12/2026): nas versões de teste, cada pessoa usa o seu retransmissor, criado na Cloudflare pelo passo a passo; antes da versão final, o EnvGuard passa a usar um retransmissor comum a todos os usuários, e o campo some do setup e da Configuração (fica em "Avançado", para quem quiser o próprio). Revisa "sem servidor" só para o retransmissor, que não guarda valor nem aprova (R41). Especificado à parte, antes da saída do beta.

### 40.5 Riscos (doc 01)

- **R40** passa a incluir o leitor de QR embutido: é um arquivo da página como os outros e entra na conferência do pareamento.
- **R42 · Celular como único método.** Perder o celular, ou o retransmissor fora do ar, impede aprovar. Mitigação: chave de recuperação obrigatória no setup; sugestão de reserva (passkey deste computador ou outro celular); **Mandar de novo** e o pedido buscado pelo app quando o aviso falha. Residual: sem reserva, celular perdido exige a chave de recuperação.
- **R43 · Pedido no tópico do celular.** Quem souber o tópico lê operação, projeto, ambiente e nome do computador (nunca valores) por até 5 minutos. Mitigação: tópico derivado do ID da passkey (que só o computador e o celular conhecem), mensagem apagada ao ser lida.

### 40.6 Testes (doc 03)

- **T238:** o app só aceita QR com o endereço da página e extrai retransmissor e código; o leitor está entre os arquivos conferidos no pareamento.
- **T239:** o setup com Celular pareia sem aprovação prévia, grava o método `celular` e segue para o passo 2; sem o celular, o setup não avança.
- **T240:** com o método `celular`, `run` e mudanças de configuração são aprovados pelo celular; a página tem **Mandar de novo** e não tem "Usar outro método" sem outra opção.
- **T241:** a tela do QR troca o código antes de vencer; um código lido continua valendo até o fim dos seus 5 minutos.
- **T242:** o pedido fica no tópico do celular e é apagado ao ser lido; o app mostra pedido aberto sem aviso.
- **T243:** nenhum texto chama o app autenticador de "app do celular".

### 40.7 Decisões

- **87.** O app do celular lê o QR com um leitor embutido (jsQR), e Ler o QR é o botão principal. Recomendado: **sim**.
- **88.** Retransmissor comum a todos antes da versão final; nas RCs, o de cada pessoa (§40.4). **Decidido pelo autor em 22/12/2026.**
- **89.** Celular como método do setup, recomendado, com o código e o Google como opções (§40.3). Recomendado: **sim**.
- **90.** O computador deixa o pedido também no tópico do celular, para o app achar sem aviso (§40.3). Recomendado: **sim**.

### 40.8 Telas

Página `#32 · Celular sem atrito: o app lê o QR e o celular entra no setup` no Figma.

### 40.9 Notas de implementação (22/12/2026)

Aprovado pelo autor e implementado em 22/12/2026.

- **Leitor de QR:** `internal/phone/web/jsqr.js` é o `dist/jsQR.js` do pacote npm `jsqr@1.4.0`, sem mudança, com um cabeçalho que diz a origem e a integridade (sha512 do pacote); a licença vai em `jsqr-LICENSE.txt`. Baixado com a autorização do autor. Conferido: só usa `evaluateAt`, sem `eval`, rede ou `Function`; e decodifica o QR que o computador desenha (`rsc.io/qr`) com o endereço completo. O app usa `BarcodeDetector` onde houver e o jsQR nos quadros do vídeo, num `canvas`, onde não houver (iPhone). O tamanho da página cresce cerca de 257 KB.
- **Correção do #27:** a câmera dentro do app estava desenhada no #27, mas a implementação dependia de `BarcodeDetector` e ficava escondida no iPhone; o início sem pareamento mostrava "Nenhum pedido agora". Agora **Ler o QR** é o botão principal, e o app sem pareamento abre em "Parear com o computador".
- **QR que se renova:** `phone.Pair` faz um código novo 45 s antes do atual vencer (`Renew` nos testes) e continua esperando cada código mostrado até o fim dos seus 5 minutos; o primeiro celular que confere é salvo uma vez. A página da Configuração e a do setup pedem `…/estado`, que traz o QR como tamanho e caminho do SVG (`{"qr":{"n","d"}}`), e o script redesenha só com `setAttribute`, depois de conferir que o caminho tem só números e `M h v z`. A espera da página da Configuração passou de 5 para 15 minutos; a do setup é a da sessão (10 minutos).
- **Tópico do celular:** `phone.PhoneTopic` é `c-` + os 16 primeiros bytes, em hexa, do SHA-256 do ID da passkey do celular; o app calcula o mesmo ao parear e guarda em `envguard.pareados`. `phone.Ask` envia o aviso e deixa o mesmo pedido nesse tópico; o app busca ao abrir e junta com os que vieram por aviso. O pedido conta como enviado se chegou por um dos dois caminhos.
- **Mandar de novo:** `POST /a/<id>/reenviar` (com o CSRF da página) reenvia aviso e tópico e volta à página com "Mandei de novo.". O canal chega ao `PhoneAsk` pelo contexto.
- **Celular como método:** `keystore.MethodPhone = "celular"`. O setup grava `Method: celular`, o celular, o retransmissor, o `PasskeyUser` e o padrão `celular`, sem segredo de código. `baseReleaser` com esse método é a aprovação só pelo celular (sem as passkeys do computador), e vale para as mudanças de configuração e para cadastrar a passkey de reserva. Remover o único celular é recusado antes de pedir aprovação. Parear outro celular é aprovado pelos celulares já pareados.
- **Setup:** o CSP da página do setup ganhou `connect-src 'self'`, para o script perguntar `…/celular/estado`; com erro no pareamento, a página volta ao passo do retransmissor com o motivo. Antes de parear, o setup confere a página publicada (R40), como a Configuração.
- **Ainda não feito:** as telas do manual e do Figma do Produto; os testes com iPhone, Android e a Cloudflare de verdade, com o autor.

## 41. Chaves SSH: conectar com aprovação, sem a chave em arquivo (issue #33)

> Status: **aprovado pelo autor em 22/12/2026** (decisões 91–100 no §41.9). **Implementado em 22/12/2026** (notas no §41.10). Spike S14 concluído no Linux, no Windows e no macOS.

**Problema.** Quem acessa vários computadores remotos tem vários pares de chaves em `~/.ssh`. Qualquer programa do usuário, inclusive um agente de código, lê e copia a chave privada.

**Objetivo (autor).** Uma maneira simples de usar essas chaves sem deixá-las expostas em pasta.

### 41.1 Jornada simulada (pessoa com três servidores)

1. Abre **Segredos → Chaves SSH**. Vazia: "Guarde aqui as chaves que você usa para acessar outros computadores." com **Adicionar chave**.
2. **Criar uma nova** é a opção recomendada. *Atrito:* o servidor ainda não conhece a chave nova; o EnvGuard a instala usando a antiga [§41.2.1]. Quem prefere manter a chave escolhe **Trazer uma que já uso**: o EnvGuard lista as chaves de `~/.ssh` pelo nome. *Atrito evitado:* não precisa saber o caminho nem o formato. Se a chave tem senha, ela é pedida ali.
3. Informa o servidor. *Atrito:* o endereço já está no `~/.ssh/config`. O EnvGuard sugere os servidores que usam aquela chave, e a pessoa só confere [§41.3].
4. O EnvGuard mostra a identificação do servidor. *Atrito:* ninguém confere uma impressão digital de cabeça. Se o computador já conhece o servidor, a tela diz isso e não pede nada [§41.3].
5. **Testar a conexão** pede uma aprovação e termina em "Conectou".
6. O arquivo continua em `~/.ssh`. *Atrito:* apagar sozinho quebraria o `git` ou o `scp` que usam a mesma chave. O EnvGuard mostra o aviso e oferece **Apagar o arquivo**, sem fazer por conta própria [§41.2].
7. No dia a dia: `envguard ssh servidor-prod`, aprova no celular, e a conexão abre. Sem nome, o comando lista os servidores.
8. Segundo computador: as chaves e os servidores vêm com o cofre. Na primeira conexão, a aprovação avisa que o servidor foi cadastrado em outro computador [§41.3].
9. O servidor foi reinstalado e a identificação mudou: a conexão para antes da aprovação e a tela explica o que conferir [§41.3].

### 41.2 As chaves

- **Criar uma nova** (Ed25519), primeira opção e recomendada: nasce cifrada no cofre e nunca passa por arquivo. Ou **trazer uma que já existe**, no formato OpenSSH ou PEM, com ou sem senha: Ed25519, ECDSA e RSA de 2048 bits ou mais. Chaves de aparelho físico (`sk-`) ficam fora: já não expõem a parte privada.
- **No cofre:** cada chave é um arquivo `ssh/<id>.env.enc`, no mesmo formato cifrado dos projetos. O acesso por computador, a recuperação, a sincronização e a troca de acessos continuam os de hoje. O nome e a chave pública ficam legíveis; a privada, nunca. A senha original é usada uma vez e não é guardada.
- **Nunca sai:** nenhuma tela mostra ou copia a chave privada. **Copiar a chave pública** é livre. Exportar a privada segue as regras do doc 01 §10.8: senha por padrão e autenticação completa.
- **O arquivo original não é apagado sozinho.** Depois de um teste de conexão que deu certo, aparece **Apagar o arquivo**, com o aviso: "O git, o scp e o VS Code deixam de achar esta chave." Enquanto o arquivo existir, a chave leva o selo **Ainda em arquivo**.
- **Chave trazida pode ter sido copiada antes.** A tela diz isso uma vez e oferece **Trocar por uma nova** (§41.2.1).
- **Excluir** pede aprovação e lista os servidores que deixam de conectar.

#### 41.2.1 Levar a chave nova ao servidor

- **Servidor que a pessoa já acessa: Instalar no servidor.** Ela escolhe a chave que usa hoje (em `~/.ssh` ou no cofre). Com uma aprovação, o EnvGuard entra com a antiga e acrescenta a chave pública nova ao `~/.ssh/authorized_keys` do usuário, sem repetir nem mexer nas outras linhas. Outra aprovação testa a entrada com a nova.
- **A chave antiga só sai depois.** Com o teste certo, aparece **Tirar a chave antiga deste servidor**. Pede outra aprovação, entra com a chave **nova** e apaga só a linha daquela chave. Se o teste falhar, nada é removido, e a pessoa continua entrando como antes.
- **Uma chave antiga em vários servidores:** a troca é um servidor por vez. **Apagar o arquivo** avisa em quais servidores cadastrados ela ainda é usada.
- **Servidor novo: Copiar a chave pública**, para colar no painel do provedor ao criar a máquina.
- **Fora da primeira etapa:** instalar entrando com senha e em servidores Windows. Nesses casos, a tela oferece copiar a chave pública.
- A chave pública é validada e o comando remoto é fixo; o nome dado à chave não entra nele.

### 41.3 Os servidores

- **Servidor:** nome, endereço, porta, usuário, chave e identificação (a chave pública do próprio servidor). Uma chave serve a vários servidores.
- **Onde fica:** `ssh.json` no cofre, com a assinatura do computador que gravou, como no §24.3. Um servidor sem assinatura válida não conecta. Um gravado por outro computador é destacado na primeira aprovação neste.
- **Sugestões do `~/.ssh/config`:** só leitura de `Host`, `HostName`, `Port`, `User` e `IdentityFile`. Nada é executado e nada mais é aproveitado.
- **Identificação:** o EnvGuard se conecta sem autenticar, lê a chave do servidor e a compara com o `known_hosts`. Igual: "Este computador já conhece este servidor." Desconhecida: mostra a impressão digital e pede para conferir. Diferente: não deixa salvar.
- **Mudou depois:** a conexão é recusada. Aceitar a nova identificação pede aprovação.

### 41.4 `envguard ssh`

- `envguard ssh <servidor>` abre a sessão. `envguard ssh <servidor> -- <comando>` roda um comando. Sem servidor, lista os nomes.
- **Ordem:** o EnvGuard pede a aprovação, abre um agente SSH próprio, inicia o `ssh` do sistema, assina uma vez, apaga a chave da memória e fecha o agente. A aprovação vem antes do `ssh` porque o servidor derruba um login demorado.
- **O agente só assina se tudo bater com o aprovado:** a identificação do servidor (`session-bind@openssh.com`, conferida pelo agente), a sessão, o usuário e a chave; uma vez, em até 60 segundos, para o processo do `ssh` que ele iniciou.
- **O `ssh` roda isolado:** `-F none`, só o agente do EnvGuard, só a identificação salva, sem repasse de agente e sem reaproveitar conexão. O `~/.ssh/config` não vale aqui, porque pode mandar executar comandos.
- **Requisito:** OpenSSH 8.9 ou mais novo. Se o `ssh` não informar o servidor ao agente, nada é assinado, e a mensagem diz para atualizar o OpenSSH.
- **Sem serviço ligado:** o agente existe só durante o login e não fica em `SSH_AUTH_SOCK`.
- **A janela sem reautenticação** (doc 01 §10.7) não vale para `ssh`.
- **Auditoria:** nome do servidor, nome da chave e resultado. O comando remoto segue a regra do `run`.

### 41.5 Aprovação

- **Título:** "Conectar em servidor-prod como deploy". **Detalhes:** endereço e porta, chave, identificação e "Sessão aberta" ou o comando exato.
- Em sessão aberta: "Quem pediu poderá rodar qualquer comando neste servidor até a conexão fechar."
- O celular mostra o servidor no lugar do projeto e "Conectar por SSH" no lugar da operação.

### 41.6 Telas

- **Menu:** **Projetos** passa a **Segredos**, com as abas **Projetos** e **Chaves SSH**. "Cofre" já é a página do repositório, e "arquivos" confundiria com o `.env`.
- **Chaves SSH:** uma lista por chave, com os servidores dentro, o comando pronto para copiar e **Testar a conexão**.
- Página `#33 · Chaves SSH: conectar com aprovação` no Figma.

### 41.7 Fora da primeira etapa

`git`, `scp`, `sftp`, `rsync` e VS Code; certificados SSH; servidor intermediário e túneis (vieram depois, no §63); outros arquivos (`.pem`, kubeconfig). O `git`, o `scp` e o VS Code são a segunda etapa provável: precisam de um agente que atenda pedidos de programas que o EnvGuard não iniciou.

**A chave do repositório do cofre:** o git do cofre usa as credenciais do próprio git (doc 05 §5). Por isso **Apagar o arquivo** é recusado para uma chave que o git usa para acessar o cofre: sem ela, o cofre não sincroniza e um segundo computador não consegue baixá-lo.

### 41.8 Riscos e testes

Riscos R44–R48 no doc 01; testes T244–T255 no doc 03. Dependência: `golang.org/x/crypto` (`ssh`, `ssh/agent`, `ssh/knownhosts`) passa de indireta a direta. É mantida pela equipe do Go e evita escrever o protocolo e a criptografia à mão.

### 41.9 Decisões (aprovadas em 22/12/2026)

- **91.** O EnvGuard assina e nunca entrega a chave privada ao `ssh` (§41.4). Recomendado: **sim**.
- **92.** Primeira etapa só com `envguard ssh`; `git`, `scp` e VS Code depois (§41.7). Recomendado: **sim**.
- **93.** Menu **Segredos**, com as abas **Projetos** e **Chaves SSH** (§41.6). Recomendado: **sim**.
- **94.** Uma aprovação vale uma conexão, sem a janela sem reautenticação (§41.4). Recomendado: **sim**.
- **95.** O arquivo original só é apagado quando a pessoa pede, depois de testar (§41.2). Recomendado: **sim**.
- **96.** O `~/.ssh/config` só sugere servidores; o `ssh` roda sem ele (§41.3, §41.4). Recomendado: **sim**.
- **97.** Exigir OpenSSH 8.9 ou mais novo, sem modo reduzido (§41.4). Recomendado: **sim**, depois de conferir o Windows no S14.
- **98.** `golang.org/x/crypto` como dependência direta (§41.8). Recomendado: **sim**.
- **99.** Criar a chave no EnvGuard é a opção principal; trazer uma existente é a alternativa (§41.2). Pedido do autor.
- **100.** **Instalar no servidor** usa a chave antiga, testa a nova e só então oferece tirar a antiga (§41.2.1). Recomendado: **sim**.

### 41.10 Notas de implementação (22/12/2026)

- **Pacotes:** `internal/sshkeys` (chaves, `ssh.json`, agente, conexão), `internal/cli/ssh.go` e `sshhome.go` (comando e ações), `internal/homepage/ssh.go` e `ssh.html` (telas).
- **Trazer uma chave** lista só as da pasta `.ssh`. Uma chave guardada em outra pasta precisa ser copiada para lá.
- **Sem aprovação:** criar e trazer uma chave, cadastrar, editar e remover um servidor, porque nada é revelado nem usado. **Com aprovação completa:** conectar, testar, instalar, tirar a antiga, aceitar outra identificação, exportar e excluir a chave.
- **Editar um servidor** não aceita outra identificação para o mesmo endereço: isso só passa pela aprovação.
- **"Conectou" e a troca em andamento** saem da auditoria deste computador; não há estado novo. Se a auditoria for apagada, é preciso testar de novo antes de apagar o arquivo.
- **Uma chave SSH nunca vai para `run` nem para `edit`**, mesmo que o arquivo cifrado seja copiado para um projeto: o valor leva uma marca. A exportação entrega a chave sem a marca, na variável `SSH_PRIVATE_KEY`.
- **Uma aprovação negada** termina com o código 3, como no `run`; os outros são os do `ssh`.
- **União no cofre:** `ssh.json` é unido chave a chave e servidor a servidor. Se os dois lados mudaram o mesmo item, fica o deste computador, inteiro.
- **Apagar o arquivo:** na dúvida sobre o git do cofre (por exemplo, `core.sshCommand` próprio), é recusado.
- **Comando comprido** aparece cortado no celular, com o aviso de vê-lo inteiro no computador.

## 42. Atalho `eg` no terminal (issue #34)

> Status: **pedido pelo autor e implementado em 22/12/2026.**

- **O que é:** `eg` faz o mesmo que `envguard`. Na instalação de teste, `eg-rc` faz o mesmo que `envguard-rc`.
- **Só com o nome livre:** se já houver um comando `eg`, na pasta da instalação ou no PATH, o instalador não cria o atalho, não mexe no outro e avisa. O instalador não vê apelidos (`alias`) do terminal; um apelido `eg` continua valendo no lugar do atalho.
- **Linux, WSL e macOS:** um link ao lado do `envguard`, que segue as atualizações. **Windows:** `eg.exe`, cópia do `envguard.exe`, trocada junto na atualização.
- **Desinstalar** tira só o atalho do EnvGuard: o link para ele ou a cópia com o mesmo conteúdo.
- **Fora desta etapa:** Homebrew e Scoop.
- Teste T256 no doc 03.

## 43. Aprovar só pelo celular (issue #35)

> Status: **pedido pelo autor no teste da rc.18, aprovado e implementado em 24/12/2026**, com as decisões 101 a 103 como recomendadas. Falta o teste com o iPhone.

**Problema.** Com o celular como método, cada pedido do terminal abre também uma janela no computador.

- **Caminho feliz:** o terminal diz "pedido enviado ao celular (iPhone da Ana)" e mostra o endereço da página; nenhuma janela abre. Aprovado no celular, o comando segue.
- **A janela abre sozinha** quando o aviso não sai para nenhum celular, ou quando ninguém responde em 20 segundos. Nela continuam **Mandar de novo**, a passkey de reserva e **Negar**.
- **O celular passa a mostrar o que só a janela mostrava.** Sem a janela, aprovar sem ver o comando seria aprovar às cegas: o aviso cifrado leva também o comando e a pasta, e a tela do pedido os mostra. Um comando cortado diz que foi cortado.
- **O retransmissor não recebe o comando.** A cópia do pedido deixada no tópico do celular (§40.3) é legível por quem opera o retransmissor; ela vai sem comando e sem pasta, e o app diz "Veja o comando na janela do computador", com **Aprovar** disponível só depois de a pessoa marcar que conferiu lá.
- **Continua abrindo a janela:** pedidos que começam na janela do EnvGuard (já é a mesma janela) e métodos que não são o celular.
- **Garantias:** a decisão continua sendo a assinatura do celular sobre o hash do pedido inteiro; a janela nunca foi o que aprova.

**Decisões:** 101. Sem janela no caminho feliz: **sim**. 102. Abrir depois de 20 s sem resposta: **sim**. 103. Comando no aviso cifrado, nunca no retransmissor: **sim**.

**Risco R49 · Aprovar sem ver o comando.** Mitigação: comando e pasta no celular; sem eles, conferência na janela. Residual: quem aprova sem ler (como R28).

**Testes:** **T257** caminho feliz não abre janela; sem envio ou sem resposta, abre uma vez. **T258** o aviso leva comando e pasta; o tópico do retransmissor não leva. **T259** o app só libera Aprovar sem o comando depois da conferência.

## 44. WSL como anexo do Windows (issue #36)

> Status: **pedido pelo autor no teste da rc.18, aprovado e implementado em 24/12/2026**, com as decisões 104 a 108 como recomendadas. Falta o teste com o Windows e o WSL de verdade. Revisa a experiência do §20 e do §35: o setup separado do WSL fica como alternativa.

**Problema.** Windows e WSL do mesmo computador pediam duas instalações, dois setups, dois pareamentos e um "Dar acesso".

- **Uma pergunta.** No Início, onde o setup do Windows termina, e em **Configuração → WSL**: "Usar também no WSL?", com as distribuições encontradas (menos as do Docker).
- **Uma aprovação.** A pessoa confere e aprova uma vez, pelo método de sempre. O EnvGuard do Windows instala a mesma versão no WSL, cria lá a chave, dá o acesso ao cofre e leva a configuração.
- **Sempre do Windows para o WSL**, por `wsl.exe`. O caminho inverso (interop) travou nos testes S12 e da rc.18 e não é usado.
- **Cada lado com a própria chave.** A chave do WSL nasce no WSL e não sai de lá; volta só a pública. A chave de recuperação é uma só, a do cofre.
- **O que vai para o WSL**, pela entrada padrão do processo, nunca em arquivo nem em argumento: o método, os celulares pareados e o retransmissor, a configuração do login, o endereço do cofre e a chave pública de recuperação. **O segredo do app autenticador não vai**: num arquivo do WSL, ele aprovaria também no Windows. Com esse método, a tela pede para parear o celular antes.
- **Mudanças seguem juntas.** Remover ou parear um celular no Windows atualiza o WSL. Se o WSL não responder, a Configuração mostra a pendência e **Tentar de novo**: um celular perdido não pode continuar valendo lá em silêncio.
- **Atualizar e desinstalar** no Windows cuidam dos dois lados; o que não der certo no WSL é dito.
- **Cofre:** o WSL usa o repositório privado com o git dele. Sem repositório, ou se o git do WSL não tiver acesso, a tela diz antes da aprovação.
- **Falha no meio:** o acesso só é dado depois que a chave do WSL existe; repetir retoma de onde parou, sem duplicar o computador na lista.

**Decisões:** 104. O Windows conduz tudo: **sim**. 105. Chave própria em cada lado: **sim**. 106. Segredo do autenticador não é copiado: **sim**. 107. Mudanças de celular propagadas, com pendência visível: **sim**. 108. Setup separado do WSL continua para quem só usa o WSL: **sim**.

**Risco R50 · WSL comprometido recebe a configuração.** Ele já podia pedir aprovações; ganha as chaves de aviso, que não aprovam, e o acesso ao cofre que a pessoa aprovou. Mitigação: chave própria, que pode ser tirada; nenhum segredo que aprove é copiado. **Risco R51 · Celular removido que ainda vale no WSL.** Mitigação: propagação e pendência visível. Residual: enquanto o WSL não responder.

**Testes:** **T260** a configuração enviada não tem chave privada do computador nem segredo do autenticador, e vai só pela entrada padrão. **T261** uma aprovação dá o acesso e configura; negar não muda nada. **T262** repetir depois de falhar não duplica o acesso. **T263** remover um celular chega ao WSL ou fica pendente e visível. **T264** distribuições do Docker ficam de fora; sem WSL, nada aparece.

### 44.1 Notas de implementação (24/12/2026)

- **Pacotes:** `internal/wslside` (só o `wsl.exe`: listar, rodar um roteiro, chamar o EnvGuard de lá) e `internal/cli/annex.go` (os dois lados). O comando interno do WSL é `envguard __anexo`.
- **Mensagem assinada.** Cada mensagem ao WSL é assinada com a chave de assinatura do Windows (Ed25519, a mesma do `projetos.json`) e leva um número crescente. Na primeira, o WSL guarda a chave pública; depois, só ela muda a configuração de lá, e uma mensagem antiga ou alterada é recusada.
- **WSL já configurado à parte:** a troca pede também a aprovação do método que ele já tem.
- **Pendência sem estado próprio.** O Windows guarda, por distribuição, o resumo da última configuração enviada e a versão. Se um dos dois difere do atual, está pendente. O envio acontece logo depois da mudança e ao abrir o EnvGuard.
- **Arquivos novos abrem nos dois lados.** O que é protegido num lado recebe também a chave do outro, enquanto ela tiver acesso ao cofre. Tirar o acesso do WSL no Cofre encerra isso.
- **Passkeys não vão:** valem para o navegador e o endereço de cada lado. No WSL, quem aprova é o celular ou o login.
- **Atualizar:** ao abrir, a versão nova do Windows instala a mesma no WSL, pelo instalador daquela versão. Uma versão de desenvolvimento não instala nada lá.
- **Desinstalar no Windows** desinstala também no WSL, do mesmo jeito (só o programa ou tudo, com ou sem tirar o acesso), com a mesma aprovação. O que ficar lá é dito.
- **Só o repositório privado** leva o cofre de um lado ao outro; sem ele, a tela explica antes.

## 45. Parear mostra o QR na hora, e o mesmo celular religa (issue #39)

> Status: **desenho aprovado pelo autor e implementado em 24/12/2026**, no teste da rc.19. Falta o teste com o iPhone. Revisa o §39.5 e o §40 no ponto em que parear pedia aprovação antes do QR.

**Problema.** Apagar o ícone do app no iPhone apaga a lista e a inscrição dos avisos. Para parear de novo, o EnvGuard pedia a aprovação do próprio celular, que não recebia mais nada. Com o celular como único método, a pessoa ficava presa.

- **Parear mostra o QR na hora.** A página do QR não aprova nem salva nada sozinha.
- **O mesmo celular** responde "Sim, é este", liga os avisos e assina com a passkey que já tem. O computador reconhece a passkey e troca só o endereço dos avisos. O nome, a passkey e a quantidade de celulares não mudam.
- **Um celular novo** cria a passkey, e o computador pede a aprovação de sempre, com o nome dele: celular antigo, passkey deste computador, código ou login. Quando a aprovação usa a página de passkey ou de celular, vale também a **chave de recuperação**. Negado ou vencido, nada é salvo, e o app diz.
- **No app:** aviso para não apagar o ícone; **Cancelar** da câmera volta para a tela de antes; um QR antigo guardado não tira da tela quem já está pareado.

**Segurança.**

- **O que o mesmo celular assina** é um resumo próprio (`envguard-religar-1`, o desafio, o retransmissor, o endereço dos avisos e a chave pública deles), nunca o desafio cru. Assim, um QR feito por outro programa não transforma o Face ID em aprovação de um pedido, e ninguém troca o endereço dos avisos no caminho.
- **A oferta do QR leva os nomes** dos celulares pareados, nunca o ID das passkeys: o ID revela o tópico onde ficam os pedidos daquele celular (§40.3). O app usa a passkey que o próprio celular encontra.
- **A aprovação de um celular novo** leva o nome e o resumo da passkey dele: vale para aquele celular, não para qualquer um que leia o QR.
- **Chave de recuperação:** só vale a criada no setup ou trocada com aprovação (`recovery_trusted`). `recovery create --force` e a chave adotada do cofre mudam a chave sem aprovação; aceitas aqui, deixariam um agente parear o próprio celular. Ela é lida em bytes, conferida em memória e apagada; não vai para a tela, a auditoria nem o disco.

**Risco R52 · Parear sem aprovação antes.** No doc 01.

**Testes:** T269 a T274, no doc 03.

### 45.1 Notas de implementação (24/12/2026)

- `release.PhonePairing.Run` serve a página do QR; `App.addPhone` decide entre `relinkPhone` e `approvePhone`. A leitura da chave em bytes saiu do setup para `internal/formkey`.
- O religar entra na auditoria como mudança de configuração (`phone_relinked`), não como aprovação: não abre o tempo sem novo código (UC-25).
- **Instalações anteriores** não têm a marca `recovery_trusted`, e a chave de recuperação não aparece como opção. Trocar a chave pelo EnvGuard, com aprovação, passa a marcar.
- **Limite conhecido:** no mesmo iPhone, escolher "É outro celular" cria uma passkey no lugar da antiga, porque o usuário da passkey é o mesmo. O celular antigo da lista deixa de aprovar e precisa ser removido.

### 45.2 Os dois esperando para sempre (24/12/2026, teste da rc.20)

No teste da rc.20 com o iPhone, o celular ficou em "Esperando o computador" e o computador em "Esperando o celular". O computador descartava calado a resposta que não conferia. A causa no iPhone ainda não foi confirmada; o que ficava calado foi corrigido:

- **Resposta recusada é dita dos dois lados.** O celular recebe o motivo (chave que o computador não conhece, assinatura que não confere, resposta que não se entende) e o que fazer; a tela do QR também diz e continua esperando. O motivo não decide nada: quem decide continua sendo a conferência. O tópico só é conhecido por quem leu o código.
- **Resposta atrasada.** O computador ouve por mais 5 minutos depois do fim do código. Antes, quem lia o QR no fim do prazo respondia para ninguém.
- Com o celular como único método e a passkey perdida, um celular novo não tinha quem o aprovasse: resolvido no §46.

**Testes:** T275 e T276, no doc 03.

## 46. Perdi o celular: voltar a aprovar com a chave de recuperação (issue #40)

> Status: **aprovado e implementado em 24/12/2026** (decisões 109 a 111). Vem do teste da rc.21. Notas no §46.6; conferido pelo autor com o iPhone na rc.22.

**Problema.** Com o celular como único método, quem perde a chave que está nele não aprova mais nada: nem um segredo, nem outro celular, nem a desinstalação. O §45 só ajuda quem ainda tem a chave. No teste, o app criou uma segunda chave para o mesmo computador, e o iPhone apagou a primeira, porque as duas tinham o mesmo usuário (limite do §45.1).

### 46.1 Perdi o celular

Aparece só quando os celulares são o único jeito de aprovar: em **Configuração → Como aprovar → Celular** e na página que espera o celular. Quem tem código, login ou passkey no computador já consegue remover e parear.

1. **Explicação:** o que é preciso (o celular novo e a chave de recuperação) e o que não muda (projetos, segredos, repositório e retransmissor).
2. **Ler o QR** com o celular. Nada é salvo ainda.
3. **Colar a chave de recuperação**, com o nome do celular novo na tela.
4. **Pronto:** o celular aprova. Os celulares antigos saem. A página sugere cadastrar uma reserva.

**O que acontece por baixo.** O EnvGuard cria uma chave nova para este computador. Com a chave de recuperação, abre cada arquivo do cofre, inclui a chave nova e tira a antiga. A configuração continua, com a chave nova e só o celular novo.

**Por que é seguro.** A chave antiga do computador não é usada como prova. Quem não tem a chave de recuperação termina com uma chave nova que não abre nada, então um agente não ganha acesso por aqui: ele só consegue estragar a configuração, o que já podia fazer apagando o arquivo. Por isso esta tela não depende da marca `recovery_trusted` do §45 e funciona nas instalações anteriores.

**Regras.**

- A chave precisa abrir **todos** os arquivos do cofre e das chaves SSH. Se algum não abrir, nada muda e a tela diz quais.
- **Ordem à prova de queda:** primeiro os arquivos passam a abrir com as duas chaves; depois a configuração troca; por último a chave antiga sai. Interrompido no meio, o EnvGuard abre com a configuração antiga ou com a nova, nunca sem acesso, e termina a troca ao abrir de novo.
- Nenhuma cópia da configuração antiga é gravada: a configuração guarda só uma marca com a chave **pública** que entra ou que sai (§46.6).
- Os projetos e as pastas deste computador (`projetos.json`) são assinados de novo com a chave nova, só se a assinatura antiga conferir.
- O envio ao repositório vai pela fila, como sempre. A troca não espera a rede.
- **WSL:** recebe o celular novo no fim da troca, sem outra aprovação. Se não responder, aparece como **pendente**, com **Tentar de novo**.
- A chave de recuperação colada segue o R38: bytes em memória, conferida e apagada, fora da tela, da auditoria e do disco. Três erros encerram.
- A auditoria registra o pedido, o método `recuperacao`, o celular novo e os que saíram. Não abre o tempo sem novo código.

### 46.2 Chave nova não apaga a antiga

Cada pareamento usa um usuário próprio e aleatório na passkey, guardado com o celular. O iPhone deixa de trocar uma chave pela outra. A oferta do QR leva os usuários já pareados, para o app reconhecer a chave certa; eles não revelam o tópico dos pedidos. Celulares já pareados continuam com o usuário antigo.

### 46.3 Nome com data

A chave no celular passa a se chamar "EnvGuard · NOTE-ANA · 24/12/2026 17:11". No app, escolher uma chave de outra instalação diz que nada mudou e pede para tentar outra. As chaves antigas são apagadas pela pessoa no app Senhas; o fim do **Perdi o celular** ensina quais, sem tocar nas de outros computadores.

### 46.4 Risco e testes

**Risco R53 (doc 01) · Troca da chave do computador sem o método configurado.** Um programa abre a tela para trocar o celular. Mitigação: sem a chave de recuperação, a chave nova não abre nenhum arquivo; a tela mostra o nome do celular. **Residual:** quem tem a chave de recuperação já abre o cofre; um programa pode estragar a configuração, o que não expõe valores.

- **T277** Com a chave certa, o cofre abre com a chave nova, a antiga não abre mais, e o celular novo aprova; projetos e repositório continuam.
- **T278** Chave errada, chave de um computador ou chave que não abre todos os arquivos: nada muda.
- **T279** Interrupção em cada ponto da troca: o EnvGuard abre e termina.
- **T280** A opção não aparece com código, login ou passkey no computador.
- **T281** Dois pareamentos no mesmo celular têm usuários diferentes; o celular antigo ainda aprova.
- **T282** O nome da chave tem o computador e a data.
- **T283** O WSL recebe o celular novo; sem resposta, fica pendente e recebe depois.

### 46.5 Decisões do autor (24/12/2026, todas "sim")

109. Trocar a chave deste computador no lugar, em vez de refazer a configuração: recomendado **sim**.
110. Os celulares antigos saem na mesma troca: recomendado **sim**, porque foram perdidos.
111. Manter a mesma chave de recuperação e só sugerir criar outra no fim: recomendado **sim**; ela foi colada neste computador, não em um estranho.

### 46.6 Notas de implementação (24/12/2026)

- `internal/cli/phonelost.go` faz a troca; `release.LostDone` é a página final. Na página que espera o celular, **Perdi o celular** encerra o pedido em espera, que é negado com o motivo; a pessoa faz de novo.
- **Marcas:** `replacing` (a chave nova, antes de mexer nos arquivos) e `replaced` (a antiga, gravada junto com a configuração nova, de uma vez). Interrompida na primeira, a troca é desfeita; na segunda, é terminada. Quem confere é o início do EnvGuard e os comandos `run`, `edit`, `init` e `ssh`. Uma trava (`.troca`) impede dois processos ao mesmo tempo e acaba com o processo.
- **Só a chave que abre os segredos muda.** A chave de assinatura das pastas e do WSL continua: ela não abre nenhum segredo, e mantê-la faz o WSL aceitar o celular novo sem refazer a ligação. É a única diferença para o texto aprovado.
- **Chaves recusadas:** a deste computador, a de um computador com nome no cofre e a de um WSL. Com o cofre vazio, só vale a chave de recuperação registrada.
- **Arquivos nas pastas dos projetos** (fora do cofre) que não abrem com a chave de recuperação não impedem a troca, mas ficam só com a chave antiga e deixam de abrir; a página avisa quais antes e no fim.
- A chave usada aqui passa a valer também para confirmar celulares novos (`recovery_trusted`): ela acabou de provar que abre o cofre.
- **Limite:** o repositório guarda o histórico; quem tem uma cópia da chave antiga do computador ainda abre as versões antigas.
- **Defeito achado no caminho:** **Incluir** a chave de recuperação em todos os arquivos (§29.2) sempre falhava, com "essa é a chave de recuperação, não a de um computador". Corrigido, com teste.

## 47. A janela mostra o que está fazendo depois da aprovação (issue #41)

> Status: **aprovado e implementado em 24/12/2026**. Vem do teste da rc.22 (problema 19). Notas no §47.4.

**Problema.** Quem aprova pelo celular não vê a página de aprovação voltar. A janela diz "Operação aberta: usar o EnvGuard no WSL (já aprovada)" e fica parada: a página só se recarrega sozinha nas operações sem o botão **Cancelar essa operação**.

### 47.1 O que muda

- **Durante:** o aviso vira um quadro com o nome da operação, o passo atual e os passos feitos. A página se atualiza sozinha a cada 2 segundos, sem recarregar com um modal aberto ou um campo em foco (como hoje no §29).
- **Usar no WSL** tem quatro passos: Aprovado no celular · Instalando no Ubuntu · Levando a configuração · Dando acesso e enviando ao repositório.
- **As outras operações** mostram só "Aprovado. Terminando…": são curtas.
- **No fim:** o quadro vira o resultado, com o próximo passo ("Abra um terminal novo do Ubuntu e use `envguard` como aqui"). Fica até a pessoa fechar.
- **Falha:** diz em qual passo parou, o motivo e **Tentar de novo**. Repetir é seguro (T262).
- **Cancelar** aparece só enquanto espera a aprovação. Depois de aprovada, uma troca no meio não tem o que cancelar. O editor e a exportação, que continuam abertos depois da aprovação, mantêm o botão.
- Quem espera o celular lê "Aprove no celular", e não "A aprovação abriu numa nova janela".

**Segurança.** Nenhum risco novo: os passos são textos fixos do programa, sem caminho nem valor, e a decisão continua sendo a aprovação.

### 47.2 Testes

- **T284** Aprovada pelo celular, a página se atualiza sozinha e passa pelos passos até o resultado, sem clique.
- **T285** Falha em cada passo: a página diz qual, e **Tentar de novo** termina.
- **T286** Depois de aprovada, não há **Cancelar**, menos no editor e na exportação.

### 47.3 Decisão do autor (24/12/2026, "sim")

112. Tirar o **Cancelar** depois da aprovação: recomendado **sim**, para não deixar o WSL pela metade.

### 47.4 Notas de implementação (24/12/2026)

- `opFlow` em `internal/homepage/window.go`: a operação que demora declara os passos, o resultado e o texto da falha; quem trabalha avisa o passo com `Window.Step`. Hoje só **Usar no WSL** tem passos.
- O resultado fica até **Entendi** ou até começar outra operação. **Tentar de novo** pede outra aprovação.
- Depois de aprovada, a página se atualiza mesmo sem o foco: a pessoa pode estar com o celular na mão ou em outra janela.
- Pedir o cancelamento pelo endereço, depois da aprovação, também é recusado. Se a operação não terminar em 10 minutos, **Cancelar** volta, para o EnvGuard não ficar preso.

## 48. Desinstalar até o fim (issue #42)

> Status: **aprovado e implementado em 24/12/2026**. Vem do teste da desinstalação no Windows. Notas no §48.6.

### 48.1 A janela fecha sozinha

A página final diz o que saiu e fecha a janela em 10 segundos, com **Fechar agora**. Se algo não pôde ser removido, a janela não fecha sozinha: a pessoa precisa ler o que falta. No navegador, a página diz que a aba pode ser fechada.

### 48.2 Antes de configurar

- O setup ganha, no rodapé, o link **Desinstalar**.
- A página lista só o programa, os atalhos e as pastas da janela. Um clique confirma, sem aprovação: ainda não há método, chave nem segredo.
- **Se houver cofre ou auditoria neste computador**, eles ficam, e a página diz onde estão. Sem a configuração, o EnvGuard não tem como pedir a aprovação que apagá-los exige.

### 48.3 Sem restos no Windows

- **Causa:** a limpeza tenta apagar uma vez, cerca de 10 segundos depois, com o EnvGuard e a janela ainda abertos.
- **Correção:** um único processo de limpeza, escondido, espera o EnvGuard e a janela desta instalação fecharem e só então apaga. Tenta por até 5 minutos. Leva a lista do que apagar já pronta: `envguard.exe`, `envguardw.exe`, `envguard-janela.exe`, o atalho `eg`, as versões `.old`, o `home.log`, `janela-wsl` e as pastas `janela` e `navegador`. As pastas do EnvGuard só saem se ficarem vazias.
- **Remover só o programa** mantém os dados e tira também os programas em uso.
- A outra instalação (principal ou de teste) tem pastas próprias e não é tocada.

### 48.4 Risco e testes

**Risco R54 (doc 01) · Desinstalar sem aprovação antes de configurar.** Um programa apaga a configuração e desinstala pela página. Mitigação: por ali saem só o programa e as pastas da janela; cofre, auditoria e chave nunca. **Residual:** um programa com o acesso da pessoa já pode apagar esses arquivos sem o EnvGuard.

- **T287** No fim, a janela fecha sozinha; com algo não removido, fica aberta.
- **T288** Sem configuração, **Desinstalar** tira o programa e mantém cofre e auditoria, se houver.
- **T289** No Windows, com o programa e a janela em uso, tudo sai depois que fecham; a outra instalação continua.
- **T290** A limpeza só apaga os caminhos da lista, com nomes que tenham espaço, acento ou aspas.

### 48.5 Decisões do autor (24/12/2026, todas "sim")

113. A janela fecha sozinha em 10 segundos: recomendado **sim**.
114. Desinstalar antes de configurar sem aprovação, mantendo cofre e auditoria: recomendado **sim**.

### 48.6 Notas de implementação (24/12/2026)

- `internal/cli/cleanup.go`: um PowerShell escondido espera o processo do EnvGuard e apaga a lista por até 5 minutos. A lista vai como dado (JSON em base64), e cada item sai dela depois de apagado: uma reinstalação feita em seguida não é tocada. Se a limpeza não começar, os itens aparecem como não removidos.
- Quem fecha a janela é o EnvGuard, que sai do ar 10 segundos depois de mostrar a página; o programa da janela fecha em seguida, em até uns 5 segundos.
- No setup, uma configuração que existe mas não abre também impede a desinstalação sem aprovação.
- Se a auditoria de antes ficar no computador, ela registra que o programa saiu.

## 49. Retransmissor: o do EnvGuard ou o seu (issue #43)

> Status: **aprovado e implementado em 25/12/2026**, decisões 115–118 aprovadas pelo autor. Completa a decisão 88 (§40.4). O retransmissor comum está no ar desde 27/12/2026, em `https://retransmissor-envguard.americofreitas.dev`. Notas no §49.8.

**Problema.** Quem escolhe o Celular precisa criar um worker na Cloudflare e colar código nele. É o passo mais pesado da configuração (`docs/atritos.md`).

### 49.1 As duas opções

| | Do EnvGuard (padrão) | O seu |
|---|---|---|
| Para quem | Todo mundo | Quem não quer depender de um serviço do projeto |
| O que fazer | Nada | Seguir a documentação e colar o endereço |
| Quem mantém | O autor | A pessoa |
| O que ele vê | Hora, tamanho e endereço de rede das mensagens | O mesmo, na conta da pessoa |

- **Setup:** escolher **Celular** abre direto o QR; a tela do retransmissor some do caminho. Um link no rodapé, **Usar o meu retransmissor**, abre o campo do endereço e o link da documentação.
- **Configuração → Como aprovar → Celular:** a linha **Retransmissor** diz "do EnvGuard" ou o endereço, com **Trocar**. Trocar pede a aprovação de sempre e mostra um QR para o celular religar.
- **Quem já tem o seu** continua com ele. Nada muda sozinho.
- **Antes de parear,** o EnvGuard deixa e busca uma mensagem de teste. Se falhar, diz a causa: endereço errado, retransmissor sem armazenamento ou sem conexão.

### 49.2 O que passa por ele vai cifrado

Hoje passam, legíveis: o pedido (operação, projeto, ambiente e nome do computador) e o pareamento (nome do computador, nomes dos celulares, a inscrição de avisos e a chave que os envia). Pior: quem controla o retransmissor poderia trocar a resposta do pareamento e pôr o próprio celular no lugar. Num retransmissor da própria pessoa isso é aceitável; num comum, não.

- **Código maior.** O QR passa a levar um código de 20 letras e números (cerca de 98 bits), em vez de 8. O tópico e a chave do pareamento saem dele. O código vai depois do `#` do endereço, que o navegador não envia, e nunca passa pelo retransmissor.
- **Uma chave por celular,** criada no pareamento e guardada nos dois lados. Com ela vão cifrados o pedido e a resposta. O pedido buscado sem o aviso passa a poder levar o comando, e a caixa "conferi na janela" (§43) deixa de ser necessária nesse caso.
- **Sem criptografia própria:** HKDF e AES-GCM, da biblioteca padrão do Go e do navegador (WebCrypto).
- Vale nas duas opções. Um celular pareado antes continua como está no retransmissor da pessoa; para usar o do EnvGuard, religa com o QR.
- **Quem aprova continua sendo a passkey.** Mesmo com a chave, o retransmissor não aprova nada.

### 49.3 O retransmissor do EnvGuard

- O código fica no repositório, em `relay/`, e é o mesmo nas duas opções.
- **Armazenamento:** Durable Objects no lugar do KV. No plano gratuito, o KV grava 1.000 vezes por dia, e cada aprovação grava pelo menos duas mensagens: umas 500 aprovações por dia, somando todos os usuários. Os Durable Objects aceitam 100 mil chamadas por dia: uns 8 mil pedidos, com cerca de 12 chamadas cada (estimativa, a medir).
- **Mensagens:** até 5 minutos, até 4 KB, apagadas ao entregar. Sem registro de conteúdo.
- **Abuso:** limite de chamadas por endereço de rede. Num domínio próprio, o limite age antes do worker e não gasta a cota; em `workers.dev`, não.
- **Se cair ou a cota acabar,** a aprovação pelo celular para para quem usa essa opção. A página de aprovação diz isso e oferece a passkey ou o método reserva. Nada é liberado sozinho.
- **Endereço:** fica gravado nos computadores e celulares, então precisa durar. Um domínio próprio permite trocar de provedor sem ninguém parear de novo.

### 49.4 Documentação de quem usa o seu

Nova página `docs/retransmissor.md`, para público técnico, com link no setup, na Configuração, no manual e no site:

1. **O que é e o que ele vê,** em cinco linhas.
2. **Pelo botão** "Deploy to Cloudflare": cria o worker e o armazenamento na conta da pessoa.
3. **Pelo terminal:** clonar, entrar em `relay/` e rodar `npx wrangler deploy`.
4. **Em outro servidor:** o protocolo, que são duas chamadas (`POST` e `GET` em `/t/<tópico>`), com os limites, os cabeçalhos e um exemplo de `curl` para conferir.
5. **Conferir, atualizar e apagar.**
6. **Erros comuns** e o que fazer em cada um.

O passo a passo de colar código no painel sai da tela. Os retransmissores já criados assim continuam funcionando.

O site e a página de privacidade deixam de dizer "não existe servidor do EnvGuard" e passam a explicar o que o retransmissor comum vê.

### 49.5 Riscos (a incluir no doc 01)

- **R41** passa a valer para as duas opções.
- **R55 · Retransmissor comum.** O autor, ou quem invadir a conta, vê hora, tamanho e endereço de rede, e pode parar o serviço. Mitigação: conteúdo cifrado, aprovação só pela passkey, nada guardado além de 5 minutos, opção de usar o seu. **Residual:** saber quando alguém aprova, e a dependência de um serviço do projeto.
- **R56 · Pareamento trocado no caminho.** Quem controla o retransmissor responde no lugar do celular. Mitigação: resposta cifrada com a chave do QR, que ele não vê. **Residual:** quem fotografar o QR na tela em até 5 minutos.

### 49.6 Testes

- **T291** Escolher **Celular** no setup leva direto ao QR; **Usar o meu retransmissor** aceita outro endereço.
- **T292** Nenhuma mensagem no retransmissor traz projeto, computador, comando, nome do celular ou chave legíveis, no pareamento, no pedido e na resposta.
- **T293** Resposta de pareamento trocada, alterada ou repetida é recusada, e nenhum celular é salvo.
- **T294** Quem já tem o seu retransmissor continua aprovando depois de atualizar; o celular antigo religa e passa a usar mensagens cifradas.
- **T295** O retransmissor apaga ao entregar e em 5 minutos, recusa mensagens grandes e limita as chamadas.
- **T296** Com o retransmissor fora do ar ou sem cota, a página diz o motivo e oferece outro método; nada é liberado.
- **T297** O teste antes de parear diz a causa certa em cada falha.
- **T298** As instruções de `docs/retransmissor.md` funcionam numa conta vazia, pelo botão e pelo terminal (manual).

### 49.7 Decisões do autor (aprovadas em 25/12/2026)

115. O do EnvGuard vem escolhido, e o próprio fica no link **Usar o meu retransmissor**: recomendado **sim**.
116. Cifrar tudo o que passa pelo retransmissor, com o código do QR maior: recomendado **sim**; sem isso, eu não ofereceria o comum.
117. Domínio próprio para o retransmissor comum: recomendado **sim**. Custa a anuidade de um domínio, e você registra.
118. Começar no plano gratuito da Cloudflare e passar para o pago (a partir de US$ 5 por mês) se o uso chegar perto do limite: recomendado **sim**.

### 49.8 Notas de implementação

- **Cifra:** `internal/phone/seal.go` e a seção "cifra" do `app.js`. HKDF-SHA256 tira do código o tópico (`p-…`) e a chave do pareamento; AES-256-GCM cifra cada mensagem, com o tópico como dado autenticado: uma mensagem não serve em outro lugar. O teste do app confere com a cifra do node, à parte.
- **Resposta do pedido:** uma chave por pedido, que vai aos celulares dentro dele (aviso ou cópia, os dois cifrados). Assim vários celulares respondem no mesmo tópico, e nem negar é possível sem ter o pedido.
- **Cópia grande demais** (mais de 4 KB cifrada): vai sem o comando, e volta a valer a conferência do §43.
- **Retransmissor:** `relay/worker.js`, com o armazenamento em Durable Objects e 300 chamadas por minuto por endereço de rede. Os antigos, com KV, seguem o mesmo protocolo e continuam valendo.
- **Endereço comum:** `phone.CommonRelay` e `COMUM` no `app.js`; um teste compara os dois. A página do celular precisa ir ao ar com o mesmo valor (R40).
- **Vários celulares:** o endereço é um por computador. Depois de trocar, cada celular lê o QR uma vez; enquanto não lê, ele aprova pelo aviso, mas não acha o pedido ao abrir o app sem aviso.
- **Perdi o celular** com o retransmissor da pessoa também parado: a troca segue pelo comum, se houver.
- **Computador com versão anterior:** aprova como antes, mas só pareia celular novo depois de atualizar (a página publicada já é a nova, R40).
- **O comum (27/12/2026):** worker `envguard-comum`, publicado pelo terminal com `relay/wrangler.comum.jsonc` (`npm run deploy:comum`), só no domínio próprio, sem `workers.dev`. O endereço está em `phone.CommonRelay` e em `COMUM` do `app.js`. Conferido no ar: envio, entrega única, recusa de outra origem e de mais de 4 KB, e o teste do endereço com a cifra, pelo código do EnvGuard. Os testes automáticos nunca o usam (`TestMain` esvazia o endereço).
- **Consumo (parte medida, parte estimada):** o computador busca a cada 2 segundos (11 buscas em 20 segundos, medido), e o app aberto, a cada 4. Uma aprovação de 30 segundos gasta umas 20 chamadas. No plano gratuito (100 mil chamadas e 13 mil GB-s por dia, por conta, somando os outros workers dela), isso dá entre 2 mil e 5 mil aprovações por dia, e não os 8 mil do §49.3: o tempo ativo dos Durable Objects pode ser o primeiro limite. Um pedido sem resposta por 5 minutos gasta umas 150 chamadas. Ao passar do limite no plano gratuito, as chamadas falham; não há cobrança.
- **Conferido pelo autor (27/12/2026, rc.24):** o celular pareado de novo pelo retransmissor comum e o acesso entre dois computadores, testado dos dois lados.
- **Não verificado:** o botão da Cloudflare, os limites atingidos de verdade e o Android com a cifra.

## 50. Atualizar sem aprovação (issue #44)

> Status: **aprovado e implementado em 27/12/2026**, decisão 119. Revisa o §10, o §29.2 e o R26 do doc 01.

**O problema.** Atualizar pela janela pedia a mesma aprovação de liberar segredos. No celular, ela não diz se a versão é boa; o instalador do terminal nunca pediu; e, se a aprovação tiver um defeito, a correção fica atrás dela.

**Como fica.**
- **Atualizar para vX.Y.Z** abre o mesmo modal, sem a frase que pedia aprovação. **Atualizar** baixa, confere e troca; a versão nova abre na mesma janela, como no §29.2.
- **O que protege a troca não muda:** assinatura do projeto, hash e só versão mais nova (R26, T63–T65).
- **Auditoria:** o pedido é gravado antes da troca e o resultado depois. Se o pedido não puder ser gravado, nada é trocado.
- **Sem Cancelar no meio:** parar uma troca pela metade é pior que esperar. As páginas dizem "Em andamento: atualizar o EnvGuard. O resultado aparece aqui.". Passados 10 minutos, **Cancelar** volta, como nas operações aprovadas (§47).
- **Continua pedindo aprovação:** liberar segredos, mudar quem aprova ou tem acesso, e desinstalar.

**Residual aceito:** um programa no computador pode acionar a atualização. No pior caso, o EnvGuard vai para uma versão mais nova e assinada e reabre fora de hora.

**Testes:** T299 e T300; T205 revisto.

**Decisão do autor (27/12/2026):** 119. Atualizar não pede aprovação.

## 51. Avisar da versão nova ao abrir (issue #45)

> Status: **aprovado e implementado em 27/12/2026**, decisão 120. Revisa o §10.

**O problema.** O EnvGuard procura versão nova ao abrir, mas só diz o resultado em Configuração → Versão. Quem não entra lá não fica sabendo.

**Como fica.**
- **Aviso no topo das telas do EnvGuard:** "Versão X disponível", com **Atualizar** e **Agora não**. **Atualizar** abre a confirmação do §50. Num EnvGuard que não troca a si mesmo (sem a chave de assinatura), o botão é **Ver como** e leva a Configuração → Versão.
- **Agora não** esconde o aviso dessa versão até o EnvGuard ser aberto de novo; outra versão, ainda mais nova, avisa outra vez. Fica só na memória: nada novo é gravado.
- **Marca no menu:** enquanto houver versão nova, o item **Configuração** mostra a marca **nova**, também depois de **Agora não**.
- **Sem esperar:** o EnvGuard abre na hora, e a consulta corre em segundo plano. O aviso entra na página já aberta, sem recarregá-la, para não perder o que a pessoa digitou. Sem internet ou com erro, nenhum aviso aparece; o erro continua só em Configuração.
- **Janela aberta por muito tempo:** procura de novo a cada 6 horas.
- **Desligar:** a opção de Configuração passa a se chamar **Procurar versão nova** ("Ao abrir e a cada 6 horas"). Desligada, não há consulta nem aviso. A consulta continua revelando o IP ao GitHub, e a tela continua dizendo isso.
- **Uma coisa por vez:** com uma operação aberta ou em andamento, o aviso não aparece.
- **Fora:** o terminal, as telas de aprovação e o setup.

**Segurança.** A troca continua protegida como no R26 e no §50. O aviso mostra só o número da versão, já validado; nenhum texto vindo do GitHub entra na página.

**Testes:** T304 (aviso em todas as telas, some com **Agora não**, a marca fica, volta com versão mais nova), T305 (surge sem recarregar a página; nada com erro, operação aberta ou busca desligada), T306 (procura de novo a cada 6 horas, e só com a opção ligada).

**Decisão do autor (27/12/2026):** 120. O aviso ao abrir e a busca a cada 6 horas, como acima.

**Notas de implementação.**
- `homepage/newversion.go` (aviso, marca e as rotas `…/atualizacao/aviso` e `…/atualizacao/agora-nao`), `js/52-versao-nova.js` e `(*homeUpdate).watch`.
- **CSP:** as telas do EnvGuard ganham `connect-src 'self'` (§25.3), para a página já aberta perguntar ao próprio EnvGuard se há versão nova. A resposta traz só a versão e se o aviso aparece; a versão entra como texto.
- A página pergunta a cada 2 segundos no primeiro minuto e, depois, a cada 5 minutos. Essas perguntas não saem do computador.
- Em Configuração e Desinstalar, só a marca no menu: a própria Configuração já tem o botão.
- Uma busca que falha não apaga a versão já encontrada.
- **Não verificado:** a janela do EnvGuard no Windows, no Ubuntu e no macOS, com uma versão nova de verdade. Em 27/12/2026, a rc.26 do autor mostrou a v0.5.0 em Configuração → Versão, que já existia; o aviso no topo só vem a partir da rc.27.

## 52. A página do celular é uma só, assinada (issue #46)

> Status: **aprovado e implementado em 27/12/2026**, decisão 121. Revisa o §39.5 e o R40 do doc 01.

**O problema.** Antes de parear, o EnvGuard recusava qualquer página do celular diferente da que veio com ele. Mas a página é uma só, para versões de teste e finais: uma versão de teste que mudasse a página impediria de parear quem está na última versão final, e atualizar não resolveria.

**Como fica.** Parear aceita a página:
- **idêntica** à que veio com o programa, como antes; ou
- **assinada pelo projeto**, com a mesma chave das atualizações (R26), com cada arquivo conferido e que não seja mais antiga que a do programa.

O endereço, o app no celular e as telas não mudam.

**Em troca.** Toda página nova precisa funcionar com as versões finais já publicadas. O que cada uma manda fica congelado em `internal/phone/testdata/contrato/`, e o teste do app roda com todos os arquivos.

**Fora:** celular já pareado. Ele não passa por essa conferência e continua aprovando.

**Testes:** T307 a T309; T237 continua.

**Decisão do autor (27/12/2026):** 121. Uma página só para todas as versões, aceita pela assinatura do projeto.

**Notas de implementação.**
- `pagina.txt` (número da página e hash de cada arquivo) e `pagina.txt.sig`, feitos na publicação do site por `releasesign pagina`. A primeira linha é própria: a assinatura de um release não serve para a página, nem o contrário.
- **Número da página:** `phone.PageNumber`. Mudou a página, o número sobe; `testdata/pagina.txt` obriga.
- **Versões até a rc.27:** seguem a regra antiga (só a página idêntica). A página não mudou desde a rc.24.
- **Sem a chave no programa** (compilado fora do release): só a página idêntica.
- **Logo depois de publicar,** o site pode misturar arquivos por uns minutos; o parear pede para tentar de novo.
- **Não verificado:** a assinatura no site de verdade, que só vai ao ar quando o `main` tiver esta mudança.

## 53. Projetos: uma lista para escolher e uma página por projeto (issue #47)

> Status: **aprovado e implementado em 28/12/2026**, decisão 122. Revisa a apresentação dos §15, §16, §22, §24 e §31. Figma: página "#47 · Projetos: uma lista para escolher e uma página por projeto".

**O problema.** Problemas 29 a 34 do `docs/atritos.md`: um projeto com 3 arquivos mostra 24 ações quase iguais, a tela não diz como usar o projeto, e um projeto com `.env` sem proteção parece normal na lista.

**Como fica.**

1. **A lista.** Uma linha por projeto: nome, estado em uma frase, ambientes e **Abrir**. Quando algo precisa da pessoa, a linha mostra também o botão que resolve. Com mais de um aviso, vale o primeiro desta ordem; a página do projeto mostra todos:

| Estado | Frase | Botão |
|---|---|---|
| `.env` na pasta | Há um .env sem proteção nesta pasta | **Proteger** |
| Sem pasta aqui | Escolha onde ele fica neste computador | **Escolher a pasta** |
| Outro aviso do arquivo ou do projeto | O aviso, em uma frase | **Abrir** |
| Nenhum | Último uso (o "Protegido" saiu no §68) | **Abrir** |

2. **A página do projeto**, com endereço próprio. Voltar, recarregar e concluir uma ação mantêm a pessoa nela.
   - **Usar no terminal:** o comando com o ambiente padrão, pronto para copiar. Sem pasta neste computador, o aviso toma o lugar do comando. Sem ambiente padrão, o comando leva o primeiro ambiente da lista.
   - **Ambientes:** nome, número de variáveis, nome do arquivo e **Editar valores**. O número abre os nomes das variáveis, como hoje.
   - **Mais ações** (do projeto) e **⋯** (de cada ambiente): o resto, com o nome completo.
3. **Uma busca só**, por projeto, arquivo ou variável. Procurar projetos numa pasta passa para dentro de **Proteger um projeto**.
4. **Avisos do cofre** (registro alterado fora do EnvGuard, projetos no formato antigo) continuam no topo da lista e também aparecem na página do projeto.

**Palavras**, em todas as telas do EnvGuard, inclusive a de aprovação e a do envio:

| Hoje | Passa a ser |
|---|---|
| tag; sem tag | ambiente; sem ambiente |
| padrão | ambiente padrão |
| A organizar | arquivos sem projeto |
| Ligar | escolher a pasta, ou escolher o projeto |
| Exportar | baixar uma cópia |

O comando não muda: `envguard run dev` continua igual. As mensagens do terminal passam a usar as mesmas palavras.

**Para onde vai cada ação de hoje.** Nenhuma sai.

| Hoje | Passa a ficar em |
|---|---|
| Proteger um projeto; Enviar arquivos | Lista → **Proteger um projeto** |
| Procurar projetos em…; pastas procuradas | **Proteger um projeto** → Não lembra onde está? |
| Ligar todas | Lista → Mais ações → **Escolher as pastas de vários projetos** |
| Exportar… (da página) | Lista → Mais ações → **Baixar uma cópia de vários projetos** |
| Excluir… (da página) | Lista → Mais ações → **Excluir vários arquivos** |
| Mostrar os arquivos que não existem mais | Lista → Mais ações → **Mostrar arquivos que não existem mais**, só quando houver |
| Adicionar arquivo… | Projeto → **Adicionar ambiente** |
| Exportar… (do projeto) | Projeto → Mais ações → **Baixar uma cópia dos segredos** |
| Renomear (o projeto) | Projeto → Mais ações → **Renomear o projeto** |
| Pastas; Adicionar pasta; Remover (a pasta) | Projeto → Mais ações → **Pastas e computadores**; Remover vira **Tirar da lista** |
| Juntar com outro… | Projeto → Mais ações → **Juntar com outro projeto**, só com outro projeto no cofre |
| Remover do cofre… | Projeto → Mais ações → **Excluir o projeto do cofre** |
| Editar | Ambiente → **Editar valores** |
| Usar como padrão | Ambiente → ⋯ → **Usar como ambiente padrão** |
| Trocar tag… | Ambiente → ⋯ → **Trocar o nome do ambiente** |
| Renomear… (o arquivo) | Ambiente → ⋯ → **Renomear o arquivo** |
| Mover para o cofre | Ambiente → ⋯ → **Mover para o cofre**, só no arquivo que ainda está na pasta |
| Exportar… (do arquivo) | Ambiente → ⋯ → **Baixar uma cópia** |
| Excluir… (do arquivo) | Ambiente → ⋯ → **Excluir este ambiente** |
| Ligar a um projeto… | Arquivos sem projeto → **Escolher o projeto** |
| Exportar… e Excluir… (de um arquivo sem projeto) | Arquivos sem projeto → ⋯ → **Baixar uma cópia** e **Excluir o arquivo** |

Novo, só como atalho: Ambiente → ⋯ → **Copiar o comando deste ambiente**.

**Excluir diz o que se perde.** A confirmação nomeia o projeto ou o ambiente, diz o que sai do cofre e o que fica, e lembra de baixar uma cópia antes.

**Uso sem mouse.** Os menus abrem com o teclado, fecham com Esc e devolvem o foco ao botão. O **⋯** tem nome para leitor de tela ("Mais ações do ambiente dev").

**Segurança.** Nenhuma garantia ou risco muda: as mesmas ações, com as mesmas aprovações. A página nova mostra só nomes e estados, nunca valores.

**Fora:** Chaves SSH (problema 35) e Cofre/Configuração (problema 36), numa próxima issue, com o mesmo padrão.

**Testes propostos:** T311 (a lista mostra, em cada linha, o estado mais grave e o botão que resolve), T312 (toda ação da tabela acima continua ao alcance, com a mesma aprovação), T313 (a página do projeto mostra o comando certo com e sem ambiente padrão e sem pasta; concluir ou cancelar uma ação volta para ela), T314 (as palavras antigas não aparecem nas telas nem nas mensagens), T315 (menus pelo teclado; nenhum valor na página).

**Decisão do autor (28/12/2026):** 122. Projetos em lista e página por projeto, com as palavras acima.

**Notas de implementação.**
- `internal/homepage/projectpage.go`: o endereço é `?projeto=` com o identificador do projeto, a pasta (projeto fora da lista do cofre) ou `sem-pasta`. Ele vai em todo formulário e link da página, e a resposta volta para ela; um projeto que não existe mais leva à lista.
- **Menus:** `<details>`, que abre sem script; `internal/webui/js/47-menu.js` fecha com Esc e com clique fora. No fim da página, a lista do menu rola para a vista.
- **Escolher as pastas de vários projetos** não abre mais sozinho depois de procurar uma pasta: o resultado traz o link.
- Um `.env.local` (ou outro nome) sem proteção tem a sua frase na lista, com **Adicionar ambiente**, porque Proteger só pega o `.env`.
- As cópias baixadas em zip usam a pasta `Arquivos sem projeto`; as antigas, com `A organizar`, continuam aceitas no envio.
- **Continuam iguais:** os comandos, os nomes de campos da auditoria e do cofre, e a página do celular.
- **Falta:** teste do autor na janela real.

## 54. Herdar variáveis de outro projeto (issue #48)

> Status: **aprovado e implementado em 28/12/2026**, a partir de uma ideia do autor (decisões 123–125; notas no §54.1). Figma: página "#48 e #49 · Herdar variáveis e trocar senhas". A primeira proposta, com herança por ambiente, projeto comum especial e grupos no editor, foi recusada pelo autor por ser burocrática.

**O problema.** Variáveis comuns (Redis, e-mail, monitoramento) se repetem em vários projetos. Trocar uma exige editar cada arquivo, e um deles fica para trás.

**Como fica.** Um projeto pode **herdar** de outro. Cada ambiente recebe também as variáveis do ambiente **de mesmo nome** do outro projeto, só para leitura. Nada é copiado: mudou na origem, muda em todos no próximo uso. A origem é um projeto como qualquer outro.

1. **Ligar.** Página do projeto → Mais ações → **Herdar variáveis de…** Uma linha por projeto, com busca. Marcar o projeto mostra, na mesma linha, os ambientes que os dois têm, já marcados; desmarcar um é a exceção. Dá para marcar mais de um projeto. Desmarcar desfaz.
2. **Editor.** A lista é a de sempre. As herdadas vêm depois das próprias, em azul e sem edição; o olho funciona, e o único ícone delas, **Editar em comuns · dev**, abre a origem em outra janela, com aprovação própria. O total conta todas.
3. **Mesmo nome.** Vale a do próprio ambiente, e a herdada sai da lista. Entre duas origens, vale a que foi ligada primeiro.
4. **Um nível só.** Quem herda não é oferecido como origem, e uma origem não pode herdar.
5. **Ambiente criado depois,** com o mesmo nome nos dois projetos, entra sozinho; o primeiro uso avisa.
6. **Baixar uma cópia** traz **Incluir as variáveis herdadas**, já marcado.
7. **Excluir** um arquivo ou um projeto de onde outros herdam diz quais comandos vão parar.

**Segurança (R57).**
- **A ligação** fica no registro de projetos do cofre, na parte assinada, só com nomes. Ligar não pede aprovação, porque não revela valor.
- **A aprovação** mostra **Herda de** e tem o caminho e o hash de cada origem. Se um arquivo muda depois do clique, nada é liberado.
- **Primeiro uso depois de uma mudança na herança:** aviso amarelo e autenticação completa, mesmo dentro do intervalo sem novo código. Negar não conta como visto.
- **Falha fechada:** origem excluída, com arquivo ilegível ou repetido, sem acesso neste computador, ou ligação sem assinatura válida: o comando para e diz qual.
- **Origem alterada fora do EnvGuard** aparece em vermelho.
- **Celular:** o nome do projeto vem com "(herda de comuns)"; com mudança na herança, ele pede para olhar o computador. A página do celular não mudou.
- **Auditoria:** só nomes e caminhos.

**Compatibilidade.** O registro com herança usa a versão 2 do formato, e as versões anteriores do EnvGuard o recusam, em vez de rodar sem as herdadas. Sem herança, continua na versão 1.

**Fora:** herdar só algumas variáveis; mais de um nível; achar sozinho as variáveis repetidas (exigiria decifrar todos os arquivos).

**Testes:** T316 a T325 (doc 03).

**Decisões do autor (28/12/2026):** **123**, a herança é do projeto, ambiente com ambiente de mesmo nome, e a origem é um projeto comum, sem tela própria. **124**, ligar não pede aprovação. **125**, a cópia inclui as herdadas por padrão.

### 54.1 Notas de implementação

- Código em `internal/cli/inherit.go`, `internal/homepage/inherit.go` e `internal/registry` (`Inherit`). A ligação guarda os ambientes que já herdavam ao salvar (`ambientes`) e os desmarcados (`exceto`): um ambiente conhecido que some da origem para o comando; um que nunca existiu lá não faz nada.
- "Primeiro uso" é calculado da auditoria, comparando com o último `run` ou edição aprovados do mesmo arquivo neste computador. Não há estado novo.
- Com a origem quebrada, o editor abre o arquivo próprio e diz por que as herdadas não vieram, e a cópia sai sem elas, com o aviso. Só o `run` para.
- `editor.js` continua sem `fetch`: o ícone Editar em… é o comportamento `editar-origem` do `internal/webui`, que manda só o número da linha.
- Dois projetos registrados com a mesma pasta do cofre: vale o que herda. Sem isso, um registro adulterado faria a herança sumir em silêncio (achado do teste T319).
- Juntar projetos mantém a herança: quem herdava do absorvido passa a herdar do que fica, e as ligações do absorvido vêm só para os ambientes dele. Se o projeto que fica é origem de outro, as ligações do absorvido não vêm (um nível só).

## 55. Gerar valores no editor (issue #49)

> Status: **aprovado e implementado em 28/12/2026** (decisões 126 e 127). Figma: a mesma página.

**O problema.** Criar uma senha forte exige outro programa.

**Como fica.** Cada variável própria tem o ícone de dado, **Gerar valor**, ao lado da lixeira. Ele preenche o campo com 32 letras e números (cerca de 190 bits), à mostra. Aparecem o ícone de copiar, o de voltar ao valor de antes e uma linha: "Se outro sistema usa este valor, troque lá também depois de salvar." Só vale ao salvar.

- **Endereço** (`postgres://usuario:senha@servidor/banco`): só a senha muda, e copiar leva só a senha. Endereço sem senha fica como está, e a tela diz.
- **Herdada:** só na origem.

**O que não faz.** O EnvGuard não troca a senha no banco nem no serviço: exigiria acesso de administrador e uma integração para cada um. A rotação automática continua fora do escopo (doc 00).

**Segurança.** Valores com `crypto.getRandomValues`, sem sorteio viciado entre os caracteres. Copiar segue o §33.3: limpa a área de transferência depois de 30 segundos, quando o navegador deixa. A senha antiga continua cifrada no histórico do cofre; ela só deixa de valer quando muda no serviço.

**Teste:** T326.

**Decisões do autor (28/12/2026):** **126**, sem a troca em três passos nem o valor "aguardando" da primeira proposta. **127**, só letras e números, 32 caracteres, sem opções.

## 56. Chave de recuperação: escolher onde guardar e conferir (issue #50)

> Status: **aprovado e implementado em 28/12/2026** (decisões 128–130), a partir de um achado e de uma ideia do autor. Figma: página "#50 · Chave de recuperação: onde guardar e conferir".

**O problema.** O Início mostra "Chave de recuperação fora deste computador" quando o arquivo não está em Downloads nem na pasta pessoal. Ele não sabe se há uma cópia: mover o arquivo para Documentos, ou apagá-lo sem copiar, dá o mesmo verde. Com a versão de teste ao lado, os dois arquivos têm nomes quase iguais, e a pessoa pode apagar a chave errada.

**Como fica.**
1. **Onde guardar.** Ao criar a chave (na configuração, em **Criar outra** e em **Mudar de lugar**), a pessoa escolhe: os pendrives ligados, as pastas do Google Drive e do OneDrive que existirem, ou **Outra pasta…**, com o seletor de sempre. Só aparece o que o computador tem. Com pendrive, ele vem escolhido.
2. **Nome do arquivo**, sempre criado pelo EnvGuard (pedido do autor): `recuperacao-envguard-<release ou rc>-<computador>-<lado>-<data>-<hora>.txt`, por exemplo `recuperacao-envguard-release-NOTE-ANA-windows-2026-12-28-1016.txt`. A data e a hora são as da criação, no horário do computador. O nome do computador vai só com letras, números e hífen. Nunca grava por cima de outro: se o nome já existir, acrescenta `-2`. Os arquivos com nomes antigos, ou renomeados, continuam valendo: o que decide é a chave dentro do arquivo.
3. **Leitura de volta.** O EnvGuard grava, lê o arquivo de novo e confere a chave antes de dizer que guardou. Num pendrive, pede para tirá-lo.
4. **Conferir a chave.** A pessoa escolhe o arquivo ou cola a chave, e o EnvGuard diz se é a desta instalação. Se for outra, avisa para não apagar: ela pode abrir outro cofre.
5. **O Início tem três estados:** *confira a chave* (nunca conferida e não encontrada), *ao alcance deste computador* (o arquivo abre agora, com o caminho e **Mudar de lugar**) e *guardada* (conferida, com a data, e não encontrada aqui).
6. **Onde procura:** o lugar escolhido, Downloads, a pasta pessoal, Documentos, Área de Trabalho e a primeira camada das pastas do Google Drive e do OneDrive. Só arquivos com nome de chave do EnvGuard.

**Pasta sincronizada.** Ela tem cópia fora, mas também abre neste computador, e um programa daqui pode ler a chave. Por isso, continua em amarelo enquanto o arquivo abrir. Uma pasta que fica trancada, como o Cofre Pessoal do OneDrive, passa a verde quando tranca. Apagar um arquivo de pasta sincronizada avisa que ele sai também da nuvem.

**Segurança.** A chave colada ou escolhida só é comparada, na memória, e apagada em seguida; não vai para a auditoria, mensagens ou arquivos temporários. O computador guarda só a data da conferência e o lugar. Conferir não pede aprovação, porque não revela nem libera nada. Risco novo: **R58**, chave de recuperação perdida ou deixada ao alcance de programas; residual: a pessoa pode apagar a cópia depois de conferir.

**Quem já usa.** Na primeira abertura, o item volta a pedir a conferência, uma vez.

**No WSL.** São dois casos:

- **WSL ligado pelo Windows (§44).** A chave de recuperação é a mesma dos dois lados, e quem cuida dela é o Windows. O item não aparece no Início do WSL; a Configuração diz "É a mesma do Windows. Para conferir, mudar de lugar ou criar outra, abra o EnvGuard no Windows.", sem botões. Criar, conferir e mudar de lugar feitos no WSL são recusados pelo código, não só escondidos na tela (`errOnWindows`). O WSL só olha as pastas do Linux: um arquivo da chave esquecido lá é avisado.
- **WSL configurado sozinho.** A chave é dele, e tudo desta seção vale lá. A lista oferece a Área de Trabalho e o OneDrive do Windows, e o EnvGuard procura também nas pastas do Windows. Pendrive e Google Drive em geral não aparecem no WSL. O nome do arquivo leva a distribuição (`…-wsl-ubuntu-<data>-<hora>.txt`).
- **O Windows não procura dentro do WSL**, porque isso ligaria o WSL.
- **Permissão:** numa pasta do Windows, a restrição `0600` do Linux pode não valer. Por isso, o arquivo lá conta como "ao alcance deste computador".

**Testes:** T327 (lugares oferecidos conforme o que existe), T328 (nome com versão, computador, lado, data e hora, na normal e na de teste; sem gravar por cima; leitura de volta; nomes antigos aceitos), T329 (conferir: a certa, a de outra instalação, arquivo inválido; nada gravado nem registrado), T330 (os três estados, também com pendrive ligado e pasta trancada), T331 (apagar numa pasta sincronizada avisa; só apaga a chave desta instalação), T332 (WSL ligado pelo Windows: o item não aparece, e o código recusa criar, conferir e mudar), T333 (WSL sozinho: oferece e procura nas pastas do Windows), T334 (quem já usa: a configuração e o arquivo de uma versão anterior continuam valendo).

**Decisões do autor (28/12/2026):**
- **128.** Pasta sincronizada fica em amarelo enquanto abrir.
- **129.** Quem já usa confere a chave uma vez.
- **130.** No WSL ligado pelo Windows, a chave é cuidada só no Windows.

### 56.1 Notas de implementação

- `internal/keyplace` diz os lugares, onde procurar e o nome do arquivo; `internal/cli/recoverykeep.go` cria, confere e muda; `internal/homepage/recoverykey.go` tem as rotas.
- Na configuração inicial, a chave só é criada depois de escolher o lugar. Se o lugar falhar, dá para escolher outro ou continuar sem a chave.
- A chave gravada num pendrive e lida de volta já conta como conferida. Nos outros lugares, a pessoa confere. **Já guardei: apagar daqui** volta a pedir a conferência, agora da cópia.
- Na configuração ficam dois campos novos e opcionais: `recovery_checked` (a chave pública conferida) e `recovery_checked_at` (a data).
- No WSL sozinho, a pasta do usuário do Windows é perguntada ao Windows uma vez, em segundo plano (`cmd.exe`), com espera de até 2 segundos. A proposta dizia que nenhum programa do Windows seria chamado.
- **Perdi meu computador** (`recover --rotate`) continua gravando a chave nova em Downloads.
- **Apagar a chave anterior** continua olhando só Downloads e a pasta pessoal.

- **Caixa de escolher arquivo no Windows (correção depois da v0.6.0).** Com a caixa aberta, a janela fica bloqueada, e o Windows ainda pode dar o foco a ela. O Wails 2.17.4 encerra o programa quando a página recusa o foco (wails#6745, sem versão corrigida). `janela/foco_windows.go` segura o foco enquanto a janela está bloqueada e o entrega depois. Remover quando o Wails publicar a correção.

**Versões já instaladas.** Atualizar não troca a chave, não move arquivos e não pede aprovação; só volta a pedir a conferência. Conferido com o código da v0.5.0 lendo e gravando a mesma configuração: ela abre normalmente. Se uma versão anterior gravar a configuração, a conferência se perde e é pedida de novo; a chave não muda. As versões anteriores acham os arquivos com os nomes novos, e a nova acha os antigos. A instalação normal e a de teste, lado a lado, só mexem na própria chave. A configuração enviada ao WSL ligado não mudou.

## 57. Trocar todas as chaves (issue #51)

> Status: **aprovado em 28/12/2026** (decisões 131 a 134), a partir de um caso de uso do autor, refeito no mesmo dia: o EnvGuard não classifica as chaves; a pessoa decide uma a uma. Figma: página "#51 · Trocar todas as chaves".

**O problema.** Depois de uma invasão, a pessoa precisa trocar todos os segredos de todos os projetos. Hoje ela abre cada ambiente e gera um valor por vez, sem saber o que falta.

**Como fica.** Em **Segredos → Mais ações → Trocar todas as chaves**:
1. **Começar.** Escolhe os projetos (todos marcados) e aprova uma vez. Um aviso pede um computador limpo.
2. **Decidir uma a uma.** A lista traz **todas** as variáveis dos projetos escolhidos, sem palpite sobre o que é segredo nem sobre quem emite. O mesmo valor sob o mesmo nome é uma linha só, com os lugares; a herdada aparece na origem. Em cada linha, a pessoa escolhe:
   - **Gerar:** a nova aparece ao lado da antiga.
   - **Colar:** um campo recebe a nova, criada no serviço.
   - **Não trocar:** fica a mesma.
3. **Marcar a caixa.** Só libera depois da escolha. A pessoa troca no serviço e marca; só então a nova vale, em todos os lugares da linha. **Mudar** ou **Voltar à antiga** desfaz, até concluir.
4. **Conferir tudo.** Com todas marcadas, a tela mostra as **não trocadas primeiro**, porque um segredo esquecido ali continuaria valendo. A caixa **Conferi todas as chaves** libera **Concluir**.
5. **Fim.** Lembra o que não fica nos projetos: computadores com acesso, chave de recuperação e chaves SSH.

**Encerrar antes do fim** é possível: a tela lista o que não foi conferido e pede confirmação. O que já foi marcado continua valendo.

**Formato da nova.** O tamanho e os caracteres da antiga (por exemplo, 64 letras de a–f e números). Se a antiga for curta, 32 letras e números. Em endereço, só a senha muda; sem senha, Gerar não muda nada, e a tela diz. Sorteio sem vício, como no §55.

**Parar e continuar.** As decisões e as novas são gravadas cifradas neste computador; a nova, **antes** de aparecer. Sem isso, fechar o EnvGuard depois de trocar no serviço perderia a senha. O arquivo é apagado ao concluir, encerrar ou descartar, e nunca vai ao cofre (§57.1).

**Segurança.**
- O pedido entrega todos os segredos de uma vez, como baixar uma cópia (§10.8 do doc 01): pede sempre a autenticação completa, também para continuar.
- A página traz só os 4 últimos caracteres. O valor inteiro vem ao clicar em ver ou copiar, um por vez. Valor curto não mostra nenhum caractere.
- A auditoria guarda nomes, decisões e horas, nunca valores.
- Risco novo: **R59** (doc 01, tabela de riscos), roteiro aberto num computador invadido entrega as chaves antigas e as novas. Residual: o EnvGuard não sabe se o computador está limpo; a pessoa é avisada.
- Residual: a pessoa pode gerar uma chave que só o serviço emite, ou não trocar um segredo. A tela de conferir reduz o segundo caso; Voltar à antiga cobre o primeiro, enquanto a antiga valer no serviço. A tela pede para apagá-la lá só com o projeto funcionando.

**O que não faz.** Não entra nos serviços, não apaga a chave antiga lá e não sugere o que é segredo. A rotação automática continua fora do escopo (doc 00).

**Testes:** T336 (todas as variáveis aparecem; mesmo nome e valor, uma linha; herdada só na origem), T337 (formato da nova, valor curto, endereço), T338 (nada muda nos projetos antes da caixa; os lugares da linha mudam juntos ou nenhum; a caixa exige uma escolha), T339 (fechar no meio não perde a nova nem as decisões), T340 (página, auditoria e saída sem valores; ver e copiar exigem o roteiro aprovado), T341 (Concluir exige todas as caixas e a geral, também no servidor; Voltar à antiga; encerrar antes), T342 (nada do roteiro vai ao cofre nem ao repositório).

**Decisões (aprovadas em 28/12/2026):**
- **131. A nova só vale ao marcar a caixa, uma chave por vez, com uma conferência geral no fim.** Pedido do autor. Revê a decisão 126 só neste roteiro.
- **132. Guardar as novas, cifradas, enquanto o roteiro está aberto.** Aprovado como "no cofre"; na implementação, ficou só neste computador (§57.1). É um estado novo.
- **133. Mostrar os 4 últimos caracteres sem clicar.** Recomendado: **sim**; é como muitos serviços identificam a chave.
- **134. O EnvGuard não classifica as chaves.** Pedido do autor.

### 57.1 Notas da implementação (28/12/2026)

Código: `internal/rotate` (lista, valor novo e página), `internal/cli/rotate.go` (pedido, troca, arquivo do roteiro) e `internal/homepage/rotate.go` (escolha dos projetos).

- **O roteiro fica no computador, não no cofre (muda a decisão 132).** É o `roteiro-de-troca.json`, ao lado da auditoria, cifrado com age para a chave deste computador e assinado por ela. No cofre, as versões anteriores recusariam o repositório inteiro ao ver um arquivo que não conhecem, e o histórico guardaria cada passo. Consequência: o roteiro continua só no computador em que começou. Se ele se perder no meio, perdem-se só as novas ainda não marcadas.
- **O que se lê sem a chave:** os caminhos dos arquivos e as contagens, para a tela dizer "4 de 9". Nomes e valores ficam na parte cifrada.
- **Assinatura:** um arquivo alterado por outro programa é recusado. Sem isso, ele poderia pôr no roteiro uma "nova" que já conhece. A tela oferece só **Descartar**.
- **Perdi o celular** (§46) cifra o roteiro também para a chave nova do computador, antes da troca.
- **Operação `rotate`:** aprovação em lote, como baixar uma cópia, sempre completa. A auditoria ganha `rotated` (nome, arquivos e se foi trocada ou voltou) e `rotation` (fim, com contagens e o que ficou sem conferir).
- **Troca:** sob a trava do cofre, confere que cada arquivo é o aprovado e grava todos ou nenhum. Se a energia cair no meio, a próxima abertura volta a antiga em todos os lugares, e a pessoa marca de novo.
- **Variável mudada fora do roteiro:** vira uma linha nova, por decidir, sem perder a nova já criada.
- **Fora da lista:** chaves SSH e arquivos que este computador não abre. Os que não abrem aparecem num aviso, nunca em silêncio.
- **Prazo:** a página fecha com 30 minutos sem uso, ou 4 horas no total. Nada se perde.
- **Residual:** **Copiar** deixa a chave na área de transferência, que outros programas leem. A página funciona sem script; sem ele, copia-se do texto.
- **Pendente:** o teste do autor na janela real.

## 58. Só entra quem você aprovou

> Status: **as duas entregas aprovadas e implementadas em 28/12/2026** (decisões 135 a 145). A issue e a página do Figma são abertas junto com a publicação da correção.

**O problema.** A lista de chaves de cada `.env.enc` vem do repositório e não é assinada. Quem escreve no repositório do cofre, ou nos arquivos dele neste computador, podia acrescentar a própria chave. Ela não abria nada na hora, mas recebia o que fosse cifrado depois: trocar uma chave entregava o valor novo; dar acesso a outro computador entregava o arquivo inteiro. Reproduzido em 28/12/2026 com valores fictícios. A aprovação não avisava.

**A regra, em palavras de prédio.** O prédio são os dados, a porta é a chave de um computador, e o porteiro é a aprovação. Só quem está dentro cria uma porta, e o porteiro diz qual está sendo criada.

### 58.1 Como fica

1. Cada computador guarda, na configuração protegida, as chaves que a pessoa aprovou. **Nada é cifrado para uma chave fora dessa lista**, em nenhuma operação.
2. A verificação vem **antes** de pedir a aprovação e antes de abrir o editor: ninguém digita para perder.
3. **Usar os segredos não para.** Abrir não cifra nada.
4. A aprovação mostra a chave inteira, com o começo e o fim em destaque, o nome, quem continua e quem sai. Só o fim da chave pode ser fabricado.

### 58.2 Conferir uma vez

Um computador que já tinha outros com acesso pede uma conferência: **Início → Conferir**. Nada vem marcado, e a página diz que o nome pode ser falso. Confirmar pede a aprovação e não muda nenhum arquivo. Até lá, editar, proteger, trocar chaves e dar ou tirar acesso ficam parados.

Quem só tem este computador, o WSL ligado a ele e a própria chave de recuperação, criada na configuração ou já conferida, não vê a página.

### 58.3 Aparece uma chave que ninguém aprovou

O **Início** e o **Cofre** avisam, e **Ver e resolver** abre a pergunta:
- **Não reconheço:** saem todas as não aprovadas, de uma vez. O resultado lista os arquivos cujas senhas trocar e lembra de conferir quem escreve no repositório.
- **É meu, dar acesso:** a pessoa cola a chave inteira, copiada no outro computador. A página não mostra a chave completa.

### 58.4 O que um computador conta ao outro

Dar e tirar acesso gravam no `computadores.json` uma nota assinada (Ed25519, a chave de assinatura do §24). Outro computador só acredita nela se quem assinou estiver aprovado nele e tiver a assinatura conhecida. A decisão mais nova vale; uma nota antiga reposta não devolve o acesso, e a junção de dois computadores fica com a mais nova.

### 58.5 Perdi meu computador

O computador novo não conhece ninguém. O último passo lista quem abre o cofre e pergunta **Quais destes ainda são seus?**, sem nada marcado. O que não for marcado perde o acesso na mesma aprovação, que mostra as duas listas.

### 58.6 Outros caminhos

- **Chave de recuperação.** Criar uma pede sempre a aprovação, também pelo terminal e com o cofre vazio. Antes, um programa podia criar uma para si, e tudo o que fosse protegido depois abriria com ela. A que o repositório informa espera a conferência.
- **Perdi o celular.** Sem o celular não há como perguntar: as não aprovadas ficam de fora, e a página diz isso antes de a pessoa colar a chave de recuperação.
- **WSL ligado.** Vale a lista do Windows; é lá que se decide.

### 58.7 Notas da implementação e limites

Código: `internal/cli/doors.go`. `recipientsOf` e `reencryptTo` são as únicas formas de cifrar um arquivo protegido, e o T344 confere isso no código-fonte. A lista fica em `acessos`, no arquivo do dispositivo. `request.Access` leva à aprovação quem entra, sai e fica, e entra no hash; só o que está ali pode receber, além do já aprovado.

- **Mudou em relação às telas aprovadas:** a parada vem ao abrir o editor, não ao salvar. **Salvar sem ela** saiu: virou **Ver e resolver**, com a mesma aprovação.
- Um programa com o controle deste computador, ou quem já tem uma chave aprovada, continua dentro.
- Se a chave estranha já estava lá na primeira conferência, só a pessoa pode reconhecê-la.
- A assinatura do outro computador é aprendida do `projetos.json` quando a pessoa o confere ou lhe dá acesso; se ele ainda não gravou nada lá, as notas dele não valem, e uma chave que ele aprovar aparece aqui como não aprovada.
- **Computadores com versão anterior continuam com a falha até serem atualizados.** Voltar a uma versão anterior e salvar a configuração apaga a lista; a conferência é pedida de novo.
- A correção não desfaz o que já foi cifrado para uma chave estranha: tirar e trocar as senhas.

**Decisões (28/12/2026):** **135.** Só recebe o que é cifrado a chave que a pessoa aprovou neste computador ou que um computador aprovado assinou. **136.** Conferir uma vez, com nada marcado. **137.** Comparar a chave inteira ou o começo e o fim. **138.** Tirar uma chave não aprovada tira todas. **139.** Criar a chave de recuperação pede sempre aprovação.

**Testes:** T343 a T354.

### 58.8 O prédio inteiro (segunda entrega)

A regra completa: toda porta dá para o prédio inteiro, também para as salas novas; nenhuma fecha sozinha; para trocar, cria a nova, testa e só então fecha a antiga; a última nunca é fechada.

1. **Arquivo novo abre em todos.** Antes, um projeto novo, um arquivo enviado ou uma chave SSH só abria neste computador, no WSL dele e com a chave de recuperação. Agora abre com todas as chaves aprovadas.
2. **Completar o acesso.** Se uma chave aprovada não abre algum arquivo (os criados antes desta versão, por exemplo), o Início e o Cofre dizem qual e quantos. Um botão, uma aprovação.
3. **Criar outra chave de recuperação** só acrescenta. A anterior continua abrindo até a pessoa **conferir a nova**, que agora também abre, em memória, cada arquivo do cofre. Só então aparece **Fechar a chave anterior**. O arquivo da anterior não pode ser apagado pelo EnvGuard antes disso. Uma chave não aprovada continua saindo na hora.
4. **Perdi meu computador** segue o mesmo: a chave usada na recuperação continua até a nova ser conferida.
5. **A última porta.** Tirar o acesso deste computador, ou removê-lo ao desinstalar, exige outra chave que abra tudo e que se saiba que funciona: a de recuperação já conferida, ou outro computador que já usou o cofre. **Remover tudo** sem isso exige marcar "Quero remover mesmo assim e perder os segredos".
6. **Falha no meio.** A chave nova é guardada neste computador antes de os arquivos mudarem, e cada resultado é aberto em memória antes de ser gravado. Se uma gravação falha, os arquivos e a configuração voltam ao que eram.

Código: `internal/cli/building.go`.

**Decisões (28/12/2026):** **140.** Arquivo novo é cifrado para todas as chaves aprovadas. **141.** O que falta é completado com uma aprovação, nunca em silêncio. **142.** Criar outra chave só acrescenta. **143.** Fechar a anterior exige conferir a nova. **144.** A última porta conferida não fecha. **145.** Perder os segredos de propósito só em Remover tudo, com uma caixa própria.

**Limites:**
- Se faltar luz entre dois arquivos, parte deles fica com a mudança. Ao dar acesso, a chave já é conhecida, e o Início oferece completar. Ao tirar, repita Tirar acesso.
- Enquanto a chave anterior não é fechada, quem a tiver ainda abre o cofre. Se ela vazou, confira a nova e feche a anterior logo.
- Um computador com versão anterior continua criando arquivos só para ele e a recuperação; o Início oferece completar.
- Dar acesso a um arquivo só, pelo terminal (`recipients add`), também vale para os arquivos novos do cofre se esse arquivo estiver nele.
- Se todas as chaves se perderem, ninguém abre o cofre, nem o EnvGuard.

Risco: R61. **Testes:** T355 a T362.

## 59. Projetos, Arquivos e Chaves SSH (issue #53)

Aprovado e implementado em 28/12/2026. No teste da v0.7.0-rc.1, o autor viu que o envio pedia o projeto arquivo por arquivo, chamava de "Projeto" um campo que queria uma pasta e punha o erro no campo errado. A causa era o modelo: o projeto nascia de uma pasta.

**Um projeto é um cadastro com nome.** A pasta é opcional e serve só de atalho no terminal. Arquivos e chaves SSH existem sem projeto e são anexados quando a pessoa quiser.

### 59.1 Telas

**Segredos** tem três abas.

1. **Projetos.** Lista com o que cada um tem ("2 arquivos · 1 chave SSH", "nada anexado"). O botão é **Novo projeto**: nome e, se quiser, a pasta. Projeto sem pasta ou sem arquivo não é aviso.
2. **Arquivos.** Todos os arquivos, com o nome do projeto ou "sem projeto". Os sem projeto têm caixa: marcar vários e **Anexar a um projeto**, escolhido uma vez para todos (um que existe ou um novo, pelo nome). O botão é **Enviar arquivos**; **Proteger uma pasta** (antes, Proteger um projeto) fica ao lado.
3. **Chaves SSH.** Como no §41, mais "Nos projetos: …".

**Enviar arquivos** confere só o ambiente de cada um. No fim: **Escolher depois**, **Enviar mais** ou **Colocar num projeto**. Enviado pela página de um projeto, já vai para ele.

**A página do projeto** tem **Arquivos**, com **Anexar arquivos**, e **Chaves SSH**, com **Anexar chaves**. **Tirar deste projeto** não exclui: o arquivo volta para "sem projeto", e a chave continua na aba dela.

### 59.2 Regras

1. Um arquivo fica num projeto só; uma chave SSH pode ficar em vários.
2. Anexar uma chave só organiza. Não dá acesso, não muda quem abre a chave, e conectar pede aprovação como antes.
3. Dois arquivos com o mesmo ambiente no mesmo projeto são recusados antes de mover qualquer um, embaixo do campo do segundo.
4. Um arquivo de que outro projeto herda (§54) não sai enquanto a herança existir.
5. Cada recusa aparece embaixo do seu campo.
6. O nome do projeto não se repete, também como o terminal o lê: "Painel Web" e "painel-web" são o mesmo.
7. Um projeto novo nunca herda arquivos que já estejam num lugar do cofre com o mesmo nome.

### 59.3 `run` e `edit` pelo nome do projeto

- Na pasta do projeto, `envguard run -- cmd` e `envguard run prd -- cmd`, como antes.
- De qualquer pasta, `envguard run loja -- cmd` (ambiente padrão da Loja) e `envguard run loja:prd -- cmd`. O mesmo vale para `edit`.
- O nome vai em minúsculas, sem acento, com hífen no lugar do espaço. A página do projeto mostra o comando pronto.
- Sem ambiente padrão, não escolhe sozinho: lista os ambientes e mostra o comando.
- O ambiente padrão não precisa mais de pasta.
- Se a palavra também é um ambiente da pasta atual, vale o ambiente; `dev:prd` é o projeto chamado dev.
- A aprovação mostra o projeto, o ambiente, o comando e a pasta onde ele vai rodar. Uma troca do ambiente padrão é avisada no uso seguinte, seja qual for a pasta.
- Um projeto com nome ou padrão mudado fora do EnvGuard não funciona pelo nome até a pessoa clicar em **Está certo** na página dele.

### 59.4 Formato

`projetos.json` ganha `chaves` em cada projeto, dentro da assinatura. O arquivo passa à versão 3 só enquanto algum projeto tem chave anexada; aí, as versões anteriores do EnvGuard recusam o arquivo, em vez de perder as chaves ao gravar. Todos os computadores precisam atualizar antes.

Código: `internal/registry/keys.go`, `internal/cli/byname.go`, `internal/homepage/attach.go`.

**Decisões (28/12/2026):** **146.** Projeto é um cadastro com nome; a pasta é opcional. **147.** Três abas: Projetos, Arquivos, Chaves SSH. **148.** O envio não pergunta o projeto; ele é escolhido no fim, uma vez para todos. **149.** Uma chave SSH pode estar em vários projetos, e anexar não dá acesso. **150.** `run projeto[:ambiente]`; o ambiente da pasta atual vence o nome do projeto. **151.** Sem ambiente padrão, o comando não escolhe.

Risco: R62. **Testes:** T363 a T373.

## 60. Criar um arquivo do zero (issue #54)

**Aprovado e implementado em 28/12/2026.** Até a v0.7.0-rc.2, um arquivo de segredos só nascia de um `.env` ou de um `.env.example`. Quem começa do zero precisa escrever antes um arquivo em texto puro, que é o que o EnvGuard quer evitar.

### 60.1 Telas

1. **Criar arquivo** aparece na página do projeto, ao lado de **Anexar arquivos** (em destaque quando o projeto não tem arquivo), e na aba **Arquivos**, ao lado de **Enviar arquivos**. Para caber, **Proteger uma pasta** vai para **Mais ações** na aba Arquivos.
2. O modal pergunta o **ambiente**. Se o projeto já tem outros arquivos, pergunta também com o que começar: em branco, ou com os mesmos nomes de variáveis de um deles. Só os nomes, que a tela já mostra hoje sem aprovação; nunca os valores.
3. **Continuar** abre o editor de sempre, com **Adicionar variável** e **Gerar valor**. O botão é **Criar arquivo**.
4. Pela página do projeto, o arquivo já nasce nele. Pela aba Arquivos, nasce sem projeto, e o fim oferece **Colocar num projeto**, como no envio.
5. Proteger uma pasta sem `.env` nem modelo oferece **Começar do zero**, que leva a **Criar arquivo**, em vez de só dizer que não achou nada.

### 60.2 Regras

1. Criar não pede aprovação, como enviar e proteger: nenhum valor guardado é mostrado. Editar depois pede, como hoje.
2. Nada é gravado antes de **Criar arquivo**. Cancelar, fechar ou deixar o prazo passar não deixa arquivo, nem vazio.
3. Os valores vão da página para a memória e saem cifrados. Nunca há um arquivo em texto puro no disco.
4. O arquivo abre com todas as chaves aprovadas (§58.8). Enquanto **conferir quem tem acesso** estiver pendente, criar também espera.
5. Um ambiente que o projeto já tem é recusado embaixo do campo, antes de abrir o editor, e conferido de novo ao gravar.
6. É preciso ao menos uma variável. Uma variável pode ficar sem valor: o editor diz quantas faltam, e o aviso depois de criar diz quais.
7. A auditoria registra a criação e os nomes, sem valores.

### 60.3 Decisões do autor (28/12/2026)

- **152.** Criar um arquivo não pede aprovação.
- **153.** Dá para começar com os nomes de outro ambiente do mesmo projeto, sem os valores.
- **154.** Variável sem valor é aceita, com aviso.
- **155.** Na aba Arquivos, Proteger uma pasta vai para Mais ações.

### 60.4 Notas de implementação

- `internal/cli/newfile.go` escolhe o lugar, cifra e grava; `internal/homepage/create.go` tem o modal e serve o editor. O editor é o mesmo (`editor.Session` com `New`), servido pela própria janela, porque não há liberação a aprovar.
- O lugar é o de sempre: na pasta do projeto deste computador, o endereço dela no cofre; sem pasta, o lugar do projeto; sem projeto, `a-organizar/`. O arquivo se chama `.env.<ambiente>.enc` no projeto e `<ambiente>.env.enc` sem projeto.
- As chaves e o ambiente são conferidos ao abrir e de novo ao gravar. Se alguém ganhou ou perdeu acesso enquanto a pessoa escrevia, nada é gravado, e a tela pede para criar de novo.
- Os nomes só vêm de um arquivo do próprio projeto; outro caminho no pedido é recusado.
- Quais variáveis ficaram sem valor só se sabe ao criar: depois, o vazio também está cifrado. Por isso a página do projeto não mantém a contagem.
- **Começar do zero** abre o projeto daquela pasta ou, sem um, **Novo projeto** com a pasta preenchida.
- Não há risco novo: o caminho é o do envio de arquivos (R60), sem ler nenhum valor.
- No mesmo teste, um erro da rc.2: ao voltar do seletor de pastas para **Novo projeto**, **Proteger uma pasta** abria por cima.

Testes T374 a T381 (doc 03).

## 61. Aplicações dentro do projeto (issue #55)

**Aprovado pelo autor em 28/12/2026 e implementado no mesmo dia.** Um projeto costuma ter mais de um programa, como um site e uma API, cada um com `dev` e `prd`. Antes, o projeto aceitava um arquivo só por ambiente, a pasta era do projeto inteiro, e um arquivo sem projeto não podia ser editado.

| Projeto Loja: aplicação | Ambiente | Pasta neste computador |
|---|---|---|
| site | dev | `~/src/site` |
| site | prd | `~/src/site` |
| api | dev | `~/src/api-dev` |
| api | prd | `~/src/api-prd` |

### 61.1 Telas

1. **Projeto continua sendo a raiz.** Na página dele, os arquivos aparecem agrupados pela aplicação, cada um com a sua pasta. Sem aplicação, a página fica como hoje.
2. **Aplicação (opcional)** é um campo do arquivo, ao lado do Ambiente, em Criar arquivo, Enviar arquivos e Anexar. Não tem cadastro próprio; as que o projeto já usa vêm como sugestão.
3. **A pasta é do arquivo.** "Pastas e computadores", no menu do projeto, sai. No ⋯ do arquivo, **Aplicação, ambiente e pasta** muda os três e substitui **Trocar o nome do ambiente**.
4. **Novo projeto** pede só o nome.
5. **Arquivo sem projeto** ganha **Editar valores**, com a aprovação de sempre.
6. A aba **Arquivos** passa a se chamar **Variáveis** (§62).

### 61.2 Regras

1. No mesmo projeto, só é recusado o mesmo par aplicação e ambiente. A recusa fica embaixo do campo.
2. Vários arquivos podem ter a mesma pasta, e cada computador tem as suas. Uma pasta continua sendo de um projeto só.
3. O nome da aplicação segue a regra do ambiente: a-z, 0-9, `-` e `_`.
4. Mudar aplicação, ambiente ou pasta não pede aprovação e fica na auditoria.
5. **Herdar variáveis** (§54) continua por ambiente: o `dev` de cada aplicação recebe o `dev` da origem. Se a origem tem aplicações, a pessoa escolhe qual delas.

### 61.3 `run` e `edit`

- **Na pasta com um arquivo só:** `envguard run -- cmd`.
- **Na pasta com mais de um:** `envguard run dev -- cmd`. Sem o ambiente, vale o padrão, se ele for de um dos arquivos da pasta; senão, o comando lista e não escolhe.
- **De qualquer pasta:** `envguard run loja/api:dev -- cmd`. `loja:dev` funciona enquanto só um arquivo da Loja for `dev`; com mais de um, o comando lista os que existem.
- **A aprovação** mostra projeto, aplicação e ambiente.
- Uma subpasta usa a pasta cadastrada mais próxima acima dela, como hoje.

### 61.4 Segurança e formato

- A aplicação e a pasta ficam no `projetos.json`, dentro das partes assinadas. Quem escreve no repositório do cofre não consegue fazer `loja/api:dev` entregar o arquivo de outra aplicação (amplia o R62).
- O `projetos.json` passa à versão 4 quando algum arquivo tiver aplicação ou pasta própria. As versões anteriores do EnvGuard recusam o arquivo, em vez de escolher o arquivo errado: todos os computadores precisam atualizar antes.
- **O que já existe continua funcionando.** Na primeira mudança feita num projeto, a pasta dele passa para cada arquivo, sem perguntar. Os comandos de hoje não mudam.

### 61.5 Decisões aprovadas

- **156.** Projeto é a raiz; Aplicação é um campo opcional do arquivo.
- **157.** A pasta é do arquivo, em cada computador, e não mais do projeto.
- **158.** Só o par aplicação e ambiente não se repete no projeto.
- **159.** Arquivo sem projeto pode ser editado.
- **160.** O comando é `projeto/aplicação:ambiente`.

### 61.6 Notas da implementação

- `internal/registry/files.go` guarda, no projeto, a aplicação de cada arquivo com um id próprio e, na parte de cada computador, a pasta de cada id. Renomear o arquivo não muda a pasta. `internal/cli/apps.go` aplica as regras; `internal/homepage/place.go` tem o modal **Aplicação, ambiente e pasta**.
- **Diferenças em relação à proposta:**
  - A pasta que o projeto já tinha não é copiada para cada arquivo. Um arquivo sem pasta própria continua seguindo a do projeto, e dar uma a um deles não mexe nos outros. Os projetos de antes ficam como estavam, sem subir de versão.
  - Por isso, enquanto um projeto tiver uma pasta dessas, o menu dele mostra **Pastas do projeto** (antes, Pastas e computadores).
  - **Trocar o nome do ambiente** continua só nos arquivos que não ficam num projeto do cofre: os sem projeto e os antigos, guardados na pasta do projeto.
  - **Novo projeto** mostra o campo da pasta só quando ela já vem preenchida, em **Proteger uma pasta** e **Começar do zero**.
- Uma pasta de arquivo alterada fora do EnvGuard invalida a assinatura da parte daquele computador, e `run` e `edit` param, como já acontecia com a do projeto.

Testes T382 a T391 (doc 03).

## 62. Arquivos seguros (issue #56)

**Aprovado pelo autor em 28/12/2026 e implementado no mesmo dia.** Nem todo segredo é uma lista de variáveis: há certificados, JSON de conta de serviço e keystores.

### 62.1 Telas

1. **Segredos** passa a ter quatro abas: **Projetos**, **Variáveis** (a atual Arquivos), **Arquivos seguros** e **Chaves SSH**.
2. **Enviar arquivo seguro:** um ou vários, de qualquer tipo, com até **10 MB** cada. Dá para marcar os projetos na hora ou depois. No fim, oferece apagar o original de Downloads (§31.5).
3. **Baixar** entrega o arquivo ao navegador e lembra de apagá-lo depois de usar.
4. No ⋯: **Renomear**, **Anexar a projetos**, **Substituir** e **Excluir**.
5. A página do projeto ganha a seção **Arquivos seguros**.

### 62.2 Regras

1. Um arquivo seguro pode estar em vários projetos, como uma chave SSH. Anexar só organiza e não dá acesso.
2. Enviar não pede aprovação. Baixar, substituir e excluir pedem autenticação completa, sem valer o intervalo sem novo código.
3. O conteúdo é cifrado na memória para todas as chaves aprovadas (§58) e nunca é gravado aberto pelo EnvGuard. O nome, o tamanho e a data ficam visíveis, como os nomes das variáveis.
4. Dar e tirar acesso, Completar o acesso, Perdi meu computador e a chave de recuperação valem também para eles.
5. O EnvGuard não abre nem mostra o conteúdo, e o arquivo sai sempre como download.
6. O limite existe porque o cofre é um repositório git e guarda cada versão enviada. Substituir muito um arquivo grande faz o cofre crescer, e a tela diz isso.
7. Computadores com versão anterior ignorariam esses arquivos ao tirar um acesso. Por isso, o primeiro arquivo seguro também passa o `projetos.json` à versão 4.

**Fora:** entregar o arquivo direto a um comando, porque exigiria gravá-lo aberto no disco, onde um agente consegue ler.

### 62.3 Decisões aprovadas

- **161.** Quatro abas; Arquivos passa a se chamar Variáveis.
- **162.** Qualquer tipo de arquivo, com até 10 MB.
- **163.** Enviar não pede aprovação; baixar, substituir e excluir pedem.
- **164.** O uso direto num comando fica fora.

### 62.4 Notas da implementação

- **Formato.** Cada arquivo é um `seguros/<id>.env.enc` no cofre, no mesmo formato dos outros, com uma variável só. O conteúdo cifrado começa com `envguard-arquivo:v1:<id>`. Por isso, um arquivo trocado por outro dentro do cofre não abre, e o conteúdo copiado para um arquivo de variáveis é recusado por `run`, `edit`, Baixar uma cópia, herança e Trocar todas as chaves (`internal/safefiles`).
- **Quem abre.** Usa o caminho dos arquivos novos (§58.8): todas as chaves aprovadas e nenhuma outra. Dar e tirar acesso, Completar o acesso e as recuperações percorrem a pasta `seguros/` como as demais.
- **O nome não é prova.** Nome, tamanho e data ficam numa linha legível, sem assinatura. Quem escreve no cofre pode trocá-los, mas não o conteúdo. O tamanho na página que baixa vem do conteúdo aberto.
- **Baixar** passa por duas telas: a aprovação e a página que entrega o arquivo, uma vez só, sempre como download e sem cache. O conteúdo sai da memória depois.
- **Substituir** cifra o novo antes de pedir a aprovação e confere, depois dela, se o arquivo e as chaves continuam os mesmos.
- **Baixar uma cópia** de um projeto não inclui os arquivos seguros. A lista de Desinstalar avisa.
- O envio e a sincronização com o repositório têm até 3 minutos, porque um arquivo de 10 MB pode não caber no limite de antes.
- O registro passa à versão 4 no primeiro arquivo seguro e não volta. Se a marca se perder numa sincronização, a gravação seguinte a repõe.

Riscos R63 e R64 (doc 01); testes T392 a T402 (doc 03).

## 63. Chaves SSH: servidor intermediário e túneis (issue #57)

> Status: **aprovado e implementado em 28/12/2026** (decisões 165 a 170). Figma: página "#57 · Chaves SSH: servidor intermediário e túneis". Revê o §41.7, que deixava `ProxyJump` e túneis para depois.

**Pedido do autor.** "Ao adicionar servidor SSH tenha mais parâmetros, ex.: LocalForward, ProxyJump."

**Hoje.** O cadastro tem nome, endereço, porta e usuário. O `ssh` roda sem o `~/.ssh/config` e com os túneis desligados (§41.4).

### 63.1 Jornada simulada

O banco da Ana só é alcançado pelo servidor `bastion`, e ela o abre no computador pela porta 5433.

1. Em **Adicionar servidor**, ela escolhe a sugestão `banco` do `~/.ssh/config`. *Atrito evitado:* o intermediário e as portas já vêm preenchidos.
2. Se o `bastion` ainda não está no EnvGuard, a tela diz isso e oferece cadastrá-lo primeiro, sem perder o que foi preenchido.
3. **Continuar** pede uma aprovação. *Atrito:* sem intermediário, ler a identificação não pede nada. Aqui é preciso entrar no `bastion` para chegar ao `banco`, e a tela explica.
4. `envguard ssh banco` abre o terminal e os túneis, com uma aprovação só.
5. Se ela quer só o banco, usa `envguard ssh --tunel banco`: os túneis ficam abertos até Ctrl+C.
6. Num segundo terminal, a porta 5433 já está em uso. *Atrito evitado:* o terminal abre, com um aviso de que aquele túnel não foi aberto de novo.

### 63.2 As opções

Ficam em **Mais opções**, fechado para quem não precisa. Cada campo mostra embaixo o nome do parâmetro do `ssh`.

| Na tela | Parâmetro | Como funciona |
|---|---|---|
| **Passar por outro servidor** | `ProxyJump` | Lista dos servidores já cadastrados. O intermediário pode ter o seu próprio, até 3 no caminho. Um caminho que volta ao início é recusado |
| **Trazer uma porta do servidor** | `LocalForward` | Porta neste computador, endereço e porta vistos do servidor. Até 10 |
| **Proxy pelo servidor** | `DynamicForward` | Uma porta SOCKS neste computador |
| **Manter a conexão ativa** | `ServerAliveInterval` | A cada quantos segundos. Vazio: desligado, como no `ssh` |

As portas abrem só em `127.0.0.1`: outros computadores da rede não as alcançam.

### 63.3 Como conecta

- **Intermediário:** o próprio EnvGuard entra nele, com a chave dele e a identificação salva, e entrega o caminho ao `ssh` por uma porta local que aceita uma única conexão. Não usa o `ProxyJump` do `ssh`, que abre outro `ssh` sem as proteções do §41.4, nem o `ProxyCommand`, que passa por um interpretador de comandos.
- **O destino continua conferido de ponta a ponta:** o `ssh` e o agente comparam a identificação do destino. Um intermediário trocado não consegue se passar por ele.
- **Uma aprovação** libera uma conexão, com a chave de cada servidor do caminho. Cada chave é usada uma vez e apagada.
- **Antes da aprovação** só dá para conferir a identificação do primeiro servidor. As outras são conferidas ao conectar e, se mudaram, a conexão para.
- **Testar**, **Instalar no servidor** e **Tirar a chave antiga** usam o mesmo caminho.
- **Com um comando** (`envguard ssh banco -- uptime`), os túneis não abrem.
- **Porta ocupada:** com o terminal, abre sem aquele túnel e avisa. Com `--tunel`, para antes de pedir a aprovação.
- **Teste de viabilidade no Linux (28/12/2026):** com dois servidores fictícios e o `ssh` do sistema, o caminho e o túnel funcionaram e a chave do destino assinou uma vez. Com o código pronto, os testes do caminho e do túnel passaram também no Windows e no macOS, com o `ssh` de cada um. Falta conferir com servidores reais.

### 63.4 Aprovação e gravação

- A aprovação mostra **Caminho** ("bastion → banco"), cada porta ("porta 5433 deste computador → 10.0.0.8:5432") e as chaves usadas. O celular mostra o mesmo no texto do pedido; a página dele não muda.
- Com um túnel, a tela diz: "Enquanto a conexão estiver aberta, qualquer programa deste computador pode usar essa porta."
- As opções ficam no `ssh.json`, dentro da assinatura do servidor. Alterar o caminho ou uma porta fora do EnvGuard impede a conexão.
- **Versões anteriores:** a primeira opção gravada passa o `ssh.json` à versão 2, e os computadores não atualizados deixam de abrir as chaves SSH até atualizar. Sem isso, conectariam ignorando o caminho.
- Remover um servidor usado como intermediário é recusado, com a lista de quem depende dele.

### 63.5 Fora

- `ProxyCommand` e `LocalCommand`: executam um comando qualquer neste computador.
- `ForwardAgent`: entrega o uso da chave ao servidor. O **Passar por outro servidor** resolve o mesmo caso.
- `RemoteForward`: abre uma porta deste computador para o servidor. Entra depois, se fizer falta.
- Um campo livre para qualquer parâmetro: deixaria passar os itens acima.

### 63.6 Riscos e testes previstos

- **R65 (novo).** Túnel aberto: qualquer programa ou agente deste computador usa a porta enquanto a conexão durar. Tratamento: só `127.0.0.1`, aviso na aprovação, túneis só em sessão ou `--tunel`. O residual fica.
- **R66 (novo).** Intermediário comprometido: vê para onde a conexão vai e pode derrubá-la, mas não lê nem altera o conteúdo, porque a identificação do destino é conferida.
- R44 e R45 passam a valer para cada servidor do caminho.
- Testes: caminho com 1 e 3 servidores; caminho circular; identificação trocada no meio e no fim; cada chave usada uma vez; opção adulterada; porta ocupada; túnel só em `127.0.0.1`; comando sem túnel; leitura do `~/.ssh/config`; versão 2; aprovação e celular mostrando tudo.

### 63.7 Decisões aprovadas

- **165.** Quatro opções: `ProxyJump`, `LocalForward`, `DynamicForward` e `ServerAliveInterval`.
- **166.** O intermediário é um servidor já cadastrado, com a chave no cofre.
- **167.** Uma aprovação para o caminho inteiro.
- **168.** `envguard ssh --tunel <servidor>` abre só os túneis.
- **169.** `RemoteForward` fica fora por enquanto.
- **170.** `ProxyCommand`, `LocalCommand` e `ForwardAgent` ficam fora de vez.

### 63.8 Notas da implementação

- **Uma porta de uma conexão só.** O EnvGuard entra em cada servidor do caminho (`internal/sshkeys/path.go`), abre a conexão até o destino e a entrega ao `ssh` numa porta local que aceita uma conexão e se fecha. O `ssh` liga em `127.0.0.1`, mas confere a identificação salva do destino.
- **Nome novo na auditoria.** Ler a identificação atrás de outro servidor é um pedido próprio, `ssh-read`: entra no caminho, não faz login no destino e não roda nada.
- **Sem nova leitura quando não precisa.** Se o `known_hosts` já conhece o destino, a aprovação é dispensada. Editar só o nome, o usuário ou as portas salva direto.
- **Sugestões.** Do `~/.ssh/config` vêm `ProxyJump`, `LocalForward`, `DynamicForward` e `ServerAliveInterval`. De um `ProxyJump` com vários servidores, só o último preenche o campo; cadastre os anteriores nele. Uma porta aberta para outros computadores (`0.0.0.0`) não é sugerida.
- **Excluir uma chave** também é recusado quando um servidor dela é caminho para um servidor de outra chave.
- **Ctrl+C com `--tunel`** fecha as portas mesmo que o sinal chegue só ao EnvGuard, e sai com 0.
- **Ainda não funciona com** `git`, `scp` e VS Code, como no §41.7.

Riscos R65 e R66 (doc 01); testes T403 a T416 (doc 03).

## 64. Projetos e chaves que sumiam da tela (correção, 29/12/2026)

Depois de atualizar para a v0.7.0-rc.4, a janela do Windows não mostrava os projetos nem as chaves SSH, e a aba **Chaves SSH** dizia que o computador não estava configurado. O cofre estava completo. Achado do autor.

- **Causa na janela.** O EnvGuard guardava, até fechar, uma falha ao abrir a configuração deste computador. No Windows, ler e trocar esse arquivo ao mesmo tempo falha por um instante, e isso é mais provável ao abrir depois de atualizar, quando o Windows também atualiza o WSL ligado a ele.
- **Correção.** A falha não é mais guardada: a página seguinte lê de novo. A leitura e a troca do arquivo tentam outra vez por até 2 segundos, em intervalos curtos, quando ele está em uso (eram meio segundo e 7 tentativas; no Windows da publicação da v0.7.0-rc.10, não bastaram).
- **Sem ler, a tela diz que não leu.** Em Projetos aparece "Os projetos não aparecem porque não foi possível lê-los agora", com o aviso de não criar de novo. Antes, a lista parecia vazia.
- **WSL e outros computadores atrasados.** O que era criado no Windows só chegava ao WSL quando o EnvGuard era aberto nele. Agora `envguard ssh`, sem nome, busca as novidades antes de listar. `envguard ssh <servidor>`, `run` e `edit` buscam quando não acham o nome ou o ambiente aqui, e procuram de novo. Sem rede, avisam e seguem com o que há.
- **O que não muda.** O `run` que acha o arquivo continua sem consultar o repositório (doc 05, C9): um valor editado em outro computador chega ao abrir o EnvGuard, em **Sincronizar** ou no `edit` do terminal.

Testes T417 a T419 (doc 03).

## 65. Página do projeto em abas (issue #58)

**Aprovado pelo autor em 29/12/2026 e implementado no mesmo dia.** Num projeto com muitos arquivos de variáveis, é preciso rolar a página inteira para chegar a Arquivos seguros e Chaves SSH. Achado do autor.

### 65.1 Telas

1. **Abas na página do projeto**, na mesma ordem das de Segredos e com a quantidade: **Variáveis**, **Arquivos seguros** e **Chaves SSH**. **Usar no terminal** fica em Variáveis. O nome, **Mais ações** e os avisos do projeto ficam acima das abas.
2. **Aplicações que abrem e fecham**, em Variáveis. A linha recolhida mostra a aplicação, os ambientes e os avisos. **Abrir todas** e **Recolher todas** ficam ao lado da busca.
3. **Buscar no projeto**, por aplicação, ambiente, nome do arquivo ou nome da variável. Abre só as aplicações com resultado.

### 65.2 Regras

1. Até 6 arquivos, tudo aberto e sem busca, como hoje. Com mais de 6, aparece a busca e, se houver mais de uma aplicação, elas começam recolhidas.
2. Arquivos sem aplicação, num projeto que tem aplicações, ficam no grupo **Sem aplicação**. Num projeto sem aplicações não há grupos: a lista fica como hoje, com a busca.
3. Depois de uma ação, a pessoa volta para a mesma aba, com a aplicação do arquivo aberta.
4. Um aviso de um arquivo nunca fica escondido: aparece na linha recolhida.
5. O que está aberto não é gravado. A aba fica no endereço da página, e um endereço sem aba abre Variáveis.
6. Abre e fecha pelo teclado e funciona sem script.

Nada muda no cofre, nos comandos nem na segurança: a busca usa só nomes, que já aparecem na tela.

### 65.3 Decisões aprovadas

- **171.** Três abas na página do projeto, com a quantidade.
- **172.** Aplicações recolhidas em projetos com mais de 6 arquivos.
- **173.** Busca dentro do projeto, só por nomes.

### 65.4 Notas da implementação

- `internal/homepage/tabs.go`. A aba, a aplicação aberta, a busca e **Abrir todas** ficam só no endereço (`parte`, `aberta`, `busca` e `todas`), e as ações e as aprovações levam o endereço de volta.
- A busca vai com Enter ou **Buscar**, como na aba Variáveis de Segredos. Não filtra enquanto se digita.
- Mudar a aplicação de um arquivo volta com a aplicação nova aberta. Anexar vários arquivos de uma vez volta com todas recolhidas.
- Os arquivos sem pasta neste computador que não são de um projeto continuam numa lista só, agora com a busca.

Testes T420 a T424 (doc 03).

### 65.5 Botões de uma palavra (29/12/2026)

Pedido do autor: "arquivo", nos botões da página do projeto, confundia, porque a pessoa está em **Variáveis** e a aba do lado se chama **Arquivos seguros**.

- **174.** Os botões do topo têm uma palavra só, porque a aba já diz do que se trata: **Novo** (**Nova**, em Chaves SSH), **Anexar** e **Enviar**, em Segredos e na página do projeto. O nome inteiro aparece ao parar o mouse em cima, e o leitor de tela o lê: "Novo ambiente", "Anexar variáveis", "Enviar arquivos .env". Com a lista vazia, o botão do meio da tela continua com o nome inteiro.
- **Criar arquivo** (§60) passa a ser **Novo ambiente** no título da janela e do editor, e o botão que grava é **Criar**.
- A linha da aplicação não conta mais os arquivos, porque já mostra os ambientes; sem ambiente, diz quantos são. O topo do projeto mostra só as aplicações, e a aba, a quantidade.
- "Arquivo" fica onde há um de verdade: enviar, renomear e baixar.

## 66. Navegação: a mesma aba é a mesma tela (issue #59)

**Aprovado e implementado em 29/12/2026** (issue #59). Telas na página "#59" do Figma. Achado do autor: a página do projeto tem as abas de Segredos, mas não as ações delas, e a navegação foi resolvida ponto a ponto, sem olhar o conjunto.

### 66.1 O que está errado

1. **O mesmo nome, telas diferentes.** No projeto, Chaves SSH só tem Anexar, Ver a chave e Tirar; Arquivos seguros não tem Renomear, Substituir nem Excluir. Em Segredos, Variáveis não deixa editar um arquivo que já tem projeto.
2. **A pessoa sai do projeto sem querer.** Para criar uma chave para um projeto, ela sai dele, cria, volta e anexa. **Ver a chave** e o fim do envio de um arquivo seguro levam à lista geral.
3. **Projetos está no nível errado.** É uma aba ao lado do que ele contém, e por isso há abas iguais dentro de abas.
4. **Cada lista tem um desenho:** o lugar dos botões, onde ficam as outras ações e se há busca.

### 66.2 Regras

1. **Projetos** é um item do menu, acima de **Segredos**. Segredos fica com três abas: **Variáveis**, **Arquivos seguros** e **Chaves SSH**, com a quantidade e o mesmo desenho das do projeto. Endereços antigos continuam abrindo a tela certa.
2. **A mesma aba é a mesma tela nos dois lugares.** Em Segredos, mostra tudo e diz o projeto na linha; no projeto, só o que é dele. O código tem uma tela por aba, e um teste falha se as ações ficarem diferentes.
3. **Botões do topo, na mesma ordem.** Variáveis: **Enviar** e **Novo**. Arquivos seguros: **Enviar**. Chaves SSH: **Nova** e **Trazer**. No projeto, há mais um: **Anexar**.
4. **Linha padrão:** nome, estado, um botão principal e o resto no **⋯**. O principal é **Editar valores**, **Baixar** e **Adicionar servidor**. Em cada servidor, é **Copiar**, com o comando ao lado; enquanto não foi testado, é **Testar**.
5. **O que é criado, trazido ou enviado no projeto já fica nele.** O modal diz em qual projeto. Cancelar, concluir e voltar de uma aprovação levam ao lugar onde a ação começou.
6. **Tirar deste projeto** e **Excluir do cofre** ficam separados no **⋯**. Excluir algo usado em outros projetos diz quais e oferece só tirar deste.
7. **Anexar** é igual nas três abas e tem a saída para criar ou enviar.
8. **Busca nas três abas**, por nomes. Em Segredos, o filtro **Sem projeto** mostra o que falta organizar; nele, em Variáveis, dá para marcar vários e anexar juntos.

### 66.3 Mais ações

| Onde | Ações |
|---|---|
| Projetos | Escolher as pastas de vários projetos |
| Segredos | Proteger uma pasta, Baixar uma cópia de vários projetos, Trocar todas as chaves, Mostrar arquivos que não existem mais, Excluir vários arquivos |
| Página do projeto | As de hoje |

### 66.4 O que não muda

O cofre, os comandos, as aprovações e o que cada ação pede. Anexar continua só organizando: não dá acesso a ninguém.

### 66.5 Decisões

- **175.** Projetos no menu; Segredos com três abas. Revê as quatro abas da decisão do §59.
- **176.** A mesma aba com as mesmas ações em Segredos e no projeto.
- **177.** O que nasce no projeto fica nele, e a ação termina onde começou.
- **178.** Linha padrão, com o resto no **⋯**, também em Chaves SSH.
- **179.** Excluir avisa dos outros projetos e oferece só tirar deste.

### 66.6 Notas de implementação

- `internal/homepage/secrets.go` guarda o que as abas têm em comum. Os modelos `variaveis`, `seguros` e `chaves` são os únicos que desenham uma aba, em Segredos e no projeto.
- **O lugar está no endereço.** A aba do projeto é `/projetos?projeto=X&parte=chaves`, e as ações (`/ssh/...`, `/seguros/...`) levam o projeto e a aba na consulta. O projeto só vale se existir no registro; senão, a volta é para Segredos.
- `Create` e `Bring` devolvem o id da chave, para anexá-la. Se anexar falhar, a chave fica no cofre e a tela diz que ela ficou sem projeto.
- **Projetos desta chave** (`sshProjects`) é novo e grava `key_projects` na auditoria. Como nos arquivos seguros, não muda quem abre a chave.
- **Usar no terminal** virou uma linha, com a explicação e o segundo comando em **Como usar**.
- **A busca aparece sempre que a aba tem algo.** Revê o §65.2, que a mostrava só com mais de 6 arquivos; recolher as aplicações continua a partir daí.
- O ambiente padrão virou o selo **padrão**, com a explicação na dica.
- Em Segredos, a ação de uma variável se chama **Tirar do projeto**, porque ali não há "este".
- Conferido na janela, com dados fictícios: criar uma chave no projeto, cancelar, marcar projetos, os menus, excluir algo usado em outros projetos e negar uma aprovação, que volta à aba do projeto.

## 67. Projeto vazio e cliques lentos (v0.7.0-rc.7)

**Corrigido em 29/12/2026.** Dois achados do autor.

### 67.1 Excluir um projeto sem arquivos

Um projeto é um cadastro com nome (§59) e pode não ter arquivo nenhum, mas **Excluir** ainda procurava os arquivos dele no cofre e parava com "não está no cofre".

- Sem arquivos de variáveis, o projeto só sai da lista, em todos os computadores. **Não pede aprovação**, como criar e renomear: nenhum segredo sai do cofre. As chaves SSH e os arquivos seguros anexados continuam no cofre, e a janela diz isso.
- O código confere de novo, na hora de gravar, que não há arquivo ali. Com algum, recusa, e o caminho é o de sempre, com aprovação.
- As outras ações do projeto foram testadas com ele vazio (T436).
- Um arquivo criado e movido ou excluído antes do primeiro commit fazia o git recusar o commit inteiro, com os outros arquivos. Agora ele é deixado de fora.

### 67.2 Cliques lentos no Windows

Medido com um cofre fictício de 27 projetos e 79 arquivos, no Windows:

| Tela | Antes | Depois |
|---|---|---|
| Projetos | 1,18 s | 0,11 s |
| Variáveis | 1,26 s | 0,15 s |
| Página de um projeto | 0,43 s | 0,19 s |
| Chaves SSH | 0,39 s | 0,11 s |
| Auditoria | 0,57 s | 0,06 s |
| Segundo clique depois de abrir | 1,74 s | 0,28 s |

- **Uma leitura por tela.** A tela lia a lista de projetos e o cofre a cada vez que precisava de um nome. Agora lê uma vez, em `internal/homepage/pagereads.go`. A leitura não passa para a tela seguinte, e toda ação a descarta. Só vale para o que é mostrado: o que uma ação faz e o que a aprovação lista são lidos pelo próprio código deles.
- **Uma conferência por pasta.** Resolver os links de uma pasta custa caro no Windows e era feito quatro vezes por arquivo.
- **Nada de disco com a tela esperando.** A atualização em segundo plano conferia as pastas segurando o cadeado das respostas do git.
- Fica aberto: a primeira tela, logo ao abrir, ainda leva cerca de 1,5 s.

## 68. A lista de projetos sem o selo "Protegido"

**Implementado em 29/12/2026**, a pedido do autor (decisão 180). Revê o §53.

O selo dizia que as variáveis estavam no cofre e que não sobrou `.env` na pasta. Um projeto só com chaves SSH não o mostrava e parecia desprotegido, quando tudo o que está no cofre está protegido. A linha mostra só o que informa: o último uso ou, se houver algo a resolver, o aviso e o botão. Um `.env` esquecido na pasta continua avisado.

## 69. Levar a chave SSH aos servidores (issue #60)

> Status: **aprovado pelo autor em 30/12/2026** (decisões 181–190 no §69.11) e implementado no mesmo dia; o que saiu diferente está no §69.12. Falta testar com servidores reais, no Windows e no iPhone. A primeira versão foi escrita sobre o `main` (v0.6.1); esta foi refeita sobre a **v0.7.0-rc.8** e o commit seguinte (90bfc6b), que já trazem os §57 a §68. Revisa os §41.2, §41.2.1 e §41.3 e as decisões 95, 96, 100 e 178. O agente de uso único, os servidores intermediários e a aprovação por conexão (§41.4, §63) não mudam.

**O problema.** O autor quis criar uma chave e instalá-la em servidores que já usa, uns no `~/.ssh/config` e outros no EnvGuard, e se perdeu. Criar, cadastrar, instalar, testar e tirar a antiga são passos soltos, um servidor por vez. Na v0.7.0, **Instalar no servidor** ficou dentro do **⋯**.

Os problemas abaixo foram reproduzidos na v0.7.0-rc.8 com o servidor de teste, menos o 6 e o 15, vistos no código:

| # | Hoje | Resolvido em |
|---|---|---|
| 1 | Com a chave nova instalada e não testada, `envguard ssh` entra com a antiga sem dizer | §69.3, §69.6 |
| 2 | Chave pública incluída à mão: não há como dizer que o servidor passou a usá-la | §69.4 |
| 3 | Excluir a chave antiga no meio da troca apaga o servidor | §69.5 |
| 4 | Duas trocas seguidas: a primeira chave continua entrando, e o EnvGuard a esquece | §69.3 |
| 5 | Teste que falha deixa a troca pendente, sem cancelar | §69.3 |
| 6 | Tirar a antiga não avisa que `scp`, `git` e VS Code podem parar | §69.5 |
| 7 | Depois da troca, o arquivo antigo fica em `~/.ssh` sem aviso, e apagar exige um teste que já não pode dar certo | §69.5 |
| 8 | Servidor sem chave só pode ser removido | §69.4 |
| 9 | `Include` e `Match` no `~/.ssh/config` escondem servidores sem dizer | §69.7 |
| 10 | Só vê chaves que estão direto em `~/.ssh` | §69.7 |
| 11 | Não há como tirar uma chave de um servidor sem trocá-la | §69.5 |
| 12 | O mesmo servidor entra duas vezes com nomes diferentes | §69.7 |
| 13 | O atalho "Instalar em…" some depois do primeiro servidor da chave | §69.2 |
| 14 | A instalação pergunta a chave de hoje, que o EnvGuard já sabe | §69.2 |
| 15 | Trocar a chave de um servidor o tira do projeto, se a nova não estiver anexada a ele | §69.1 |

### 69.1 Cofre e projeto

Continua a regra do §66: **a mesma aba é a mesma tela** em Segredos e no projeto. O caminho novo é um só e abre dos dois lugares.

| | Em Segredos | No projeto |
|---|---|---|
| Servidores oferecidos | todos | os das chaves do projeto primeiro; depois, os outros |
| Chave criada ou trazida | sem projeto, ou nos que a pessoa marcar | já nasce no projeto (177) |
| No fim | volta para Segredos | volta para a aba do projeto |

- **O servidor aparece no projeto pela chave dele**, como hoje. Não há outra ligação para cuidar.
- **A troca não tira o servidor do projeto.** Se a chave antiga está em projetos e a nova não, o primeiro passo mostra "Anexar também a: Loja", já marcado.

### 69.2 O caminho

**Levar aos servidores** passa a ser o botão principal da chave, no lugar de **Adicionar servidor**, que vai para o **⋯**. Também abre sozinho depois de criar ou trazer uma chave, e pelo **⋯** do servidor, como **Trocar a chave**.

**Passo 1 de 3 · Escolher.** Uma lista única, com busca e várias marcações:

```
Levar a chave Trabalho 2026 aos servidores                 1 de 3
[ Buscar servidor                    ]

NO ENVGUARD
[x] prod         deploy@10.0.0.5      entra com  Trabalho       Loja
[x] banco        ana@10.0.0.9         entra com  Trabalho       por bastion
[ ] vps          root@vps.exemplo.com já tem esta chave
NO SEU ~/.ssh/config
[x] homologacao  ana@hml.exemplo.com  entra com  id_ed25519
[ ] github.com   serviço de git: inclua a chave pública no site dele

+ Outro servidor…                     Entro com senha, ou é Windows…
[x] Anexar também a: Loja             [Agora não]        [Continuar]
```

- **A chave de hoje já vem escolhida:** a do cofre, ou a do `IdentityFile`. Clicar nela permite trocar. Sem saber, a linha pede a escolha.
- Uma chave de arquivo com senha pede a senha **uma vez**, mesmo servindo a vários servidores. Ela não é guardada.
- Nenhum servidor vem marcado, menos ao entrar por **Trocar a chave**.
- Do `~/.ssh/config` vêm também o intermediário e as portas (§63). Se o intermediário não está no EnvGuard, a linha oferece incluí-lo, e ele é feito primeiro.
- **Agora não** guarda a chave e sai.

**Passo 2 de 3 · Conferir** a identificação de cada um, sem entrar neles.
- Conhecido por este computador: uma linha verde, sem perguntar.
- Desconhecido: mostra a identificação e pede **Conferi**, um a um. Não há "conferir todos".
- Atrás de um intermediário e desconhecido: ler a identificação pede uma aprovação própria, como no §63. É o único caso com uma aprovação a mais, uma para todos eles.
- Diferente da conhecida, ou sem resposta: sai do pedido, com o motivo. Os outros seguem.

**Aprovação, uma só:** "Instalar e testar a chave Trabalho 2026 em 3 servidores". Traz nome, usuário, endereço, caminho, identificação e a chave com que entra em cada um, e diz: "Nenhuma chave é removida." O celular mostra o número e os nomes; se não couberem, pede para olhar o computador.

**Passo 3 de 3 · Resultado**, atualizado enquanto trabalha (§47):

```
prod          Pronto: já entra com Trabalho 2026
banco         Não instalou: o servidor não aceitou a chave Trabalho    [Tentar de novo]
homologacao   Pronto: já entra com Trabalho 2026

2 servidores ainda aceitam a chave antiga.   [Tirar as antigas…]   [Concluir]
```

- Em cada servidor: entra com a de hoje, acrescenta a nova, sai, entra com a nova. **Só com o teste certo** o servidor passa a usar a nova.
- Uma falha não para os outros nem desfaz os que deram certo. **Tentar de novo** vale só para os que falharam e pede outra aprovação.
- Fechar a janela não perde nada: o estado fica em cada servidor.
- Até 20 servidores por aprovação, para a lista caber na leitura.

### 69.3 O estado de cada servidor

A linha mostra um estado e **um** botão, com o resto no **⋯** (178):

| Estado | Frase | Botão |
|---|---|---|
| Alterado fora do EnvGuard | Não conecta | nenhum; o **⋯** tem Remover |
| Sem chave | Escolha a chave com que ele entra | **Escolher** |
| Falta instalar | Trabalho 2026 ainda não está lá | **Instalar** |
| Troca parada | Entra com Trabalho; a troca para Trabalho 2026 não terminou | **Continuar** |
| Falta testar | Ainda não conectou com esta chave | **Testar** |
| Pronto | Conectou | **Copiar** |

- Vale o primeiro da lista. **Trabalho também entra** aparece como selo, e tirar fica no **⋯**.
- Na troca parada, o servidor aparece nas duas chaves, e o **⋯** tem **Já incluí a chave no servidor** (testa a nova) e **Cancelar a troca**. Cancelar volta à chave de hoje e avisa se a nova já foi incluída lá.
- **Chaves que ainda entram.** O servidor guarda as que o EnvGuard instalou ou usou e ainda não tirou. Uma segunda troca acrescenta à lista, não substitui. A tela diz "que o EnvGuard conhece".

### 69.4 Quem entra com senha, servidor Windows e painel do provedor

**Entro com senha, ou é Windows…** mostra a chave pública com **Copiar** e onde colar: no Linux, uma linha pronta para o terminal; no Windows, o arquivo certo para conta comum e para administrador; no provedor, o painel. Depois, **Já incluí: testar** termina igual ao caminho automático. O EnvGuard não pede nem recebe a senha do servidor.

**Editar** ganha o campo **Chave**, também nos servidores sem chave. A chave do servidor nunca muda sem um teste certo.

### 69.5 Tirar, apagar e excluir

- **Tirar as antigas…** (uma aprovação, vários servidores). Entra com a nova e apaga só a linha da antiga. Avisa: "O `scp`, o `git`, o VS Code e os outros computadores que usam esta chave deixam de entrar. A nova só funciona pelo `envguard ssh`." Quem precisa desses programas deixa a antiga.
- **Tirar uma chave de um servidor**, sem troca, só se outra chave do cofre já entrou nele. Sem isso, o EnvGuard recusa, para a pessoa não ficar de fora, e mostra a linha a apagar à mão.
- **O arquivo antigo em `~/.ssh`.** Quando nenhum servidor conhecido depende mais dele, o resultado diz que ele continua lá e oferece **Guardar no cofre e apagar o arquivo…**. Com aprovação, o EnvGuard guarda a cópia, abre-a de novo e a compara antes de apagar. A recusa para a chave que o git do cofre usa continua (§41.7), e o aviso lembra do GitHub e de outros lugares que o EnvGuard não vê.
- **Excluir a chave** não apaga servidores: eles ficam **Sem chave** ou voltam à outra que têm. A confirmação lista onde ela ainda entra e oferece tirá-la de lá antes. A recusa do §63 (chave de um servidor que é caminho para outro) e o **Só tirar deste projeto** (179) continuam.
- **Renomear a chave** entra no **⋯** dela.
- No servidor, a linha passa de `envguard` a `envguard-<8 letras do identificador>`, para diferenciar as chaves. O nome continua sem ir (R48).

### 69.6 Terminal

- `envguard ssh` sozinho, na pasta de um projeto, lista primeiro os servidores das chaves dele.
- Na troca parada, avisa antes da aprovação: "entrando com Trabalho; a troca para Trabalho 2026 não terminou".
- Sem chave ou falta instalar: para antes da aprovação e diz onde resolver.
- `envguard ssh <nome>` continua sendo só o nome do servidor.

### 69.7 O que é lido do computador

- **`Include`** passa a ser seguido só dentro de `~/.ssh`, até 5 níveis e 50 arquivos, sem executar nada. **`Match`** continua ignorado. Se algo ficou de fora, a lista diz: "Parte do seu `~/.ssh/config` não foi lida."
- **Chaves fora de `~/.ssh`** citadas em `IdentityFile` aparecem na lista. **Outro arquivo…** abre o seletor de sempre.
- **Servidor repetido** (mesmo endereço, porta, usuário e caminho): a tela diz "Já está no cofre como prod" e segue com ele. Mesmo nome e endereço diferente: pede outro nome.
- **No WSL,** cada lado lê o próprio `~/.ssh`; servidores e chaves vêm do cofre e são os mesmos.

### 69.8 Dados

O servidor ganha dois campos no `ssh.json`, dentro da assinatura: `nova` (chave da troca em andamento) e `ainda_entram` (chaves públicas conhecidas e não tiradas, com o nome). `chave` passa a aceitar vazio.

- **Versão 3**, só a partir do primeiro campo novo gravado. Como na versão 2 (§63), os computadores não atualizados deixam de abrir as chaves SSH até atualizar.
- **Muda uma escolha do §41.10:** a troca em andamento sai da auditoria deste computador e vai para o cofre. Assim, o outro computador também a vê, e nenhuma chave antiga é esquecida. "Conectou" continua vindo da auditoria.
- **Quem já usa:** na primeira gravação, o que a auditoria sabe da troca passa para o servidor. Chaves esquecidas antes disso (problema 4) são procuradas na auditoria e voltam à lista.

### 69.9 Segurança

- **R48 (revisto):** instalar e testar cabem numa aprovação porque nenhum dos dois tira acesso. Tirar continua separado, com outra aprovação e só depois do teste.
- **R67, novo · uma aprovação para vários servidores:** um programa poderia incluir um servidor a mais e contar com a pressa. Todos estão no pedido e no hash, com usuário, endereço, caminho, identificação e chave; até 20; servidor gravado por outro computador vem destacado; se algo muda depois do clique, aquele servidor não é tocado. **Residual:** quem aprova sem ler.
- **Apagar o arquivo** passa a depender de a cópia do cofre abrir e ser igual, e não de um teste.
- **Auditoria:** um evento por servidor, com o resultado, sob o mesmo pedido. Só nomes, endereços e chaves públicas.
- Nenhuma garantia (G1–G4) muda.

**Fora:** entrar com senha para instalar; instalar sozinho em servidor Windows; `git`, `scp` e VS Code com a chave do cofre (§41.7); troca automática por prazo.

### 69.10 Etapas e testes

| Etapa | O que entrega | Resolve |
|---|---|---|
| **A. Correções** | versão 3; estados; cancelar a troca; excluir sem apagar servidor; escolher a chave; avisos no terminal e ao tirar a antiga | 1 a 6, 8 |
| **B. Caminho único** | Levar aos servidores, em Segredos e no projeto; leitura do config; senha e Windows; repetidos | 9, 10, 12 a 15 |
| **C. Limpeza** | tirar sem troca; arquivo antigo; renomear; lista do terminal | 7, 11 |

- **T442** O caso do autor: chave nova levada, num pedido só, a um servidor do EnvGuard e a um do `~/.ssh/config`, sem redigitar endereço nem escolher a chave de hoje.
- **T443** O mesmo caminho em Segredos e no projeto, com a volta para o lugar de origem; o servidor trocado continua no projeto.
- **T444** Um servidor falha e os outros terminam; tentar de novo só mexe no que falhou.
- **T445** Dados, caminho, identificação ou arquivo de chave mudam depois da aprovação: aquele servidor não é tocado.
- **T446** A chave do servidor só muda com o teste certo; troca parada avisa no terminal; cancelar volta à de hoje.
- **T447** Duas trocas seguidas: as duas antigas continuam na lista até serem tiradas.
- **T448** Excluir uma chave não apaga servidor; servidor sem chave aceita outra.
- **T449** Chave incluída à mão: **Já incluí: testar** conclui a troca.
- **T450** Tirar uma chave é recusado sem outra já testada naquele servidor.
- **T451** O arquivo só é apagado se a cópia do cofre abre e é igual; a chave do git do cofre é recusada.
- **T452** `Include` fora de `~/.ssh`, em círculo ou em excesso não é seguido; `ProxyCommand` e `Match exec` nunca executam; a tela avisa o que não leu.
- **T453** Servidor atrás de intermediário: conhecido não pede a leitura; desconhecido pede uma para todos.
- **T454** Versões 1 e 2 lidas e convertidas, com a troca em andamento e as antigas da auditoria; a versão anterior recusa a 3 sem estragar o arquivo.
- **T455** Servidor repetido leva ao que já existe.

### 69.11 Decisões do autor (30/12/2026)

- **181.** Uma aprovação para instalar e testar, em vários servidores; tirar continua separado (revisa a 100).
- **182.** A troca em andamento e as chaves que ainda entram vão para o `ssh.json`, na versão 3.
- **183.** Excluir a chave deixa os servidores, sem chave.
- **184.** Apagar o arquivo antigo depois de conferir a cópia do cofre, sem exigir teste de conexão (amplia a 95).
- **185.** Seguir `Include` dentro de `~/.ssh` (amplia a 96).
- **186.** O ambiente não vira atalho no `envguard ssh`.
- **187.** O servidor aparece no projeto pela chave (§59), sem ligação própria com projeto e ambiente; a troca leva a chave nova para os mesmos projetos.
- **188.** A aba Chaves SSH continua organizada por chave (§66), sem uma vista de servidores.
- **189.** **Levar aos servidores** é o botão principal da chave; Adicionar servidor vai para o **⋯** (revisa a 178).
- **190.** Excluir a chave e remover o servidor continuam também no projeto, com o aviso do §66.

### 69.12 Notas de implementação (30/12/2026)

Código em `internal/cli/sshcarry.go` e `internal/homepage/sshcarry.go`; dados em `internal/sshkeys/store.go`.

O que ficou diferente do texto aprovado:

- **A senha da chave de arquivo e "Anexar também a"** ficam no passo 2, e não no 1. Só depois da escolha se sabe quais arquivos têm senha e quais projetos faltam.
- **A chave de hoje** é um seletor sempre visível em cada linha, em vez de um nome que se clica.
- **Serviços de git** (`github.com` e parecidos) aparecem desabilitados, com a explicação ao lado.
- **Trocar a chave**, no **⋯** do servidor, pergunta antes qual chave vai para lá: uma do cofre ou uma nova. Depois, o caminho é o mesmo, com aquele servidor marcado.
- **+ Outro servidor…** abre o cadastro e volta com as marcações. Elas ficam só na memória do EnvGuard aberto; a senha nunca é guardada nem volta para a página.
- **Outro arquivo…** envia a chave pelo formulário, sem gravar arquivo temporário.
- **Um servidor cujo resultado é incerto** (a conexão caiu depois de instalar) fica como troca parada, com **Continuar**.
- Na chave criada dentro de um projeto, "Anexar também a" não repete esse projeto: ela já nasce nele.

Limites que continuam: as chaves esquecidas antes da versão 3 só voltam se estiverem na auditoria deste computador, e a lista de chaves que ainda entram traz apenas as que o EnvGuard conhece.

## 70. A chave de recuperação e o acesso tirado, vistos do outro computador (issue #62)

> Status: **aprovado pelo autor em 31/12/2026** (decisões 191–193) e implementado no mesmo dia. Resolve os problemas 46 e 47 do `docs/atritos.md`. Falta testar com dois computadores de verdade. Telas no Figma, página #62.

### 70.1 Por quê

- **Chave de recuperação como "Sem nome".** Criar outra num computador fazia o outro mostrar a chave nova como um computador sem nome, com **Tirar acesso**, até a anterior ser fechada. A nota assinada do §58.4 diz que a chave entrou, mas não que é de recuperação.
- **Sem acesso, a mensagem não ajudava.** `run` pedia a aprovação e depois falhava com o texto em inglês da biblioteca; `edit` mandava conferir quem tem acesso, o que não resolve.

### 70.2 Qual é a chave de recuperação

O computador em que a chave de recuperação foi criada, ou em que a cópia dela foi conferida, grava no `computadores.json`, em `recuperacao-assinada`, uma nota assinada: a chave atual, as anteriores que ainda abrem, a data e quem assina. Quem só soube da chave pelo cofre não assina, porque pode estar atrasado.

O outro computador acredita nela pelas regras do §58.4: só de um computador aprovado nele, com a assinatura conhecida, sem data futura e mais nova que a chave que ele já tem. Então:

- a nova passa a ser a atual dele, e nenhuma das duas aparece em **Computadores com acesso**;
- **Tirar acesso** recusa as duas; a anterior só sai por **Fechar a chave anterior**;
- enquanto a anterior abre algum arquivo, o Cofre avisa: "A chave de recuperação anterior ainda abre o cofre. Confira a nova e feche a anterior no computador em que você a criou." No computador que a criou, ou em que a nova foi conferida, o aviso leva à Configuração.

Uma nota também não traz de volta, como atual, uma chave que este computador já conhece como anterior.

A nota **não aprova chave nenhuma**: a chave precisa já estar aprovada. Ela também não marca como recuperação a chave de um computador conhecido, nem a do WSL ligado. E a chave nova não conta como conferida: parear outro celular com ela (§45) continua esperando a conferência neste computador.

**Sem prova** (nota de uma versão anterior, ou computador que ainda não conhece ninguém), a chave aparece como **Chave sem nome**, com "Pode ser uma chave de recuperação. Confira antes de tirar o acesso.", e o modal de **Tirar acesso** repete o aviso. Se o cofre só declara, a tela diz "Diz ser". Vale também em **Conferir quem tem acesso** e em **Perdi meu computador**.

### 70.3 Sem acesso a um arquivo

`run`, `edit`, `encrypt` e **Baixar uma cópia** conferem se este computador abre o arquivo **antes** de pedir a aprovação. As mensagens:

| Caso | Mensagem |
|---|---|
| Há nota assinada, de um computador aprovado aqui, de que o acesso foi tirado | este computador não abre mais Loja · dev: o acesso dele foi tirado em 30/12/2026. Se foi engano, use Cofre → Dar acesso a outro computador, em um que ainda abra |
| Sem prova do motivo | este computador não tem acesso a Loja · dev. Em um que tenha, use Cofre → Dar acesso a outro computador; depois, sincronize aqui |
| No WSL ligado | este WSL não tem acesso a Loja · dev. No EnvGuard do Windows, em Configuração → WSL, clique em Dar acesso; depois, sincronize aqui |
| A lista diz que abre, mas o valor não abre | Loja · dev não abre com a chave deste computador. O arquivo pode ter sido alterado fora do EnvGuard |

O último caso só aparece depois da aprovação, porque nada é decifrado antes dela. O texto da biblioteca não vai para a tela nem para a auditoria. O Cofre e o Início fazem a mesma distinção entre o acesso tirado e o que ainda não foi dado.

A herança e o roteiro de troca já conferiam o acesso antes da aprovação; passam a usar a mensagem do último caso.

### 70.4 Segurança e limites

- Nenhuma chave passa a receber segredos por causa da nota (R60), e nenhuma garantia (G1–G4) muda.
- **Residual (R60):** um computador aprovado e comprometido pode dizer que uma chave que ele mesmo aprovou é a de recuperação, e ela sai da lista de computadores. Ela já receberia os segredos antes disso. O sinal é a chave de recuperação deste computador voltar a "não conferida", e o arquivo guardado não ser o dela.
- Versões anteriores ignoram a nota nova e a mantêm no arquivo; continuam mostrando "Sem nome" até atualizar.
- Chaves criadas antes desta versão não ganham a nota sozinhas: ficam como **Chave sem nome** até a anterior ser fechada ou outra ser criada.

**Código:** `internal/cli/access.go`; a nota é gravada por `saveDoors` e lida por `learnDoors`.

**Decisões (31/12/2026):** **191.** A chave de recuperação é contada aos outros computadores numa nota assinada, que não aprova chave. **192.** Sem prova, a tela diz que pode ser uma chave de recuperação, em vez de "Sem nome". **193.** O acesso é conferido antes da aprovação, e a mensagem só diz que ele foi tirado quando há prova.

**Testes:** T456 a T461.

## 71. A chave do computador e o repositório ficam no Cofre (issue #63)

> Status: **aprovado pelo autor em 31/12/2026** (decisões 194–196) e implementado no mesmo dia. Resolve o problema 36 do `docs/atritos.md` e revê o §32.4. Falta o teste do autor. Telas no Figma, página #63.

### 71.1 Por quê

- A chave deste computador ficava em Configuração → Recuperação, mas serve para dar acesso, que se faz no Cofre.
- O repositório aparecia nas duas telas: o Cofre mostrava o endereço, e só a Configuração trocava.

### 71.2 O que muda

**Cofre**

- Ao lado do endereço do repositório, **Trocar**, ou **Conectar** quando não há um. O modal, as recusas e a aprovação são os do §32.4.
- A chave deste computador aparece inteira, com **Copiar chave**, uma única vez na página:

| Estado | Onde aparece |
|---|---|
| Falta acesso, no todo ou em parte, ou esperando o outro lado | no aviso do alto |
| Este computador abre os arquivos | na linha **este computador**, em Computadores com acesso |
| Sem cofre, cofre vazio, ou conflito sem acesso | num cartão **Este computador** |

- Sem script, ou se o navegador recusa a cópia, a chave continua na página para selecionar.

**Configuração**

- Saem a chave deste computador e o Repositório do cofre. Fica uma linha, "Repositório e computadores ficam no Cofre", com **Abrir o Cofre**.
- A chave de recuperação continua em Recuperação: ela serve para quando se perdem os computadores.
- As rotas `/configuracao/repositorio` e `/configuracao/criar-repositorio` deixam de existir.

**Textos.** Dar acesso, Conferir quem tem acesso e os erros de chave mandam a **EnvGuard → Cofre** e lembram que, em versões anteriores, a chave fica em Configuração: os dois computadores podem estar em versões diferentes.

### 71.3 Segurança

Nada muda nas garantias nem nos riscos. A chave mostrada é a pública, que já aparecia nas duas telas. Dar acesso e trocar o repositório pedem a mesma aprovação de antes.

**Decisões (31/12/2026):** **194.** A chave deste computador e o repositório ficam só no Cofre. **195.** A chave de recuperação continua na Configuração. **196.** Os textos citam também o lugar das versões anteriores.

**Testes:** T462 e T463; T186 e T187 passam a valer no Cofre.
