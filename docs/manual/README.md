# Manual funcional do EnvGuard

Versão 0.7.0, em teste · telas refeitas em 19/12/2026, depois das três rodadas de correção da revisão de QA · textos atualizados em 20/12/2026 (doc 06 §29–§35) · Projetos, herança e chave de recuperação em 28/12/2026 (doc 06 §53–§56) · aplicações e arquivos seguros em 28/12/2026 (doc 06 §61 e §62) · Projetos e Segredos no menu em 29/12/2026 (doc 06 §66) · chaves SSH em 30/12/2026 (doc 06 §69)

Este manual descreve, tela a tela, tudo o que o EnvGuard faz: o primeiro uso, a proteção de projetos, o uso dos segredos, o cofre, outros computadores, a recuperação, a configuração, a auditoria e a linha de comando. Cada caso de uso foi executado de verdade antes de ser descrito, e as imagens são dessas execuções.

## Sumário

- [Como este manual foi feito](#como-este-manual-foi-feito)
- [Conceitos](#conceitos)
- [Mapa dos casos de uso](#mapa-dos-casos-de-uso)
- [1. Primeiro uso](#1-primeiro-uso)
- [2. Início](#2-início)
- [3. Proteger uma pasta](#3-proteger-uma-pasta)
- [4. Enviar arquivos .env pelo navegador](#4-enviar-arquivos-env-pelo-navegador)
- [5. Projetos: a lista e a página de cada projeto](#5-projetos-a-lista-e-a-página-de-cada-projeto)
- [6. Usar os segredos (run)](#6-usar-os-segredos-run)
- [7. Editar os valores](#7-editar-os-valores)
- [8. Baixar uma cópia](#8-baixar-uma-cópia)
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
- [20. Chaves SSH](#20-chaves-ssh)
- [21. Atalho eg](#21-atalho-eg)
- [22. Trocar todas as chaves](#22-trocar-todas-as-chaves)
- [23. Arquivos seguros](#23-arquivos-seguros)

## Como este manual foi feito

- **Ambiente isolado.** Três "computadores" simulados no Linux, cada um com a sua pasta pessoal `/home/ana` e o seu nome: **NOTE-ANA** (o primeiro), **NOTEBOOK-CASA**, chamado de Notebook de casa (o segundo), e **NOTEBOOK-NOVO** (o da recuperação), mais uma instalação de teste (`envguard-rc`). Nenhum cofre, conta ou credencial real foi usado.
- **Dados fictícios.** Os projetos `loja-api`, `pagamentos`, `painel-web` e `site` têm valores de teste, como `FICTICIO_canario_…`.
- **App autenticador.** As aprovações usaram o código de 6 dígitos ou, depois da passkey cadastrada (UC-34), a passkey simulada. O login Google aparece como no programa publicado, mas não foi usado.
- **Caminhos de exemplo.** O repositório privado do cofre aparece como `git@github.com:ana-exemplo/cofre.git`; no teste, esse endereço apontava para um repositório local.
- **Janela própria.** As telas mostram o conteúdo da janela própria do EnvGuard (doc 06 §18), sem a moldura da janela.
- **Telas.** As telas do uso diário foram refeitas em 28/12/2026, na v0.7.0, usando o EnvGuard de verdade no ambiente isolado. Duas dependem de um ambiente que ele não tem e foram geradas pelo próprio programa com dados de teste: [Usar o mesmo cofre do Windows](#windows-com-wsl) (só no WSL com o Windows) e [Seus projetos no novo formato](#5-projetos-a-lista-e-a-página-de-cada-projeto) (só ao atualizar de uma versão muito antiga). As do celular, do WSL, das chaves SSH, da lista de projetos e de Trocar todas as chaves também são geradas assim. Em algumas telas mais antigas, a aba **Variáveis** ainda aparece como **Arquivos**, e a aba **Arquivos seguros** não aparece.
- **"Pedido por".** Nas aprovações de `run`, "pedido por bash" representa o terminal: no ambiente isolado, o programa que pede tem um nome interno, trocado na imagem. No uso normal, aparece o programa que pediu (por exemplo, `npm` ou o terminal).

## Conceitos

| Termo | O que é |
|---|---|
| **App** | O EnvGuard aberto: a página dele, numa janela própria (veja **Janela**), em `127.0.0.1`. Abre com `envguard` (ou `envguard app`). Até a v0.5.0 se chamava "home"; `envguard home` não existe mais. Na janela própria, fecha quando você fecha a janela; no navegador comum, fecha pelo botão **Fechar o EnvGuard** (no menu, também na janela) ou depois de 30 minutos. É onde fica tudo o que não é rodar um comando. |
| **Projeto** | Um nome que junta os arquivos de variáveis, os arquivos seguros e as chaves SSH que ele usa. O registro dos projetos fica no cofre, igual em todos os computadores. Dois clones do mesmo repositório podem ser pastas do mesmo projeto. É a pasta onde o comando roda, ou o nome escrito nele, que decide qual projeto o `envguard run` usa. |
| **Aplicação** | O programa que usa o arquivo, quando o projeto tem mais de um (`api`, `site`). Opcional. |
| **Arquivo protegido** | O `.env` cifrado (`.env.enc`, `dev.env.enc`…). Os nomes das variáveis ficam legíveis; os valores, não. |
| **Ambiente** | O nome dado a cada arquivo do projeto (`dev`, `hml`, `prd`…). Escolhe o arquivo em `envguard run <ambiente>`. Até a v0.5.0, a tela dizia "tag". |
| **Ambiente padrão** | O que `envguard run -- <comando>` e `envguard edit` usam quando o comando não diz qual. Um por projeto, o mesmo em todas as pastas e em todos os computadores. Marcado em Projetos; sem marca, é o `.env.enc`. |
| **Cofre** | A pasta do usuário onde ficam os arquivos protegidos. É um repositório git, com cópia num repositório privado. |
| **Aprovação** | A página "Foi você que pediu isto?", a cada uso dos segredos, com código do app, login ou passkey. O que começa no EnvGuard (inclusive a Configuração, Excluir e Desinstalar) aprova na própria janela do EnvGuard e volta a ela; só o que começa no terminal abre uma janela própria. |
| **Janela** | A janela própria do EnvGuard. No WSL, com o EnvGuard do Windows aberto, as páginas do WSL abrem numa janela dele, "EnvGuard · WSL (Ubuntu)" (se ele não responder, o terminal mostra o endereço para abrir no navegador). Desde a v0.5.0-rc.16, o programa `envguard-janela`, instalado ao lado do `envguard` (no Linux, precisa da biblioteca WebKitGTK); na barra de tarefas, ela aparece com o escudo do EnvGuard (no macOS, ainda com o ícone genérico); sem ele, o Edge (ou o Chrome) em modo aplicativo, sem barra de endereço, sem abas e sem as extensões do navegador do dia a dia, com uma pasta só dela. No Windows e no WSL é sempre o Edge do Windows, e a pasta é a mesma para os dois: o login Google feito numa vale para a outra. Sem Edge nem Chrome, as páginas abrem no navegador padrão, com um aviso. |
| **Chave do computador** | A identidade de cada computador (`age1…`). É pública e serve para dar acesso. |
| **Chave de recuperação** | Um arquivo que abre o cofre se você perder os computadores. Deve ficar fora do computador. |
| **Arquivo seguro** | Um certificado, uma chave de serviço ou qualquer outro arquivo, guardado cifrado no cofre ([seção 23](#23-arquivos-seguros)). |
| **Arquivos sem projeto** | Arquivos enviados pelo navegador que ainda não têm projeto, já cifrados. |

## Mapa dos casos de uso

| # | Caso de uso | Onde | Pede aprovação? |
|---|---|---|---|
| UC-01 | Configurar o primeiro computador | navegador (setup) | código do app ao cadastrar |
| UC-02 | Ver o que falta para ficar seguro | Início | não |
| UC-03 | Proteger uma pasta que tem `.env` | Segredos → Mais ações → Proteger uma pasta | não |
| UC-04 | Proteger uma pasta só com `.env.example` | Segredos → Mais ações → Proteger uma pasta | não |
| UC-05 | Proteger pelo terminal | `envguard init` | não |
| UC-06 | Enviar um ou vários `.env` (ou uma cópia baixada) pelo navegador | Segredos → Variáveis → Enviar | não |
| UC-54 | Começar um ambiente do zero | página do projeto, ou Segredos → Variáveis → Novo | não |
| UC-07 | Anexar variáveis a um projeto | Segredos → Variáveis, ou a página do projeto | não |
| UC-52 | Criar um projeto | Projetos → Novo | não |
| UC-53 | Anexar chaves SSH a um projeto | página do projeto, ou Segredos → Chaves SSH | não |
| UC-08 | Mudar a aplicação, o ambiente ou a pasta de um arquivo | Projeto → ⋯ | não |
| UC-38 | Renomear um arquivo | Projetos | não |
| UC-09 | Ver os nomes das variáveis | Projetos | não |
| UC-10 | Rodar um comando com os segredos | `envguard run` | sim |
| UC-11 | Escolher o ambiente | `envguard run <ambiente>` | sim |
| UC-12 | Negar um pedido / errar o código | aprovação | — |
| UC-13 | Aprovar só com o clique, dentro do intervalo | Configuração + `run` | clique |
| UC-14 | Editar valores no editor visual | `envguard edit` ou Editar | sim |
| UC-15 | Baixar uma cópia (cifrada com senha ou texto puro) | Mais ações da lista ou do projeto, ou ⋯ do ambiente | sim, completa |
| UC-16 | Excluir um ou vários arquivos | Segredos → Mais ações → Excluir vários arquivos, ou o ⋯ de um arquivo | sim, completa |
| UC-17 | Conectar, criar ou trocar o repositório privado | setup ou Cofre | sim (menos no setup) |
| UC-18 | Sincronizar | Cofre | não |
| UC-19 | Configurar outro computador e dar acesso | setup + Cofre | sim (dar acesso) |
| UC-20 | Escolher as pastas dos projetos neste computador | Mais ações da lista → Escolher as pastas de vários projetos, ou Escolher a pasta | não |
| UC-21 | Resolver um conflito | Cofre | não |
| UC-22 | Recuperar o cofre num computador novo | setup | sim |
| UC-23 | Tirar o acesso de um computador | Cofre | sim |
| UC-24 | Excluir um projeto do cofre | Projeto → Mais ações → Excluir o projeto do cofre | sim |
| UC-25 | Mudar o intervalo sem novo código | Configuração | sim |
| UC-26 | Criar outra chave de recuperação | Configuração | sim |
| UC-27 | Saber da versão nova e atualizar | aviso no topo das telas ou Configuração → Versão | não |
| UC-28 | Consultar a auditoria | Auditoria | não |
| UC-29 | Barrar `.env` em commits | hook de pre-commit / `envguard check` | não |
| UC-30 | Windows com WSL: instalar e configurar os dois lados | instaladores + setup do WSL + Cofre do Windows | sim (dar acesso) |
| UC-45 | Usar também no WSL, configurado pelo Windows | Início ou Configuração → WSL, no Windows | sim |
| UC-31 | Escolher onde as páginas abrem e limpar a janela | Configuração → Janela | não |
| UC-32 | Escolher o ambiente padrão | Projeto → ⋯ → Usar como ambiente padrão | não |
| UC-33 | Ser avisado de um pedido de aprovação; ligar, desligar e testar os avisos | aviso do Windows ou do Linux + Configuração → Avisos | não |
| UC-34 | Aprovar com passkey: cadastrar, aprovar, escolher o método padrão e remover | Início / Configuração → Como aprovar + aprovação | código do app ou login para cadastrar e remover |
| UC-35 | Passar os projetos para o novo formato (registro no cofre) | Projetos → Seus projetos no novo formato | não |
| UC-36 | Escolher uma pasta no seletor; adicionar, remover, renomear e juntar projetos | Projetos e Cofre | não |
| UC-37 | Desinstalar | Configuração → Desinstalar | sim (um pedido só, também para tirar o acesso) |
| UC-39 | Aprovar pelo celular: criar o retransmissor, parear, aprovar e remover | Setup (passo 1) ou Configuração → Como aprovar → Celular + app do EnvGuard no celular | no setup, nada; depois, o método já configurado para um celular novo e para remover; o mesmo celular, só o rosto ou a digital |
| UC-40 | Criar uma chave SSH | Segredos → Chaves SSH, ou a página do projeto | não |
| UC-41 | Trazer uma chave SSH que já uso | Segredos → Chaves SSH, ou a página do projeto | não |
| UC-42 | Adicionar um servidor | Segredos → Chaves SSH, ou a página do projeto | não |
| UC-43 | Levar uma chave a vários servidores e tirar as antigas | Segredos → Chaves SSH, ou a página do projeto | sim, completa: uma para instalar e testar, outra para tirar |
| UC-44 | Conectar num servidor | `envguard ssh` | sim, completa |
| UC-57 | Passar por outro servidor e abrir túneis | Segredos → Chaves SSH → servidor → Mais opções; `envguard ssh --tunel` | para ler a identificação e para conectar |
| UC-46 | Herdar variáveis de outro projeto | Projeto → Mais ações → Herdar variáveis de… | não; o primeiro uso depois da mudança, sim, completa |
| UC-47 | Gerar um valor forte | editor, ícone de dado | a da edição |
| UC-48 | Trocar todas as chaves | Segredos → Mais ações → Trocar todas as chaves | sim, completa, também para continuar |
| UC-49 | Conferir quem tem acesso ao cofre, uma vez | Início ou Cofre → Conferir | sim |
| UC-50 | Resolver uma chave que você não aprovou | Início ou Cofre → Ver e resolver | sim |
| UC-51 | Completar o acesso de um computador já aprovado | Início ou Cofre → Completar o acesso | sim |
| UC-55 | Guardar um arquivo seguro | Segredos → Arquivos seguros, ou a página do projeto | não |
| UC-56 | Baixar, substituir ou excluir um arquivo seguro | Segredos → Arquivos seguros, ou a página do projeto | sim, completa |

---

## 1. Primeiro uso

**Instalar.** No Linux, no WSL e no Mac, o instalador (`install.sh`) põe o programa em `~/.local/bin`. Se essa pasta não está no PATH, ele pergunta: "Acrescentar ~/.local/bin ao PATH no ~/.bashrc? [s/N]" (no zsh, `~/.zshrc`). Com **s**, ele acrescenta uma linha marcada "# EnvGuard" e pede para abrir um novo terminal. Sem resposta em 30 segundos, ou com **N**, nada muda, e o "Próximo passo" mostra o caminho completo (`~/.local/bin/envguard`). Com `ENVGUARD_NO_MODIFY_PATH=1`, ele não pergunta. O Desinstalar tira essa linha (só a que o instalador escreveu) e guarda antes uma cópia do arquivo como estava, em `~/.bashrc.envguard-antes` (ou `~/.zshrc.envguard-antes`).

**UC-01 · Configurar o primeiro computador.** Rode `envguard` num terminal fora do agente de IA. Na primeira vez, ele abre a configuração na janela do EnvGuard, em três passos, e devolve o terminal na hora: "EnvGuard: a configuração abriu na janela do EnvGuard." A página fecha sozinha em 10 minutos. Só há uma configuração aberta por vez: rodar `envguard` de novo reabre a mesma página. Com a configuração aberta, `envguard run`, `edit` e `init` também a reabrem: "EnvGuard: a configuração deste computador está aberta; abri a página de novo. Conclua lá e rode o comando outra vez."

**Passo 1: como você vai aprovar.** O **Celular** vem primeiro, marcado, com o selo **Recomendado**: o pedido chega como aviso e você aprova com o rosto ou a digital, sem digitar nada. Depois vêm o **app autenticador** (código de 6 dígitos de um app como Google Authenticator, Microsoft Authenticator ou Senhas do iPhone) e o **Login Google do EnvGuard**; quando o programa não é o oficial, ou o Google não responde, o login aparece desabilitado, com o motivo.

Com o **Celular**, o setup pede o endereço do seu retransmissor ([como criar](../retransmissor.md)), testa e mostra o QR; quando o retransmissor do EnvGuard estiver no ar, o QR aparece direto, e o seu fica no link **Usar o meu retransmissor**. A tela diz: "Aponte o celular para o QR". Sem o app, a câmera do celular abre a página do EnvGuard, que ensina a instalar na tela de início e diz: "Abra o EnvGuard pelo ícone novo e toque em **Ler o QR**. O QR continua na tela do computador." No app, **Ler o QR** abre a câmera dentro do app; ao ler, vem **Parear com NOTE-ANA?**, com dois passos: **Criar a chave** (rosto ou digital) e **Ligar os avisos**. O QR se renova sozinho enquanto a página espera, então a instalação pode levar o tempo que for. Quando o celular pareia, o setup segue sozinho para o passo 2. Aqui não há aprovação antes de parear: é a primeira configuração. Sem câmera, **Digitar o código** no app aceita o retransmissor e o código mostrados embaixo do QR.

![Passo 1: método de aprovação](img/01-setup-inicio.png)

![Celular: aponte para o QR](img/312-setup-celular-qr.png)

Com o app autenticador (Google Authenticator, Microsoft Authenticator ou o app Senhas do iPhone; não é o app do EnvGuard no celular), escaneie o QR, ou clique em **Digitar a chave manualmente**, e informe o código de 6 dígitos que o app mostrar. No app, a conta tem o nome da instalação: "No app, procure a conta **NOTE-ANA · Linux**, do emissor EnvGuard." (na instalação de teste, o emissor é "EnvGuard RC"). A chave do app fica só neste computador, no arquivo protegido de configuração. Se você voltar do passo 2 para o 1 e escolher o app de novo, o setup vai direto ao passo 2, com "Código do app já verificado".

![Cadastrar o app autenticador](img/02-setup-totp.png)

*No iPhone, apontar a câmera para o QR abre "Adicionar Código de Verificação" do app Senhas: toque em **+** para criar um item novo.*

![Chave para digitar manualmente](img/03-setup-totp-chave.png)

**Passo 2: seus segredos.** As opções:

- **Primeiro computador:** começa um cofre novo. O campo **Repositório privado para a cópia do cofre (pode ficar para depois)** é opcional. Se preenchido, o repositório precisa estar vazio: um que já tem um cofre recebe "Esse repositório já tem um cofre: escolha Já uso o EnvGuard em outro computador"; um com outro conteúdo, "Esse repositório já tem conteúdo; use um repositório vazio só para o cofre." Ele é conectado sem aprovação extra (é a primeira vez que o endereço é gravado), e a primeira cópia sai quando o EnvGuard abre, já com a chave de recuperação. Se o envio falhar, o EnvGuard mostra o envio pendente com **Tentar de novo**. Deixado em branco, o repositório é conectado depois, pelo EnvGuard.
- **Usar o mesmo cofre do Windows deste computador:** só no WSL, quando o Windows do mesmo computador já tem o EnvGuard configurado. Aparece primeiro, como recomendada (veja [Windows com WSL](#windows-com-wsl)).
- **Já uso o EnvGuard em outro computador:** traz o cofre do repositório privado (veja a [seção 11](#11-outro-computador)).
- **Perdi meu computador:** traz o cofre e o abre com a chave de recuperação (veja a [seção 13](#13-perdi-meu-computador)).

Cada opção mostra só os campos que usa: **Endereço do repositório do cofre** aparece com "Já uso…" e "Perdi meu computador"; **A chave de recuperação** e **Trocar a chave de recuperação depois**, só com "Perdi meu computador". Com "Primeiro computador", só o repositório opcional. Os erros vêm sem detalhe técnico, por exemplo "Não foi possível acessar o repositório do cofre. Confira o endereço e se o git deste computador tem acesso a ele." ou "Esse repositório ainda não tem um cofre. Se este é o seu primeiro computador, escolha Primeiro computador."

![Passo 2: seus segredos](img/05-setup-passo2.png)

**Passo 3: chave de recuperação e nome.** Escolha **onde guardar a chave de recuperação**: um pendrive ligado (o recomendado), uma pasta do Google Drive ou do OneDrive, **Downloads** ou **Outra pasta…**. Só aparece o que o computador tem, e nada é criado antes de você escolher.

![Onde guardar a chave de recuperação](img/220-chave-onde.png)

O EnvGuard dá o nome ao arquivo, por exemplo `recuperacao-envguard-release-NOTE-ANA-windows-2026-12-28-1016.txt`: a versão (`release` ou `rc`, a de teste), o computador, o sistema, a data e a hora. Assim, dá para guardar várias chaves juntas sem trocar o nome. Os arquivos com nomes antigos continuam valendo.

Depois de gravar, ele lê o arquivo de volta e diz "Chave guardada e conferida". Num pendrive, pede para tirá-lo. **Guardar em outro lugar também** faz uma segunda cópia da mesma chave.

![Chave guardada no pendrive](img/221-chave-guardada.png)

O nome do computador vem preenchido com o nome da instalação (por exemplo, "NOTE-ANA · Linux"); mude se quiser, por exemplo para "Notebook da Ana". Esse nome aparece na barra lateral do EnvGuard, no título das janelas, na aprovação e na lista de computadores com acesso. Deixar o campo vazio mantém o nome sugerido.

No fim, a página resume o método, o nome, onde está a chave de recuperação e a chave pública deste computador. Em seguida, **a mesma janela** vira o EnvGuard, já pronta para **Proteger uma pasta**: nenhuma janela nova abre. Se o EnvGuard não abrir em até um minuto, a página diz como abri-la (pelo atalho ou com `envguard`).

![Configuração concluída](img/07-setup-concluido.png)

## 2. Início

**UC-02 · Ver o que falta.** A primeira página do EnvGuard é uma lista do que falta para os segredos ficarem seguros, com o pendente primeiro: conferir a chave de recuperação e tirá-la do alcance do computador, conectar um repositório privado (com o botão **Conectar**), arquivos sem projeto ("1 arquivo sem projeto", com **Escolher o projeto**), arquivos que este computador não abre, `.env` em texto puro esquecido. O que está certo aparece com ✓, por exemplo a configuração do computador, o cofre com cópia no repositório privado e a integridade da auditoria. Nada aqui libera valores.

- **Chave de recuperação:** o item tem três estados.
  - **Confira a chave de recuperação** (amarelo): o EnvGuard não a encontrou no computador, mas ainda não sabe se a sua cópia é a certa. Use **Conferir a chave**.
  - **A chave de recuperação está ao alcance deste computador** (amarelo): ela está numa pasta que os programas daqui podem ler, inclusive numa pasta sincronizada. Use **Mudar de lugar** ou **Já guardei: apagar daqui**. Se ela está num pendrive ligado, basta tirá-lo.
  - **Chave de recuperação guardada** (verde): você conferiu, e ela não está ao alcance.

  Quem já usava o EnvGuard confere a chave uma vez depois de atualizar. No WSL ligado pelo Windows o item não aparece: a chave é a mesma, e quem cuida dela é o Windows.

  ![A chave ao alcance do computador](img/222-chave-alcance.png)

- **`.env` esquecido:** o Início olha as pastas dos seus projetos neste computador. Um `.env` (ou `.env.local`, `.env.prd`…) em texto puro aparece como "**.env sem proteção em loja-api**: um agente de IA consegue ler esse arquivo.", com **Proteger** (para o `.env`) ou a dica "Use Adicionar ambiente e escolha .env.local" (para os outros nomes). Os modelos (`.env.example`, `.env.sample`, `.env.template`) não contam. O conteúdo não é lido.

![Início com pendentes](img/10-home-inicio.png)

Logo depois do setup, o Início sugere **Aprovar mais rápido com a passkey deste computador**, com **Cadastrar** e **Agora não** (UC-34). O menu lateral leva a **Projetos**, **Segredos**, **Cofre**, **Auditoria** e **Configuração**, e mostra abaixo da marca o nome deste computador.

**Abrir e fechar o EnvGuard.** Na janela própria do EnvGuard, o EnvGuard fecha quando você fecha a janela (antes, ele espera terminar o que estiver gravando), e o rodapé do menu diz "Fechar esta janela fecha o EnvGuard", e o botão **Fechar o EnvGuard** fecha de qualquer lugar. No WSL, no Linux e no macOS, `envguard` abre a janela e devolve o terminal na hora, dizendo onde o EnvGuard escreve o registro e como fechar:

```
EnvGuard: o EnvGuard de Notebook da Ana abriu na janela do EnvGuard (registro em /home/ana/.local/state/envguard/home.log).
Feche a janela do EnvGuard para encerrar. Para fechar por aqui: envguard --fechar
```

Com o EnvGuard já aberto, `envguard` só o traz de volta ("o EnvGuard já estava aberto; abri de novo na janela do EnvGuard"). No Windows, o atalho EnvGuard do menu Iniciar abre o EnvGuard sem nenhuma janela de terminal junto. O atalho que o WSL grava no Windows (**Ligar avisos do Windows**) também abre sem terminal, pelo `wslg.exe` do WSL da Microsoft Store; num WSL antigo, sem ele, um terminal ainda abre junto. Se você instalou antes desta versão, o atalho passa a abrir sem terminal na próxima vez que o EnvGuard abrir. Na janela própria, o EnvGuard fica aberto por até 12 horas.

**Sem a janela própria.** Se a janela própria não abrir e o EnvGuard for para o navegador comum, ele também roda à parte e devolve o terminal (no Windows, pelo `envguardw.exe`):

```
EnvGuard: abriu no navegador. Ele fecha sozinho às 15:30, pelo botão Fechar o EnvGuard ou com envguard --fechar.
```

Ele fica 30 minutos: o rodapé diz "127.0.0.1 · encerra às HH:MM" e tem o botão **Fechar o EnvGuard**, que não pede aprovação. Encerrar espera o que estiver gravando ou enviando, como fechar a janela, e mostra "O EnvGuard foi fechado. Para abrir de novo: envguard." O EnvGuard avisa dois minutos antes do fim, e rodar `envguard` de novo traz a página de volta. A página de encerramento diz o prazo real. Num Linux sem área de trabalho (servidor, SSH), o EnvGuard continua preso ao terminal: fechar o terminal o encerra.

**Uma operação por vez.** O EnvGuard faz uma operação que pede aprovação de cada vez. Enquanto uma está aberta (aprovação sem resposta, editor ou exportação), toda página do EnvGuard mostra **Operação aberta**, com o que é (por exemplo, "editar loja-api · .env.enc", "excluir 2 arquivos", "trocar o intervalo sem novo código"), se está esperando a aprovação ou já aprovada, até quando ela se encerra sozinha (no editor, o prazo real, contando o **Mais 10 minutos**), o link **Voltar à operação aberta** e o botão **Cancelar essa operação**. Cancelar encerra a aprovação, o editor ou a exportação sem liberar nem gravar nada. Depois de aprovada, uma operação que está terminando não tem **Cancelar**: a página mostra "Aprovado. Terminando…" (ou os passos, no WSL) e depois o resultado, sozinha. Vale para todas as operações do EnvGuard, inclusive as da Configuração, Atualizar, Excluir, Desinstalar e Regravar.

**Modais.** Os modais (Proteger, Baixar uma cópia, Excluir…) fecham com **Esc**, com um clique fora deles ou no ✕. Ao abrir, o primeiro campo já está em foco, também nos que abrem com a página recarregada (Renomear, Trocar o ambiente, Juntar, Adicionar pasta). Um erro num modal mantém o modal aberto, com o que você digitou e o erro dentro dele. Um endereço errado no EnvGuard mostra "Página não encontrada".

## 3. Proteger uma pasta

Em **Segredos → Mais ações**, **Proteger uma pasta** abre um modal com três caminhos: **Escolher a pasta…** (ou colar o caminho), **Não lembra onde está?**, que procura projetos com `.env` dentro de uma pasta, e **Só tem o arquivo?**, com **Enviar arquivos**. Proteger não pede aprovação, porque cifrar não revela nada.

![Projetos, ainda vazio](img/11-projetos-vazio.png)

**UC-03 · Projeto com `.env`.** Cole o caminho da pasta, ou use **Escolher a pasta…** (o seletor de pastas, UC-36), e clique em **Ver o que muda**. O EnvGuard mostra o plano antes de fazer qualquer coisa:

- cifrar as N variáveis do `.env` e guardar no cofre;
- apagar o `.env` em texto puro da pasta;
- fazer o git ignorar o `.env` (`.gitignore`);
- instalar a verificação antes de cada commit (hook de pre-commit), quando a pasta é um repositório git.

Se o projeto já está protegido e a pasta ainda tem um `.env` (por exemplo, no segundo computador, com um `.env` antigo), o plano diz "Juntar as 2 variáveis do .env ao arquivo protegido: 1 nova, 1 substituída" e mostra uma caixa a marcar: "O .env desta pasta troca o valor de NEXT_PUBLIC_API no cofre". Sem marcar, nada muda. Se o `.env` da pasta é mais antigo que o cofre, não marque: apague o `.env` da pasta e use o do cofre. A tela com a caixa ainda não foi refeita.

![Modal Proteger uma pasta](img/12-proteger-modal.png)

![Plano antes de proteger](img/13-proteger-plano.png)

**Não lembra onde está?** Informe onde ficam os seus projetos (por exemplo, `~/source`; o disco inteiro não vale) e clique em **Procurar**. O modal lista as pastas com um `.env` sem proteção, cada uma com **Proteger**, e diz quantos projetos do cofre têm pasta lá. Só os nomes são lidos, nunca o conteúdo. A primeira busca numa pasta grande leva alguns segundos: ela para em 3 segundos ou 20.000 pastas e mostra o que achou até ali. As pastas procuradas ficam em **Pastas procuradas**, cada uma com **✕** para esquecê-la, só enquanto o EnvGuard está aberto.

Em **Proteger**, o arquivo vai para o cofre. O projeto nasce com o nome da pasta (ou do repositório), como ela é, com espaços e acentos; **Renomear** troca depois. O resultado é uma caixa curta: o título "**loja-api** protegido", o comando pronto para copiar, já com a pasta e o ambiente certo (sem ele quando é o ambiente padrão), e os avisos em linhas separadas:

```
cd ~/projetos/loja-api && envguard run -- <comando>
```

Os avisos lembram quando o cofre ainda não tem cópia fora do computador ("O cofre ainda não tem cópia fora deste computador. Conectar repositório") ou quando falta a chave de recuperação. Use o comando nos scripts do `package.json`. Nenhum texto sugere um ambiente que o projeto não tem.

![Projeto protegido](img/14-proteger-feito.png)

O `.gitignore` do projeto passa a ignorar `.env` e `.env.*`, mas mantém os arquivos `.enc` e os modelos (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`).

**UC-04 · Projeto só com `.env.example`.** Sem `.env`, o EnvGuard oferece começar do `.env.example`. O modelo continua como está, e os valores de exemplo são trocados depois, no editor ([seção 7](#7-editar-os-valores)).

![Começar do .env.example](img/15-proteger-example.png)

**Pasta sem `.env` nem modelo.** O modal oferece **Começar do zero**: abre o projeto daquela pasta ou **Novo projeto**, já com a pasta. Lá, use **Novo** (UC-54).

![Pasta sem .env](img/253-pasta-sem-env.png)

**UC-05 · Pelo terminal.** Dentro da pasta do projeto, `envguard init` abre o EnvGuard já no modal **Proteger uma pasta**, com essa pasta preenchida e o plano à vista, e devolve o terminal. Se o EnvGuard já estiver aberto, ele vai para esse modal ("o EnvGuard já estava aberto; abri de novo na janela do EnvGuard"). Se o plano não pode seguir (projeto já protegido, pasta inválida, `.env` ilegível), o `init` só diz o motivo no terminal, numa frase, e não abre o EnvGuard. Um projeto só com arquivos de ambiente conta como protegido: "este projeto já está protegido (prd, dev). Para usar: envguard run prd -- <comando>".

![init pelo terminal abre o plano no EnvGuard](img/132-init-cli-plano.png)

## 4. Enviar arquivos .env pelo navegador

**UC-06 · Enviar um ou vários `.env`.** Em **Segredos → Variáveis → Enviar**, arraste ou escolha até 20 arquivos de até 256 KB. Ao continuar, cada arquivo é cifrado na hora e guardado no cofre com o nome original (`dev.env` vira `dev.env.enc`). Nada é gravado em texto puro e nada pede aprovação. Você não precisa ter um projeto.

Na página de um projeto, **Anexar → Enviar outros arquivos** abre o mesmo envio, e os arquivos já vão para ele.

**Cópia baixada do EnvGuard.** O envio também aceita o `.age` de uma cópia cifrada com senha ([seção 8](#8-baixar-uma-cópia)), de um arquivo ou de vários. Preencha antes o campo **Senha, se for uma cópia baixada do EnvGuard** (opcional) e depois escolha o arquivo. Ele é aberto com a senha só na memória, e cada `.env` dentro dele segue o caminho de sempre. Num zip com vários arquivos, a pasta de cada um vem como sugestão de projeto. Uma senha errada responde "Senha errada, ou o arquivo não é uma cópia baixada do EnvGuard." Uma cópia em texto puro de vários arquivos não é aceita: "Este é um zip em texto puro; descompacte e envie os arquivos."

![Enviar arquivos](img/16-enviar-modal.png)

**Conferir os arquivos** mostra quantas variáveis cada um tem e o ambiente sugerido pelo nome (`dev`, `hml`, `prd`…). Corrija se precisar (a–z, 0–9, `-` e `_`) e clique em **Guardar**. Enviando para um projeto, dá também para marcar o **ambiente padrão** (UC-32). Um arquivo com nome de modelo (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`) mostra o aviso "**.env.example é nome de arquivo modelo.** Se tem segredos, guarde com outro nome." e o campo **Guardar como**, já com `.env`.

![Conferir os arquivos](img/244-conferir-arquivos.png)

![Conferir com nome de modelo](img/175-enviar-nome-modelo.png)

No fim, **Colocar num projeto** leva todos de uma vez para um projeto que existe ou para um novo (UC-07). **Enviar mais** continua o envio, e **Escolher depois** deixa os arquivos sem projeto, em **Segredos → Variáveis**.

![Fim do envio](img/245-envio-feito.png)

**Apagar o original.** O EnvGuard procura cada arquivo enviado em Downloads (no WSL, também na pasta Downloads do Windows). Se achar um com o mesmo conteúdo, a tela diz "**dev.env** ainda está em Downloads, com o mesmo conteúdo." com o botão **Apagar**. Antes de apagar, ele confere o conteúdo de novo, e a auditoria registra que o original saiu (só o caminho). Apagar tira o arquivo da pasta; não sobrescreve o disco. Se o arquivo estava em outra pasta, ou o navegador trocou o nome, a tela continua pedindo para você apagar os originais. Se nenhum arquivo enviado é válido, a tela diz "Nada foi guardado" e oferece **Enviar outros arquivos**.

Um arquivo sem projeto com o mesmo nome de outro que já está lá ganha um número (`dev-2.env.enc`). Ao ser guardado num projeto, ele volta ao nome com que foi enviado (`dev.env.enc`).

## 5. Projetos: a lista e a página de cada projeto

No menu, **Projetos** é a lista dos seus projetos, e **Segredos** é tudo o que está no cofre, com ou sem projeto. Os dois mostram as mesmas três abas, com a quantidade de cada uma:

| Aba | O que guarda | Botões do topo | Botão de cada linha |
|---|---|---|---|
| **Variáveis** | os arquivos `.env` cifrados | **Novo**, **Enviar** | **Editar valores** |
| **Arquivos seguros** ([seção 23](#23-arquivos-seguros)) | certificados e outros arquivos | **Enviar** | **Baixar** |
| **Chaves SSH** ([seção 20](#20-chaves-ssh)) | as chaves e os servidores | **Trazer**, **Nova** | **Levar aos servidores** |

O resto fica no **⋯** de cada linha. Pare o mouse em cima de um botão para ver o nome inteiro, como "Novo ambiente".

**Em Segredos ou no projeto, a aba faz a mesma coisa.** A diferença:

- Em **Segredos**, a linha diz de qual projeto é, e **Sem projeto** mostra só o que falta organizar.
- Na página do projeto aparece só o que é dele. O que você cria, traz ou envia ali já fica nele. **Anexar** traz o que já está no cofre, e **Tirar deste projeto**, no ⋯, tira sem excluir.

Cancelar, concluir ou voltar de uma aprovação leva você para onde começou.

![Uma chave criada dentro do projeto](img/270-chave-no-projeto.png)

**Tirar ou excluir.** **Excluir do cofre** apaga de todos os lugares. Se um arquivo seguro ou uma chave também está em outros projetos, a tela diz quais e oferece só tirar deste.

![Excluir algo usado em outros projetos](img/271-excluir-em-outros.png)

**UC-52 · Criar um projeto.** Em **Projetos**, **Novo** pede só o nome, que não pode ser igual ao de outro projeto. A aplicação e a pasta são de cada arquivo (UC-08).

![Novo projeto](img/238-novo-projeto.png)

**A lista.** **Projetos** mostra uma linha por projeto: o nome, o que ele tem ("2 aplicações · 4 arquivos · 1 arquivo seguro", ou "nada anexado"), os ambientes (`dev`, `hml`, `prd`…) e **Abrir**. A lista é a mesma em todos os seus computadores. Quando algo depende de você, a linha diz o quê e mostra o botão que resolve:

| Estado | Botão |
|---|---|
| Há um `.env` sem proteção nesta pasta | **Proteger** |
| Há um arquivo sem proteção nesta pasta: `.env.local` | **Enviar arquivos** |
| Outro aviso (por exemplo, o ambiente padrão não existe mais) | só **Abrir**; a página do projeto explica |
| Nada a resolver: Último uso 28/12 14:02 · run | só **Abrir** |

![A lista de projetos](img/239-projetos.png)

**Buscar.** O campo filtra por projeto, pasta, arquivo, ambiente ou variável enquanto você digita; nos projetos que batem só por um ambiente, aparece só ele. **Com aviso** mostra os projetos com algo a resolver. Ao abrir um projeto e voltar por **← Projetos**, a busca continua.

**Mais ações**, no topo de Projetos, tem **Escolher as pastas de vários projetos** (UC-20), quando falta alguma. Em **Segredos**, **Mais ações** tem **Proteger uma pasta** ([seção 3](#3-proteger-uma-pasta)), **Baixar uma cópia de vários projetos** ([seção 8](#8-baixar-uma-cópia)), **Trocar todas as chaves** (UC-48), **Mostrar arquivos que não existem mais** e **Excluir vários arquivos** ([seção 9](#9-excluir-arquivos-protegidos)). Cada item só aparece quando serve para algo.

![Mais ações em Segredos](img/268-segredos-acoes.png)

**A página do projeto.** **Abrir** leva a ela, com as três abas. Em **Variáveis**:

- **Usar no terminal:** o comando pronto, com **Copiar**. Troque `npm start` pelo seu comando. **Como usar** diz em qual pasta rodar e mostra o comando com o nome do projeto, que funciona em qualquer pasta. Sem pasta neste computador, só ele aparece.
- **Os arquivos:** cada linha tem o nome do arquivo, o ambiente, quantas variáveis, o último uso, a pasta neste computador e **Editar valores** ([seção 7](#7-editar-os-valores)). Clique na quantidade de variáveis para ver os nomes. O selo **padrão** marca o ambiente que vale quando o comando não diz qual. Com aplicações, os arquivos aparecem agrupados por elas; clique na linha de uma para abrir ou fechar.

![A página de um projeto](img/240-projeto.png)

**Projeto com mais de 6 arquivos.** As aplicações começam fechadas. A linha mostra os ambientes e qualquer aviso. **Abrir todas** e **Recolher todas** valem para a lista inteira. **Buscar**, que existe em todas as abas, acha por nomes (aqui, de aplicação, ambiente, arquivo ou variável) e nunca por valor:

![Buscar no projeto](img/265-projeto-busca.png)

Depois de editar, renomear ou mudar um arquivo, você volta para a mesma aba, com a aplicação dele aberta.

![A aba Arquivos seguros do projeto](img/266-projeto-seguros.png)

![A aba Chaves SSH do projeto](img/269-projeto-chaves.png)

As telas de janelas abertas sobre a página do projeto, mais abaixo, mostram, em parte, a página antiga ao fundo: sem **Projetos** no menu, com as abas e os botões de antes.

O **⋯** de cada arquivo tem **Copiar o comando deste ambiente**, **Usar como ambiente padrão** (UC-32), **Aplicação, ambiente e pasta** (UC-08), **Renomear o arquivo** (UC-38), **Baixar uma cópia**, **Tirar deste projeto** e **Excluir do cofre**. Tirar não exclui: o arquivo continua em **Segredos → Variáveis**, sem projeto. Um arquivo antigo que ainda está na pasta do projeto tem também **Mover para o cofre**.

![Mais ações de um ambiente](img/212-ambiente-acoes.png)

**Mais ações**, no topo da página, vale para o projeto inteiro: **Renomear o projeto**, **Baixar uma cópia dos segredos**, **Pastas do projeto** (quando ele tem uma), **Herdar variáveis de…** (UC-46), **Juntar com outro projeto** (UC-39) e **Excluir o projeto do cofre** (UC-24). Ao concluir ou cancelar, você volta para a página do projeto.

![Mais ações do projeto](img/213-projeto-acoes.png)

Os menus abrem com Enter ou espaço, fecham com Esc e devolvem o foco ao botão.

**Pastas do projeto.** Um projeto protegido por uma pasta tem a pasta dele, que vale para os arquivos sem pasta própria. A tela mostra onde ele está em cada computador. Nas pastas deste, **Tirar da lista** faz o comando parar de funcionar ali; não apaga a pasta nem os segredos. **Adicionar pasta** abre o seletor (UC-36).

![Pastas do projeto](img/214-pastas-computadores.png)

**Último uso** conta só o que aconteceu: "aberto" quando a edição foi aprovada e fechada sem salvar, "editado" quando salvou, e o `run` só quando foi aprovado.

**Renomear o projeto.** O nome aparece em todos os computadores e na aprovação; dois projetos não podem ter o mesmo, e ele pode ter até 80 caracteres.

**UC-35 · Passar os projetos para o novo formato.** Na primeira vez que a v0.5.0 abre num computador que usava uma versão anterior, Projetos mostra **Seus projetos no novo formato** com **Conferir**. A tela lista um projeto por entrada do cofre, com as pastas deste computador e o ambiente padrão. Se duas pastas do mesmo projeto tinham padrões diferentes, ela pede para escolher um. **Gravar no cofre** grava o registro e envia; nada é decifrado e os arquivos do cofre não mudam de lugar. Depois disso, o `ligacoes.json` e o `padroes.json` deste computador saem. Num computador configurado já na v0.5.0 com o cofre de outro, o aviso não aparece: lá as pastas vêm de **Escolher as pastas de vários projetos** (UC-20). Se dois computadores gravarem ao mesmo tempo, um deles mostra "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo."

![Seus projetos no novo formato](img/171-migrar.png)

**UC-36 · Escolher uma pasta.** **Adicionar pasta**, **Escolher a pasta** e **Escolher a pasta…** (em Proteger uma pasta) abrem o seletor de pastas. Ele começa na pasta pessoal e tem atalhos no topo (no WSL, as pastas do Windows; no Windows, as unidades). Clique numa pasta para entrar nela; o caminho no topo volta a qualquer nível. Pastas que são repositório git têm o selo **git**, e a pasta que já é de um projeto mostra o nome dele. **Escolher esta pasta** confirma. Só os nomes das pastas aparecem, sem arquivos nem pastas ocultas. Para colar um caminho, abra **Colar um caminho** (aceita `~`).

O seletor não aceita como pasta de projeto a raiz, a pasta pessoal, as pastas acima delas, nem uma pasta que tenha dentro pastas de outros projetos: tudo abaixo dela passaria a usar os arquivos do projeto. Nesses casos o botão some e a página explica por quê. Se a pasta já é de outro projeto, o seletor avisa ("Esta pasta já é de X. Se escolher, ela sai de X…") e o botão vira **Tirar de X e escolher**.

![Seletor de pastas](img/170-seletor-pastas.png)

**UC-39 · Juntar dois projetos.** Em **Mais ações → Juntar com outro projeto**, quando dois projetos são o mesmo. O modal lista os outros, com a pasta e o ambiente padrão de cada um; o escolhido passa para este, com os arquivos e as pastas, sem decifrar nada. Só um ambiente padrão fica: o deste projeto ou, se ele não tiver um marcado, o do outro. A nota do modal diz qual, e a mensagem final repete. Se os dois têm um arquivo com o mesmo nome, nada muda: antes, exclua um deles (⋯ → **Excluir este ambiente**).

![Juntar com outro projeto](img/172-juntar.png)

**UC-46 · Herdar variáveis de outro projeto.** Para não repetir as mesmas variáveis em vários projetos. Guarde as comuns num projeto qualquer (por exemplo, `comuns`) e, em cada projeto que precisa delas, use **Mais ações → Herdar variáveis de…** Marque o projeto: os ambientes que os dois têm aparecem na mesma linha, já marcados. `loja-api · dev` passa a receber as variáveis de `comuns · dev`, `prd` as de `prd`, e assim por diante. Desmarque um ambiente só se ele for exceção; para desfazer tudo, desmarque o projeto. Salvar não pede aprovação.

![Herdar variáveis de…](img/215-herdar.png)

- Nada é copiado: mudou em `comuns`, muda em todos no próximo comando.
- Se os dois têm uma variável com o mesmo nome, vale a do próprio projeto. Entre dois projetos de origem, vale o que foi marcado primeiro.
- Um ambiente criado depois, com o mesmo nome nos dois, entra sozinho.
- O `dev` de cada aplicação recebe o `dev` da origem. Se a origem tem aplicações, você escolhe qual.
- Quem herda não aparece na lista dos outros, e um projeto de onde outros herdam não pode herdar.
- Em **N variáveis**, as herdadas aparecem em azul; passe o mouse para ver de onde vêm.

A aprovação mostra **Herda de**. No primeiro uso depois de uma mudança na herança, ela avisa e pede a autenticação completa, mesmo dentro do intervalo sem novo código.

![Primeiro uso depois de herdar](img/218-aprovar-herda.png)

Se o arquivo de origem for excluído, alterado de um jeito que não abre, ou se este computador não tiver acesso a ele, o comando para e diz qual é, em vez de rodar sem as variáveis. A página do projeto mostra o mesmo aviso. Computadores com uma versão anterior do EnvGuard não leem os projetos do cofre depois da primeira herança: atualize-os antes.

**UC-54 · Começar um ambiente do zero.** Na página do projeto, **Novo**: diga o **ambiente** (`dev`, `hml`, `prd`…) e, se quiser, a **aplicação** e a **pasta** (UC-08). Se o projeto já tem outros arquivos, escolha com o que começar: os **mesmos nomes** de um deles ou **em branco**. Vêm só os nomes; os valores ficam para você preencher.

![Novo ambiente](img/248-criar-arquivo.png)

Uma aplicação e um ambiente que o projeto já tem são recusados embaixo do campo.

![Ambiente repetido](img/249-criar-repetido.png)

**Continuar** abre o editor de sempre, na mesma janela, com **Adicionar variável** e **Gerar valor**. Não pede aprovação, porque nenhum segredo guardado aparece. É preciso pelo menos uma variável, e uma variável pode ficar sem valor: o rodapé diz quantas faltam.

![Editor com os nomes de outro ambiente](img/250-criar-editor-nomes.png)

![Editor de um ambiente novo](img/251-criar-editor.png)

**Criar** cifra e guarda no cofre. Antes disso, nada é gravado: **Cancelar**, fechar a janela ou deixar passar os 10 minutos não deixa arquivo nenhum. Os valores nunca passam por um arquivo em texto puro. Editar depois pede aprovação, como qualquer arquivo.

![Arquivo criado](img/252-criar-feito.png)

Em **Segredos → Variáveis**, **Novo** faz o mesmo sem um projeto. No fim, o EnvGuard pergunta de qual projeto ele é; **Cancelar** deixa para depois.

**UC-07 · Anexar variáveis a um projeto.** **Segredos → Variáveis** lista todos os arquivos de variáveis do cofre, com o nome do projeto ou "sem projeto". Clique em **Sem projeto**, marque um ou vários e clique em **Anexar a um projeto**. Para um só, use o ⋯ dele.

![A aba Variáveis](img/241-arquivos.png)

![Só os arquivos sem projeto](img/267-sem-projeto.png)

Escolha o projeto uma vez, para todos, ou **Projeto novo**, só com o nome. Confira a aplicação (opcional) e o ambiente de cada um: dois arquivos do mesmo projeto não podem ter o mesmo par, e a tela aponta qual mudar antes de mover qualquer um. Nada é decifrado. Se o projeto já tiver um arquivo com o mesmo nome, você escolhe entre guardar com outro nome e juntar (as variáveis novas entram e as repetidas são substituídas).

![Anexar a um projeto](img/242-anexar.png)

![Dois arquivos com o mesmo ambiente](img/243-mesmo-ambiente.png)

Um arquivo fica num projeto só. Para mudar de projeto, use **Tirar deste projeto** e anexe ao outro.

**UC-53 · Anexar chaves SSH a um projeto.** Na página do projeto, na aba **Chaves SSH**, **Anexar**: marque quantas quiser, ou use **Criar outra**. De Segredos, use **Projetos desta chave**, no ⋯. A mesma chave pode estar em vários projetos. Serve só para achar: não dá acesso a nada, e conectar continua pedindo a sua aprovação. Computadores com uma versão anterior do EnvGuard não leem os projetos do cofre depois da primeira chave anexada: atualize-os antes.

![Anexar chaves](img/246-anexar-chaves.png)

**UC-08 · Aplicação, ambiente e pasta.** No ⋯ do arquivo. Serve para um projeto com mais de um programa, como um site e uma API, cada um com o seu `dev`:

| Aplicação | Ambiente | Pasta neste computador |
|---|---|---|
| api | dev | `/home/ana/src/loja/api` |
| api | prd | `/home/ana/src/loja/api` |
| site | dev | `/home/ana/src/loja/site` |

![Aplicação, ambiente e pasta](img/254-aplicacao-pasta.png)

- Os três são opcionais. Só o mesmo par de aplicação e ambiente não se repete no projeto.
- Dentro da pasta do arquivo, o comando não precisa do nome do projeto. Vários arquivos podem ter a mesma pasta, e cada computador tem as suas. Uma pasta é de um projeto só.
- Sem pasta própria, o arquivo segue a do projeto, se houver uma.
- Mudar não pede aprovação (não revela valores) e fica na auditoria.
- Computadores com uma versão anterior do EnvGuard não leem os projetos do cofre depois da primeira aplicação ou pasta de arquivo: atualize-os antes.

Num arquivo sem projeto, ou guardado na pasta do projeto (modelo antigo), o ⋯ tem só **Trocar o nome do ambiente**.

![Trocar o nome do ambiente](img/21-trocar-tag.png)

**UC-38 · Renomear um arquivo.** ⋯ → **Renomear o arquivo** abre o modal com o nome atual. Escreva o nome novo sem o `.enc`, que o EnvGuard acrescenta. O conteúdo cifrado e o ambiente não mudam, nada pede aprovação, e a troca fica na auditoria ("renomeado"). Se ele era o ambiente padrão do projeto, continua sendo: ".env.example.enc agora se chama .env.enc. Ele continua o ambiente padrão: envguard run -- <comando>, sem ambiente, usa este arquivo." O modal recusa um nome que o projeto já tem, um nome com `/` ou `\` e os nomes de modelo (`.env.example`, `.env.sample`, `.env.template`, `.env.dist`). Um arquivo guardado na pasta do projeto (modelo antigo) precisa antes de **Mover para o cofre**.

![Renomear um arquivo, com o nome recusado](img/176-renomear-arquivo.png)

**Salvar pelo EnvGuard.** Ao salvar (renomear, trocar o ambiente, escolher a pasta…), o botão mostra **Gravando…** e os outros botões esperam a resposta, para não salvar duas vezes. O EnvGuard grava no cofre deste computador e responde na hora, mesmo numa pasta nunca vista e com o envio ao repositório parado; o envio ao repositório vem logo depois, sem você esperar, e o Cofre mostra "pendente" até ele terminar. Recarregar a página não repete o que foi salvo.

![Gravando…](img/173-gravando.png)

**UC-32 · Escolher o ambiente padrão.** Num projeto com vários arquivos (`.env.enc`, `hml.env.enc`, `prd.env.enc`), ⋯ → **Usar como ambiente padrão** escolhe qual deles `envguard run -- <comando>` e `envguard edit` usam quando o comando não diz o ambiente: "prd.env.enc agora é o ambiente padrão do projeto loja-api, em todas as pastas e computadores". A página do projeto mostra "Ambiente padrão" nele. Para trocar, marque outro, e para voltar ao `.env.enc`, marque-o. A troca não pede aprovação (não revela valores) e fica na auditoria como mudança de configuração, com o projeto e os arquivos antigo e novo. Na próxima aprovação de `run` sem ambiente, a página destaca: "O padrão desta pasta mudou desde o último uso: era .env.enc, agora prd.env.enc. Se não foi você que trocou, clique em Negar." Quando nada foi marcado, vale o `.env.enc`. Se o arquivo marcado foi excluído ou renomeado, o projeto mostra um aviso e ele é ignorado até você marcar outro.

![Padrão mudou desde o último uso](img/160-padrao-mudou.png)

**UC-09 · Ver os nomes das variáveis.** **N variáveis**, no ambiente, abre os nomes das variáveis do arquivo, nunca os valores. Clicar num nome pede a edição daquele arquivo: depois da aprovação, o editor abre já nessa variável, com a linha marcada e o valor em foco.

![Nomes das variáveis](img/22-projetos-nomes.png)

## 6. Usar os segredos (run)

**UC-10 · Rodar um comando.** `envguard run -- <comando>` confere se o comando existe, abre a aprovação numa janela própria e, depois de aprovada, roda o comando com as variáveis no ambiente. Nada é gravado em disco. Sem dizer o ambiente, o arquivo usado é o do ambiente padrão do projeto (UC-32); sem um marcado, o `.env.enc`. No `package.json`:

```json
{ "scripts": { "dev": "envguard run dev -- node server.js" } }
```

Se o arquivo traz uma variável do sistema, como `PATH`, `NODE_OPTIONS` ou `LD_PRELOAD`, o terminal avisa ("EnvGuard: prd.env.enc troca PATH do terminal; o comando vai usar o valor do arquivo.") e a aprovação mostra o aviso com os nomes. O valor do arquivo vence o do terminal, o que pode mudar qual programa roda, como outra versão do Node. Se não esperava, negue e tire a variável do arquivo. *(Tela do aviso ainda não refeita no manual.)*

`run` acha o projeto pela pasta: a pasta mais específica deste computador no registro que contém a pasta atual (num monorepo, `loja/api` vence `loja`). Numa subpasta sem arquivos próprios, `run`, `edit` e o `-f` usam os arquivos da pasta do projeto. Se a parte deste computador no registro foi alterada fora do EnvGuard, `run` e `edit` param e o EnvGuard pede para conferir as pastas e gravar de novo, com aprovação.

**De qualquer pasta, pelo nome do projeto.** `envguard run loja -- npm start` usa o ambiente padrão da Loja, e `envguard run loja:prd -- npm start`, o prd. O nome vai em minúsculas, sem acento, com hífen no lugar do espaço ("Painel Web" é `painel-web`); a página do projeto mostra o comando pronto. Sem ambiente padrão, o EnvGuard não escolhe: mostra os ambientes e o comando para copiar. Se a palavra também for um ambiente da pasta atual, vale o ambiente.

**Com aplicações.** Na pasta de cada aplicação, `envguard run dev -- npm start` usa o arquivo dela. Se a pasta tem um arquivo só, `envguard run -- npm start` basta. De qualquer outra pasta, `envguard run loja/api:dev -- npm start`. `loja:dev` funciona enquanto só um arquivo da Loja for `dev`. O EnvGuard nunca escolhe entre dois; ele lista:

```
$ envguard run loja:dev -- npm start
erro: mais de uma aplicação de Loja tem o ambiente dev; diga qual: envguard run loja/api:dev -- <comando>; envguard run loja/site:dev -- <comando>
```

A aprovação mostra o projeto, a aplicação e o ambiente.

![Aprovação com aplicação](img/261-aprovar-aplicacao.png)

Se o nome do projeto foi mudado fora do EnvGuard, o comando para, e a página do projeto pede para conferir, com **Está certo**.

A página de aprovação diz o que será liberado ("Usar os segredos de loja-api"), o comando (cada argumento entre aspas simples quando precisa; um argumento com quebra de linha aparece como `$'x\ny'`, igual ao `envguard log`), o projeto, o arquivo com o ambiente e o selo **padrão** quando ele é o padrão (".env.enc · sem dizer o ambiente · padrão") e a **Pasta**, com o nome deste computador ("Notebook da Ana · /home/ana/projetos/loja-api"). Num `run` fora da raiz do projeto, **Pasta** mostra onde o comando roda e **Pasta do projeto**, a raiz. Se o arquivo usado sem dizer o ambiente mudou desde o último uso, ela destaca a troca (UC-32). Com o app autenticador, você digita o código; com o Google, faz o login; com passkey cadastrada, confirma no Windows Hello, no celular ou na chave (UC-34).

![Aprovação de run](img/30-aprovar-run.png)

**Detalhes do pedido** mostra a operação, o arquivo no cofre, o diretório, o remote git, o estado do git (com os arquivos alterados), o computador ("Notebook da Ana · NOTE-ANA / ana"), quem pediu e o identificador, que é o mesmo da auditoria.

**Pedidos que começam no EnvGuard.** A aprovação de algo pedido no EnvGuard (editar, baixar uma cópia, mudar o intervalo, excluir, desinstalar) abre na própria janela do EnvGuard e diz que o pedido veio dela ("pedido pelo EnvGuard, nesta janela"). **Quem pediu**, nos detalhes, diz o mesmo. Esses pedidos não têm pasta e não mostram a linha **Diretório**; ela aparece em `run`, `edit` e na exportação pelo editor, com a pasta do projeto. Nas listas de arquivos das aprovações (excluir, dar e tirar acesso, remover do cofre, recuperar), cada arquivo aparece pelo nome atual do projeto ("site-institucional · .env.enc") ou como "A organizar · dev-2.env.enc", nunca pelo caminho no cofre.

![Detalhes do pedido](img/31-aprovar-detalhes.png)

Com o app autenticador, **Autorizar** e **Negar** respondem sem trocar de página: a janela mostra "Autorizado" ou "Negado · Nada foi liberado." e se fecha sozinha. Com o Google, o login passa pela página do Google e a janela não consegue se fechar; a página final diz "Pode fechar esta janela." Se o navegador bloquear o script da página, os botões funcionam como antes e a janela fica aberta com o resultado.

![Autorizado](img/32-aprovado.png)

**Com o celular como método**, o pedido do terminal vai só para o celular: nenhuma janela abre, e o terminal mostra o endereço da página, se você quiser abri-la. A janela abre sozinha se o aviso não sair ou se ninguém responder em 20 segundos.

Quando o pedido vem do terminal, o sistema também mostra um aviso do EnvGuard; veja [Avisos de aprovação](#uc-33--avisos-de-aprovação).

No terminal, o comando roda normalmente:

```
$ envguard run -- node server.js
EnvGuard: aprove ou negue no navegador: http://127.0.0.1:…/a/…
API ouvindo na porta 3000 banco: configurado
```

**UC-11 · Escolher o ambiente.** Num projeto com vários arquivos, `envguard run <ambiente>` escolhe pelo ambiente, seja qual for o nome do arquivo. O ambiente e o `-f` sempre vencem o padrão. O EnvGuard nunca escolhe sozinho: sem dizer o ambiente, ele só segue o padrão.

```
$ envguard run -- npm start
erro: este projeto não tem .env.enc nem ambiente padrão; escolha pelo ambiente: envguard run <ambiente> (ambientes: dev, hml, prd), ou marque um ambiente padrão no EnvGuard: Projetos → Abrir → ⋯ → Usar como ambiente padrão

$ envguard run qa -- npm start
erro: nenhum arquivo deste projeto tem o ambiente qa; este projeto tem: dev, hml, prd
```

Num projeto sem nenhum ambiente, a segunda mensagem termina com "dê um ambiente a um arquivo no EnvGuard: Projetos → Abrir → ⋯ → Aplicação, ambiente e pasta". `envguard run -f .env.test.enc -- npm test` escolhe pelo nome do arquivo; um nome que não existe cita o projeto e os arquivos dele. Um comando que não existe não chega a pedir aprovação: "erro: comando não encontrado: X; nada foi pedido".

**Fora de um projeto.** Na pasta pessoal: "erro: esta é a sua pasta pessoal, não a pasta de um projeto. Entre na pasta do projeto: cd <pasta> && envguard run -- <comando>" (na raiz, "esta é a raiz do sistema"). Numa pasta sem nada: "erro: .env.enc não existe nesta pasta. Para proteger o projeto, crie o .env com as variáveis e rode envguard init". Numa pasta com `.env` (ou só `.env.example`) ainda não protegido: "erro: o .env desta pasta ainda não está protegido. Proteja com envguard init (abre o EnvGuard em Proteger) e rode de novo." O EnvGuard só confere se o arquivo existe; não lê o `.env`.

**UC-12 · Negar ou errar o código.** Cada pedido aceita três tentativas de código errado ("Código incorreto ou já usado. Confira o app e tente de novo."), e três erros negam o pedido. Cada código vale uma vez. Um código que acabou de ser usado em outra aprovação não aprova, mas também não gasta tentativa: a página diz "Este código já foi usado. Aguarde o próximo código (N s).", conta os segundos e limpa o campo. Um código mais antigo que esse pede "Digite o código que aparece agora no app." Isso vale também quando o código é a alternativa à passkey.

Ao aprovar um `run`, o terminal diz "EnvGuard: aprovado. Rodando <comando> com N variáveis de <arquivo>." antes de o comando começar. **Negar** encerra o pedido, o comando não roda ("erro: pedido negado."), e a negação vai para a auditoria. Quando a aprovação veio do EnvGuard, o botão se chama **Negar e voltar** e volta para o EnvGuard; não há outro link para sair. O texto ao negar ou ao expirar diz o que não aconteceu: "Nada foi liberado." (run, edit, exportar), "Nada foi excluído." (Excluir), "Nada mudou." (Configuração, acesso ao cofre, recuperação) e "Nada foi removido; o EnvGuard continua instalado." (Desinstalar). Quando o pedido é recusado por outro motivo, a página diz qual ("Código do app autenticador incorreto (3 tentativas). Nada foi liberado."). Um pedido sem resposta expira: a página mostra "Pedido expirado. O tempo para responder acabou. Nada foi liberado." Abrir de novo um pedido já respondido mostra "Pedido encerrado".

*A imagem abaixo é a do código errado; a mensagem do código já usado ainda não tem tela.*

![Código incorreto](img/33-codigo-errado.png)

![Pedido negado](img/34-negado.png)

## 7. Editar os valores

**UC-14 · Editor visual.** `envguard edit` (ou `envguard edit <ambiente>`, ou o botão **Editar valores** na página do projeto; sem dizer o ambiente, abre o mesmo arquivo que o `run` usaria) pede aprovação e abre o editor. Pelo EnvGuard, a aprovação abre **na própria janela do EnvGuard**: o bloco **PEDIDO** diz "Editar .env.enc · loja-api" e "pedido pelo EnvGuard, nesta janela", e **Negar e voltar** nega e volta; o rodapé diz "Se não foi você, negue." Depois de aprovar, a mesma janela vai ao editor. Pelo terminal, a aprovação abre numa janela própria.

![Aprovação para editar](img/40-aprovar-edit.png)

O cabeçalho diz o projeto, o arquivo e quantas variáveis ele tem ("loja-api · .env.enc · 4 variáveis"). Os valores aparecem mascarados; o ícone de olho mostra um valor. É possível alterar valores, renomear e remover variáveis (a lixeira pergunta antes: "Remover DATABASE_URL? A variável sai do arquivo quando você salvar. Até lá, dá para desfazer.") e **Adicionar variável**.

![Editor](img/41-editor.png)

Cada linha mudada ganha um selo (**alterada**, **renomeada**, **nova**), e o rodapé conta as alterações antes de salvar ("3 alterações · 1 alterada · 1 renomeada · 1 nova"). Enter num campo não salva. **Cancelar** e **Baixar…** com alterações não salvas pedem confirmação, e sair ou recarregar a página faz o navegador perguntar. A edição tem prazo de 10 minutos: dois minutos antes, a página avisa ("A edição fecha às HH:MM. Salve antes disso, ou as alterações se perdem.") e mostra o botão **Mais 10 minutos**, que estende o prazo sem recarregar a página e sem perder o que você digitou. Dá para estender três vezes (cerca de 34 minutos no total); depois, o botão some e o aviso diz "Este é o prazo final; salve antes." Estender não é uma aprovação nova. No fim do prazo, a página diz "A edição fechou por tempo e nada foi salvo." e oferece **Voltar ao EnvGuard**.

![Editor com alterações](img/42-editor-alterado.png)

**Variáveis herdadas** (UC-46) vêm depois das próprias, em azul e sem edição. O olho mostra o valor, e o ícone **Editar em comuns · dev** pede para abrir o arquivo de origem em outra janela, com aprovação própria; o que você digitou aqui não se perde. Para usar outro valor só neste projeto, adicione uma variável com o mesmo nome: a herdada sai da lista.

![Editor com variáveis herdadas](img/216-editor-herdadas.png)

**UC-47 · Gerar um valor.** O ícone de dado, ao lado da lixeira, preenche o campo com 32 letras e números sorteados e mostra o valor. Ao lado dele aparece **Copiar**, que limpa a área de transferência depois de 30 segundos, quando o navegador deixa; a seta volta ao valor de antes. Num endereço como `postgres://usuario:senha@servidor/banco`, só a senha muda, e **Copiar** leva só ela. O valor só vale ao salvar. O EnvGuard não troca a senha no banco nem no serviço: se outro sistema usa o valor, troque lá também.

![Gerar valor](img/217-gerar-valor.png)

**Salvar** grava o arquivo cifrado no cofre. Pelo EnvGuard, a janela volta a Projetos, com a mesma busca e o mesmo filtro de antes, e uma frase só com contagens: "Salvo em loja-api (.env.prd): 1 alterada, 1 nova. Reinicie o comando para usar os valores novos." Pelo terminal, o editor mostra a página do resumo com os nomes, e o terminal repete o resumo completo: "Salvo loja-api · .env.enc. Adicionadas: CACHE_URL, NOVA_VAR. Alteradas: API_KEY. Removidas: REDIS_URL." (no resumo e na auditoria, renomear conta como uma adicionada e uma removida).

![Alterações salvas (edição pelo terminal)](img/43-editor-salvo.png)

**Negar** na aprovação volta para o EnvGuard com "Negado.".

![Negado, de volta ao EnvGuard](img/174-negado-home.png)

**Baixar…** exporta os valores salvos deste arquivo, com aprovação separada, numa janela própria. Se a edição não puder começar (por exemplo, o arquivo saiu do cofre), o botão **Editar** mostra o motivo na própria página. Se ela parar depois da aprovação (negada ou expirada), o motivo aparece na próxima página do EnvGuard ("A última operação não foi concluída: …").

Se o cofre tiver repositório privado, o editor traz as alterações do outro computador antes de abrir. Assim, editar a mesma variável em sequência nos dois computadores não gera conflito.

## 8. Baixar uma cópia

**UC-15 · Baixar uma cópia dos segredos.** São três caminhos para o mesmo modal: na lista, **Mais ações → Baixar uma cópia de vários projetos** (todos vêm marcados; desmarque os que não quer); no projeto, **Mais ações → Baixar uma cópia dos segredos** (só os dele); no ambiente, ⋯ → **Baixar uma cópia** (só ele). Pede a autenticação completa, nunca dispensada pelo intervalo sem novo código.

![Baixar uma cópia](img/50-exportar-modal.png)

A aprovação abre na própria janela do EnvGuard e lista cada arquivo como "projeto · arquivo · ambiente". Com um arquivo só, ela diz "Baixar uma cópia dos segredos de loja-api · .env.prd".

![Aprovação para baixar uma cópia](img/52-exportar-aprovar.png)

Depois de aprovar, a página mostra o que vai sair e você escolhe o formato. O foco já está na senha, e Enter baixa.

- **Um arquivo** sai direto, sem zip: `loja-api.env.prd.age` (cifrado) ou `loja-api.env.prd.txt` (texto puro). O nome nunca é `.env`.
- **Vários arquivos** vão num zip, com uma pasta por projeto (`loja-api/.env.prd`, `Arquivos sem projeto/dev.env`).

Os formatos:

- **Cifrado com senha (recomendado):** cifrado com a senha (mínimo de 10 caracteres). Para usar, mande de volta ao EnvGuard pelo envio ([seção 4](#4-enviar-arquivos-env-pelo-navegador)), com a mesma senha; quem não usa o EnvGuard abre com `age -d arquivo.age > arquivo`. A senha não é guardada.
- **Texto puro:** exige marcar o alerta de segurança. O arquivo fica legível em Downloads; apague assim que terminar.

**Incluir as variáveis herdadas** aparece, já marcado, quando o arquivo herda de outro projeto (UC-46). Desmarque para baixar só as próprias.

**Gerar senha** preenche os dois campos com uma senha forte (por exemplo, `k7m2q-9xw4f-…`) e a mostra uma vez, com **Copiar**. Guarde a senha onde quem vai abrir o arquivo possa achá-la. Copiar põe a senha na área de transferência e a limpa depois de 30 segundos, quando o navegador deixa; a página avisa: "Outros programas deste computador podem ler a área de transferência; cole a senha e copie outra coisa em seguida." Sem o script da página, o botão gera a senha no EnvGuard e devolve a página com ela. A senha nunca vai para a auditoria.

O download acontece uma vez. A CLI monta o arquivo na memória e não grava nada no disco. Depois de baixar, a página diz "Download iniciado. Voltando ao EnvGuard…" e volta sozinha para o EnvGuard em 3 segundos; o link **Voltar ao EnvGuard** faz o mesmo na hora. Projetos mostra "Cópia baixada: …". O último uso só vira "cópia baixada" depois do download.

![Escolher o formato](img/53-exportar-formato.png)

## 9. Excluir arquivos protegidos

**UC-16 · Excluir um ou vários.** Para reimportar arquivos, primeiro exclua os antigos.

- **⋯ → Excluir este ambiente**, na página do projeto, exclui só aquele. O modal diz onde ele está, o que acontece e lembra de baixar uma cópia antes.
- **Mais ações → Excluir vários arquivos**, na lista, mostra todos os arquivos, agrupados por projeto, e **nada vem marcado**. Abaixo da lista, o modal conta os marcados ("Nenhum arquivo marcado.", "Marcado: 1 arquivo.", "Marcados: 3 arquivos."). Para mais de um, digite `excluir N`, com N igual ao número de marcados; a partir de dois, o campo já mostra a dica com o número certo.

Se outros projetos herdam do arquivo (UC-46), o modal diz quais comandos vão parar.

![Excluir um arquivo de onde outros herdam](img/219-excluir-origem.png)

![Excluir um arquivo](img/60-excluir-um.png)

![Excluir vários](img/61-excluir-varios.png)

O que acontece com o arquivo depende de onde ele está:

- **No cofre:** sai com um commit; as versões anteriores ficam no histórico do cofre.
- **Na pasta do projeto:** é apagado, e só volta se estiver no git do projeto. O modal avisa em vermelho quando não está.

A aprovação, com autenticação completa, abre na própria janela do EnvGuard, diz que o pedido veio dela e lista os arquivos pelo projeto e os ambientes ("Arquivos sem projeto · dev.env.enc · ambiente dev"). Depois, a janela volta a Projetos com o resultado. **Negar e voltar** volta com "Nada foi excluído." Nada é decifrado. Um arquivo que mudou depois do pedido não é excluído. Para reimportar, use **Proteger uma pasta → Enviar arquivos**.

![Aprovação da exclusão](img/63-excluir-aprovar.png)

## 10. Cofre e repositório privado

A página **Cofre** é só sobre sincronização e computadores: o estado principal (sem cópia fora, sem acesso, conflito, envio pendente), **Sincronizar**, a faixa Repositório · Última alteração · Envio e os **Computadores com acesso**. Os projetos ficam em Projetos: a tabela "Projetos no cofre" e a busca de pastas saíram daqui. **Excluir o projeto do cofre**, **Mover para o cofre** e **Escolher a pasta** estão na página do projeto, e a busca de pastas, em **Proteger uma pasta** ([seção 5](#5-projetos-a-lista-e-a-página-de-cada-projeto)). Um arquivo do cofre alterado fora do EnvGuard aparece como aviso no Cofre, com o nome do projeto.

![Cofre sem repositório](img/70-cofre.png)

**UC-17 · Conectar o repositório privado.** Crie um repositório vazio e privado (GitHub, GitLab ou servidor próprio), só para o cofre, e cole o endereço em **Conectar repositório**. O repositório também pode ser informado no próprio setup ([seção 1](#1-primeiro-uso)). O EnvGuard usa as credenciais do seu git (chave SSH ou gerenciador de credenciais); nenhum token é pedido nem guardado. Primeiro ele testa o endereço, depois pede aprovação para gravar. A aprovação mostra o **ENDEREÇO DO REPOSITÓRIO** (com a senha escondida, se houver uma no endereço). Como em Editar e Baixar uma cópia, as aprovações do Cofre (conectar, dar e tirar acesso) abrem na própria janela do EnvGuard e voltam a ela com o resultado ("Repositório conectado ao cofre.").

**Criar com o `gh`.** Se o `gh` (o programa do GitHub para o terminal) está instalado e logado neste computador, o modal mostra **Criar repositório privado no GitHub**, com o nome `envguard-cofre` (dá para trocar: letras, números, `.`, `_` e `-`). Ele cria o repositório privado na sua conta e preenche o endereço; depois, **Testar e conectar** pede a aprovação, como sempre. O aviso "Repositório privado criado no GitHub" aparece só no modal. Confira o endereço na aprovação. Depois de conectar, o que o EnvGuard gravou no cofre ao conectar (o nome deste computador, a chave de recuperação) vai ao repositório sozinho, na rodada seguinte: o **Envio** fica "em dia" sem **Tentar de novo**. Um nome que já existe responde "já existe um repositório com esse nome na sua conta; escolha outro nome". Sem o `gh`, essa opção não aparece.

**Recusas.** Antes de pedir aprovação, o EnvGuard recusa o repositório de um projeto seu ("esse é o repositório do projeto loja-api. Use um repositório só para o cofre") e um repositório com outro conteúdo ("esse repositório já tem conteúdo e não é este cofre…"). Nada é enviado ao endereço antes da aprovação.

![Conectar o repositório](img/71-cofre-conectar.png)

![Aprovação para conectar](img/73-cofre-aprovar.png)

Depois, cada mudança vira um commit e é enviada. O commit registra só a operação e o caminho, nunca nomes ou valores. Mesmo privado, o repositório mostra os nomes dos projetos e das variáveis; os valores vão cifrados.

**Trocar o repositório.** No **Cofre**, ao lado do endereço, fica **Trocar** (ou **Conectar**, se ainda não há um). O modal é o mesmo de conectar, com as mesmas recusas e a aprovação na mesma janela. O endereço novo só vale depois de a primeira sincronização com ele dar certo; se ela falhar, o anterior continua. O resultado lembra: "O repositório antigo continua com as versões cifradas que já recebeu."

![Cofre conectado](img/74-cofre-conectado.png)

**Chave deste computador.** É a chave que você cola no outro computador para ele dar acesso a este. Ela é pública, não é segredo. No Cofre, aparece inteira na linha **este computador**, com **Copiar chave**. Se este computador ainda não tem acesso, ela aparece no aviso do alto; se ainda não há cofre, logo abaixo da escolha de como começar. Em versões anteriores, ela ficava na Configuração.

![Cofre antes de começar](img/315-cofre-sem-cofre.png)

**UC-18 · Sincronizar.** O EnvGuard sincroniza ao abrir. **Sincronizar** traz e envia na hora ("Alterações do repositório privado trazidas.", "Cofre em dia com o repositório privado."). Mudanças em variáveis diferentes se juntam sozinhas. Durante um envio, o Cofre mostra a etiqueta **enviando** e "Enviando ao repositório…", e se atualiza sozinho. Logo depois de uma alteração feita fora do EnvGuard (no terminal), a etiqueta diz **conferindo** por alguns segundos. Se um envio falha, o Cofre mostra "N alterações ainda não enviadas" e o botão **Tentar de novo**; depois de um erro, o repositório aparece como "sem resposta" até um Sincronizar dar certo, e o Início mostra o pendente. Se o repositório demorar mais de 10 s, a página volta com "A operação continua. O resultado aparece aqui quando ela terminar; recarregue a página em alguns segundos." e o resultado aparece na página seguinte (o mesmo vale para **Proteger** e **Criar o cofre**). As gravações pelo EnvGuard nunca esperam o repositório: elas respondem na hora e o envio vem a cada poucos segundos. O estado do cofre na tela (pendentes, alterado fora do EnvGuard) é conferido a cada poucos segundos, sem parar a página: uma mudança feita no terminal aparece ao abrir a página seguinte. Ao fechar, o EnvGuard espera o envio em andamento. Se outro computador tiver mudado o registro de projetos ao mesmo tempo, a mudança daqui é descartada e a tela seguinte avisa: "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo." Os comandos no terminal (`run`, `edit`, `init`) continuam enviando no fim.
## 11. Outro computador

Se o "outro computador" é o WSL do mesmo Windows (ou o Windows do mesmo WSL), siga [Windows com WSL](#windows-com-wsl), no fim desta seção: o setup do WSL faz quase tudo sozinho.

**UC-19 · Configurar o segundo computador.** No computador novo, rode `envguard`, escolha **Já uso o EnvGuard em outro computador** e informe o endereço do repositório do cofre.

![Setup do segundo computador](img/80-outro-setup.png)

A chave de recuperação é uma só para o cofre: a do primeiro computador. O setup do segundo computador não cria outra, e o último passo diz isso.

![Último passo do segundo computador](img/81-outro-passo3.png)

O fim do setup mostra a chave deste computador, quantos arquivos vieram do repositório e o que falta: dar acesso a partir do outro computador. Em seguida, a mesma janela vira o EnvGuard.

![Setup concluído, falta acesso](img/82-outro-concluido.png)

Enquanto o acesso não vem, o Cofre do computador novo explica o que fazer, com a chave pronta para copiar. Em **Computadores com acesso**, ele lista só os computadores: a chave de recuperação do cofre não aparece como um computador "Sem nome" nem tem **Tirar acesso**. O primeiro computador registra a chave de recuperação no repositório ao conectá-lo, e a nota da lista diz: "A chave de recuperação também abre todos os arquivos e não aparece nesta lista".

![Computador novo ainda sem acesso](img/86-b-cofre-antes.png)

Se o acesso foi tirado por outro computador seu, o Cofre diz quando, em vez de "ainda não lê":

![Acesso tirado por outro computador](img/311-cofre-acesso-tirado.png)

No terminal, `envguard run` e `envguard edit` param antes de pedir a aprovação. A mensagem diz se o acesso foi tirado ("este computador não abre mais Loja · dev: o acesso dele foi tirado em 30/12/2026") ou se ainda não foi dado ("este computador não tem acesso a Loja · dev"), e o que fazer. Se o arquivo foi alterado fora do EnvGuard, a mensagem diz isso.

No computador que já lê o cofre: **Cofre → Dar acesso a outro computador**, cole a chave copiada do **Cofre** do computador novo e dê um nome.

![Dar acesso](img/83-dar-acesso.png)

A aprovação mostra o nome e a chave inteira, com o começo e o fim em destaque, e quem continua com acesso: só autorize se acabou de colar a chave e o começo e o fim são os mesmos que aparecem no outro computador. Todos os arquivos do cofre, listados na página, são cifrados de novo, também para essa chave. Dar acesso recusa a chave de recuperação e uma chave que já abre todos os arquivos ("essa chave já tem acesso ao cofre"), antes de pedir aprovação.

![Aprovação de dar acesso](img/84-dar-acesso-aprovar.png)

O resultado é "Acesso dado. No outro computador, clique em Sincronizar."

![Dois computadores com acesso](img/85-cofre-dois-computadores.png)

No computador novo, **Sincronizar**. Ele passa a abrir os arquivos. (No WSL configurado com o mesmo cofre do Windows, o EnvGuard percebe o acesso sozinho; veja [Windows com WSL](#windows-com-wsl).) Os arquivos do cofre já aparecem em **Projetos**, cada projeto com "sem pasta neste computador". Depois, ligue as pastas dos projetos com **Escolher as pastas de vários projetos**, em Projetos (UC-20).

![Computador novo sincronizado](img/87-b-cofre-sincronizado.png)

**UC-20 · Escolher as pastas no computador novo.** Em **Projetos**, **Mais ações → Escolher as pastas de vários projetos** (quando há projetos sem pasta aqui) abre a lista dos projetos do cofre que ainda não têm pasta neste computador. **Procurar projetos em…** já vem com uma pasta sugerida: a primeira que existir entre `~/src`, `~/source`, `~/projetos`, `~/code` e `~/repos`, ou a pasta equivalente à do outro computador (`C:\Users\ana\source\loja` sugere `~/source`). O resultado é uma lista **Projeto · Pasta · Por quê**:

- "mesmo repositório" (o remote da pasta daqui é o do projeto): vem marcado;
- "mesmo nome da pasta no outro computador" ou "mesmo nome do projeto": vem **sempre desmarcado**. Confira e marque você mesmo: esses dados vêm do registro do cofre, que outro computador pode ter escrito.

Uma pasta não aparece em duas linhas, e valem as recusas do seletor (raiz, pasta pessoal, pasta que contém outros projetos, pasta de outro projeto), com o motivo na linha. **Usar N pastas** grava todas as pastas marcadas de uma vez. Isso vale só neste computador, não decifra nada e não pede aprovação: o `envguard run` continua mostrando o projeto, a pasta e o arquivo na aprovação. Se nada for achado, procure em outra pasta, ou use **Escolher a pasta** (ou **Adicionar pasta…**) no cartão do projeto, com o seletor de pastas (UC-36). Vale para qualquer computador novo, não só o WSL.

![Escolher as pastas de vários projetos](img/88-b-ligar-todas.png)

Depois de **Usar N pastas**, Projetos diz quantos projetos agora têm pasta neste computador:

![Projetos com pasta neste computador](img/89-b-cofre-ligado.png)

### Conferir quem tem acesso

**UC-49 · Conferir uma vez.** Os seus segredos só são cifrados para as chaves que você aprovou neste computador. Se outros já tinham acesso, o Início pede uma conferência: **Conferir**. Marque só o que é seu, comparando o começo e o fim da chave com o que aparece no outro computador, em Cofre (em versões anteriores, em Configuração). O nome pode ser falso. Confirmar pede a aprovação e não muda nenhum arquivo. Até lá, editar, proteger e dar acesso ficam parados; usar os segredos continua normal.

![Quem tem acesso ao cofre](img/231-conferir-acesso.png)

![A aprovação de dar acesso](img/232-aprovar-acesso.png)

**UC-50 · Uma chave que você não aprovou.** Se aparecer uma no cofre, o Início e o Cofre avisam, e nada é cifrado para ela. Em **Ver e resolver**:
- **Tirar do cofre:** ela sai de todos os arquivos, com uma aprovação. O resultado lista as senhas a trocar na origem.
- **É meu, dar acesso:** cole a chave inteira, copiada no outro computador.

![Você reconhece esta chave?](img/233-reconhecer-chave.png)

**UC-51 · Completar o acesso.** Todo computador aprovado abre o cofre inteiro, também o que for criado depois. Se algum arquivo antigo ficou de fora, o Início diz qual computador e quantos. **Completar o acesso** resolve com uma aprovação.

![Completar o acesso](img/235-completar-acesso.png)

No WSL ligado ao Windows, isso se resolve no EnvGuard do Windows.

### Windows com WSL

**UC-45 · Usar também no WSL, pelo Windows.** É o caminho recomendado. Configure o EnvGuard no Windows, conecte o repositório privado do cofre e, no **Início**, responda a **Usar também no WSL?** (ou use **Configuração → WSL → Usar aqui**). Confira e aprove uma vez. O EnvGuard do Windows instala a mesma versão no WSL, cria lá uma chave própria, dá acesso ao cofre e leva a forma de aprovar, os celulares e o endereço do cofre. Depois, abra um terminal novo no WSL e use `envguard run` como no Windows.

![Usar também no WSL?](img/190-wsl-inicio.png)

- **Antes:** o git do WSL precisa abrir o repositório do cofre (no GitHub, `gh auth login` no terminal do WSL). Se você aprova com o app autenticador, pareie um celular: o código do app vale só no Windows. A tela diz o que falta antes de pedir a aprovação.
- **Depois de aprovar**, a janela mostra cada passo e se atualiza sozinha. No fim, diz **Pronto** e o que fazer; feche com **Entendi**. Se um passo falhar, ela diz qual e por quê, e **Tentar de novo** continua: o que já foi feito não se perde.

![Passos no WSL](img/199-wsl-passos.png)

![Pronto no WSL](img/200-wsl-pronto.png)

![Falha num passo](img/201-wsl-falhou.png)

- **Mudanças:** parear ou remover um celular, trocar o repositório ou atualizar no Windows vale também no WSL. Se ele não responder, a seção **WSL** mostra **pendente** e **Tentar de novo**.
- **Desinstalar** no Windows desinstala também no WSL e avisa se algo ficou lá.
- **Se o WSL já tinha configuração própria**, a troca pede também a aprovação dele.
- **Distribuições do Docker** não aparecem na lista.

![WSL pendente](img/191-wsl-pendente.png)

Se você usa só o WSL, ou prefere configurar cada lado à parte, siga o UC-30.

**UC-30 · Instalar e configurar os dois lados.** A regra é **instale onde os seus projetos rodam**. Para o EnvGuard, o Windows e o WSL do mesmo computador são dois computadores: cada um tem a sua instalação, a sua chave e a sua cópia do cofre, sincronizadas pelo repositório privado. Instalar só no Windows não vale para o WSL, e vice-versa: o `npm run dev` do WSL chama o `envguard` do Linux.

| Onde você roda os projetos | Instale em | Configure |
|---|---|---|
| Só no Windows (PowerShell, VS Code do Windows) | Windows | `envguard`, primeiro computador |
| Só no WSL | WSL | `envguard`, primeiro computador |
| Nos dois | Windows **e** WSL | o primeiro que instalar é o primeiro computador; o outro usa **o mesmo cofre do Windows deste computador** |
| Linux ou Mac | nele | `envguard`, primeiro computador |

**Instalar nos dois lados.** No fim, cada instalador lembra do outro lado:

- o do Windows (`install.ps1`), quando o computador tem WSL: diz que, depois de configurar, o EnvGuard pergunta no Início e instala lá com uma aprovação (UC-45);
- o do WSL (`install.sh`): "Este é o WSL. Para projetos do Windows, instale também no Windows", com o comando do `install.ps1`. Se o EnvGuard do Windows já está instalado, ele diz isso e sugere **Início → Usar também no WSL?**, no Windows.

**Configurar o segundo lado.** Comece pelo Windows: configure-o como primeiro computador e conecte o repositório privado (Cofre → Conectar repositório, [seção 10](#10-cofre-e-repositório-privado)). Depois, no WSL, rode `envguard`:

1. No passo 2 do setup, a primeira opção é **Usar o mesmo cofre do Windows deste computador** (recomendada). O setup perguntou ao Windows, pela integração do WSL, só o que é público: o endereço do repositório do cofre e o nome do computador. Nenhuma chave ou segredo passa entre os lados.

   ![Usar o mesmo cofre do Windows](img/95-wsl-mesmo-cofre.png)

2. Ao continuar, o setup cria a chave do WSL e traz o cofre do repositório. No passo 3, escolha o nome deste lado.
3. Só no fim do passo 3, já com o nome escolhido, o pedido vai ao Windows: o EnvGuard do Windows abre em **Cofre → Dar acesso a outro computador** com a chave do WSL já colada e esse nome. Confira o final da chave com o que o WSL mostra, clique em **Dar acesso** e aprove, como sempre.
4. No WSL, a janela do setup vira o EnvGuard, aberto no Cofre: "**Esperando o acesso do Windows (NOTE-ANA · Windows).** No EnvGuard do Windows, confira o final da chave e clique em Dar acesso. Esta página continua sozinha." Ela confere a cada 5 segundos, por até 10 minutos. Quando o acesso chega, diz "Pronto: este computador já abre o cofre." e, se houver projetos sem pasta no WSL, vai para Projetos com **Escolher as pastas de vários projetos** aberto (UC-20). Se o prazo passar, a página diz que o acesso ainda não chegou: dê o acesso no Windows e clique em **Sincronizar** no WSL.

*A espera do acesso ainda não tem tela: ela depende do Windows com o WSL. A tela de escolher as pastas está em [Outro computador](#11-outro-computador).*

Se o Windows ainda não tem repositório privado, a opção aparece desabilitada, com o motivo: ligue o repositório no Windows primeiro. Se o WSL não consegue falar com o Windows (a integração do WSL desligada ou travada), a opção não aparece e vale o caminho de sempre, **Já uso o EnvGuard em outro computador**, descrito acima. Apontar o WSL para a pasta do cofre do Windows (`/mnt/c/...`) não é suportado.

**Saber em qual lado você está.** Cada lado tem o seu nome, dado no setup; sem nome, vale o da instalação: "NOTE-ANA · Windows" ou "NOTE-ANA · WSL (Ubuntu)". Ele aparece na barra lateral do EnvGuard, abaixo da marca, no título das janelas (por exemplo, "EnvGuard · NOTE-ANA · WSL (Ubuntu) · Início") e na linha **Pasta** da aprovação ("NOTE-ANA · WSL (Ubuntu) · /home/ana/src/api-pagamentos").

**Um EnvGuard por lado.** Os dois podem ficar abertas ao mesmo tempo, cada uma com a sua porta. Rodar `envguard` no WSL abre o EnvGuard do WSL, nunca a do Windows, e vice-versa.

### Instalação de teste (versões candidatas)

Para testar uma versão candidata (RC) sem trocar a instalação que cuida dos seus projetos, instale a **versão de teste** ao lado da principal (doc 06 §23). Ela é o comando `envguard-rc`, com chave, cofre, auditoria, porta, link dos avisos e atalho ("EnvGuard RC") próprios. Nada dela toca na instalação principal (`envguard`), e vice-versa.

No Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.ps1 | iex
```

No Linux, WSL ou Mac:

```bash
curl -fsSL https://raw.githubusercontent.com/americofreitasjr/envguard/main/scripts/install-rc.sh | sh
```

O instalador de teste instala a versão mais nova, contando as RCs.

Depois, `envguard-rc` abre o EnvGuard ou o setup da instalação de teste. Toda página dela traz a faixa **Versão de teste** no topo, e o título da janela e os avisos dizem "EnvGuard RC", por exemplo "EnvGuard RC · NOTE-ANA · Linux · Configurar este computador":

![Setup da instalação de teste, com a faixa no topo](img/96-instalacao-teste.png)

- **Use só dados de teste** e um repositório de cofre separado. Nunca ligue a instalação de teste ao cofre da principal.
- No WSL, "Usar o mesmo cofre do Windows" liga a instalação de teste do WSL à **de teste** do Windows.
- A atualização pelo EnvGuard da instalação de teste oferece as RCs novas e a versão oficial; a da principal, só as oficiais.
- **Desinstalar** pelo EnvGuard da instalação de teste remove só ela.

## 12. Conflito entre computadores

**UC-21 · Resolver um conflito.** Se a mesma variável mudou nos dois computadores antes de sincronizar (por exemplo, um deles estava sem rede), a sincronização para e nada é alterado. O Cofre avisa "A sincronização parou: a mesma variável mudou aqui e no outro computador" e lista o arquivo e a variável em conflito, sem valores. Escolha **Ficar com os valores daqui** ou **Ficar com os do outro computador**. Para conferir um valor antes, abra o arquivo no editor. O conflito continua no Cofre e no Início até ser resolvido.

![Sincronização parada num conflito](img/90-conflito.png)

Depois da escolha, o Cofre confirma: "Alterações daqui e do repositório privado juntadas e enviadas."

![Conflito resolvido](img/92-conflito-resolvido.png)

## 13. Perdi meu computador

**UC-22 · Recuperar o cofre.** Num computador novo, rode `envguard`, cadastre o app autenticador e escolha **Perdi meu computador**. Informe o endereço do repositório e, no campo **A chave de recuperação: o caminho do arquivo ou a chave colada**, o caminho do arquivo (por exemplo, no pendrive) ou a própria chave, colada do gerenciador de senhas (o texto que começa com `AGE-SECRET-KEY-1`, com ou sem as linhas de comentário). A chave colada fica só na memória, até a recuperação terminar: a página nunca a mostra de volta, nem num erro, e ela não vai para o disco nem para a auditoria. A chave de um computador é recusada: "esta é a chave de um computador, não a chave de recuperação". Por padrão, a chave de recuperação é trocada em seguida, porque passou por um computador novo.

![Perdi meu computador](img/120-perdi-setup.png)

No último passo, **Quais destes ainda são seus?** lista os computadores que abrem o cofre. Marque os que você ainda usa; os outros, como o perdido, perdem o acesso na mesma aprovação, que mostra as duas listas.

![Quais destes ainda são seus?](img/234-perdi-quais-ficam.png)

![Último passo da recuperação](img/121-perdi-depois.png)

Ao concluir, tudo segue **na mesma janela**: a página final vai à aprovação "Abrir o cofre neste computador com a chave de recuperação", que mostra quem ganha, quem perde e quem continua com acesso e lista os arquivos, e, depois de aprovada, ao EnvGuard, no **Cofre**. O Cofre mostra o resultado e o próximo passo: "Seus segredos voltaram: este computador abre o cofre. O computador perdido não abre mais os arquivos de agora. Troque as senhas e chaves dos projetos na origem: ele ainda tem as versões antigas." O resultado continua na tela enquanto o Cofre mostra "Enviando ao repositório…" e a página recarrega sozinha. Recarregar mostra o Cofre sem começar de novo. Com a chave colada, a página final diz "Recuperação: a que você colou" e o mesmo próximo passo da chave em arquivo. Se a janela fechar antes da aprovação, abrir o EnvGuard de novo (pelo atalho ou com `envguard`) retoma a recuperação.

![Aprovar a abertura com a chave de recuperação](img/122-perdi-concluir.png)

A chave nova fica em Downloads, com o nome do computador, a data e a hora: leve para fora do computador em Configuração → Recuperação, **Mudar de lugar**. A chave usada para abrir o cofre não é apagada pelo EnvGuard, esteja onde estiver.

![Cofre do computador recuperado](img/124-c-cofre.png)

## 14. Tirar acesso e remover do cofre

**UC-23 · Tirar o acesso de um computador** (vendido ou perdido). Em **Computadores com acesso**, **Tirar acesso** abre a confirmação. A aprovação mostra quem perde o acesso, quem continua e os arquivos. Os arquivos do cofre são cifrados de novo sem essa chave. O computador ainda tem as versões antigas, então troque também as senhas e chaves na origem. A chave de recuperação não sai por aqui (para trocá-la, use Configuração → Recuperação → Criar outra), e uma chave que não abre nenhum arquivo é recusada ("essa chave não tem acesso ao cofre").

![Tirar acesso](img/125-tirar-acesso-modal.png)

**Chave sem nome.** Uma chave sem nome na lista pode ser de recuperação, se foi criada por uma versão anterior. O EnvGuard avisa antes de tirar. Compare com a que está escrita no arquivo da chave de recuperação, em `public key`.

![Tirar o acesso de uma chave sem nome](img/310-tirar-chave-sem-nome.png)

![Aprovação de tirar acesso](img/126-tirar-acesso-aprovar.png)

![Acesso tirado](img/127-tirar-acesso-feito.png)

**UC-24 · Excluir um projeto do cofre** (projeto encerrado). Na página do projeto, **Mais ações → Excluir o projeto do cofre**. A confirmação diz o que sai, o que fica e lembra de baixar uma cópia antes. A aprovação abre na própria janela do EnvGuard, lista os arquivos que saem e volta a Projetos com o resultado. Os arquivos saem do cofre em todos os computadores; o histórico do repositório continua com as versões cifradas. O projeto também sai da lista de Projetos e do registro (com as pastas deste computador). Se ainda precisar dos valores, exporte antes. Um projeto **sem arquivos de variáveis** só sai da lista, sem aprovação: as chaves SSH e os arquivos seguros anexados continuam no cofre.

![Excluir o projeto do cofre](img/128-remover-modal.png)

![Aprovação de remover](img/129-remover-aprovar.png)

O resultado diz "site-institucional saiu do cofre." Logo depois, o Cofre mostra o envio pendente até ele terminar, em segundo plano.

![Projeto removido](img/130-remover-feito.png)

## 15. Configuração

A página **Configuração** reúne a aprovação (método, intervalo sem novo código e passkeys, UC-34), a recuperação, a versão, a janela, os avisos e a desinstalação. O que muda quem pode liberar os segredos pede a aprovação do método configurado ("pede o código do app", com o app autenticador; "pede o login", com o Google; com passkey cadastrada, "… ou a passkey"); o resto muda na hora. O repositório e a chave deste computador ficam no **Cofre** ([seção 10](#10-cofre-e-repositório-privado)); a linha **Repositório e computadores ficam no Cofre** leva até lá. Os textos do EnvGuard usam sempre o método deste computador: "Dar e tirar acesso pedem o código do app" no Cofre, "Pede o código do app." nos modais Conectar e Tirar acesso, "As duas opções pedem o código do app" em Desinstalar. As aprovações da Configuração abrem na própria janela do EnvGuard e voltam à Configuração com o resultado.

![Configuração](img/110-configuracao.png)

**UC-25 · Tempo sem novo código.** Depois de um código, login ou passkey, `run` e `edit` podem pedir só o clique em Autorizar por 5 minutos a 8 horas. O padrão é **A cada pedido**, o mais seguro. Nesse tempo, um agente que controle o navegador consegue clicar. O intervalo nunca vale para dar acesso, exportar, excluir ou mudar a configuração.

A linha da Configuração e o modal usam as palavras dos métodos deste computador: com o app autenticador, **Sem novo código por** ("Para mudar, pede o código do app."); com passkey, **Sem novo código ou passkey por**; com o Google, **Sem novo login por**. Com o intervalo em zero, a linha diz **Novo código**, com o valor "A cada pedido (mais seguro)". **Mudar** leva a mesma janela à aprovação, que tem o título "Mudar o tempo sem novo código" (ou "… código ou passkey"), mostra o novo tempo numa caixa escura ("SEM NOVO CÓDIGO POR 15 minutos", ou "NOVO CÓDIGO A cada pedido") e diz que o pedido veio do EnvGuard. **Negar e voltar** volta com "Nada mudou.". O resultado é "Pronto: sem novo código por 15 minutos." ou "Pronto: cada pedido volta a pedir o código do app.". O terminal e a auditoria dizem "sem novo código por 15 minutos" ou "novo código a cada pedido".

![Escolher o intervalo](img/111-intervalo.png)

Com o intervalo ativo, a aprovação diz até quando vale e pede só o clique, com as palavras do método deste computador: "Sem novo código até 14:44: você se autenticou há pouco. Confira o pedido." (com passkey, "Sem novo código ou passkey até…"; com o Google, "Sem novo login até…").

![Aprovação sem código](img/112-aprovar-sem-codigo.png)

**UC-26 · Criar outra chave de recuperação.** **Criar outra** pergunta onde guardar, como no setup, e gera uma chave nova. A de antes continua abrindo o cofre. Guarde a nova, use **Conferir a chave** e só então clique em **Fechar a chave anterior**.

![A chave anterior, depois de conferir a nova](img/236-fechar-anterior.png)

Os outros computadores ficam sabendo da troca ao sincronizar. Enquanto a anterior ainda abre, o Cofre deles avisa:

![Aviso no outro computador](img/309-cofre-recuperacao-anterior.png)

**Conferir a chave.** Escolha o arquivo da chave ou cole o texto dela. O EnvGuard diz se é a desta instalação; ele só compara, e não guarda a chave. Se ela for de outra instalação (por exemplo, a de teste) ou de outro cofre, ele avisa para não apagar: ela pode abrir outro cofre. Conferir não pede aprovação, porque não libera nada.

![Conferir a chave de recuperação](img/223-chave-conferir.png)

**Mudar de lugar.** O EnvGuard copia a chave para o lugar escolhido, confere a cópia e só então apaga o arquivo antigo. Se a pasta antiga é sincronizada, o arquivo sai também da nuvem.

![Mudar a chave de lugar](img/224-chave-mudar.png)

**Chave anterior.** Depois de fechada, enquanto uma chave anterior desta instalação estiver em Downloads ou na pasta pessoal, a Configuração mostra: "**Chave anterior em ~/Downloads/recuperacao-envguard.txt.** Ela não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do repositório.", com **Apagar a chave anterior**. O EnvGuard reconhece a chave pelo conteúdo, não pelo nome do arquivo. Ele só apaga chaves que esta instalação já usou como recuperação: a da instalação de teste ou de outro cofre fica. Um arquivo com a chave atual e uma anterior juntas não é apagado. Apagar remove o arquivo, mas não limpa o disco.

![Criar outra chave de recuperação](img/113-nova-recuperacao.png)

![Chave nova criada](img/114-recuperacao-nova.png)

**UC-27 · Versão e atualização.** O EnvGuard procura versão nova ao abrir e a cada 6 horas. Quando há uma, as telas mostram no topo "Versão X disponível", com **Atualizar** e **Agora não**. **Agora não** esconde o aviso até o EnvGuard ser aberto de novo; a marca **nova** continua no item Configuração do menu.

![O aviso de versão nova ao abrir](img/208-versao-nova.png)

![Depois de Agora não, só a marca no menu](img/209-versao-nova-depois.png)

Dá para desligar em **Configuração → Versão → Procurar versão nova**, porque a consulta revela o seu IP ao GitHub; sem ela, não há aviso.

![Versão e a busca, na Configuração](img/210-versao-config.png)

 Sem conexão, a seção diz que não foi possível verificar. **Atualizar** baixa a versão nova e confere a assinatura do EnvGuard; não pede aprovação, porque só entra uma versão mais nova e assinada pelo projeto. O programa é trocado, a troca fica na auditoria e **a versão nova abre na mesma janela**, na Configuração, com o aviso "Atualizado para vX.Y.Z"; o EnvGuard da versão anterior se encerra sozinho, sem deixar outra janela aberta. Enquanto isso, as páginas dizem "Em andamento: atualizar o EnvGuard" e não oferecem **Cancelar**. Se a versão nova não abrir, o EnvGuard continua na versão anterior e diz o erro na Configuração; feche o EnvGuard e abra o EnvGuard de novo. Se ninguém voltar à janela em 2 minutos, a versão nova abre a própria janela. Quem usa o EnvGuard no terminal recebe o terminal de volta: a versão nova continua separada dele (feche com `envguard --fechar`). A versão anterior fica como `envguard.old`. *A tela deste caso de uso ainda não foi refeita para a atualização na mesma janela e sem aprovação (27/12/2026).*

**UC-31 · Janela.** A seção **Janela** mostra onde as páginas do EnvGuard abrem. O padrão é a **janela própria**. Desde a v0.5.0-rc.16, ela é o programa `envguard-janela`, que o instalador e a atualização põem ao lado do `envguard` no Windows, no Linux e no macOS (no WSL, não: a janela é a do EnvGuard do Windows). Ela só abre páginas do EnvGuard neste computador; o login do Google abre no navegador, e a página diz "O login abriu no seu navegador". A janela de uma aprovação fecha sozinha depois de aprovar ou negar. No Linux, sem a biblioteca WebKitGTK, o terminal diz como instalar (`sudo apt install libwebkit2gtk-4.1-0` no Ubuntu e no Debian) e a página abre como antes. Sem o programa da janela, vale o comportamento anterior: o Edge (no Windows e no WSL; o Chrome, se faltar o Edge) ou o Chrome, o Chromium ou o Edge (no Mac e no Linux), em modo aplicativo e com uma pasta só do EnvGuard, longe das extensões do navegador do dia a dia. **Usar o navegador padrão** volta ao comportamento antigo, numa aba; **Usar a janela própria** desfaz. A troca vale na próxima página aberta, não pede aprovação e fica na auditoria. Se a janela própria não puder abrir, a página vai para o navegador padrão e o aviso "Abrimos no navegador padrão; a janela própria precisa do Edge ou do Chrome." aparece no terminal, na página e nesta seção.

**Limpar a janela** apaga a pasta da janela própria: sai da conta Google nela e esquece o tamanho. Serve para trocar de conta. Não pede aprovação e não mexe nos segredos, no cofre nem na configuração. Como a próprio EnvGuard costuma estar aberta na janela, a página diz "A janela está aberta. Feche todas as janelas do EnvGuard (esta também): a limpeza acontece assim que elas fecharem. Depois, abra o EnvGuard de novo." No Windows e no WSL, a pasta é a mesma para as duas instalações, então limpar numa limpa a outra. **Desinstalar → tudo** também apaga essa pasta; **só o programa** a mantém.

![Janela e Avisos na Configuração](img/150-janela-avisos.png)

*Tela ainda não refeita para o programa da janela (doc 06 §39.2): com ele, a linha diz só "Janela própria", sem o nome do navegador.*

<a id="uc-33--avisos-de-aprovação"></a>
**UC-33 · Avisos de aprovação.** Quando um `envguard run` ou `envguard edit` feito no terminal (por você, pelo `npm run dev` ou por um agente) precisa de aprovação, o computador mostra um aviso do EnvGuard, com o nome e o logo no topo, junto com a janela de aprovação, que abre como sempre. Assim você fica sabendo mesmo se estiver em outra janela. O que você inicia no EnvGuard (exportar, excluir, editar pelo EnvGuard) não avisa: você já está olhando para a tela.

- **O que o aviso diz:** "Pedido de aprovação", "<projeto> pede os valores de <arquivo> (ambiente <ambiente>)" e, na segunda linha, a operação (por exemplo, `run · npm run dev` ou `edit`). Só nomes, nunca valores.
- **No WSL**, o aviso diz de que lado veio: "app-mobile (WSL Ubuntu) pede os valores de dev.env.enc (ambiente dev)". Ele aparece na central de notificações do Windows, junto com os do Windows.
- **Clicar no aviso** abre o pedido numa janela nova, se ele ainda estiver esperando. Se a primeira janela ainda estiver aberta, ficam duas do mesmo pedido; qualquer uma serve. Depois que o pedido termina, o clique não abre nada. **O aviso nunca aprova:** a aprovação é sempre na janela, com o código, o login ou a passkey.
- **Windows:** o aviso fica guardado na central de notificações. Ele depende do atalho EnvGuard do menu Iniciar, que o instalador (`install.ps1`) registra. O EnvGuard do WSL usa o mesmo registro: com o EnvGuard instalado no Windows, não há nada a fazer no WSL.
- **Só o WSL instalado:** em **Configuração → Avisos**, **Ligar avisos do Windows** registra o EnvGuard no Windows, apontando para o WSL. Você ganha também o atalho EnvGuard no menu Iniciar, que abre o EnvGuard. Com o EnvGuard do Windows instalado, esse botão não aparece. Num WSL antigo, sem o `wslg.exe`, a seção avisa: "Este WSL é a versão antiga, que vem com o Windows: o atalho EnvGuard abre o EnvGuard junto com uma janela de terminal. Para abrir sem terminal, rode no PowerShell `wsl --update` e abra o EnvGuard de novo (o atalho se refaz sozinho)."
- **Linux com área de trabalho:** o aviso vem pelo sistema de notificações (`notify-send`), com o botão **Abrir pedido**. Em versões antigas, sem botão, o aviso termina com "A janela de aprovação está aberta." Sem área de trabalho (servidor, SSH), não há aviso, e a seção diz isso (como na imagem acima).
- **Mac:** sem aviso por enquanto.

Em **Configuração → Avisos**:

- **Desligar** / **Ligar:** muda na hora, sem aprovação (não muda quem libera os segredos), e fica na auditoria. Desligados, os pedidos continuam abrindo a janela de aprovação.
- **Mostrar um aviso:** mostra um aviso de exemplo, sem pedido nenhum. Se ele não aparecer, confira o modo Não perturbar do Windows.

**Cuidado com avisos falsos.** Qualquer programa do seu computador consegue mostrar uma notificação parecida e levar você a uma página falsa que pede o código do app autenticador. Confira o pedido na janela antes de digitar o código. A passkey (UC-34) não pode ser repassada por uma página falsa.

*A tela do próprio aviso ainda não foi feita para este manual: ela depende do Windows ou de uma área de trabalho Linux, e virá no próximo teste com o autor.*

<a id="uc-34--aprovar-com-passkey"></a>
**UC-34 · Aprovar com passkey.** Uma passkey aprova os pedidos sem digitar o código: você confirma com a digital, o rosto ou o PIN do **Windows Hello** (no Mac, o **Touch ID**), com o **celular** (escaneando o QR que o navegador mostra) ou tocando numa **chave física** (YubiKey ou similar). A passkey não entra no setup: ela é cadastrada depois, pelo EnvGuard, e o app autenticador (ou o login Google) continua configurado como alternativa.

- **Sugestão no Início:** depois do setup, o Início mostra **"Aprovar mais rápido com a passkey deste computador"**, com **Cadastrar** e **Agora não**. "Agora não" esconde a sugestão; dá para cadastrar depois em **Configuração → Aprovação → Passkeys → Cadastrar**.

  ![Sugestão de passkey no Início](img/140-passkey-sugestao.png)

- **Cadastrar:** em **Configuração → Como aprovar**, a linha **Passkeys** tem **Cadastrar** (ou **Cadastrar outra**). O modal pergunta o tipo (este computador, celular ou chave física) e um nome, por exemplo "Notebook do trabalho". **Cadastrar** leva a mesma janela do EnvGuard a uma aprovação que **pede primeiro o método já configurado** (o modal diz "Pede o código do app antes."; com o Google, o login): é isso que impede um programa de cadastrar a própria passkey. Depois do código, a mesma janela mostra **Cadastrar a passkey**; **Criar a passkey** chama o Windows Hello, o QR do celular ou a chave. A janela diz "Passkey cadastrada" e volta à Configuração. A primeira passkey cadastrada vira a preferida.

  ![Cadastrar uma passkey](img/142-passkey-modal.png)

  ![Código antes do cadastro](img/143-passkey-codigo.png)

  ![Criar a passkey](img/144-passkey-cadastro.png)

  ![Passkey cadastrada](img/145-passkey-cadastrada.png)

- **Só com PIN:** o EnvGuard não consegue saber se você usou digital, rosto ou PIN. O cadastro do tipo **Este computador** e a linha dela na Configuração avisam: "Com digital ou rosto, um agente não consegue aprovar. Só com PIN, a proteção é menor que a do app autenticador: um programa que descubra o seu PIN pode aprovar."
- **Aprovar:** com passkey cadastrada, a página de aprovação abre em `http://localhost:<porta>` (a passkey não funciona em `127.0.0.1`). A página mostra **um botão**, com o método padrão ("Aprovar com Windows Hello", "Aprovar com o celular", "Aprovar com a chave física", o campo do código com **Aprovar com o código**, ou **Entrar com o Google**). **Usar outro método**, logo abaixo, leva à lista dos outros métodos deste computador, cada um com uma linha de explicação; escolher um vale só para esse pedido, e **‹ Voltar** volta ao padrão. Cada passkey pede só as passkeys daquele tipo. Se o padrão não funciona aqui (por exemplo, o navegador não oferece a passkey deste computador), a página já abre na lista e diz por quê. **Negar** continua igual. Cancelar a janela do Windows Hello não gasta tentativa; três passkeys ou códigos recusados negam o pedido. A assinatura vale só para aquele pedido e só naquela página.

  ![Aprovar com passkey](img/146-aprovar-passkey.png)

  ![Usar outro método](img/147-aprovar-passkey-codigo.png)

- **Método padrão:** **Usar como padrão**, ao lado de cada passkey e do código do app (ou do login Google), escolhe o botão da página de aprovação; a etiqueta **padrão na aprovação** marca o atual. Sem escolha, vale a passkey, depois o código, depois o Google. Não pede aprovação (não muda quem pode aprovar) e fica na auditoria.
- **Remover:** **Remover** pede o código do app (com o Google, o login), na mesma janela. Sem nenhuma passkey, a aprovação volta a ser só pelo código (ou pelo login).
- **Sem novo código ou passkey por (UC-25):** vale igual. Depois de uma aprovação com passkey, `run` e `edit` pedem só o clique em Autorizar durante o tempo escolhido.
- **Auditoria:** a aprovação aparece como "passkey Notebook do trabalho" (tipo e nome; nunca a assinatura nem o ID). O cadastro, a remoção e a troca do método padrão aparecem como mudança de configuração.

*As telas foram feitas com uma passkey de teste, simulada no navegador. A janela do Windows Hello, o QR do celular e a chave física ainda não aparecem aqui.*

**UC-39 · Aprovar pelo celular.** O pedido chega como aviso no celular; você toca, vê o que está aprovando e confirma com o rosto ou a digital. O app do EnvGuard no celular é uma página instalada na tela de início, sem loja de aplicativos. A página de aprovação do computador continua abrindo em todo pedido: o celular nunca é o único caminho.

- **Retransmissor:** leva o pedido e a resposta entre o computador e o celular, cifrados. Ele não lê nem aprova nada.
  - **O do EnvGuard:** já vem escolhido e não pede nada.
  - **O seu:** crie pelo botão da Cloudflare, pelo terminal ou em outro servidor, com as instruções em [Usar o seu retransmissor](../retransmissor.md), e informe o endereço ao parear. O EnvGuard testa e, se falhar, diz a causa.
  - **Trocar:** em **Configuração → Como aprovar → Retransmissor**. O EnvGuard mostra um QR; leia com cada celular que aprova neste computador. Ler o QR com um celular já pareado basta como aprovação.

![Usar o meu retransmissor, no setup](img/205-retransmissor-meu.png)

![A linha Retransmissor na Configuração](img/206-retransmissor-config.png)

*A tela mostra o retransmissor do EnvGuard; com o seu, a linha traz o endereço dele.*
- **Parear:** **Parear** mostra o QR na hora; embaixo, para quem não tem câmera, o código (por exemplo `ana K7QM-3XWP-9RTB-HV2D-6NCF`). No celular: aponte a câmera para o QR, instale o EnvGuard na tela de início como a página ensina (no iPhone, **Compartilhar → Adicionar à Tela de Início**), abra pelo ícone novo e toque em **Ler o QR**: a câmera abre dentro do app, também no iPhone. O QR se renova sozinho enquanto a página espera. O app mostra **Parear com NOTE-ANA?** com o nome do celular e dois passos: **Parear** pede o rosto ou a digital e **Ligar os avisos** pede a permissão de avisos. No Android, o app instalado já segue com o QR que o navegador leu. Antes de mostrar o QR, o EnvGuard confere se a página do celular publicada é a desta versão; se não for, o pareamento nem começa.

![O QR para parear](img/193-parear-qr.png)

No celular: a página que ensina a instalar, o app antes de ler o QR e o pareamento.

![No celular: instalar, ler o QR e parear](img/313-celular-parear.png)

Depois de **Parear**, o app espera o computador e avisa quando está pronto. As duas últimas são a resposta a um pedido aprovado e o app sem pedidos.

![No celular: esperando, pareado, aprovado e sem pedidos](img/314-celular-pronto.png)

- **Confirmar um celular novo:** depois de ler o QR, o computador pergunta se foi você e mostra o nome do celular. Aprove com o método já configurado: o celular antigo, a passkey deste computador, o código do app ou o login. Sem isso, nada é salvo e o app diz que o computador não confirmou.
- **Perdeu o celular, ou a chave dele?** Se ele é o único jeito de aprovar, use **Perdi o celular**, em **Configuração → Como aprovar → Celular** ou na página que espera o celular. Tenha à mão o celular que vai aprovar (pode ser o mesmo) e a chave de recuperação.

![Perdi o celular, na página de aprovação](img/196-perdi-explica.png)

  1. Leia o QR com o celular e crie a chave nova.
  2. Cole a chave de recuperação e clique em **Trocar o celular**.

![Colar a chave de recuperação](img/197-perdi-chave.png)

  O celular novo passa a aprovar e os antigos deixam de aprovar neste computador. Projetos, segredos, repositório do cofre e retransmissor continuam. O pedido que estava esperando é encerrado: faça de novo. Se a chave não abrir todos os arquivos, nada muda, e a página diz quais. Se o computador desligar no meio, o EnvGuard termina ou desfaz a troca quando abrir.

![Pronto, você voltou a aprovar](img/198-perdi-pronto.png)

- **Quem tem outro método** (código, login ou passkey deste computador) não vê **Perdi o celular**: remova o celular antigo e pareie o novo. Com só o celular, parear mais um também aceita a chave de recuperação (**Usar outro método → Chave de recuperação**), se ela foi criada no setup ou trocada com aprovação.
- **Várias chaves do EnvGuard no celular?** Cada uma tem o nome do computador e, a partir da v0.5.0-rc.22, a data e a hora em que foi criada. Escolher a errada não muda nada: o app diz e deixa tentar outra. Para limpar, no app Senhas do iPhone procure `americofreitasjr.github.io` e apague as antigas deste computador.

![Confirmar um celular novo com a chave de recuperação](img/195-parear-chave.png)

- **Apagou o ícone do EnvGuard no celular?** O celular apaga junto os avisos, mas a sua chave continua nele. Clique em **Parear outro**, leia o QR, toque em **Sim, é este**, em **Ligar os avisos** e confirme com o rosto ou a digital. O computador reconhece o celular: não pede mais nada nem cria um segundo. Se a resposta não conferir, o celular e a tela do QR dizem o motivo; dá para tentar de novo com o mesmo QR.

![O app pergunta se é o mesmo celular](img/194-celular-mesmo.png)

- **Aprovar:** quando o celular é o método padrão (**Usar como padrão** na linha dele) ou o computador não tem passkey, o aviso sai junto com a página de aprovação, que mostra **Aviso enviado para iPhone da Ana**. Com outro padrão, escolha **Usar outro método → Celular** para mandar o aviso. Se o aviso não chegar (modo foco, avisos desligados), **Mandar de novo para o celular** envia outra vez; e abrir o EnvGuard no celular pelo ícone mostra o pedido mesmo sem aviso, porque o computador também o deixa no retransmissor, num endereço só deste celular. No celular, a tela mostra **Liberar os segredos?** (ou a operação), o projeto em letras grandes, o ambiente e o computador, com **🔒 Aprovar** e **Não fui eu**. A página do computador segue sozinha: autoriza, ou nega com "Negado no celular". Sem resposta até o pedido expirar, nada é liberado e os outros métodos continuam na página.
- **O que o celular mostra:** o projeto, o arquivo, o comando e a pasta, mesmo quando o app busca o pedido sem o aviso. Um celular pareado antes da v0.5.0-rc.24 não traz o comando nesse caso, até ler o QR de novo: confira na janela do computador e marque que conferiu para liberar **Aprovar**.

![O pedido no celular](img/192-celular-pedido.png)

- **Retransmissor parado ou sem cota:** a página de aprovação diz isso. Use outro método ou troque o retransmissor. Nada é liberado sozinho.

![O retransmissor não respondeu](img/207-retransmissor-parado.png)

- **Remover:** **Remover**, na linha do celular, pede aprovação; ele deixa de receber os pedidos deste computador. Se o celular é o único jeito de aprovar (escolhido no setup), o EnvGuard não remove: "pareie outro celular antes de remover este".
- **Celular como único método:** escolhido no setup, ele aprova também as mudanças de configuração, e a página de aprovação não tem "Usar outro método". O Início sugere **Cadastre uma reserva**: "Se perder o celular, só a chave de recuperação abre os segredos." Cadastrar a passkey deste computador pede o celular.
- **Auditoria:** a aprovação aparece como passkey do celular, com o nome dele; o pareamento e a remoção, como mudança de configuração.

*As telas do app foram feitas no navegador do computador, com dados fictícios; no celular, a letra é a do sistema.*

**UC-37 · Desinstalar.** **Configuração → Desinstalar…** abre a página de desinstalação, com duas opções:

- **Remover só o programa:** apaga o executável, os atalhos e a linha do PATH que o instalador acrescentou; mantém a chave deste computador, o cofre e a auditoria. Reinstalar continua de onde parou. Com repositório privado, a caixa **Tirar também o acesso deste computador do cofre** aparece **desmarcada**. Marcada, o texto final diz: "O programa saiu, e este computador não abre mais o cofre. Para voltar, reinstale e, em outro computador, use Cofre → Dar acesso a este computador (a chave dele continua a mesma)."
- **Remover tudo deste computador:** também apaga a configuração (a chave), o cofre local, a auditoria, o registro do EnvGuard (`home.log`) e a pasta da janela própria. Antes, a página confere a chave de recuperação e as cópias fora do computador e pede para digitar **remover**. Com repositório privado, **Tirar também o acesso deste computador do cofre** vem marcado.

Sem repositório privado, a caixa não aparece, e a página diz: "Sem repositório do cofre, não há acesso a tirar de outro lugar."

**A última chave.** Se nenhuma outra chave conferida abre o cofre, o EnvGuard não tira o acesso deste computador. **Remover tudo** só segue se você marcar **Quero remover mesmo assim e perder os segredos**. Para não perder nada, crie e confira antes a chave de recuperação.

![Aviso da última chave](img/237-ultima-chave.png)

**Um pedido só.** Com a caixa marcada, desinstalar e tirar o acesso viram **uma aprovação só**, na própria janela do EnvGuard: "Desinstalar o EnvGuard deste computador e tirar o acesso dele ao cofre". A página de aprovação mostra as duas ações, o final da chave deste computador e os arquivos do cofre que serão cifrados de novo sem ela. Ela pede sempre o código (ou a passkey, ou o login): o intervalo sem novo código não vale aqui. Depois de aprovada, o EnvGuard tira a chave dos arquivos, tira o nome do computador, envia ao repositório e só então remove o programa. **Negar e voltar** volta com "Nada foi removido; o EnvGuard continua instalado."

**Se o envio falhar, nada muda.** Se o repositório não responder, o EnvGuard desfaz a retirada neste computador e diz: "O acesso deste computador não foi tirado e nada foi removido: o repositório do cofre não respondeu. Confira a conexão e desinstale de novo." Se o repositório recebeu a retirada mas a resposta se perdeu, a retirada fica: "O acesso deste computador foi tirado, mas o EnvGuard não foi removido; desinstale de novo para terminar."

**Projetos que ainda usam o EnvGuard.** A página lista os projetos com hook de pre-commit, com **Remover hook**, e os scripts do `package.json` que chamam `envguard run --`, para você tirar (o EnvGuard não edita o `package.json`). "O hook impede o commit de um .env por engano; sem ele, essa proteção sai." Com dois ou mais projetos com hook, **Remover todos os hooks** tira todos de uma vez, sem aprovação: "3 hooks removidos." e, se algum falhar, "Não foi possível: <pasta>: <motivo>". Só sai o hook do EnvGuard; o de outra ferramenta fica. "Remover tudo" também tira o hook do EnvGuard dos projetos que a auditoria cita.

**Fica com você.** O repositório do cofre é apagado por você, no GitHub (ou onde ele estiver). No Windows com WSL, a página lembra o outro lado: "O EnvGuard do Windows continua instalado e com acesso ao cofre. Para tirar o acesso dele, desinstale por lá, ou use Cofre → Tirar acesso aqui."

No fim, a janela diz o que saiu e **fecha sozinha em 10 segundos** (ou em **Fechar agora**). No Windows, o que a própria janela usa (os programas em uso e a pasta da janela) sai logo depois que ela fecha. Se algo não puder ser removido, a janela diz "Quase tudo saiu", lista o que falta e fica aberta até você fechar. O caminho manual está em [Instalação e desinstalação](../instalacao.md#desinstalação).

![Desinstalado](img/202-desinstalado.png)

![Quase tudo saiu](img/203-desinstalado-com-sobra.png)

**Antes de configurar.** Instalou e desistiu? Na primeira tela da configuração, use **Desinstalar**. Sai só o programa, com um clique e sem aprovação. Se houver um cofre ou uma auditoria de uma instalação anterior, eles ficam, e a tela diz onde.

![Desinstalar antes de configurar](img/204-desinstalar-antes.png)

## 16. Auditoria

**UC-28 · Consultar a auditoria.** A página **Auditoria** mostra cada operação deste computador, da mais recente para a mais antiga: pedidos, aprovações, negações, expirações, execuções, edições, cópias baixadas, exclusões, trocas de ambiente, de projetos e de configuração. Ela confere a cadeia de hashes ("Auditoria íntegra: N eventos, cadeia de hashes conferida."). Busca e filtro por tipo de evento estão no topo; **Detalhes** abre os campos de cada evento (numa edição, os nomes das variáveis alteradas); as listas aparecem separadas por vírgula. Nunca há valores.

O resumo nomeia o projeto pelo nome atual ("editar · loja-api · .env.enc", "protegido: pagamentos · .env.enc"). A mudança do intervalo aparece como "sem novo código por 15 minutos" ou "novo código a cada pedido", juntar projetos, como "novo-a juntado a painel-web · 1 arquivo movido" (no `envguard log`, "projetos: novo-a juntado a painel-web"), e a exportação de um arquivo pelo editor, como "exportar · loja-api · .env.enc". Os detalhes do juntar usam rótulos ("projeto juntado (nome)", "movidos de"), sem os nomes internos dos campos. Pedidos com lista de arquivos (excluir, dar e tirar acesso) não quebram mais a conferência da cadeia. Conectar o repositório aparece no resumo como "conectar o repositório do cofre", e não só como "configuração". Uma operação cancelada aparece com o motivo "cancelada no EnvGuard" (**Cancelar essa operação**) ou "cancelada no terminal" (Ctrl+C), nunca "context canceled". Nos detalhes, o organizar diz "somado a um arquivo com o mesmo nome: sim/não" e a sincronização, "alterações dos dois lados combinadas: sim/não"; antes os dois diziam "juntado", que se confundia com Juntar projetos.

Se outro processo do EnvGuard estiver gravando na auditoria por mais de 10 segundos (raro: o EnvGuard e um `envguard run` ao mesmo tempo esperam um pelo outro), o terminal diz "a auditoria está ocupada por outro processo do EnvGuard; tente de novo" e a operação é cancelada. Rode de novo.

![Auditoria](img/100-auditoria.png)

![Detalhes de um evento](img/101-auditoria-detalhes.png)

![Filtrada por negado](img/102-auditoria-filtro.png)

No Windows, uma cópia pode ir para o Visualizador de Eventos: `envguard eventlog install`, uma vez, como administrador.

## 17. Linha de comando

```
$ envguard help
EnvGuard — segredos do .env cifrados num cofre local e liberados só com a sua aprovação.

Uso:
  envguard                     abre o EnvGuard (ou a configuração, na primeira vez)
  envguard run [ambiente] -- <cmd>
                              pede aprovação e roda o comando com os segredos
  envguard run <projeto>[/aplicação][:ambiente] -- <cmd>
                              o mesmo, de qualquer pasta, pelo nome do projeto
  envguard init                abre "Proteger uma pasta" no EnvGuard, para a pasta atual
  envguard edit [ambiente]    abre o editor visual dos valores, após aprovação

Repositório e CI:
  check         confere se nenhum segredo em texto puro vai para o git
  hook          instala o hook de pre-commit que roda o check

Outros:
  eventlog      registra o EnvGuard no Event Log (Windows, como administrador)
  version       mostra a versão
  help          mostra esta ajuda, ou a de um comando

Configuração, cofre, outros computadores, recuperação, auditoria, atualização
e desinstalação ficam no EnvGuard.

Exemplos:
  envguard run dev -- nest start --watch
  envguard run -- npm run start:dev
  envguard run -f .env.test.enc -- npm test

Detalhes de um comando: envguard help <comando>
Documentação: https://github.com/americofreitasjr/envguard#readme
```

`--version` e `-v` valem como `version`. Uma opção desconhecida responde "erro: opção desconhecida: --x" e mostra a ajuda do comando. Um comando desconhecido responde só duas linhas, "erro: comando desconhecido: x" e "Ajuda: envguard help".

**UC-29 · Barrar `.env` em commits.** O hook de pre-commit, instalado ao proteger um projeto com git (ou com `envguard hook`), roda `envguard check` e bloqueia o commit de um `.env` em texto puro:

```
$ git add -f .env.local && git commit -m teste
AVISO: arquivo .env.local em texto puro existe no diretório
ERRO: arquivo .env rastreado pelo git: .env.local
```

`envguard check`, sozinho, serve para a CI e responde `OK` quando está tudo certo.

**Comandos que mudaram de lugar.** `config`, `recipients`, `recovery`, `vault`, `log` e `encrypt` ainda funcionam no terminal, mas avisam que vão sair e indicam o lugar no EnvGuard:

```
$ envguard log
aviso: envguard log sai do terminal numa próxima versão; use o EnvGuard (envguard) → Auditoria.
```

## 18. O que não foi coberto

- **Login Google:** aparece nas telas, mas não foi usado; o fluxo é o mesmo, com o login no lugar do código.
- **Atualizar e Desinstalar pelo EnvGuard:** o binário de teste não estava instalado no lugar padrão.
- **Windows:** o atalho do menu Iniciar, o `envguardw.exe` sem terminal, os avisos e o Event Log não foram testados neste ambiente (Linux).
- **WSL com Windows:** a tela "Usar o mesmo cofre do Windows" foi gerada pelo programa com dados de teste.
- **Avisos de aprovação (UC-33):** sem telas; o clique no aviso e o Linux com área de trabalho não foram testados.
- **Passkey (UC-34):** telas feitas com uma passkey simulada no navegador; cadastro e aprovação reais (Windows Hello, celular, chave física, Touch ID) ficam para o teste manual com o autor.
- **Exportação em texto puro:** a tela foi conferida, mas o download não foi feito.
- **Migração para o registro (UC-35):** a tela foi gerada pelo programa com dados de teste.
- **Mover** um `.env.enc` antigo da pasta do projeto para o cofre e o `init --no-cofre`.
- **Sem tela ainda:** o código já usado, **Mais 10 minutos** no editor, o envio de um `.age` baixado, a página de **Fechar o EnvGuard**, a espera do acesso no WSL e a caixa de juntar um `.env` antigo. **Criar repositório privado no GitHub** foi fotografado, mas o `gh` real não foi testado.
- **Instalador e PATH:** a pergunta do `install.sh` não foi testada num terminal real neste ambiente.

- **Telas de 28/12/2026 (v0.7.0):** 90 imagens refeitas de uma vez. As que ficaram são de 22 a 28/12/2026 e já têm o menu e as palavras de hoje; algumas do celular e do editor não mudaram desde então. As de **Novo ambiente** (UC-54) e as da aba **Variáveis** foram feitas depois, no mesmo dia, assim como as de aplicações e de arquivos seguros. As de Projetos, de Segredos e da página do projeto são de 29/12/2026 (doc 06 §66). As das chaves SSH e a da lista de projetos são de 30/12/2026 (doc 06 §68 e §69).

## 19. Achados do teste

### Teste de 16/12/2026

Pontos encontrados durante o primeiro teste. Nenhum expõe valores. Todos foram corrigidos depois do teste ([doc 06 §17](../spec/06-experiencia-de-uso.md#17-correções-do-teste-do-manual-16122026)): os de gravidade alta na v0.4.1, os outros em seguida. A descrição abaixo é a do comportamento encontrado no teste.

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

### Telas refeitas em 19/12/2026

Pontos vistos ao refazer as telas. Nenhum expõe valores. B1 a B8 foram corrigidos na quarta rodada de correções (19/12/2026) e conferidos ao refazer as telas 14, 61, 63, 84, 101, 110, 111, 126, 129 e 172. B9 e B10 foram corrigidos no reteste final (19/12/2026); as telas 70, 71, 74, 85, 100, 102, 110, 113, 140 e 142 foram refeitas depois dele, já com as palavras do método configurado. A descrição é a do comportamento encontrado.

| # | Onde | O que acontece |
|---|---|---|
| B1 · corrigido | Proteger um projeto → resultado | A mensagem de "Feito" termina com "aviso: as opções do envguard init saem numa próxima versão; rode envguard init e confirme no EnvGuard.", um aviso do terminal que não cabe no EnvGuard (tela 14). |
| B2 · corrigido | Renomear | Ao renomear `site` para `site-institucional`, o aviso diz "site-institucional agora se chama site-institucional." |
| B3 · corrigido | Aprovações de dar e tirar acesso, remover do cofre, excluir e recuperar | A lista de arquivos usa o caminho no cofre ("site · .env.enc", "a-organizar · dev-2.env.enc") em vez do nome do projeto depois de renomeado e de "A organizar" (telas 63, 84, 126, 129). |
| B4 · corrigido | Cofre do computador novo, antes de receber acesso | A lista de computadores com acesso mostra a chave de recuperação como "Sem nome", com **Tirar acesso** (como o A3). Depois de sincronizar, ela some. |
| B5 · corrigido | Aprovação de `run` | A linha **Pasta** passou a mostrar o nome da instalação ("NOTE-ANA · Linux") em vez do nome do setup ("Notebook da Ana") depois de conectar o repositório e de outro computador entrar no cofre (telas 112, 146 e 147). |
| B6 · corrigido | Terminal da recuperação | Um arquivo de "A organizar" aparece com o caminho completo no cofre: "/home/ana/.local/share/envguard/cofre/a-organizar/dev-2.env.enc: acesso atualizado (4 chaves com acesso)". |
| B7 · corrigido | Auditoria | O resumo da mudança do intervalo para zero diz "reautenticar depois de a cada pedido". |
| B8 · corrigido | Excluir vários | O contador "Marcados:" ficou vazio com três arquivos marcados no teste sem interface. |
| B9 · corrigido | Cofre do computador novo, antes de receber acesso | Se o primeiro computador conectou o repositório e o segundo foi configurado sem que o EnvGuard do primeiro fosse reaberta, o repositório ainda não registra a chave de recuperação: o computador novo a mostra como "Sem nome", com **Tirar acesso**. Some depois que o primeiro computador reabre o EnvGuard ou dá acesso. |
| B10 · corrigido | Auditoria | Depois de um pedido com lista de arquivos (excluir, dar ou tirar acesso), a página mostra "Auditoria inválida: linha N: hash não confere (evento alterado)". O pedido grava os arquivos com o novo campo do nome do projeto, e a conferência da cadeia, ao ler a linha de novo, monta o evento com os campos em outra ordem. Nada foi alterado de fato. |

## 20. Chaves SSH

**Segredos → Chaves SSH** guarda no cofre as chaves que você usa para entrar em outros computadores. A chave privada nunca aparece na tela, e cada conexão pede a sua aprovação. Precisa do OpenSSH 8.9 ou mais novo.

Cada chave diz em quais projetos ela está (UC-53). Em cada servidor, o comando fica ao lado, com um botão, que é sempre o próximo passo:

| Botão | Quando aparece |
|---|---|
| **Copiar** | A conexão já funcionou |
| **Testar** | O servidor ainda não conectou com esta chave |
| **Instalar** | A chave ainda não está no servidor |
| **Continuar** | Uma troca de chave parou no meio. Até terminar, ele entra com a de antes |
| **Escolher** | O servidor está sem chave |

O resto fica no **⋯** da chave e no de cada servidor. **Renomear** a chave muda só o nome no EnvGuard.

![Chaves SSH](img/247-ssh.png)

**UC-40 · Criar uma chave.** **Nova** (ou **Criar uma chave**, quando ainda não há nenhuma), dê um nome e confirme. Ela nasce cifrada no cofre e não vira arquivo. Em seguida, abre **Levar aos servidores** (UC-43); **Agora não** deixa para depois.

![Criar uma chave](img/181-ssh-criar.png)

**UC-41 · Trazer uma chave que já uso.** Em **Trazer**, escolha uma da pasta `.ssh`, ou use **Outro arquivo…**, e informe a senha dela, se tiver. O arquivo continua lá, com o selo **Ainda em arquivo**. **Apagar o arquivo…** pede a sua aprovação e só apaga depois de conferir que a cópia do cofre abre e é igual. Sem o arquivo, o git, o scp e o VS Code deixam de achar a chave, também no GitHub. O EnvGuard recusa apagar a chave que o repositório do cofre usa.

**UC-42 · Adicionar um servidor.** Em **Adicionar servidor**, no **⋯** da chave, preencha nome, endereço, porta e usuário, ou clique numa sugestão do seu `~/.ssh/config`. A tela seguinte mostra a identificação do servidor: se este computador ainda não o conhece, compare com a que o provedor informa. Se o servidor já está no cofre, o EnvGuard diz com que nome e segue com ele.

![Conferir o servidor](img/182-ssh-conferir.png)

**UC-43 · Levar a chave aos servidores.** **Levar aos servidores** é o botão principal da chave e abre sozinho depois de criar ou trazer uma. É igual em **Segredos** e na página do projeto, onde os servidores do projeto vêm primeiro.

1. **Escolher.** Marque os servidores, até 20: os do EnvGuard e os do seu `~/.ssh/config`. A chave com que você entra hoje já vem escolhida; troque se não for ela.

   ![Escolher os servidores](img/183-ssh-instalar.png)

2. **Conferir.** Compare a identificação dos servidores que este computador ainda não conhece e marque **Conferi** em cada um. Se a chave de hoje é um arquivo com senha, informe-a aqui, uma vez. Se ela está em algum projeto e a nova não, a tela oferece anexar a nova também.

   ![Conferir os servidores](img/305-ssh-levar-conferir.png)

   Uma aprovação vale para todos e mostra cada servidor, com o endereço, a identificação e a chave de entrada.

   ![Aprovar a instalação](img/308-ssh-aprovar-instalar.png)

3. **Resultado.** O EnvGuard entra com a chave de hoje, inclui a nova e testa. O servidor só passa a usar a nova se o teste der certo. Se um falhar, os outros seguem, e **Tentar de novo** vale só para ele.

   ![Resultado](img/306-ssh-levar-resultado.png)

**Se você entra com senha, ou se o servidor é Windows,** use **Entro com senha, ou é Windows…**: a tela mostra a chave pública e onde colar. Depois, **Já incluí: testar**.

**Trocar a chave de um servidor** fica no **⋯** dele e segue os mesmos passos. Se a troca parar no meio, o **⋯** tem **Já incluí a chave no servidor** e **Cancelar a troca**.

**Tirar chaves.** Instalar não remove nenhuma chave. **Tirar as antigas…**, no resultado, ou **Tirar uma chave deste servidor**, no **⋯** dele, pede outra aprovação e apaga só a linha da chave marcada. O `scp`, o `git`, o VS Code e os outros computadores que usam essa chave deixam de entrar. O EnvGuard recusa tirar uma chave se nenhuma outra do cofre já entrou naquele servidor.

![Tirar chaves dos servidores](img/307-ssh-tirar.png)

**Excluir a chave** não apaga os servidores: eles ficam em **Servidores sem chave**, até você escolher outra.

**UC-44 · Conectar.** No terminal:

```bash
envguard ssh servidor-prod
envguard ssh servidor-prod docker ps
```

A aprovação mostra o servidor, a chave e o comando. Sem comando, a sessão é aberta, e quem pediu pode rodar qualquer coisa até ela fechar. `envguard ssh` sozinho busca as novidades do cofre e lista os servidores, também os cadastrados em outro computador ou no Windows. Na pasta de um projeto, os dele vêm primeiro.

![Aprovar uma conexão](img/184-ssh-aprovar.png)

**UC-57 · Passar por outro servidor e abrir túneis.** Em **Adicionar servidor**, no ⋯ da chave, ou em **Editar**, no ⋯ do servidor, abra **Mais opções**:

| Na tela | No `ssh` | Para quê |
|---|---|---|
| **Passar por outro servidor** | `ProxyJump` | O servidor só é alcançado por outro, já cadastrado aqui. Até 3 no caminho |
| **Trazer uma porta do servidor** | `LocalForward` | Usar neste computador algo que só o servidor vê, como um banco. Até 10 |
| **Proxy pelo servidor** | `DynamicForward` | Navegar pela rede do servidor |
| **Manter a conexão ativa** | `ServerAliveInterval` | Conexões que caem quando ficam paradas |

![Mais opções do servidor](img/301-ssh-opcoes.png)

Se a sugestão do seu `~/.ssh/config` passa por um servidor que ainda não está aqui, o EnvGuard pede para cadastrá-lo primeiro e depois volta.

![Cadastrar primeiro o servidor do caminho](img/302-ssh-caminho.png)

Atrás de outro servidor, **Continuar** pede a sua aprovação: o EnvGuard entra no do caminho para ler a identificação. Não pede se este computador já conhece o destino.

![Lista com o caminho e as portas](img/303-ssh-lista-caminho.png)

```bash
envguard ssh banco
envguard ssh --tunel banco
```

O primeiro abre o terminal e as portas. O segundo abre só as portas, até Ctrl+C. Com um comando (`envguard ssh banco uptime`), as portas não abrem. Uma aprovação vale para o caminho inteiro e mostra cada servidor, cada chave e cada porta.

![Aprovar um túnel](img/304-ssh-aprovar-tunel.png)

- As portas só funcionam neste computador, mas qualquer programa dele pode usá-las enquanto a conexão estiver aberta.
- Porta já em uso: a sessão abre sem ela e avisa; com `--tunel`, o comando para antes da aprovação.
- Um servidor usado como caminho não pode ser removido. A mensagem diz quem depende dele.
- Depois de usar **Mais opções** ou **Levar aos servidores**, atualize o EnvGuard nos seus outros computadores: a versão anterior deixa de abrir as chaves SSH.

**Se a identificação do servidor mudar**, a conexão para antes da aprovação. Atrás de outro servidor, para ao conectar, sem entrar nele. Use **Conferir a identificação**, no ⋯ do servidor, e aceite só se você sabe por que mudou, por exemplo, porque o servidor foi reinstalado.

**Em outro computador**, as chaves e os servidores vêm com o cofre. A primeira aprovação avisa que o servidor foi cadastrado em outro computador.

**Ainda não funciona com** git, scp, rsync e VS Code.

## 21. Atalho eg

`eg` faz o mesmo que `envguard` (`eg run dev -- npm start`). O instalador só o cria se o nome estiver livre e avisa quando não está. Na instalação de teste, o atalho é `eg-rc`. Desinstalar tira só o atalho do EnvGuard. Homebrew e Scoop ainda não criam o atalho.

## 22. Trocar todas as chaves

**UC-48 · Trocar todas as chaves depois de uma invasão.** Em **Segredos → Mais ações → Trocar todas as chaves**, escolha os projetos e aprove uma vez. Se o computador foi invadido, faça isto em outro, limpo: num invadido, quem invadiu vê também as chaves novas.

![Escolher os projetos](img/225-trocar-comecar.png)

A lista traz todas as variáveis. O EnvGuard não adivinha qual é segredo: em cada linha, você escolhe.

- **Gerar** cria uma nova no formato da antiga e mostra as duas lado a lado. Num endereço de banco, só a senha muda.
- **Colar** guarda a que você criou no serviço.
- **Não trocar** deixa como está.

Depois, troque no serviço e marque a caixa. **Só então a nova vale**, em todos os projetos daquela linha. **Voltar à antiga** desfaz. Só apague a antiga no serviço quando o projeto estiver funcionando com a nova.

![O roteiro](img/226-trocar-roteiro.png)

**Continuar depois** guarda tudo, cifrado, neste computador, e o EnvGuard oferece **Continuar** na próxima vez. Sem uso, a página fecha sozinha em 30 minutos, e nada se perde. O roteiro não aparece em outro computador.

![Continuar um roteiro](img/227-trocar-continuar.png)

Com todas marcadas, a conferência geral mostra primeiro as que você não trocou. Marque **Conferi todas as chaves** e **Concluir**.

![Conferência geral](img/228-trocar-conferir.png)

No fim, o EnvGuard lembra o que não fica nos projetos: tirar o acesso do computador invadido, criar outra chave de recuperação e trocar as chaves SSH. Reinicie os programas que estiverem rodando.

![O que falta no fim](img/229-trocar-fim.png)

**Encerrar** antes do fim lista o que não foi conferido. O que você já marcou continua valendo; as novas não marcadas são apagadas.

![Encerrar antes do fim](img/230-trocar-encerrar.png)

## 23. Arquivos seguros

**Segredos → Arquivos seguros** guarda certificados, chaves de serviço, keystores e qualquer outro arquivo de até 10 MB, cifrado no cofre. O EnvGuard não abre nem mostra o conteúdo. O nome, o tamanho e a data ficam visíveis.

![A aba Arquivos seguros](img/255-seguros.png)

**UC-55 · Guardar um arquivo seguro.** Em **Enviar** (ou **Enviar arquivo seguro**, quando ainda não há nenhum), arraste ou escolha um ou vários. Marque os projetos que os usam, se quiser; dá para fazer isso depois. Na página de um projeto, eles já ficam nele. Não pede aprovação.

![Enviar arquivo seguro](img/256-seguro-enviar.png)

No fim, **Apagar** tira o original de Downloads, se ele ainda estiver lá com o mesmo conteúdo. Um arquivo vazio ou acima do limite é recusado com o motivo, e os outros são guardados. Um nome que já existe ganha um número.

![Arquivos guardados](img/257-seguro-enviado.png)

**UC-56 · Baixar, substituir ou excluir.** Os três pedem a autenticação completa, mesmo dentro do intervalo sem novo código.

- **Baixar** entrega o arquivo ao navegador, uma vez por aprovação. Ele vai **aberto** para Downloads: apague depois de usar, porque um programa ou agente de IA neste computador consegue ler o que está lá.
- **Substituir** (no ⋯) troca o conteúdo e mantém o nome e os projetos.
- **Excluir do cofre** (no ⋯) tira o arquivo do cofre e de todos os projetos.

As versões anteriores ficam no histórico do cofre. Por isso, trocar muitas vezes um arquivo grande faz o cofre crescer.

![Baixar, depois da aprovação](img/258-seguro-baixar.png)

![O aviso depois de baixar](img/259-seguro-baixado.png)

**Renomear** e **Projetos deste arquivo** ficam no ⋯ e não pedem aprovação. Um arquivo pode estar em vários projetos. Anexar só organiza e não dá acesso a ninguém.

![Projetos de um arquivo](img/260-seguro-projetos.png)

- Dar e tirar acesso de um computador, a chave de recuperação e **Perdi meu computador** valem também para eles.
- Eles não vão em **Baixar uma cópia**: baixe um por um.
- O EnvGuard não entrega o arquivo direto a um comando. Isso exigiria gravá-lo aberto no disco.
- Computadores com uma versão anterior do EnvGuard não leem os projetos do cofre depois do primeiro arquivo seguro: atualize-os antes.
