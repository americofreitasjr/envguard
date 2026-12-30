# Guia de uso

Passo a passo com imagens de cada tela e todos os casos de uso: [Manual funcional](manual/README.md).

Tudo o que não é rodar um comando acontece no **EnvGuard**: rode `envguard` num terminal fora do agente de IA. Ele abre numa janela própria e se encerra quando você a fecha. Sem a janela própria, abre no navegador e se encerra depois de 30 minutos, com aviso dois minutos antes. Rodar `envguard` de novo, com o EnvGuard aberto, só o traz de volta.

No Windows, o atalho **EnvGuard** do Menu Iniciar faz o mesmo. Usa Windows e WSL? Configure no Windows e responda **Usar também no WSL?** no Início: ele instala e configura o WSL com uma aprovação.

## O que pede aprovação

Pedem a sua aprovação, pelo celular, com a passkey, com o código do app autenticador ou com o login:

- usar os segredos (`run`) e editar (`edit`);
- dar e tirar acesso de um computador, conectar o repositório do cofre, remover um projeto do cofre;
- mudar o método, as contas ou o intervalo sem novo código; criar a chave de recuperação;
- baixar uma cópia, baixar, substituir ou excluir um arquivo seguro, excluir arquivos e desinstalar;
- conectar por SSH.

Não pedem: proteger uma pasta, criar ou enviar arquivos (cifrar não revela nada), organizar projetos, sincronizar o cofre e atualizar (só entra uma versão mais nova e assinada pelo projeto).

## Início

A primeira página é uma lista do que falta, com o pendente primeiro: configuração, chave de recuperação, cópia do cofre fora deste computador, arquivos que este computador não abre, `.env` em texto puro esquecido em algum projeto. Quando está tudo certo, ela diz isso.

## Projetos

A lista tem uma linha por projeto, com o estado e, quando algo depende de você, o botão que resolve. **Abrir** leva à página do projeto, com o comando para copiar e os ambientes.

- **Novo** (**Projetos**): dê um nome ao projeto. Na página do projeto, crie ou anexe os arquivos de variáveis, os arquivos seguros e as chaves SSH que ele usa.
- **Aplicação, ambiente e pasta** (⋯ de cada arquivo): num projeto com mais de um programa, diga qual usa o arquivo (`api`, `site`) e a pasta dele neste computador. Dentro dela, o comando não precisa do nome do projeto. Só o mesmo par de aplicação e ambiente não se repete.
- **Novo** (página do projeto ou **Segredos → Variáveis**): começa um ambiente do zero, sem escrever um `.env` antes. Diga o ambiente, escreva as variáveis no editor e clique em **Criar**. Se o projeto já tem outro ambiente, dá para começar com os mesmos nomes, sem os valores. Não pede aprovação.
- **Enviar** (página do projeto ou **Segredos → Variáveis**): escolha (ou arraste) até 20 arquivos de até 256 KB. Cada um é cifrado na hora e guardado no cofre com o nome original (`dev.env` vira `dev.env.enc`). Confira o **ambiente** (sugerido pelo nome: `dev`, `hml`, `prd`…) e, no fim, coloque num projeto, crie um ou deixe para depois. Apague os originais.
- **Anexar a um projeto:** em **Segredos → Variáveis → Sem projeto**, marque os arquivos. Nada é decifrado. Dá também para editar os valores sem escolher um projeto. Se o projeto já tiver um arquivo com o mesmo nome, você escolhe entre guardar com outro nome e juntar.
- **Proteger uma pasta** (**Segredos → Mais ações**, ou `envguard init` dentro dela): o EnvGuard mostra o plano (variáveis que serão cifradas, `.env` que será apagado, `.gitignore`, hook de pre-commit) e você confirma. Sem `.env`, ele oferece começar do `.env.example` ou do zero. Não lembra onde está? O mesmo modal procura.
- **De qualquer pasta:** `envguard run loja -- npm start` usa o ambiente padrão do projeto Loja; `envguard run loja:prd -- npm start` diz o ambiente, e `envguard run loja/api:prd -- npm start`, também a aplicação.
- **Editar valores:** abre o editor visual depois da aprovação. Pelo terminal: `envguard edit`. O ícone de dado gera um valor forte.
- **Herdar variáveis de…** (**Mais ações** do projeto): cada ambiente recebe também as variáveis do ambiente de mesmo nome de outro projeto, só para leitura. Bom para as comuns, que você passa a trocar num lugar só. Se os dois têm a mesma variável, vale a do próprio projeto.
- **Trocar todas as chaves** (**Segredos → Mais ações**): um roteiro com todas as variáveis dos projetos, para depois de uma invasão. Em cada uma, você escolhe **Gerar**, **Colar** ou **Não trocar**, troca no serviço e marca a caixa; só então a nova vale. Dá para parar e continuar depois, no mesmo computador.
- **⋯ de cada arquivo:** copiar o comando, usar como ambiente padrão, mudar a aplicação, o ambiente e a pasta, renomear, baixar uma cópia, tirar do projeto e excluir do cofre. Mudar a aplicação, o ambiente ou a pasta não pede aprovação e fica na auditoria.
- **Baixar uma cópia:** de um ambiente, de um projeto ou de vários (**Segredos → Mais ações**). Depois da aprovação, escolha o formato. **Cifrado com senha** (padrão) gera um `.age` que abre com `age -d arquivo.zip.age > arquivo.zip`. **Texto puro** exige marcar o alerta; apague o arquivo assim que terminar. A CLI monta o arquivo na memória e não grava nada.
- **Excluir:** um arquivo, pelo ⋯; vários, em **Segredos → Mais ações** (nada vem marcado, e você digita "excluir N"). Pede autenticação completa. Do cofre, os arquivos saem com um commit e as versões anteriores ficam no histórico; da pasta do projeto, só voltam se estiverem no git.

