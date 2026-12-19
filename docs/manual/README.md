# Manual funcional do EnvGuard

Versão 0.4.1 · testado em 16/12/2026; telas alteradas pelas correções refeitas em 17/12/2026

Este manual descreve, tela a tela, tudo o que o EnvGuard faz: o primeiro uso, a proteção de projetos, o uso dos segredos, o cofre, outros computadores, a recuperação, a configuração, a auditoria e a linha de comando. Cada caso de uso foi executado de verdade antes de ser descrito, e as imagens são dessas execuções.

## Sumário

- [Como este manual foi feito](#como-este-manual-foi-feito)
- [Conceitos](#conceitos)
- [Mapa dos casos de uso](#mapa-dos-casos-de-uso)
- [1. Primeiro uso](#1-primeiro-uso)
- [2. Início](#2-início)
- [3. Proteger um projeto](#3-proteger-um-projeto)
- [4. Enviar arquivos .env pelo navegador](#4-enviar-arquivos-env-pelo-navegador)
- [5. Projetos: tags, nomes e "A organizar"](#5-projetos-tags-nomes-e-a-organizar)
- [6. Usar os segredos (run)](#6-usar-os-segredos-run)
- [7. Editar os valores](#7-editar-os-valores)
- [8. Exportar](#8-exportar)
- [9. Excluir arquivos protegidos](#9-excluir-arquivos-protegidos)
- [10. Cofre e repositório privado](#10-cofre-e-repositório-privado)
- [11. Outro computador](#11-outro-computador)
  - [Windows com WSL](#windows-com-wsl)
  - [Instalação de teste (versões candidatas)](#instalação-de-teste-versões-candidatas)
- [12. Conflito entre computadores](#12-conflito-entre-computadores)
- [13. Perdi meu computador](#13-perdi-meu-computador)
- [14. Tirar acesso e remover do cofre](#14-tirar-acesso-e-remover-do-cofre)
- [15. Configuração](#15-configuração)
- [16. Auditoria](#16-auditoria)
- [17. Linha de comando](#17-linha-de-comando)
- [18. O que não foi coberto](#18-o-que-não-foi-coberto)
- [19. Achados do teste](#19-achados-do-teste)

## Como este manual foi feito

- **Ambiente isolado.** Quatro "computadores" simulados (DEV-2024, NOTEBOOK-CASA, NOTEBOOK-NOVO e NOTEBOOK-SALA, este configurado para refazer as telas do segundo computador), cada um com a sua pasta pessoal, no WSL. Nenhum cofre, conta ou credencial real foi usado.
- **Dados fictícios.** Os projetos `loja-api`, `site-institucional`, `app-mobile` e `api-pagamentos` têm valores de teste, como `FICTICIO_canario_…`.
- **App autenticador.** Todas as aprovações usaram o código de 6 dígitos. O login Google aparece desativado nas imagens porque o binário de teste não é o oficial; no binário publicado ele vem habilitado e é a opção recomendada.
- **Caminhos de exemplo.** Nas imagens, a pasta pessoal aparece como `/home/ana`. O repositório privado do cofre aparece como `git@github.com:ana-exemplo/cofre.git`; no teste, esse endereço apontava para um repositório local.
- **Janela própria.** Com o doc 06 §18 (depois da v0.4.2), o EnvGuard abre as páginas numa janela própria, sem barra de endereço e sem abas. **As telas deste manual ainda são as do navegador com abas** e serão refeitas; o conteúdo das páginas é o mesmo.
- **Visual único (doc 06 §27, v0.5.0).** Todas as páginas (setup, home, aprovação, editor, exportação e auditoria) passaram a ter o mesmo visual. As telas do setup passo 2, dos nomes, da aprovação e do editor, da exportação, da auditoria e do "Negado" já são as novas; **as outras ainda são as de antes** e serão refeitas (o conteúdo é o mesmo, mudam cores e botões).
- **"Pedido por".** Nas aprovações, "pedido por … Relay(…)" mostra o programa do ambiente de teste. No uso normal, aparece o programa que pediu (por exemplo, `npm` ou o terminal).

## Conceitos

| Termo | O que é |
|---|---|
| **Home** | A página do EnvGuard, aberta numa janela própria (veja **Janela**), em `127.0.0.1`. Abre com `envguard`. Na janela própria, fecha quando você fecha a janela; no navegador comum, fecha com o terminal ou depois de 30 minutos. É onde fica tudo o que não é rodar um comando. |
| **Projeto** | A pasta deste computador onde o VS Code ou o terminal está aberto e o `npm run` roda. É ela que decide qual arquivo o `envguard run` usa. Dois clones do mesmo repositório em pastas diferentes são dois projetos. |
| **Arquivo protegido** | O `.env` cifrado (`.env.enc`, `dev.env.enc`…). Os nomes das variáveis ficam legíveis; os valores, não. |
| **Tag** | O ambiente do arquivo (`dev`, `hml`, `prd`…). Escolhe o arquivo em `envguard run <tag>`. |
| **Padrão** | O arquivo que `envguard run -- <comando>` e `envguard edit` usam numa pasta quando vêm sem tag. Marcado em Projetos; sem marca, é o `.env.enc`. Vale só neste computador. |
| **Cofre** | A pasta do usuário onde ficam os arquivos protegidos. É um repositório git, com cópia num repositório privado. |
| **Aprovação** | A página "Foi você que pediu isto?", a cada uso dos segredos, com código do app ou login. O que começa na home aprova na própria janela da home; o que começa no terminal abre uma janela própria. |
| **Janela** | A janela própria do EnvGuard: o Edge (ou o Chrome) em modo aplicativo, sem barra de endereço, sem abas e sem as extensões do navegador do dia a dia, com uma pasta só dela. No Windows e no WSL é sempre o Edge do Windows, e a pasta é a mesma para os dois: o login Google feito numa vale para a outra. Sem Edge nem Chrome, as páginas abrem no navegador padrão, com um aviso. |
| **Chave do computador** | A identidade de cada computador (`age1…`). É pública e serve para dar acesso. |
| **Chave de recuperação** | Um arquivo que abre o cofre se você perder os computadores. Deve ficar fora do computador. |
| **A organizar** | Arquivos enviados pelo navegador que ainda não têm projeto, já cifrados. |

## Mapa dos casos de uso

| # | Caso de uso | Onde | Pede aprovação? |
|---|---|---|---|
| UC-01 | Configurar o primeiro computador | navegador (setup) | código do app ao cadastrar |
| UC-02 | Ver o que falta para ficar seguro | Início | não |
| UC-03 | Proteger um projeto que tem `.env` | Projetos → Proteger | não |
| UC-04 | Proteger um projeto só com `.env.example` | Projetos → Proteger | não |
| UC-05 | Proteger pelo terminal | `envguard init` | não |
| UC-06 | Enviar um ou vários `.env` pelo navegador | Projetos → Enviar arquivos | não |
| UC-07 | Ligar um arquivo de "A organizar" a um projeto | Projetos | não |
| UC-08 | Trocar a tag de um arquivo | Projetos | não |
| UC-09 | Ver os nomes das variáveis | Projetos | não |
| UC-10 | Rodar um comando com os segredos | `envguard run` | sim |
| UC-11 | Escolher o arquivo pela tag | `envguard run <tag>` | sim |
| UC-12 | Negar um pedido / errar o código | aprovação | — |
| UC-13 | Aprovar só com o clique, dentro do intervalo | Configuração + `run` | clique |
| UC-14 | Editar valores no editor visual | `envguard edit` ou Editar | sim |
| UC-15 | Exportar (cifrado com senha ou texto puro) | Projetos → Exportar | sim, completa |
| UC-16 | Excluir um ou vários arquivos | Projetos → Excluir | sim, completa |
| UC-17 | Conectar o repositório privado | Cofre | sim |
| UC-18 | Sincronizar | Cofre | não |
| UC-19 | Configurar outro computador e dar acesso | setup + Cofre | sim (dar acesso) |
| UC-20 | Escolher a pasta de um projeto sem remote | Cofre | não |
| UC-21 | Resolver um conflito | Cofre | não |
| UC-22 | Recuperar o cofre num computador novo | setup | sim |
| UC-23 | Tirar o acesso de um computador | Cofre | sim |
| UC-24 | Remover um projeto do cofre | Cofre | sim |
| UC-25 | Mudar o intervalo sem novo código | Configuração | sim |
| UC-26 | Criar outra chave de recuperação | Configuração | sim |
| UC-27 | Verificar atualização | Configuração | não |
| UC-28 | Consultar a auditoria | Auditoria | não |
| UC-29 | Barrar `.env` em commits | hook de pre-commit / `envguard check` | não |
| UC-30 | Windows com WSL: instalar e configurar os dois lados | instaladores + setup do WSL + Cofre do Windows | sim (dar acesso) |
| UC-31 | Escolher onde as páginas abrem e limpar a janela | Configuração → Janela | não |
| UC-32 | Usar um arquivo como padrão do projeto | Projetos → Usar como padrão | não |
| UC-33 | Ser avisado de um pedido de aprovação; ligar, desligar e testar os avisos | aviso do Windows ou do Linux + Configuração → Avisos | não |
| UC-34 | Aprovar com passkey: cadastrar, aprovar, escolher a preferida e remover | Início / Configuração → Aprovação + aprovação | código do app ou login para cadastrar e remover |
| UC-35 | Passar os projetos para o novo formato (registro no cofre) | Projetos → Seus projetos no novo formato | não |
| UC-36 | Escolher uma pasta no seletor; adicionar, remover, renomear e juntar projetos | Projetos e Cofre | não |

---

## 1. Primeiro uso

**UC-01 · Configurar o primeiro computador.** Rode `envguard` num terminal fora do agente de IA. Na primeira vez, ele abre a configuração no navegador, em três passos. A página fecha sozinha em 10 minutos.

**Passo 1: como você vai aprovar.** Escolha entre o login Google do EnvGuard (recomendado, um clique) e o app autenticador (mais seguro: um agente com acesso ao navegador não consegue aprovar).

![Passo 1: método de aprovação](img/01-setup-inicio.png)

Com o app autenticador, escaneie o QR no app do celular, ou clique em **Digitar a chave manualmente**, e informe o código de 6 dígitos que o app mostrar. A chave do app fica só neste computador, no arquivo protegido de configuração.

![Cadastrar o app autenticador](img/02-setup-totp.png)

![Chave para digitar manualmente](img/03-setup-totp-chave.png)

**Passo 2: seus segredos.** Três opções:

- **Primeiro computador:** começa um cofre novo; o repositório privado é conectado depois, pela home.
- **Usar o mesmo cofre do Windows deste computador:** só no WSL, quando o Windows do mesmo computador já tem o EnvGuard configurado. Aparece primeiro, como recomendada (veja [Windows com WSL](#windows-com-wsl)).
- **Já uso o EnvGuard em outro computador:** traz o cofre do repositório privado (veja a [seção 11](#11-outro-computador)).
- **Perdi meu computador:** traz o cofre e o abre com a chave de recuperação (veja a [seção 13](#13-perdi-meu-computador)).

Cada opção mostra só os campos que usa: **Endereço do repositório do cofre** aparece com "Já uso…" e "Perdi meu computador"; **Onde está a chave de recuperação** e **Trocar a chave de recuperação depois**, só com "Perdi meu computador". Com "Primeiro computador", não há nada a preencher.

![Passo 2: seus segredos](img/05-setup-passo2.png)

**Passo 3: chave de recuperação e nome.** A chave de recuperação é criada na pasta pessoal (ou em Downloads). Copie para um pendrive ou gerenciador de senhas e apague daqui. O nome do computador aparece na lista de computadores com acesso.

![Passo 3: chave de recuperação e nome](img/06-setup-passo3.png)

No fim, a página resume o método, o nome, onde está a chave de recuperação e a chave pública deste computador, e indica o próximo passo: `envguard`.

![Configuração concluída](img/07-setup-concluido.png)

## 2. Início

**UC-02 · Ver o que falta.** A primeira página da home é uma lista do que falta para os segredos ficarem seguros, com o pendente primeiro: tirar a chave de recuperação do computador, conectar um repositório privado, arquivos que este computador não abre, `.env` em texto puro esquecido. O que está certo aparece com ✓, por exemplo a configuração do computador e a integridade da auditoria. Nada aqui libera valores.

![Início com um pendente](img/10-home-inicio.png)

O menu lateral leva a **Projetos**, **Cofre**, **Auditoria** e **Configuração**.

**Abrir e fechar a home.** Na janela própria do EnvGuard, a home fecha quando você fecha a janela (antes, ela espera terminar o que estiver gravando), e o rodapé do menu diz "Fechar esta janela encerra a home". No WSL, no Linux e no macOS, `envguard` abre a janela e devolve o terminal na hora. No Windows, o atalho EnvGuard do menu Iniciar abre a home sem nenhuma janela de terminal junto. O atalho que o WSL grava no Windows (**Ligar avisos do Windows**) também abre sem terminal, pelo `wslg.exe` do WSL da Microsoft Store; num WSL antigo, sem ele, um terminal ainda abre junto. Se você instalou antes desta versão, o atalho passa a abrir sem terminal na próxima atualização pela home. Para fechar sem a janela, use `envguard home --fechar`. Se a janela própria não abrir e a home for para o navegador comum, ela continua como antes: o rodapé mostra quando a home encerra, ela avisa dois minutos antes, e rodar `envguard` de novo traz a página de volta.

**Modais.** Os modais (Proteger, Exportar, Excluir, Ligar…) fecham com **Esc**, com um clique fora deles ou no ✕. Ao abrir, o primeiro campo já está em foco.

## 3. Proteger um projeto

Em **Projetos**, o botão **Proteger um projeto** abre um modal com duas abas: **Pasta do projeto** e **Enviar arquivos**. Proteger não pede aprovação, porque cifrar não revela nada.

![Projetos, ainda vazio](img/11-projetos-vazio.png)

**UC-03 · Projeto com `.env`.** Informe a pasta e clique em **Ver o que muda**. A home mostra o plano antes de fazer qualquer coisa:

- cifrar as N variáveis do `.env` e guardar no cofre;
- apagar o `.env` em texto puro da pasta;
- fazer o git ignorar o `.env` (`.gitignore`);
- instalar a verificação antes de cada commit (hook de pre-commit).

![Modal Proteger um projeto](img/12-proteger-modal.png)

![Plano antes de proteger](img/13-proteger-plano.png)

Em **Proteger**, o arquivo vai para o cofre. Um projeto com remote git fica no caminho do remote (`github.com/ana-exemplo/loja-api/.env.enc`); um projeto sem remote fica em `local/<nome>`. O aviso lembra quando o cofre ainda não tem cópia fora do computador e sugere o próximo passo: `envguard run -- <comando>` nos scripts do `package.json`.

![Projeto protegido](img/14-proteger-feito.png)

O `.gitignore` do projeto passa a ignorar `.env` e `.env.*`, mas mantém os arquivos `.enc` e os modelos (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`).

**UC-04 · Projeto só com `.env.example`.** Sem `.env`, a home oferece começar do `.env.example`. O modelo continua como está, e os valores de exemplo são trocados depois, no editor ([seção 7](#7-editar-os-valores)).

![Começar do .env.example](img/15-proteger-example.png)

**UC-05 · Pelo terminal.** Dentro da pasta do projeto, `envguard init` abre a home já no modal **Proteger um projeto**, com essa pasta preenchida e o plano à vista. Se a home já estiver aberta, a mesma home abre numa nova janela.

![init pelo terminal abre o plano na home](img/132-init-cli-plano.png)

## 4. Enviar arquivos .env pelo navegador

**UC-06 · Enviar um ou vários `.env`.** Na aba **Enviar arquivos**, arraste ou escolha até 20 arquivos de até 256 KB. Ao continuar, cada arquivo é cifrado na hora e guardado no cofre com o nome original (`dev.env` vira `dev.env.enc`). Nada é gravado em texto puro e nada pede aprovação.

![Enviar arquivos](img/16-enviar-modal.png)

Na tela **Conferir: tag e projeto**, cada arquivo mostra quantas variáveis tem e a tag sugerida pelo nome (`dev`, `hml`, `prd`…). Você pode corrigir a tag (a–z, 0–9, `-` e `_`) e escolher o projeto pelo nome, na lista. Para um projeto que ainda não existe, escolha **Projeto novo, numa pasta…** e informe a pasta. Com **Escolher depois**, o arquivo fica em **A organizar**. Se o projeto já tiver um arquivo com o mesmo nome ou a mesma tag, ele também fica em "A organizar", para você decidir lá. **Deixar tudo em A organizar** pula a escolha. A coluna **Padrão** marca o arquivo que `envguard run -- <comando>`, sem tag, vai usar na pasta (UC-32): um por pasta, e só com um projeto que tenha pasta neste computador.

> A tela abaixo ainda mostra o campo antigo, em que se escrevia a pasta; agora o projeto é escolhido pelo nome.

![Conferir tag e projeto](img/17-enviar-conferir.png)

O resultado diz o que foi ligado a cada projeto e o que ficou em "A organizar", e pede para apagar os arquivos originais: o navegador não diz ao EnvGuard onde eles estão.

![Resultado do envio](img/18-enviar-resultado.png)

## 5. Projetos: tags, nomes e "A organizar"

A lista de **Projetos** mostra um bloco por **projeto**, com o nome que você escolheu. O registro dos projetos fica no cofre, então é o mesmo em todos os computadores (Windows, WSL, outro computador). Dentro de cada bloco:

- **Pastas:** onde o projeto está em cada computador. As deste computador vêm primeiro, com o selo **este computador** e **Remover**; as de outros computadores aparecem apagadas, só para informação. **+ Adicionar pasta deste computador…** abre o seletor de pastas (UC-36).
- **Arquivos:** ordenados pela tag (`dev`, `hml`, `stg`, `prd`, as outras em ordem alfabética e, por último, os sem tag), cada um com a tag, o selo **padrão** (UC-32), quantas variáveis tem, o estado, o último uso e as ações (**Editar**, **Trocar tag…**, **Usar como padrão**, **Excluir…**).

No cabeçalho do bloco ficam **Renomear** (o nome aparece em todos os computadores e na aprovação) e **Juntar com outro…**, para quando dois projetos são o mesmo: os arquivos e as pastas do outro passam para este, sem decifrar nada. Um projeto com até 3 arquivos vem aberto. Pastas com arquivos protegidos que ainda não estão no registro continuam aparecendo como antes, agrupadas pela pasta.

A lista vem do registro, da auditoria e das pastas que você varrer (campo **Procurar**, por exemplo `~/source`). A busca filtra por projeto, arquivo ou variável e **Com aviso** mostra só o que precisa de atenção. Arquivos do cofre sem projeto nem pasta neste computador ficam no fim, em **Sem pasta neste computador**, com **Escolher a pasta** (projetos sem remote) ou **Procurar a pasta**, que abre o seletor de pastas. **Excluir…** e **Exportar…**, no topo, listam os arquivos agrupados da mesma forma. "A organizar" continua separado, acima da lista.

**UC-35 · Passar os projetos para o novo formato.** Na primeira vez que esta versão abre em cada computador, Projetos mostra **Seus projetos no novo formato** com **Conferir**. A tela lista um projeto por entrada do cofre, com as pastas deste computador e o padrão. Se duas pastas do mesmo projeto tinham padrões diferentes, ela pede para escolher um. **Gravar no cofre** grava o registro e envia; nada é decifrado e os arquivos do cofre não mudam de lugar. Depois disso, o `ligacoes.json` e o `padroes.json` deste computador saem. Se dois computadores gravarem ao mesmo tempo, um deles mostra "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo."

![Seus projetos no novo formato](img/171-migrar.png)

**UC-36 · Escolher uma pasta.** **Adicionar pasta…**, **Procurar a pasta** e **Escolher a pasta…** (em Proteger um projeto) abrem o seletor de pastas. Ele começa na pasta pessoal e tem atalhos no topo (no WSL, as pastas do Windows; no Windows, as unidades). Clique numa pasta para entrar nela; o caminho no topo volta a qualquer nível. Pastas que são repositório git têm o selo **git**, e a pasta que já é de um projeto mostra o nome dele. **Escolher esta pasta** confirma. Só os nomes das pastas aparecem, sem arquivos nem pastas ocultas. Para colar um caminho, abra **Colar um caminho**.

![Seletor de pastas](img/170-seletor-pastas.png)

**Juntar com outro…** lista os outros projetos; o escolhido passa para este, com os arquivos e as pastas. Se os dois têm um arquivo com o mesmo nome, nada muda até você renomear ou excluir um deles.

![Juntar com outro projeto](img/172-juntar.png)

![Lista de projetos e A organizar](img/19-projetos-lista.png)

**UC-07 · Ligar um arquivo de "A organizar".** **Ligar a um projeto…** lista os projetos pelo nome; escolha um, ou **Projeto novo** com a pasta deste computador. O arquivo vai para o projeto no cofre, sem decifrar, e dá para ajustar a tag. Um projeto que ainda não tem pasta neste computador também serve: o arquivo vai direto para o cofre. Se o projeto já tiver um arquivo com o mesmo nome, você escolhe entre guardar com outro nome e juntar (as variáveis novas entram e as repetidas são substituídas).

![Ligar a um projeto](img/20-ligar-modal.png)

**UC-08 · Trocar a tag.** **Trocar tag…** muda a tag sem pedir aprovação (não revela valores), e a troca fica na auditoria. Num mesmo projeto, duas tags não se repetem; vazio significa sem tag.

![Trocar a tag](img/21-trocar-tag.png)

**UC-32 · Usar um arquivo como padrão do projeto.** Num projeto com vários arquivos (`dev.env.enc`, `prd.env.enc`), **Usar como padrão** escolhe qual deles `envguard run -- <comando>` e `envguard edit` usam quando vêm sem tag. O arquivo ganha o selo **padrão**. Há um padrão por projeto, o mesmo em todas as pastas e em todos os computadores. Para trocar, use **Usar como padrão** em outro arquivo, e para voltar ao `.env.enc`, marque-o. A troca não pede aprovação (não revela valores) e fica na auditoria como mudança de configuração, com o projeto e os arquivos antigo e novo. Na próxima aprovação de `run` sem tag nessa pasta, a página destaca: "O padrão desta pasta mudou desde o último uso: era dev.env.enc, agora prd.env.enc". Se não foi você que trocou, negue. Quando nada foi marcado, o `.env.enc` aparece com o selo. Se o arquivo marcado foi excluído ou renomeado, o projeto mostra um aviso e o padrão é ignorado até você marcar outro. Uma pasta que ainda não está no registro passa a fazer parte dele quando você marca o padrão.

![Padrão da pasta mudou](img/160-padrao-mudou.png)

**UC-09 · Ver os nomes das variáveis.** **▸ nomes** abre os nomes das variáveis do arquivo, nunca os valores. Clicar num nome pede a edição daquele arquivo: depois da aprovação, o editor abre já nessa variável, com a linha marcada e o valor em foco.

![Nomes das variáveis](img/22-projetos-nomes.png)

## 6. Usar os segredos (run)

**UC-10 · Rodar um comando.** `envguard run -- <comando>` abre a aprovação numa nova janela e, depois de aprovada, roda o comando com as variáveis no ambiente. Nada é gravado em disco. Sem tag, o arquivo usado é, nesta ordem: o marcado como padrão da pasta (UC-32); senão, o `.env.enc`. No `package.json`:

```json
{ "scripts": { "dev": "envguard run dev -- node server.js" } }
```

Sem tag, `run` acha o projeto pela pasta: a pasta mais específica deste computador no registro que contém a pasta atual (num monorepo, `loja/api` vence `loja`). Se a parte deste computador no registro foi alterada fora do EnvGuard, `run` e `edit` param e a home pede para conferir as pastas e gravar de novo, com aprovação.

A página de aprovação diz o que será liberado (projeto e tag), o nome do projeto, o comando, o arquivo com a tag e o selo **padrão** quando ele é o padrão da pasta (por exemplo, "dev.env.enc · tag dev · padrão"), o caminho no cofre e a pasta. Se o arquivo usado sem tag mudou desde o último uso nesta pasta, ela destaca a troca (UC-32). Nas outras operações (editar, exportar, excluir, cofre, configuração), no lugar do comando aparece quem pediu. Com o app autenticador, você digita o código; com o Google, faz o login; com passkey cadastrada, confirma no Windows Hello, no celular ou na chave (UC-34).

![Aprovação de run](img/30-aprovar-run.png)

**Detalhes do pedido** mostra a operação, o arquivo, o diretório, o remote git, o estado do git (com os arquivos alterados), o computador, quem pediu e o identificador, que é o mesmo da auditoria.

![Detalhes do pedido](img/31-aprovar-detalhes.png)

![Autorizado](img/32-aprovado.png)

Com o app autenticador, **Autorizar** e **Negar** respondem sem trocar de página: a janela mostra "Autorizado" ou "Negado" por 2 segundos e se fecha sozinha. Com o Google, o login passa pela página do Google e a janela não consegue se fechar; a página final diz "Pronto. Pode fechar esta janela." Se o navegador bloquear o script da página, os botões funcionam como antes e a janela fica aberta com o resultado. *(A imagem acima ainda é a da versão anterior, que dizia "Pode fechar esta aba"; a tela nova não foi refeita.)*

Quando o pedido vem do terminal, o sistema também mostra um aviso do EnvGuard; veja [Avisos de aprovação](#uc-33--avisos-de-aprovação).

No terminal, o comando roda normalmente:

```
$ envguard run dev -- node server.js
EnvGuard: aprove ou negue no navegador: http://127.0.0.1:…/a/…
API ouvindo na porta 3000 banco: configurado
```

**UC-11 · Escolher o arquivo pela tag.** Num projeto com vários arquivos, `envguard run <tag>` escolhe pela tag, seja qual for o nome do arquivo. A tag e o `-f` sempre vencem o padrão. O EnvGuard nunca escolhe sozinho: sem tag, ele só segue o padrão que você marcou.

```
$ envguard run -- npm start
erro: este projeto não tem .env.enc nem arquivo padrão; escolha pela tag: envguard run <tag> (tags: dev, hml, prd), ou marque um padrão na home: Projetos → Usar como padrão

$ envguard run qa -- npm start
erro: nenhum arquivo deste projeto tem a tag qa; este projeto tem: dev, hml, prd
```

`envguard run -f .env.test.enc -- npm test` escolhe pelo nome do arquivo.

**UC-12 · Negar ou errar o código.** Cada pedido aceita três tentativas, e cada código vale uma vez: um código já usado em outra aprovação é recusado, mesmo dentro dos 30 segundos de validade. **Negar** encerra o pedido, o comando não roda, e a negação vai para a auditoria. Um pedido sem resposta expira.

![Código incorreto](img/33-codigo-errado.png)

![Pedido negado](img/34-negado.png)

## 7. Editar os valores

**UC-14 · Editor visual.** `envguard edit` (ou `envguard edit <tag>`, ou o botão **Editar** em Projetos; sem tag, abre o mesmo arquivo que o `run` usaria: o padrão da pasta ou o `.env.enc`) pede aprovação e abre o editor no navegador. Pela home, a aprovação abre **na própria janela da home**; depois de aprovar, a mesma janela vai ao editor e, ao salvar ou cancelar, volta para Projetos. **Negar** volta para a home com "Negado.". Pelo terminal, a aprovação abre numa janela própria, como antes. Os valores aparecem mascarados; o ícone de olho mostra um valor. É possível alterar valores, renomear e remover variáveis e **Adicionar variável**. O rodapé conta as alterações antes de salvar.

![Aprovação para editar](img/40-aprovar-edit.png)

![Editor](img/41-editor.png)

![Editor com alterações](img/42-editor-alterado.png)

**Salvar** grava o arquivo cifrado no cofre e mostra o resumo só com nomes (Alterada, Nova, Removida). O terminal mostra o mesmo resumo. **Baixar…** exporta os valores salvos deste arquivo, com aprovação separada.

![Alterações salvas](img/43-editor-salvo.png)

![Negado, de volta à home](img/174-negado-home.png)

Se a edição não puder começar (por exemplo, o arquivo saiu do cofre), o botão **Editar** mostra o motivo na própria página. Se ela parar depois da aprovação (negada ou expirada), o motivo aparece na próxima página da home.

Se o cofre tiver repositório privado, o editor traz as alterações do outro computador antes de abrir. Assim, editar a mesma variável em sequência nos dois computadores não gera conflito.

## 8. Exportar

**UC-15 · Exportar arquivos.** **Exportar…** lista os arquivos (todos vêm marcados; desmarque os que não quer). Pede a autenticação completa, nunca dispensada pelo intervalo sem novo código.

![Exportar](img/50-exportar-modal.png)

A aprovação abre na própria janela da home e lista cada arquivo com a tag. Depois do download, **Voltar à home** leva de volta a Projetos (a página do download não volta sozinha).

![Aprovação da exportação](img/52-exportar-aprovar.png)

Depois de aprovar, você escolhe o formato:

- **Cifrado com senha (recomendado):** um `.zip.age` cifrado com a senha (mínimo de 10 caracteres). Abre com `age -d arquivo.zip.age > arquivo.zip`. A senha não é guardada.
- **Texto puro:** exige marcar o alerta de segurança. O arquivo fica legível em Downloads; apague assim que terminar.

O download acontece uma vez. A CLI monta o arquivo na memória e não grava nada no disco.

![Escolher o formato](img/53-exportar-formato.png)

## 9. Excluir arquivos protegidos

**UC-16 · Excluir um ou vários.** Para reimportar arquivos, primeiro exclua os antigos.

- **Excluir…** na linha de um arquivo exclui só aquele. O modal diz onde ele está e o que acontece.
- **Excluir…** no topo lista todos os arquivos, **nada vem marcado**. Para mais de um, digite `excluir N`.

![Excluir um arquivo](img/60-excluir-um.png)

![Excluir vários](img/61-excluir-varios.png)

O que acontece com o arquivo depende de onde ele está:

- **No cofre:** sai com um commit; as versões anteriores ficam no histórico do cofre.
- **Na pasta do projeto:** é apagado, e só volta se estiver no git do projeto. O modal avisa em vermelho quando não está.

A aprovação, com autenticação completa, lista os arquivos e as tags. Nada é decifrado. Um arquivo que mudou depois do pedido não é excluído. Para reimportar, use **Proteger um projeto → Enviar arquivos**.

![Aprovação da exclusão](img/63-excluir-aprovar.png)

## 10. Cofre e repositório privado

A página **Cofre** mostra o repositório, a última alteração, o estado do envio, os projetos no cofre (com a pasta neste computador e como ela foi ligada) e os computadores com acesso.

![Cofre sem repositório](img/70-cofre.png)

**UC-17 · Conectar o repositório privado.** Crie um repositório vazio e privado (GitHub, GitLab ou servidor próprio) e cole o endereço em **Conectar repositório**. O EnvGuard usa as credenciais do seu git (chave SSH ou gerenciador de credenciais); nenhum token é pedido nem guardado. Primeiro ele testa o endereço, depois pede aprovação para gravar. Como em Editar e Exportar, as aprovações do Cofre (conectar, dar e tirar acesso, remover do cofre) abrem na própria janela da home e voltam a ela com o resultado. As da Configuração ainda abrem numa janela própria.

![Conectar o repositório](img/71-cofre-conectar.png)

![Aprovação para conectar](img/73-cofre-aprovar.png)

Depois, cada mudança vira um commit e é enviada. O commit registra só a operação e o caminho, nunca nomes ou valores. Mesmo privado, o repositório mostra os nomes dos projetos e das variáveis; os valores vão cifrados.

![Cofre conectado](img/74-cofre-conectado.png)

**UC-18 · Sincronizar.** A home sincroniza ao abrir. **Sincronizar** traz e envia na hora. Mudanças em variáveis diferentes se juntam sozinhas.

**Salvar pela home.** Ao salvar (Renomear, Ligar, Trocar tag, Usar como padrão, Adicionar pasta…), o botão mostra **Gravando…** e os outros botões esperam a resposta, para não salvar duas vezes. A home grava no cofre deste computador e responde na hora; o envio ao repositório vem logo depois, sem você esperar, e o Cofre mostra "pendente" até ele terminar. Ao fechar, a home espera o envio em andamento. Se outro computador tiver mudado o registro de projetos ao mesmo tempo, a mudança daqui é descartada e a tela seguinte avisa: "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo." Os comandos no terminal (`run`, `edit`, `init`) continuam enviando no fim.

![Gravando…](img/173-gravando.png)

## 11. Outro computador

Se o "outro computador" é o WSL do mesmo Windows (ou o Windows do mesmo WSL), siga [Windows com WSL](#windows-com-wsl), no fim desta seção: o setup do WSL faz quase tudo sozinho.

**UC-19 · Configurar o segundo computador.** No computador novo, rode `envguard`, escolha **Já uso o EnvGuard em outro computador** e informe o endereço do repositório do cofre.

![Setup do segundo computador](img/80-outro-setup.png)

![Nome do segundo computador](img/81-outro-passo3.png)

O fim do setup mostra a chave deste computador e o que falta: dar acesso a partir do outro computador.

![Setup concluído, falta acesso](img/82-outro-concluido.png)

A chave de recuperação é uma só para o cofre: a do primeiro computador. O setup do segundo computador não cria outra, e ele passa a usar a do cofre. Ela nunca aparece na lista de computadores com acesso.

Enquanto o acesso não vem, o Cofre do computador novo explica o que fazer, com a chave pronta para copiar.

![Computador novo ainda sem acesso](img/86-b-cofre-antes.png)

No computador que já lê o cofre: **Cofre → Dar acesso a outro computador**, cole a chave e dê um nome.

![Dar acesso](img/83-dar-acesso.png)

A aprovação mostra a chave e destaca o final: só autorize se acabou de colar a chave e o final é o mesmo que aparece no outro computador. Todos os arquivos do cofre são cifrados de novo, também para essa chave.

![Aprovação de dar acesso](img/84-dar-acesso-aprovar.png)

![Dois computadores com acesso](img/85-cofre-dois-computadores.png)

No computador novo, **Sincronizar**. Ele passa a abrir os arquivos.

![Computador novo sincronizado](img/87-b-cofre-sincronizado.png)

**UC-20 · Ligar as pastas no computador novo.** Projetos com remote git são achados por **Procurar a pasta**, na linha do arquivo, que abre um modal (informe onde ficam os seus projetos, por exemplo `~/src`): a ligação vem do remote. O mesmo campo fica no fim da página Cofre. Projetos sem remote pedem **Escolher a pasta**. A escolha vale só neste computador, não decifra nada e não pede aprovação.

![Escolher a pasta](img/88-b-escolher-pasta.png)

![Pasta ligada](img/89-b-cofre-ligado.png)

### Windows com WSL

**UC-30 · Instalar e configurar os dois lados.** A regra é **instale onde os seus projetos rodam**. Para o EnvGuard, o Windows e o WSL do mesmo computador são dois computadores: cada um tem a sua instalação, a sua chave e a sua cópia do cofre, sincronizadas pelo repositório privado. Instalar só no Windows não vale para o WSL, e vice-versa: o `npm run dev` do WSL chama o `envguard` do Linux.

| Onde você roda os projetos | Instale em | Configure |
|---|---|---|
| Só no Windows (PowerShell, VS Code do Windows) | Windows | `envguard`, primeiro computador |
| Só no WSL | WSL | `envguard`, primeiro computador |
| Nos dois | Windows **e** WSL | o primeiro que instalar é o primeiro computador; o outro usa **o mesmo cofre do Windows deste computador** |
| Linux ou Mac | nele | `envguard`, primeiro computador |

**Instalar nos dois lados.** No fim, cada instalador lembra do outro lado:

- o do Windows (`install.ps1`), quando o computador tem WSL: "Seus projetos também rodam no WSL? Instale lá também", com o comando do `install.sh`;
- o do WSL (`install.sh`): "Este é o WSL. Para projetos do Windows, instale também no Windows", com o comando do `install.ps1`. Se o EnvGuard do Windows já está instalado, ele diz isso e lembra o próximo passo: `envguard`, aqui no WSL.

**Configurar o segundo lado.** Comece pelo Windows: configure-o como primeiro computador e conecte o repositório privado (Cofre → Conectar repositório, [seção 10](#10-cofre-e-repositório-privado)). Depois, no WSL, rode `envguard`:

1. No passo 2 do setup, a primeira opção é **Usar o mesmo cofre do Windows deste computador** (recomendada). O setup perguntou ao Windows, pela integração do WSL, só o que é público: o endereço do repositório do cofre e o nome do computador. Nenhuma chave ou segredo passa entre os lados.

   ![Usar o mesmo cofre do Windows](img/95-wsl-mesmo-cofre.png)

2. Ao continuar, o setup cria a chave do WSL e traz o cofre do repositório.
3. A home do Windows abre em **Cofre → Dar acesso a outro computador** com a chave do WSL já colada e o nome sugerido ("DEV-2024 · WSL (Ubuntu)"). Confira o final da chave com o que o setup do WSL mostra, clique em **Dar acesso** e aprove, como sempre.
4. No WSL, abra a home (`envguard`) e clique em **Sincronizar**: ele passa a abrir os arquivos.

Se o Windows ainda não tem repositório privado, a opção aparece desabilitada, com o motivo: ligue o repositório no Windows primeiro. Se o WSL não consegue falar com o Windows (a integração do WSL desligada ou travada), a opção não aparece e vale o caminho de sempre, **Já uso o EnvGuard em outro computador**, descrito acima. Apontar o WSL para a pasta do cofre do Windows (`/mnt/c/...`) não é suportado.

**Saber em qual lado você está.** A barra lateral da home mostra, abaixo da marca, o nome da instalação: "DEV-2024 · Windows" ou "DEV-2024 · WSL (Ubuntu)". A aprovação mostra o lado na linha **Pasta** ("WSL (Ubuntu) · /home/ana/src/api-pagamentos"). No WSL, quando o Windows do mesmo computador também tem o EnvGuard, o título da janela da home também leva o lado ("EnvGuard — Início · WSL (Ubuntu)"). No Windows, o título ainda não mostra o lado.

**Uma home por lado.** As duas homes podem ficar abertas ao mesmo tempo, cada uma com a sua porta. Rodar `envguard` no WSL abre a home do WSL, nunca a do Windows, e vice-versa.

### Instalação de teste (versões candidatas)

Para testar uma versão candidata (RC) sem trocar a instalação que cuida dos seus projetos, instale a **versão de teste** ao lado da principal (doc 06 §23). Ela é o comando `envguard-rc`, com chave, cofre, auditoria, porta, link dos avisos e atalho ("EnvGuard RC") próprios. Nada dela toca na instalação principal (`envguard`), e vice-versa.

No Windows (PowerShell):

```powershell
irm https://github.com/americofreitasjr/envguard/releases/latest/download/install-rc.ps1 | iex
```

No Linux, WSL ou Mac:

```bash
curl -fsSL https://github.com/americofreitasjr/envguard/releases/latest/download/install-rc.sh | sh
```

O instalador de teste instala a versão mais nova, contando as RCs. Até sair a primeira versão oficial com ele (a v0.5.0), troque `latest/download` por `download/<versão>`, por exemplo `download/v0.5.0-rc.3`.

Depois, `envguard-rc` abre a home ou o setup da instalação de teste. Toda página dela traz a faixa **Versão de teste** no topo, e o título da janela e os avisos dizem "EnvGuard RC". Nas duas instalações, o título também diz onde a página está, por exemplo "EnvGuard RC · DEV-2024 · WSL (Ubuntu) · Início", para separar as janelas do Windows e do WSL do mesmo computador:

![Setup da instalação de teste, com a faixa no topo](img/96-instalacao-teste.png)

- **Use só dados de teste** e um repositório de cofre separado. Nunca ligue a instalação de teste ao cofre da principal.
- No WSL, "Usar o mesmo cofre do Windows" liga a instalação de teste do WSL à **de teste** do Windows.
- A atualização pela home da instalação de teste oferece as RCs novas e a versão oficial; a da principal, só as oficiais.
- **Desinstalar** pela home da instalação de teste remove só ela.

## 12. Conflito entre computadores

**UC-21 · Resolver um conflito.** Se a mesma variável mudou nos dois computadores antes de sincronizar (por exemplo, um deles estava sem rede), a sincronização para e nada é alterado. O Cofre avisa que há alterações pendentes e o que há para trazer.

![Sincronização parada num conflito](img/90-conflito.png)

O botão do topo mostra o arquivo e a variável em conflito, sem valores. Escolha **Ficar com os valores daqui** ou **Ficar com os do outro computador**. Para conferir um valor antes, abra o arquivo no editor.

![Escolher o lado](img/91-conflito-escolher.png)

![Conflito resolvido](img/92-conflito-resolvido.png)

## 13. Perdi meu computador

**UC-22 · Recuperar o cofre.** Num computador novo, rode `envguard`, cadastre o app autenticador e escolha **Perdi meu computador**. Informe onde está a chave de recuperação e o endereço do repositório. Por padrão, a chave de recuperação é trocada em seguida, porque passou por um computador novo.

![Perdi meu computador](img/120-perdi-setup.png)

![Último passo da recuperação](img/121-perdi-depois.png)

Ao concluir, a configuração termina e a aprovação "Abrir o cofre neste computador com a chave de recuperação" abre numa nova janela, com a lista dos arquivos.

![Recuperação: computador configurado](img/122-perdi-concluir.png)

Depois de aprovar, o terminal confirma:

```
Seus segredos voltaram: este computador abre o cofre.
Nova chave de recuperação em ~/recuperacao-envguard-2.txt; a antiga deixou de abrir o cofre.
Agora tire o acesso do computador perdido: envguard → Cofre → Tirar acesso.
E troque as senhas e chaves dos projetos na origem.
```

![Cofre do computador recuperado](img/124-c-cofre.png)

## 14. Tirar acesso e remover do cofre

**UC-23 · Tirar o acesso de um computador** (vendido ou perdido). Em **Computadores com acesso**, **Tirar acesso** abre a confirmação. Os arquivos do cofre são cifrados de novo sem essa chave. O computador ainda tem as versões antigas, então troque também as senhas e chaves na origem.

![Tirar acesso](img/125-tirar-acesso-modal.png)

![Aprovação de tirar acesso](img/126-tirar-acesso-aprovar.png)

![Acesso tirado](img/127-tirar-acesso-feito.png)

**UC-24 · Remover um projeto do cofre** (projeto encerrado). **Remover…** na linha do projeto: a aprovação lista os arquivos que saem, e eles saem do cofre em todos os computadores, e o histórico do repositório continua com as versões cifradas. Se ainda precisar dos valores, exporte antes.

![Remover do cofre](img/128-remover-modal.png)

![Aprovação de remover](img/129-remover-aprovar.png)

![Projeto removido](img/130-remover-feito.png)

## 15. Configuração

A página **Configuração** reúne a aprovação (com as passkeys, UC-34), a recuperação, a chave deste computador, a versão, a janela e os avisos. O que muda quem pode liberar os segredos pede o código do app ou o login; o resto muda na hora.

![Configuração](img/110-configuracao.png)

**UC-25 · Sem novo código ou passkey por.** Depois de um código, login ou passkey, `run` e `edit` podem pedir só o clique em Autorizar por 5 minutos a 8 horas. O padrão é a cada pedido, o mais seguro. Nesse tempo, um agente que controle o navegador consegue clicar. O intervalo nunca vale para dar acesso, exportar, excluir ou mudar a configuração.

![Escolher o intervalo](img/111-intervalo.png)

Com o intervalo ativo, a aprovação diz até quando vale e pede só o clique:

![Aprovação sem código](img/112-aprovar-sem-codigo.png)

**UC-26 · Criar outra chave de recuperação.** **Criar outra** gera uma chave nova (em Downloads ou na pasta pessoal). A antiga deixa de abrir o cofre. O Início avisa enquanto a chave estiver no computador.

![Criar outra chave de recuperação](img/113-nova-recuperacao.png)

![Chave nova criada](img/114-recuperacao-nova.png)

**UC-27 · Versão e atualização.** A home verifica atualização ao abrir; dá para desligar, porque a consulta revela o seu IP ao GitHub. **Atualizar** confere a assinatura do EnvGuard antes de trocar o programa e reabre a home na versão nova. A versão anterior fica como `envguard.old`.

**UC-31 · Janela.** A seção **Janela** mostra onde as páginas do EnvGuard abrem. O padrão é a **janela própria**: o Edge (no Windows e no WSL; o Chrome, se faltar o Edge) ou o Chrome, o Chromium ou o Edge (no Mac e no Linux), em modo aplicativo e com uma pasta só do EnvGuard, longe das extensões do navegador do dia a dia. **Usar o navegador padrão** volta ao comportamento antigo, numa aba; **Usar a janela própria** desfaz. A troca vale na próxima página aberta, não pede aprovação e fica na auditoria. Se a janela própria não puder abrir, a página vai para o navegador padrão e o aviso "Abrimos no navegador padrão; a janela própria precisa do Edge ou do Chrome." aparece no terminal, na página e nesta seção.

**Limpar a janela** apaga a pasta da janela própria: sai da conta Google nela e esquece o tamanho. Serve para trocar de conta. Não pede aprovação e não mexe nos segredos, no cofre nem na configuração. Como a própria home costuma estar aberta na janela, a limpeza espera você fechar todas as janelas do EnvGuard (com a home ainda rodando no terminal); depois, abra a home de novo com `envguard`. No Windows e no WSL, a pasta é a mesma para as duas instalações, então limpar numa limpa a outra. **Desinstalar → tudo** também apaga essa pasta; **só o programa** a mantém.

![Janela e Avisos na Configuração](img/150-janela-avisos.png)

<a id="uc-33--avisos-de-aprovação"></a>
**UC-33 · Avisos de aprovação.** Quando um `envguard run` ou `envguard edit` feito no terminal (por você, pelo `npm run dev` ou por um agente) precisa de aprovação, o computador mostra um aviso do EnvGuard, com o nome e o logo no topo, junto com a janela de aprovação, que abre como sempre. Assim você fica sabendo mesmo se estiver em outra janela. O que você inicia na home (exportar, excluir, editar pela home) não avisa: você já está olhando para a tela.

- **O que o aviso diz:** "Pedido de aprovação", "<projeto> pede os valores de <arquivo> (tag <tag>)" e, na segunda linha, a operação (por exemplo, `run · npm run dev` ou `edit`). Só nomes, nunca valores.
- **No WSL**, o aviso diz de que lado veio: "app-mobile (WSL Ubuntu) pede os valores de dev.env.enc (tag dev)". Ele aparece na central de notificações do Windows, junto com os do Windows.
- **Clicar no aviso** abre o pedido numa janela nova, se ele ainda estiver esperando. Se a primeira janela ainda estiver aberta, ficam duas do mesmo pedido; qualquer uma serve. Depois que o pedido termina, o clique não abre nada. **O aviso nunca aprova:** a aprovação é sempre na janela, com o código ou o login.
- **Windows:** o aviso fica guardado na central de notificações. Ele depende do atalho EnvGuard do menu Iniciar, que o instalador (`install.ps1`) registra. O EnvGuard do WSL usa o mesmo registro: com o EnvGuard instalado no Windows, não há nada a fazer no WSL.
- **Só o WSL instalado:** em **Configuração → Avisos**, **Ligar avisos do Windows** registra o EnvGuard no Windows, apontando para o WSL. Você ganha também o atalho EnvGuard no menu Iniciar, que abre a home. Com o EnvGuard do Windows instalado, esse botão não aparece.
- **Linux com área de trabalho:** o aviso vem pelo sistema de notificações (`notify-send`), com o botão **Abrir pedido**. Em versões antigas, sem botão, o aviso termina com "A janela de aprovação está aberta." Sem área de trabalho (servidor, SSH), não há aviso.
- **Mac:** sem aviso por enquanto.

Em **Configuração → Avisos**:

- **Desligar** / **Ligar:** muda na hora, sem aprovação (não muda quem libera os segredos), e fica na auditoria. Desligados, os pedidos continuam abrindo a janela de aprovação.
- **Mostrar um aviso:** mostra um aviso de exemplo, sem pedido nenhum. Se ele não aparecer, confira o modo Não perturbar do Windows.

**Cuidado com avisos falsos.** Qualquer programa do seu computador consegue mostrar uma notificação parecida e levar você a uma página falsa que pede o código do app autenticador. Confira o pedido na janela antes de digitar o código. A passkey (UC-34) não pode ser repassada por uma página falsa.

A seção **Avisos** aparece na imagem da UC-31, acima. *A tela do próprio aviso ainda não foi feita para este manual: ela depende do Windows de verdade, e virá no próximo teste com o autor.*

<a id="uc-34--aprovar-com-passkey"></a>
**UC-34 · Aprovar com passkey.** Uma passkey aprova os pedidos sem digitar o código: você confirma com a digital, o rosto ou o PIN do **Windows Hello** (no Mac, o **Touch ID**), com o **celular** (escaneando o QR que o navegador mostra) ou tocando numa **chave física** (YubiKey ou similar). A passkey não entra no setup: ela é cadastrada depois, pela home, e o app autenticador (ou o login Google) continua configurado como alternativa.

- **Sugestão no Início:** depois do setup, o Início mostra uma vez **"Aprovar mais rápido com Windows Hello"**, com **Cadastrar** e **Agora não**. "Agora não" esconde a sugestão; dá para cadastrar depois pela Configuração.

  ![Sugestão de passkey no Início](img/140-passkey-sugestao.png)

- **Cadastrar:** em **Configuração → Aprovação**, a linha **Passkeys** tem **Cadastrar** (ou **Cadastrar outra**). O modal pergunta o tipo (este computador, celular ou chave física) e um nome, por exemplo "Notebook do trabalho". **Cadastrar** abre uma nova janela que **pede primeiro o código do app (ou o login)**: é isso que impede um programa de cadastrar a própria passkey. Depois do código, a mesma janela mostra **Cadastrar a passkey**; **Criar a passkey** chama o Windows Hello, o QR do celular ou a chave. A janela diz "Passkey cadastrada" e se fecha sozinha. A primeira passkey cadastrada vira a preferida.

  ![Cadastrar uma passkey](img/142-passkey-modal.png)

  ![Código antes do cadastro](img/143-passkey-codigo.png)

  ![Criar a passkey](img/144-passkey-cadastro.png)

  ![Passkey cadastrada](img/145-passkey-cadastrada.png)

- **Só com PIN:** o EnvGuard não consegue saber se você usou digital, rosto ou PIN. O cadastro do tipo **Este computador** e a linha dela na Configuração avisam: "Com digital ou rosto, um agente não consegue aprovar. Só com PIN, a proteção é menor que a do app autenticador: um programa que descubra o seu PIN pode aprovar."
- **Aprovar:** com passkey cadastrada, a página de aprovação abre em `http://localhost:<porta>` (a passkey não funciona em `127.0.0.1`). O botão principal é a passkey preferida ("Aprovar com Windows Hello", "Aprovar com o celular" ou "Aprovar com a chave física"); as outras aparecem como botões menores, e cada botão pede só as passkeys daquele tipo. **Usar o código do app** abre o campo do código na mesma página; com o login Google, **Entrar com o Google** fecha esta página e abre a do login. **Negar** continua igual. Cancelar a janela do Windows Hello não gasta tentativa; três passkeys ou códigos recusados negam o pedido. A assinatura vale só para aquele pedido e só naquela página.

  ![Aprovar com passkey](img/146-aprovar-passkey.png)

  ![Usar o código do app](img/147-aprovar-passkey-codigo.png)

- **Preferida:** **Usar como preferida**, ao lado de cada passkey, troca o botão principal. Não pede aprovação (não muda quem pode aprovar) e fica na auditoria.
- **Remover:** **Remover** pede o código do app (ou o login). Sem nenhuma passkey, a aprovação volta a ser só pelo código (ou pelo login).
- **Sem novo código ou passkey por (UC-25):** vale igual. Depois de uma aprovação com passkey, `run` e `edit` pedem só o clique em Autorizar durante o tempo escolhido.
- **Auditoria:** a aprovação aparece como "passkey Notebook do trabalho" (tipo e nome; nunca a assinatura nem o ID). O cadastro, a remoção e a troca da preferida aparecem como mudança de configuração.

*As telas foram feitas com uma passkey de teste, simulada no navegador. A janela do Windows Hello, o QR do celular e a chave física ainda não aparecem aqui.*

**Desinstalar** aparece na Configuração quando o EnvGuard foi instalado pelo instalador; veja [Instalação e desinstalação](../instalacao.md#desinstalação).

## 16. Auditoria

**UC-28 · Consultar a auditoria.** A página **Auditoria** mostra cada operação deste computador, da mais recente para a mais antiga: pedidos, aprovações, negações, expirações, execuções, edições, exportações, exclusões, trocas de tag e de configuração. Ela confere a cadeia de hashes ("Auditoria íntegra: N eventos"). Busca e filtro por tipo de evento estão no topo; **Detalhes** abre os campos de cada evento. Nunca há valores.

![Auditoria](img/100-auditoria.png)

![Detalhes de um evento](img/101-auditoria-detalhes.png)

![Filtrada por negado](img/102-auditoria-filtro.png)

No Windows, uma cópia pode ir para o Visualizador de Eventos: `envguard eventlog install`, uma vez, como administrador.

## 17. Linha de comando

```
$ envguard help
EnvGuard — segredos do .env cifrados num cofre local e liberados só com a sua aprovação.

Uso:
  envguard                     abre a home no navegador (ou a configuração, na primeira vez)
  envguard run [tag] -- <cmd>  pede aprovação e roda o comando com os segredos
  envguard init                abre "Proteger um projeto" na home, para a pasta atual
  envguard edit [tag]          abre o editor visual dos valores, após aprovação

Repositório e CI:
  check         confere se nenhum segredo em texto puro vai para o git
  hook          instala o hook de pre-commit que roda o check

Outros:
  eventlog      registra o EnvGuard no Event Log (Windows, como administrador)
  version       mostra a versão
  help          mostra esta ajuda, ou a de um comando
```

**UC-29 · Barrar `.env` em commits.** O hook de pre-commit, instalado ao proteger um projeto (ou com `envguard hook`), roda `envguard check` e bloqueia o commit de um `.env` em texto puro:

```
$ git add -f .env.local && git commit -m teste
AVISO: arquivo .env.local em texto puro existe no diretório
ERRO: arquivo .env rastreado pelo git: .env.local
```

`envguard check`, sozinho, serve para a CI e responde `OK` quando está tudo certo.

**Comandos que mudaram de lugar.** `config`, `recipients`, `recovery`, `vault`, `log` e `encrypt` ainda funcionam no terminal, mas avisam que vão sair e indicam o lugar na home:

```
$ envguard log
aviso: envguard log sai do terminal numa próxima versão; use a home (envguard) → Auditoria.
```

## 18. O que não foi coberto

- **Login Google:** o binário de teste não traz o cliente oficial; o fluxo é o mesmo, com o login no lugar do código.
- **Atualizar e Desinstalar pela home:** o binário de teste já era a versão mais nova e não estava instalado no lugar padrão.
- **Windows:** o atalho do Menu Iniciar e o Event Log não foram testados neste ambiente (WSL).
- **Avisos de aprovação (UC-33):** sem telas ainda; o clique no aviso e o Linux com área de trabalho não foram testados.
- **Passkey (UC-34):** sem telas ainda; cadastro e aprovação reais (Windows Hello, celular, chave física, Touch ID) ficam para o teste manual com o autor.
- **Exportação em texto puro:** a tela foi conferida, mas o download não foi feito.
- **Janela própria:** as telas foram feitas no navegador com abas, antes do doc 06 §18; a janela de aplicativo e a seção Janela da Configuração não aparecem nas imagens.
- **Mover** um `.env.enc` antigo da pasta do projeto para o cofre e o `init --no-cofre`.

## 19. Achados do teste

Pontos encontrados durante o teste. Nenhum expõe valores. Todos foram corrigidos depois do teste ([doc 06 §17](../spec/06-experiencia-de-uso.md#17-correções-do-teste-do-manual-16122026)): os de gravidade alta na v0.4.1, os outros em seguida. As telas que as correções mudaram foram refeitas com a versão corrigida; a descrição abaixo é a do comportamento encontrado no teste.

| # | Gravidade | Onde | O que acontece |
|---|---|---|---|
| A1 | Alta · corrigido | Cofre → Dar acesso | O computador novo grava o próprio nome no repositório durante o setup. Em seguida, o "Dar acesso" do outro computador é recusado no envio (histórico divergente), e o aviso aparece só no terminal. A página manda clicar em Sincronizar **no computador novo**, o que não resolve: ele continua sem acesso até o computador que deu acesso sincronizar. |
| A2 | Alta · corrigido | Setup "Já uso em outro computador" | O setup cria uma chave de recuperação nova no computador novo, mas os arquivos nunca são cifrados para ela: essa chave não abre nada, embora a tela diga que ela "abre os seus segredos". |
| A3 | Alta · corrigido | Cofre do computador novo | A chave de recuperação criada no primeiro computador aparece como um computador "Sem nome", com o botão "Tirar acesso". Clicar ali tira a recuperação sem a pessoa saber. |
| A4 | Alta · corrigido | Configuração → Criar outra chave de recuperação | A aprovação tem o título "Dar acesso ao cofre para outro computador" e diz "só autorize se você acabou de colar a chave do seu outro computador". O texto não corresponde à operação e acostuma a pessoa a autorizar "dar acesso" sem ter colado nada. |
| A5 | Média · corrigido | Cofre → Conectar repositório | Com um endereço que o teste aceita mas a gravação recusa (por exemplo, `file://…`), a página diz "o endereço responde, a aprovação abriu numa nova aba", mas nada abre. O erro aparece só no terminal. |
| A6 | Média · corrigido | Aprovações de configuração, cofre, exclusão e recuperação | O bloco "Comando" mostra o comando interno (`vault remote …`, `config reauth 15 minutos`, `vault remove …`, `recovery restore`, `excluir 2`), em vez de descrever a operação. |
| A7 | Média · corrigido | Remover do cofre | A aprovação não lista os arquivos que vão sair, ao contrário de Excluir e Exportar. |
| A8 | Média · corrigido | Exportar → formato | O texto do alerta mostra um termo interno: "(X7)". O teste `TestNoJargonInUserText` não pega esse termo. |
| A9 | Média · corrigido | Auditoria | Tipos de evento sem tradução ("deleted", "exported", "init", "organize", "tag", "vault") misturados com os traduzidos; nos detalhes, os nomes dos campos aparecem em inglês ("reason"). No Início, "Último: … · vault". |
| A10 | Baixa · corrigido | Cofre, conflito | A mensagem diz "Clique em Sincronizar", mas o botão se chama "Tentar de novo". |
| A11 | Baixa · corrigido | Aviso de envio do cofre (terminal) | O erro do git é cortado na última linha: "push do cofre: and the repository exists.". |
| A12 | Baixa · corrigido | Pedido negado | A página repete a palavra: "Pedido negado / pedido negado: negado pelo usuário". |
| A13 | Baixa · corrigido | Exportar | Depois do download, a página não muda nem confirma que o arquivo foi baixado. |
| A14 | Baixa · corrigido | Projetos | Os links "Trocar tag…" usam o azul padrão do navegador e quebram linha em nomes longos; "organize" quebra na coluna Último uso. |
| A15 | Baixa · corrigido | Cofre do computador novo | Um projeto achado por **Procurar** volta a "não encontrado aqui" depois de ligar outro projeto com **Escolher a pasta**. |