### Arquivos seguros

**Arquivos seguros**, em **Segredos** e na página do projeto, guarda certificados, chaves de serviço e qualquer outro arquivo de até 10 MB, cifrado no cofre.

- **Enviar** não pede aprovação. No fim, apague o original de Downloads.
- **Baixar** pede a autenticação completa e entrega o arquivo aberto em Downloads. Apague depois de usar: um programa ou agente de IA consegue ler o que está lá.
- **⋯:** renomear, escolher os projetos do arquivo (só organiza), substituir e excluir do cofre. As versões anteriores ficam no histórico do cofre; trocar muitas vezes um arquivo grande faz o cofre crescer.
- Eles não vão em **Baixar uma cópia** nem chegam a um comando.

### Arquivos por ambiente

`envguard run dev -- nest start --watch` usa o arquivo do ambiente `dev`, seja qual for o nome dele; `envguard edit dev` abre esse arquivo no editor. Sem dizer o ambiente, vale o ambiente padrão do projeto; sem um marcado, o `.env.enc`; se ele não existir, o erro lista os ambientes (o EnvGuard nunca escolhe sozinho). A página de aprovação mostra o arquivo e o ambiente usados. `envguard run -f .env.test.enc -- npm test` escolhe pelo nome. Veja o [guia para Node.js](node.md).

## Cofre

O cofre é uma pasta sua que é um repositório git: `%LOCALAPPDATA%\envguard\cofre` no Windows, `~/.local/share/envguard/cofre` no Linux e WSL, `~/Library/Application Support/envguard/cofre` no macOS. Cada projeto fica num caminho derivado do remote git dele (`github.com/voce/api/.env.enc`), igual em qualquer computador; um projeto sem remote fica em `local/<nome>`, e você escolhe a pasta dele em cada computador.

- **Repositório privado:** em **Cofre → Conectar repositório**. Cada mudança vira um commit (só a operação e o caminho, nunca nomes ou valores) e é enviada; o EnvGuard sincroniza ao abrir. Sem repositório, perder o computador leva os arquivos junto.
- **Conflito:** se a mesma variável mudou em dois computadores, a sincronização para e mostra o arquivo e a variável, sem valores. Escolha o lado na página Cofre.
- **Mover para o cofre:** um `.env.enc` antigo dentro do projeto continua valendo e tem precedência; o ⋯ dele na página do projeto o leva para o cofre.
- **Excluir o projeto do cofre:** para um projeto encerrado, em **Mais ações** do projeto. Baixe uma cópia antes, se ainda precisar dos valores.

## Chaves SSH

Em **Segredos → Chaves SSH**, ou na página do projeto, **Nova** cria uma chave que já nasce no cofre e **Trazer** guarda uma que você já usa. **Levar aos servidores** instala e testa a chave em vários servidores de uma vez, os do EnvGuard e os do seu `~/.ssh/config`, com uma aprovação. Depois, conecte com `envguard ssh <servidor>`: cada conexão pede a sua aprovação. Servidores atrás de outro, portas e túneis ficam em **Mais opções**. Detalhes no [manual](manual/README.md#20-chaves-ssh).

## Outro computador

1. No computador novo, rode `envguard` e escolha **Já uso o EnvGuard em outro computador**, com o endereço do repositório do cofre.
2. No computador antigo, abra o EnvGuard → **Cofre → Dar acesso a outro computador**, cole a chave que o novo mostrou e aprove. Confira o começo e o fim da chave na aprovação: só autorize se você acabou de colá-la.
3. No novo, **Sincronizar**.

**Tirar acesso** (computador vendido ou perdido): na lista de computadores com acesso. Ele deixa de abrir as próximas versões, mas os valores que já passaram por ele podem ter sido copiados: troque as credenciais na origem.

Não copie a chave de um computador para outro: ela sairia da proteção e você não conseguiria tirar o acesso de só uma das cópias.

## Recuperação

No último passo da configuração, você escolhe onde guardar a chave de recuperação: um pendrive (o recomendado), uma pasta do Google Drive ou do OneDrive, Downloads ou outra pasta. O nome do arquivo diz a versão, o computador, a data e a hora. O Início avisa enquanto ela estiver ao alcance do computador e só diz "guardada" depois que você a confere. Em **Configuração → Recuperação** você confere a chave, muda de lugar, cria outra ou a inclui nos arquivos que ainda não a têm. Ao criar outra, a anterior continua abrindo o cofre até você conferir a nova e escolher **Fechar a chave anterior**. Se a anterior vazou, faça isso logo.

**Perdi meu computador:** num computador novo, rode `envguard` e escolha **Perdi meu computador**, com o endereço do repositório e o caminho da chave de recuperação. Uma aprovação abre o cofre neste computador; por padrão, uma chave de recuperação nova é criada em seguida, porque a usada passou por um computador novo. Confira a nova e feche a anterior. Depois, tire o acesso do computador perdido.

## Configuração

- **Sem novo código por:** depois de um código ou login, `run` e `edit` pedem só o clique, por até 8 horas. O padrão é a cada pedido. Nesse intervalo, um agente que controle o navegador consegue clicar em Autorizar. Nunca vale para dar acesso, exportar ou mudar a configuração.
- **Versão:** o EnvGuard verifica atualização ao abrir e a cada 6 horas (pode ser desligado; a consulta revela ao GitHub o seu IP). **Atualizar** não pede aprovação: confere a assinatura do EnvGuard antes de trocar o programa e abre a versão nova na mesma janela. A versão anterior fica como `envguard.old`.
- **Desinstalar:** veja [Instalação e desinstalação](instalacao.md#desinstalação).

## Auditoria

A página **Auditoria** mostra cada pedido, aprovado ou negado, com busca e filtros, e confere a integridade da cadeia. No Windows, uma cópia pode ir para o Visualizador de Eventos: `envguard eventlog install`, uma vez, como administrador.
