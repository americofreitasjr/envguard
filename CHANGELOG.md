# Notas de versão

Cada versão publicada tem aqui a sua seção, no formato das notas de release do GitHub. O workflow de Release copia a seção da tag para a página do release e **não publica** se ela faltar. Como escrever: `.claude/skills/release/SKILL.md`.

## v0.7.0 — em preparação

### O que mudou

#### Novidades
* **Projetos e Segredos no menu, com as mesmas abas.** **Segredos** mostra tudo o que está no cofre em Variáveis, Arquivos seguros e Chaves SSH. A página de um projeto tem as mesmas abas, com as mesmas ações, só do que é dele: o que você cria, traz ou envia ali já fica nele, e você volta para lá no fim (doc 06 §66).
* **Um projeto não precisa de pasta.** Ele tem um nome, e a pasta é opcional. Envie quantos arquivos quiser e, no fim, coloque num projeto, crie um ou deixe para depois. Na página do projeto, anexe os arquivos e as chaves SSH que ele usa (doc 06 §59).
* **Começar um ambiente do zero.** **Novo**, na página do projeto ou na aba **Variáveis**, abre o editor sem precisar de um `.env` antes. Dá para começar em branco ou com os nomes de outro ambiente do projeto, sem os valores. O arquivo já nasce cifrado (doc 06 §60).
* **Site e API no mesmo projeto.** Cada arquivo de variáveis pode dizer a **aplicação** e ter a sua **pasta**. O projeto Loja pode ter `api · dev` e `site · dev`, e o comando é `envguard run dev -- npm start` na pasta de cada um, ou `envguard run loja/api:dev -- npm start` de qualquer lugar (doc 06 §61).
* **Arquivos seguros.** Guarde certificados, chaves de serviço e qualquer outro arquivo de até 10 MB, cifrado no cofre. Enviar não pede aprovação; baixar, substituir e excluir pedem (doc 06 §62).
* **SSH por outro servidor e com túneis.** Em **Mais opções** do servidor, escolha por qual outro ele passa (`ProxyJump`), quais portas trazer (`LocalForward`), um proxy (`DynamicForward`) e o intervalo para manter a conexão ativa. Uma aprovação libera o caminho inteiro. `envguard ssh --tunel banco` abre só as portas, e as sugestões do seu `~/.ssh/config` já vêm preenchidas (doc 06 §63).
* **Levar uma chave SSH a vários servidores.** Crie a chave, marque os servidores que você já usa, no EnvGuard ou no seu `~/.ssh/config`, e aprove uma vez: o EnvGuard instala e testa em cada um. Uma troca que parou no meio pode ser continuada ou cancelada, e excluir uma chave não apaga mais os servidores dela (doc 06 §69).
* **Excluir sem surpresa.** Antes de excluir um arquivo seguro ou uma chave SSH usada em outros projetos, a tela diz quais e oferece só tirar deste (doc 06 §66).
* **Página do projeto em abas.** Variáveis, Arquivos seguros e Chaves SSH ficam a um clique, com a quantidade de cada uma. Num projeto com muitos arquivos, as aplicações abrem e fecham, e há uma busca por aplicação, ambiente ou variável (doc 06 §65).
* **Botões mais curtos.** A aba já diz do que se trata: **Novo**, **Anexar** e **Enviar**. O nome inteiro aparece ao parar o mouse em cima.
* **A chave deste computador e o repositório ficam no Cofre.** Lá você copia a chave com **Copiar chave** e troca o endereço do repositório com **Trocar**. Os dois saíram da Configuração (doc 06 §71).
* **Editar um arquivo sem projeto**, direto na aba **Variáveis**.
* **Usar um projeto de qualquer pasta, pelo nome.** `envguard run loja -- npm start` usa o ambiente padrão da Loja, e `envguard run loja:prd -- npm start`, o prd. Também em `envguard edit`.
* **Trocar todas as chaves.** Um roteiro para depois de uma invasão, em **Segredos → Mais ações**. Ele lista todas as variáveis dos projetos, e você decide uma a uma: gerar, colar ou não trocar. A nova só vale quando você marca a caixa, e uma conferência geral fecha o roteiro. Dá para parar e continuar depois (doc 06 §57).
* **Quem tem acesso, com a sua aprovação.** Os seus segredos só são cifrados para as chaves que você aprovou. Se aparecer outra no cofre, o Início avisa, e você decide: tirar ou reconhecer. A aprovação mostra a chave inteira, quem entra, quem sai e quem continua (doc 06 §58).
* **Perdi meu computador** pergunta quais dos outros computadores ainda são seus. Os que você não marcar perdem o acesso na mesma aprovação.
* **Todo computador aprovado abre o cofre inteiro**, também os projetos novos. O que faltar aparece no Início, com **Completar o acesso**.
* **Trocar a chave de recuperação sem susto.** A anterior continua abrindo até você conferir a nova e escolher **Fechar a chave anterior** (doc 06 §58.8).
* **A última chave nunca é fechada.** Antes de tirar o acesso deste computador, o EnvGuard exige outra chave que já funcione.

#### Correções
* No Windows, os projetos e as chaves SSH podiam sumir da janela até fechar e abrir o EnvGuard, sem nada ter sido perdido no cofre. Se não for possível ler, a tela agora diz isso (doc 06 §64).
* O que era criado no Windows não aparecia no terminal do Ubuntu (WSL) nem nos outros computadores até abrir o EnvGuard neles. Agora `envguard ssh`, `run` e `edit` buscam as novidades quando não acham o nome.
* Um projeto novo não abria nos seus outros computadores, mesmo com acesso ao cofre.
* Depois de criar outra chave de recuperação, o outro computador mostrava a nova como um computador "Sem nome", com **Tirar acesso**. Agora ele sabe que ela é a de recuperação, e avisa enquanto a anterior ainda abrir o cofre (doc 06 §70).
* Num computador sem acesso, `envguard run` pedia a aprovação e só depois falhava, com um texto em inglês. Agora ele para antes e diz o motivo e o que fazer (doc 06 §70).
* **Segurança:** quem pudesse escrever no repositório do cofre, ou um programa do seu computador, podia acrescentar a própria chave à lista de um arquivo e receber o que fosse salvo depois. Agora essa chave não recebe nada (doc 06 §58).
* Criar uma chave de recuperação pelo terminal, ou com o cofre vazio, não pedia aprovação. Agora pede.
* Os cliques estavam lentos no Windows. As telas abrem até dez vezes mais rápido num cofre com muitos projetos (doc 06 §67).
* Na lista, um projeto só com chaves SSH parecia desprotegido, porque não tinha o selo "Protegido". O selo saiu: tudo o que está no cofre está protegido. A linha mostra o último uso e os avisos (doc 06 §68).
* Um projeto sem arquivos não podia ser excluído. Agora ele sai da lista, sem pedir aprovação (doc 06 §67).
* Um arquivo criado e logo depois movido ou excluído podia impedir o cofre de registrar as outras mudanças do mesmo momento.
* No envio de arquivos, "Projeto" pedia uma pasta e o erro aparecia embaixo de Ambiente. Agora cada erro fica no seu campo.
* Fechar o EnvGuard espera também a consulta às pastas dos projetos que estiver em andamento.

#### Atenção ao atualizar
* Depois que você anexar uma chave SSH a um projeto, usar uma aplicação ou guardar um arquivo seguro, os computadores com versão anterior não leem mais os projetos do cofre. Atualize todos antes.
* Depois que você usar **Mais opções** num servidor ou **Levar aos servidores**, os computadores com versão anterior não abrem mais as chaves SSH do cofre até atualizar.
* **Proteger um projeto** agora se chama **Proteger uma pasta** e fica em **Segredos → Mais ações**.
* **Atualize todos os seus computadores.** Os que ficarem na versão anterior continuam com a falha.
* Se você usa mais de um computador, cada um pede uma vez para **conferir quem tem acesso**. Até lá, editar e proteger ficam parados; usar os segredos continua normal.
* Se aparecer uma chave que você não reconhece, tire do cofre e troque na origem as senhas que a tela listar.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0

## v0.7.0-rc.11 — 31/12/2026

### O que mudou

#### Novidades
* **A chave deste computador fica no Cofre**, inteira, com **Copiar chave**, também quando este computador ainda não tem acesso ou ainda não há cofre (doc 06 §71).
* **O repositório é trocado no Cofre**, com **Trocar** (ou **Conectar**) ao lado do endereço. A Configuração só leva até lá.

#### Correções
* Depois de criar outra chave de recuperação, o outro computador mostrava a nova como um computador "Sem nome", com **Tirar acesso**. Agora ele sabe que ela é a de recuperação, e avisa enquanto a anterior ainda abrir o cofre (doc 06 §70).
* Num computador sem acesso, `envguard run` pedia a aprovação e só depois falhava, com um texto em inglês; `envguard edit` mandava conferir quem tem acesso, o que não resolvia. Agora os dois param antes e dizem o motivo e o que fazer (doc 06 §70).
* No Windows, com dois comandos ou janelas do EnvGuard ao mesmo tempo, ler ou gravar a configuração podia falhar com "acesso negado". Agora ele espera um pouco mais e tenta de novo (doc 06 §64).
* Quando outro computador tira o acesso deste, o Cofre e o Início dizem isso e quando foi, em vez de "ainda não lê".

#### Atenção ao atualizar
* Atualize todos os seus computadores. Num que ficar na versão anterior, a chave dele continua em **Configuração**, e uma chave de recuperação nova ainda pode aparecer como "Sem nome".

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.11

## v0.7.0-rc.9 — 30/12/2026

### O que mudou

#### Novidades
* **Levar uma chave SSH a vários servidores.** Crie a chave, marque os servidores que você já usa, no EnvGuard ou no seu `~/.ssh/config`, e aprove uma vez: o EnvGuard instala e testa em cada um. É igual em **Segredos** e na página do projeto (doc 06 §69).
* **Cada servidor mostra o próximo passo:** Instalar, Continuar, Testar, Copiar ou Escolher. Uma troca de chave que parou no meio pode ser continuada ou cancelada.
* **Tirar chaves dos servidores**, de vários de uma vez, com outra aprovação. O EnvGuard recusa se nenhuma outra chave do cofre já entrou ali, para você não ficar de fora.
* **Renomear uma chave** e trazer uma de **Outro arquivo…**, fora da pasta `.ssh`.
* `envguard ssh`, na pasta de um projeto, lista primeiro os servidores dele.

#### Correções
* Excluir uma chave no meio de uma troca apagava o servidor. Agora os servidores continuam na lista, até você escolher outra chave.
* Com a chave nova instalada e ainda não testada, `envguard ssh` entrava com a antiga sem dizer. Agora ele avisa.
* Depois de duas trocas seguidas, o EnvGuard esquecia a primeira chave, que continuava entrando no servidor.
* Servidores que estão em arquivos incluídos (`Include`) no `~/.ssh/config` não apareciam.

#### Atenção ao atualizar
* Depois que você usar **Levar aos servidores**, os computadores com versão anterior não abrem mais as chaves SSH do cofre até atualizar. Atualize todos antes.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.9

## v0.7.0-rc.8 — 29/12/2026

### O que mudou

#### Correções
* Os cliques estavam lentos no Windows. Num cofre com muitos projetos, a tela Projetos passou de 1,2 segundo para 0,1 (doc 06 §67).
* Um projeto sem arquivos não podia ser excluído. Agora ele sai da lista, sem pedir aprovação. As chaves SSH e os arquivos seguros anexados a ele continuam no cofre.
* Um arquivo criado e logo depois movido ou excluído podia impedir o cofre de registrar as outras mudanças do mesmo momento.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.8

## v0.7.0-rc.7 — 29/12/2026

### O que mudou

#### Novidades
* **Projetos no menu.** **Projetos** fica acima de **Segredos**, que mostra tudo o que está no cofre em três abas: Variáveis, Arquivos seguros e Chaves SSH (doc 06 §66).
* **A página do projeto faz tudo o que Segredos faz.** Criar ou trazer uma chave SSH, enviar um arquivo seguro, adicionar e testar um servidor: tudo sem sair do projeto. O que você cria, traz ou envia ali já fica nele, e você volta para lá no fim.
* **Excluir sem surpresa.** Antes de excluir um arquivo seguro ou uma chave SSH usada em outros projetos, a tela diz quais e oferece só tirar deste.
* **Busca em todas as abas**, por nomes e nunca por valores. Em Segredos, **Sem projeto** mostra só o que falta organizar.
* **Projetos desta chave.** Escolha em quais projetos uma chave SSH aparece, direto em Segredos.

#### Atenção ao atualizar
* **Projetos** saiu das abas de Segredos e foi para o menu.
* **Proteger uma pasta** fica em **Segredos → Mais ações**, em qualquer aba.
* As ações menos usadas de cada chave e de cada servidor foram para o **⋯** da linha.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.7

## v0.7.0-rc.6 — 29/12/2026

### O que mudou

#### Novidades
* **Página do projeto em abas.** Variáveis, Arquivos seguros e Chaves SSH ficam a um clique, com a quantidade de cada uma (doc 06 §65).
* **Projeto grande sem rolar tanto.** Com mais de 6 arquivos, as aplicações começam fechadas, com os ambientes e os avisos na linha. A busca acha por aplicação, ambiente ou nome da variável, nunca pelo valor.
* **Botões mais curtos.** A aba já diz do que se trata: **Novo**, **Anexar** e **Enviar**. O nome inteiro aparece ao parar o mouse em cima.

#### Atenção ao atualizar
* **Criar arquivo** agora se chama **Novo**, na aba Variáveis e na página do projeto. **Enviar arquivos** virou **Enviar**.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.6

## v0.7.0-rc.5 — 29/12/2026

### O que mudou

#### Correções
* No Windows, os projetos e as chaves SSH podiam sumir da janela até fechar e abrir o EnvGuard, sem nada ter sido perdido no cofre. Se não for possível ler, a tela agora diz isso (doc 06 §64).
* O que era criado no Windows não aparecia no terminal do Ubuntu (WSL) nem nos outros computadores até abrir o EnvGuard neles. Agora `envguard ssh`, `run` e `edit` buscam as novidades quando não acham o nome.

#### Atenção ao atualizar
* Se, na rc.4, os projetos ou as chaves sumiram da janela, não crie de novo: eles estão no cofre e voltam ao fechar e abrir o EnvGuard.
* Um valor mudado em outro computador só chega ao `envguard run` depois de abrir o EnvGuard ou usar **Sincronizar**.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.5

## v0.7.0-rc.4 — 29/12/2026

### O que mudou

#### Novidades
* **SSH por outro servidor e com túneis.** Em **Mais opções** do servidor, escolha por qual outro ele passa (`ProxyJump`), quais portas trazer (`LocalForward`), um proxy (`DynamicForward`) e o intervalo para manter a conexão ativa (`ServerAliveInterval`). As sugestões do seu `~/.ssh/config` já vêm preenchidas (doc 06 §63).
* **Uma aprovação para o caminho inteiro**, que mostra cada servidor, cada chave e cada porta.
* **`envguard ssh --tunel banco`** abre só as portas, até Ctrl+C. Elas funcionam só neste computador.

#### Atenção ao atualizar
* Depois que você usar **Mais opções** num servidor, os computadores com versão anterior não abrem mais as chaves SSH do cofre até atualizar. Atualize todos antes.
* Enquanto um túnel estiver aberto, qualquer programa do computador pode usar aquela porta.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.4

## v0.7.0-rc.3 — 28/12/2026

### O que mudou

#### Novidades
* **Site e API no mesmo projeto.** Cada arquivo de variáveis pode dizer a **aplicação** e ter a sua **pasta**. O projeto Loja pode ter `api · dev` e `site · dev`, e o comando é `envguard run dev -- npm start` na pasta de cada um, ou `envguard run loja/api:dev -- npm start` de qualquer lugar (doc 06 §61).
* **Arquivos seguros.** Guarde certificados, chaves de serviço e qualquer outro arquivo de até 10 MB, cifrado no cofre. Enviar não pede aprovação; baixar, substituir e excluir pedem (doc 06 §62).
* **Editar um arquivo sem projeto**, direto na aba **Variáveis**.
* **Criar um arquivo de segredos do zero.** **Criar arquivo**, na página do projeto ou na aba **Variáveis**, abre o editor sem precisar de um `.env` antes. Dá para começar em branco ou com os nomes de outro ambiente do projeto, sem os valores. O arquivo já nasce cifrado (doc 06 §60).
* **A aba Arquivos agora se chama Variáveis**, ao lado de Projetos, Arquivos seguros e Chaves SSH.

#### Correções
* Na volta do seletor de pastas, **Proteger uma pasta** abria por cima de **Novo projeto**.

#### Atenção ao atualizar
* **Atualize todos os seus computadores antes de usar.** Depois da primeira aplicação, pasta de arquivo ou arquivo seguro, as versões anteriores não leem mais os projetos do cofre.
* Os arquivos seguros não vão em **Baixar uma cópia**: baixe um por um.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.3

## v0.7.0-rc.2 — 28/12/2026

### O que mudou

#### Novidades
* **Projetos, Arquivos e Chaves SSH, cada um na sua aba.** Um projeto tem um nome, e a pasta é opcional. Envie quantos arquivos quiser e, no fim, coloque num projeto, crie um ou deixe para depois. Na página do projeto, anexe os arquivos e as chaves SSH que ele usa (doc 06 §59).
* **Usar um projeto de qualquer pasta, pelo nome.** `envguard run loja -- npm start` usa o ambiente padrão da Loja, e `envguard run loja:prd -- npm start`, o prd. Também em `envguard edit`.

#### Correções
* No envio de arquivos, "Projeto" pedia uma pasta e o erro aparecia embaixo de Ambiente. Agora cada erro fica no seu campo.
* Fechar o EnvGuard espera também a consulta às pastas dos projetos que estiver em andamento.

#### Atenção ao atualizar
* Depois que você anexar uma chave SSH a um projeto, os computadores com versão anterior não leem mais os projetos do cofre. Atualize todos antes.
* **Proteger um projeto** agora se chama **Proteger uma pasta** e fica em **Segredos → Arquivos**.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.2

## v0.7.0-rc.1 — 28/12/2026

### O que mudou

#### Novidades
* **Trocar todas as chaves.** Um roteiro para depois de uma invasão, em **Segredos → Mais ações**. Ele lista todas as variáveis dos projetos, e você decide uma a uma: gerar, colar ou não trocar. A nova só vale quando você marca a caixa, e uma conferência geral fecha o roteiro. Dá para parar e continuar depois (doc 06 §57).
* **Quem tem acesso, com a sua aprovação.** Os seus segredos só são cifrados para as chaves que você aprovou. Se aparecer outra no cofre, o Início avisa, e você decide: tirar ou reconhecer. A aprovação mostra a chave inteira, quem entra, quem sai e quem continua (doc 06 §58).
* **Perdi meu computador** pergunta quais dos outros computadores ainda são seus. Os que você não marcar perdem o acesso na mesma aprovação.
* **Todo computador aprovado abre o cofre inteiro**, também os projetos novos. O que faltar aparece no Início, com **Completar o acesso**.
* **Trocar a chave de recuperação sem susto.** A anterior continua abrindo até você conferir a nova e escolher **Fechar a chave anterior** (doc 06 §58.8).
* **A última chave nunca é fechada.** Antes de tirar o acesso deste computador, o EnvGuard exige outra chave que já funcione.

#### Correções
* Um projeto novo não abria nos seus outros computadores, mesmo com acesso ao cofre.
* **Segurança:** quem pudesse escrever no repositório do cofre, ou um programa do seu computador, podia acrescentar a própria chave à lista de um arquivo e receber o que fosse salvo depois. Agora essa chave não recebe nada (doc 06 §58).
* Criar uma chave de recuperação pelo terminal, ou com o cofre vazio, não pedia aprovação. Agora pede.

#### Atenção ao atualizar
* **Atualize todos os seus computadores.** Os que ficarem na versão anterior continuam com a falha.
* Se você usa mais de um computador, cada um pede uma vez para **conferir quem tem acesso**. Até lá, editar e proteger ficam parados; usar os segredos continua normal.
* Se aparecer uma chave que você não reconhece, tire do cofre e troque na origem as senhas que a tela listar.
* **Versão de teste.** Guarde a chave de recuperação e uma cópia dos segredos fora do computador antes de atualizar.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.1...v0.7.0-rc.1

## v0.6.1 — 28/12/2026

### O que mudou

#### Correções
* **No Windows, escolher um arquivo fechava o EnvGuard.** Acontecia em **Conferir a chave** e podia acontecer em **Enviar arquivos**, tanto ao escolher quanto ao cancelar. Agora a janela continua aberta (doc 06 §56.1).

#### Atenção ao atualizar
* Se o EnvGuard fechou ao conferir a chave de recuperação, nada foi perdido: atualize e confira de novo.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.6.0...v0.6.1

## v0.6.0 — 28/12/2026

### O que mudou

#### Novidades
* **Projetos em lista.** Uma linha por projeto, com o estado em uma frase e, quando algo depende de você, o botão que resolve (doc 06 §53).
* **Uma página para cada projeto.** O comando pronto para copiar e os ambientes ficam à vista. As ações raras ficam em **Mais ações** e no menu **⋯** de cada ambiente.
* **Herdar variáveis de outro projeto.** Guarde as variáveis comuns num projeto só. Em **Mais ações → Herdar variáveis de…**, cada ambiente passa a receber também as do ambiente de mesmo nome, só para leitura. A aprovação mostra de onde elas vêm (doc 06 §54).
* **Gerar valor.** No editor, o ícone de dado cria um valor forte, com 32 letras e números. Num endereço de banco, só a senha muda (doc 06 §55).
* **Escolha onde guardar a chave de recuperação.** Num pendrive, numa pasta do Google Drive ou do OneDrive, em Downloads ou em outra pasta. O nome do arquivo diz a versão, o computador, a data e a hora (doc 06 §56).
* **Conferir a chave de recuperação.** Mostre a cópia que você guardou, e o EnvGuard diz se é a desta instalação. **Mudar de lugar** copia a chave, confere a cópia e só então apaga o arquivo antigo.
* **Palavras mais claras.** "Tag" virou "ambiente", "A organizar" virou "arquivos sem projeto" e "Exportar" virou "Baixar uma cópia".

#### Correções
* O Início dizia que a chave de recuperação estava fora do computador só porque o arquivo tinha saído de Downloads. Agora ele só diz "guardada" depois de você conferir a chave.
* No WSL ligado pelo Windows, criar outra chave de recuperação podia ser desfeito depois. Agora, só o Windows cuida dela.

#### Atenção ao atualizar
* **O Início pede para conferir a chave de recuperação uma vez.** A chave não muda, nenhum arquivo é movido, e os arquivos com nomes antigos continuam valendo.
* **Herança:** depois da primeira, as versões anteriores do EnvGuard não leem mais os projetos daquele cofre. Atualize todos os seus computadores antes de ligar uma.
* **Gerar um valor** não troca a senha no banco nem no serviço: troque lá também.
* Os comandos não mudaram: `envguard run dev -- npm start` continua igual.
* **Ainda beta.** Guarde a chave de recuperação e uma cópia dos segredos fora do computador. Guardar a chave em pendrive e em pastas de nuvem foi testado só com pastas simuladas.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.5.0...v0.6.0

## v0.6.0-rc.3 — 28/12/2026

### O que mudou

#### Novidades
* **Escolha onde guardar a chave de recuperação.** Num pendrive, numa pasta do Google Drive ou do OneDrive, em Downloads ou em outra pasta. O EnvGuard lê o arquivo de volta antes de dizer que guardou (doc 06 §56).
* **Nome que identifica o arquivo.** Ele diz a versão (normal ou de teste), o computador, a data e a hora, por exemplo `recuperacao-envguard-rc-NOTE-ANA-windows-2026-12-28-1016.txt`.
* **Conferir a chave.** Mostre a cópia que você guardou, e o EnvGuard diz se é a desta instalação.
* **Mudar de lugar.** O EnvGuard copia a chave, confere a cópia e só então apaga o arquivo antigo.

#### Correções
* O Início dizia que a chave estava fora do computador só porque o arquivo tinha saído de Downloads. Agora ele só diz "guardada" depois de você conferir a chave, e avisa enquanto ela estiver ao alcance.
* No WSL ligado pelo Windows, criar outra chave de recuperação podia ser desfeito depois. Agora, só o Windows cuida dela.

#### Atenção ao atualizar
* Versão de teste. Para testar, prefira a instalação de teste.
* O Início pede para conferir a chave de recuperação uma vez. A chave não muda, nenhum arquivo é movido, e os arquivos com nomes antigos continuam valendo.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.5.0...v0.6.0-rc.3

## v0.6.0-rc.2 — 28/12/2026

### O que mudou

#### Novidades
* **Herdar variáveis de outro projeto.** Guarde as variáveis comuns num projeto só. Em **Mais ações → Herdar variáveis de…**, cada ambiente passa a receber também as do ambiente de mesmo nome, só para leitura. No editor, elas aparecem em azul (doc 06 §54).
* **Herança à vista na aprovação.** A página mostra de onde o ambiente herda. No primeiro uso depois de uma mudança, ela avisa e pede a autenticação completa. Se a origem sumir ou for alterada por fora, o comando para e diz qual é.
* **Gerar valor.** No editor, o ícone de dado cria um valor forte, com 32 letras e números. Num endereço de banco, só a senha muda (doc 06 §55).

#### Atenção ao atualizar
* Versão de teste. Para testar, prefira a instalação de teste.
* Depois da primeira herança, as versões anteriores do EnvGuard não leem mais os projetos daquele cofre. Se a instalação normal usa o mesmo cofre, não ligue uma herança antes de atualizá-la.
* Gerar um valor não troca a senha no banco nem no serviço: troque lá também.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.5.0...v0.6.0-rc.2

## v0.6.0-rc.1 — 28/12/2026

### O que mudou

#### Novidades
* **Projetos em lista.** Uma linha por projeto, com o estado em uma frase e, quando algo depende de você, o botão que resolve: por exemplo, um `.env` sem proteção na pasta (doc 06 §53).
* **Uma página para cada projeto.** O comando pronto para copiar e os ambientes ficam à vista. As ações raras ficam em **Mais ações** e no menu **⋯** de cada ambiente.
* **Palavras mais claras.** "Tag" virou "ambiente", "A organizar" virou "arquivos sem projeto" e "Exportar" virou "Baixar uma cópia". O nome da ação diz o que ela afeta, como **Excluir o projeto do cofre**.
* **Procurar projetos** fica dentro de **Proteger um projeto**, para quando você não lembra onde está o `.env`.

#### Atenção ao atualizar
* Versão de teste. Para testar, prefira a instalação de teste.
* Os comandos não mudaram: `envguard run dev -- npm start` continua igual, e nada muda no cofre.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.5.0...v0.6.0-rc.1

## v0.5.0 — 27/12/2026

### O que mudou

#### Novidades
* **Aprovar pelo celular.** Pareie o celular com um QR e aprove com o rosto ou a digital. O celular mostra o projeto, o comando e a pasta, e a janela do computador nem precisa abrir (doc 06 §40 e §43).
* **Retransmissor pronto para usar.** Os pedidos chegam ao celular pelo retransmissor do EnvGuard, sem criar conta. Tudo passa cifrado, e nenhum valor passa por ele. Quem preferir pode usar o próprio (doc 06 §49).
* **Perdeu o celular ou o computador?** A chave de recuperação libera um celular novo ou traz o cofre para outro computador, sem refazer a configuração (doc 06 §46).
* **Passkey.** Aprove também com o Windows Hello, o Touch ID ou uma chave física (doc 06 §21).
* **Janela própria.** O EnvGuard abre na janela dele, e as aprovações do que começa ali acontecem nela mesma (doc 06 §39).
* **Avisos de aprovação** no Windows, no WSL e no Linux: o clique abre o pedido (doc 06 §19).
* **Chaves SSH no cofre.** `envguard ssh servidor` conecta depois da sua aprovação, com uma chave que não fica em arquivo (doc 06 §41).
* **Projetos com nome.** Cada projeto tem nome, pastas por computador e um arquivo padrão, iguais em todos os seus computadores (doc 06 §24).
* **Windows e WSL juntos.** O EnvGuard do Windows instala e configura o do WSL com uma aprovação (doc 06 §44).
* **Mais rápido.** Abrir telas e salvar não espera mais o repositório: o envio corre em segundo plano (doc 06 §25).
* **Atualizar ficou simples.** O EnvGuard avisa quando há versão nova e atualiza sem pedir aprovação. A troca continua protegida pela assinatura do projeto (doc 06 §50 e §51).
* **Desinstalar num pedido só**, também tirando o acesso do computador ao cofre (doc 06 §34 e §48).
* **Atalho `eg`** no lugar de `envguard`, se o nome estiver livre (doc 06 §42).

#### Correções
* No segundo computador, proteger uma pasta com um `.env` antigo podia trocar valores novos do cofre pelos antigos. Agora o EnvGuard mostra antes quais variáveis mudam.
* Renomear um arquivo protegido não faz mais o projeto perder o arquivo padrão.
* A busca por versão nova deixaria de funcionar quando a lista de versões publicadas crescesse.

#### Atenção ao atualizar
* **Quem vem da v0.4.2: rode o instalador de novo** depois de atualizar, ou no lugar de atualizar. A v0.4.2 troca só o programa principal; o instalador traz também a janela própria. Sem ela, as telas abrem no navegador.
* **Projetos:** na primeira abertura, confira e grave os seus projetos no novo formato, em cada computador. Nada é decifrado, e os arquivos do cofre não mudam de lugar.
* **`envguard home` não existe mais:** use `envguard` ou `envguard app`.
* **Linux:** a janela precisa da biblioteca WebKitGTK (no Ubuntu e no Debian, `sudo apt install libwebkit2gtk-4.1-0`).
* **`envguard ssh`** precisa do OpenSSH 8.9 ou mais novo e ainda não serve para git, scp e VS Code.
* **Ainda beta.** Guarde a chave de recuperação e uma cópia dos segredos fora do computador. A aprovação pelo celular foi testada no iPhone; no Android, ainda não. No Mac, o ícone da janela aparece genérico.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0

## v0.5.0-rc.28 — 27/12/2026

### O que mudou

#### Correções
* **Parear depois que a página do celular mudar.** O EnvGuard passa a aceitar também uma página mais nova, desde que assinada pelo projeto. Antes, qualquer mudança na página impedia de parear quem ainda não tinha atualizado (doc 06 §52).

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.27. Para testar, prefira a instalação de teste.
* Celular já pareado continua valendo; não é preciso parear de novo.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.28

## v0.5.0-rc.27 — 27/12/2026

### O que mudou

#### Novidades
* **Aviso de versão nova.** Quando há uma versão nova, o EnvGuard avisa no topo das telas, com **Atualizar** e **Agora não**. A marca **nova** fica no item Configuração do menu (doc 06 §51).
* **Procura também com a janela aberta.** A busca acontece ao abrir e a cada 6 horas. Para desligar: **Configuração → Versão → Procurar versão nova**.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.26. Para testar, prefira a instalação de teste.
* O aviso aparece pela primeira vez quando sair uma versão depois desta.
* Quem já tinha desligado a verificação continua sem busca e sem aviso.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.27

## v0.5.0-rc.26 — 27/12/2026

### O que mudou

#### Correções
* No Linux, abrir o EnvGuard pelo menu de aplicativos não fazia nada. Agora abre, também com o atalho criado por uma versão anterior.
* No Linux, o ícone do EnvGuard aparece no menu e na barra logo depois de instalar, sem sair da sessão.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.25. Para testar, prefira a instalação de teste.
* A correção do ícone vem pelo instalador, não pela atualização na janela. Se o ícone faltar, rode o instalador de novo.
* A partir da rc.25, atualizar pela janela não pede aprovação.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.26

## v0.5.0-rc.25 — 27/12/2026

### O que mudou

#### Novidades
* **Atualizar sem aprovar.** Atualizar pela janela do EnvGuard não pede mais o celular, o código ou a passkey. O que protege a troca continua igual: só entra uma versão mais nova, assinada pelo projeto (doc 06 §50).

#### Correções
* A janela do EnvGuard aparece com o ícone na barra de tarefas do Windows e na barra do Ubuntu. No macOS, ela ainda aparece com o ícone genérico.
* Ao parear um celular com o EnvGuard desatualizado no computador, a mensagem agora diz para atualizar. Falha de rede ou do site aparece com a causa certa.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.24. Para testar, prefira a instalação de teste.
* Atualizar da rc.24 para esta ainda pede a aprovação, pela última vez.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.25

## v0.5.0-rc.24 — 27/12/2026

### O que mudou

#### Novidades
* **Aprovar pelo celular sem criar nada antes.** O EnvGuard já vem com um retransmissor, o serviço que leva o pedido ao celular e traz a resposta. Ao escolher o celular, o QR aparece direto (doc 06 §49).
* **Ou use o seu retransmissor.** Está em **Usar o meu retransmissor**, com [instruções](https://github.com/americofreitasjr/envguard/blob/main/docs/retransmissor.md). O EnvGuard testa o endereço antes do QR e, se falhar, diz a causa.
* **Trocar de retransmissor.** Em **Configuração → Como aprovar → Retransmissor**, lendo um QR com o celular.
* **Tudo cifrado no caminho.** O retransmissor não lê o pedido nem a resposta, e não aprova nada.

#### Correções
* No Windows, `envguard --fechar` às vezes parava de funcionar depois de atualizar pela janela.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.23. Para testar, prefira a instalação de teste.
* Um celular já pareado continua aprovando com o retransmissor que usa hoje. Para passar ao do EnvGuard e cifrar tudo, use **Trocar** e leia o QR com ele.
* Para parear um celular novo, atualize antes o EnvGuard no computador. No celular, feche o app e abra de novo antes de ler o QR.
* O código do QR ficou maior: 20 caracteres, para quem digita.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.24

## v0.5.0-rc.23 — 24/12/2026

### O que mudou

#### Novidades
* **A janela mostra o que está fazendo.** Depois de aprovar **Usar também no WSL?**, a janela mostra cada passo, avisa sozinha quando termina e diz como usar. Se um passo falhar, ela diz qual e oferece **Tentar de novo** (doc 06 §47).
* **Desinstalar antes de configurar.** A primeira tela da configuração tem **Desinstalar**: sai só o programa, com um clique. Um cofre de antes fica (doc 06 §48).
* **Versão de teste na página.** O site mostra como instalar a versão de teste ao lado da principal.

#### Correções
* No fim da desinstalação, a janela fecha sozinha em 10 segundos. Se algo não puder ser removido, ela fica aberta e lista o que falta.
* No Windows, a desinstalação não deixa mais programas e pastas do EnvGuard para trás.
* Uma operação já aprovada não oferece mais **Cancelar**, para não parar no meio. O editor e a exportação continuam com ele.
* O link do instalador de teste no manual funciona.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.22. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.23

## v0.5.0-rc.22 — 24/12/2026

### O que mudou

#### Novidades
* **Perdi o celular.** Se o celular é o único jeito de aprovar e ele não aprova mais, a chave de recuperação libera outro celular, ou o mesmo pareado de novo, sem refazer a configuração. Está em **Configuração → Como aprovar → Celular** e na página que espera o celular (doc 06 §46).
* **Chaves com nome e data.** No celular, a chave passa a se chamar, por exemplo, "EnvGuard · NOTE-ANA · 24/12/2026 17:11".

#### Correções
* Parear de novo não apaga mais, no iPhone, a chave do pareamento anterior.
* Escolher no celular a chave de outra instalação não muda nada: o app diz e deixa tentar outra.
* **Incluir** a chave de recuperação em todos os arquivos do cofre sempre falhava; agora funciona.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.21. Para testar, prefira a instalação de teste.
* No celular, feche o app do EnvGuard e abra de novo antes de ler o QR.
* Só apague as chaves antigas do celular depois de conferir que o celular aprova.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.22

## v0.5.0-rc.21 — 24/12/2026

### O que mudou

#### Correções
* Ao parear, o celular e o computador não ficam mais esperando um pelo outro para sempre: se a resposta do celular não confere, os dois dizem o motivo, e dá para tentar de novo com o mesmo QR (doc 06 §45.2).
* Quem lê o QR pouco antes de o código vencer tem mais 5 minutos para terminar no celular.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.20. Para testar, prefira a instalação de teste.
* No celular, feche o app do EnvGuard e abra de novo antes de ler o QR.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.21

## v0.5.0-rc.20 — 24/12/2026

### O que mudou

#### Novidades
* **Parear mostra o QR na hora.** A confirmação de que é você vem depois, e só para um celular novo, com o nome dele na tela (doc 06 §45).
* **Perdeu o celular que aprovava?** A chave de recuperação também confirma o celular novo.

#### Correções
* Quem apagou o ícone do EnvGuard no celular não fica mais preso: basta ler o QR e confirmar com o rosto ou a digital. O computador reconhece o mesmo celular.
* No app do celular, **Cancelar** da câmera volta para a tela de antes.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.19. Para testar, prefira a instalação de teste.
* Em instalações anteriores, a opção da chave de recuperação ao parear só aparece depois de trocar essa chave na Configuração.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.20

## v0.5.0-rc.19 — 24/12/2026

### O que mudou

#### Novidades
* **Aprovar só pelo celular.** Com o celular como método, o pedido do terminal vai direto para ele, sem abrir janela no computador. O celular mostra o comando e a pasta. A janela só abre se o aviso não sair ou se ninguém responder em 20 segundos (doc 06 §43).
* **WSL configurado pelo Windows.** O EnvGuard do Windows pergunta "Usar também no WSL?". Com uma aprovação, ele instala lá, leva a configuração e os celulares e dá acesso ao cofre. Atualizar, mudar celulares e desinstalar no Windows valem também para o WSL (doc 06 §44).
* **`envguard ssh servidor comando`** funciona sem o `--`.

#### Correções
* A configuração não expira mais no meio: o prazo conta da última ação.
* No fim da configuração, a janela não mostra mais um erro nem se fecha.
* Tocar no segundo aviso do celular abre o pedido.
* No WSL, a janela abre também quando o Windows usa a porta reserva, e o terminal mostra como abrir de novo se ela não aparecer.
* O erro do retransmissor mostra o endereço tentado e a causa.
* Chaves SSH: **Instalar no servidor…** virou botão, a tela mostra o comando da sua instalação, e conectar pelo terminal também conta como teste.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.18. Para testar, prefira a instalação de teste.
* No Windows com WSL, use a pergunta do Início em vez de configurar o WSL à parte. O git do WSL precisa ter acesso ao repositório do cofre.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.19

## v0.5.0-rc.18 — 22/12/2026

### O que mudou

#### Novidades
* **Chaves SSH no cofre.** Em Segredos → Chaves SSH, você cria uma chave que nunca vira arquivo ou traz uma que já usa. `envguard ssh servidor` conecta depois da sua aprovação, no computador ou no celular, que mostra o servidor, a chave e o comando. O EnvGuard também instala a chave nova no servidor e, depois do teste, tira a antiga (doc 06 §41).
* **Menu Segredos.** Projetos virou Segredos, com as abas Projetos e Chaves SSH.
* **Atalho `eg`.** O instalador cria `eg` como nome curto de `envguard`, se o nome estiver livre. Na instalação de teste, é `eg-rc` (doc 06 §42).

#### Correções
* O instalador do Windows não para mais quando o EnvGuard está aberto.
* O endereço do retransmissor do celular é aceito sem `https://`, e o erro diz quando o worker não é o do EnvGuard.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.17. Para testar, prefira a instalação de teste.
* `envguard ssh` precisa do OpenSSH 8.9 ou mais novo e ainda não serve para git, scp e VS Code.
* No WSL, atualize também a instalação do WSL: cada lado tem a sua.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.18

## v0.5.0-rc.17 — 22/12/2026

### O que mudou

#### Novidades
* **O celular lê o QR sozinho.** O app do EnvGuard no celular abre em "Parear com o computador", com **Ler o QR**. A câmera abre dentro do app, também no iPhone, e o pareamento mostra dois passos: criar a chave e ligar os avisos (doc 06 §40.2).
* **Celular já no setup.** Na primeira configuração, o Celular vem primeiro, como recomendado: você pareia o celular e não precisa de app autenticador. O app autenticador e o login Google continuam como opções (doc 06 §40.3).
* **O QR não vence mais.** Enquanto a página espera, o QR se renova sozinho, e dá tempo de instalar o app com calma.
* **Mandar de novo.** Se o aviso não chegar, a página de aprovação manda de novo. Abrir o app pelo ícone também mostra o pedido, mesmo sem aviso.
* **Reserva para o celular.** Quando o celular é o único jeito de aprovar, o Início sugere cadastrar a passkey deste computador, e o EnvGuard não deixa remover o último celular.

#### Correções
* **O setup explica qual app usar.** O texto do app autenticador cita exemplos e avisa que não é o app do EnvGuard no celular.
* **A janela do macOS volta a compilar.** Os arquivos da janela do macOS faltaram na rc.16.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.16. Para testar, prefira a instalação de teste.
* Quem já pareou um celular na rc.16 deve abrir o app do celular uma vez para pegar a versão nova.
* No WSL, atualize também a instalação do WSL: cada lado tem a sua.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.17

## v0.5.0-rc.16 — 22/12/2026

### O que mudou

#### Novidades
* **Aprovar pelo celular.** Em Configuração → Como aprovar → Celular, você pareia o celular com um QR e um código. Depois disso, o pedido chega como aviso no app do EnvGuard no celular, e você aprova com o rosto ou a digital. O app é uma página instalada na tela de início, sem loja. A resposta volta por um retransmissor gratuito na sua conta da Cloudflare, e a Configuração ensina a criar. A página de aprovação do computador continua abrindo em todo pedido (doc 06 §39.5).
* **Janela própria do EnvGuard.** O EnvGuard abre numa janela própria, o programa `envguard-janela`, instalado junto, em vez de uma janela do Edge ou do Chrome. O login do Google abre no navegador. No Linux, a janela precisa da WebKitGTK; sem ela, o EnvGuard continua usando o navegador e explica por quê (doc 06 §39.2).
* **WSL usa a janela do Windows.** Com o EnvGuard aberto no Windows, as páginas do WSL abrem numa janela dele, "EnvGuard · WSL", por um pedido assinado (doc 06 §39.3).
* **Aprovação com um botão.** A página de aprovação mostra só o método padrão, com **Usar outro método** para os outros. O padrão é escolhido em Configuração → Como aprovar (doc 06 §39.4).
* **`envguard app`.** É o novo comando para abrir o EnvGuard. "home" saiu dos textos (doc 06 §39.1).
* **O terminal confirma a aprovação.** Depois de aprovar um `run`, o terminal mostra o que vai rodar e com quantas variáveis.

#### Correções
* **Desinstalar não corrompe mais o `~/.bashrc`.** O arquivo agora é gravado com cópia antes e troca atômica.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.15. Para testar, prefira a instalação de teste.
* `envguard home` não existe mais: use `envguard app`. Os atalhos se refazem sozinhos.
* No WSL, atualize também a instalação do WSL: cada lado tem a sua.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.16

## v0.5.0-rc.15 — 21/12/2026

### O que mudou

#### Correções
* **Proteger não troca mais valores do cofre sem avisar.** No segundo computador, uma pasta com um `.env` antigo mostrava Proteger, e o clique trocava valores novos do cofre pelos antigos. Agora o plano diz antes quais variáveis seriam substituídas e só segue com a troca marcada.
* **Renomear o `.env.enc` mantém o padrão.** Num projeto sem padrão marcado, renomear o `.env.enc` fazia `envguard run` sem tag parar de achar o arquivo. Agora o nome novo vira o padrão.
* **Nome do computador na aprovação.** Dentro do tempo sem novo código, a aprovação mostrava o nome do sistema em vez do nome dado no setup.
* **Textos.** Desinstalar negado diz "Negado."; a exportação cifrada explica como reimportar pela home; a Auditoria não mostra mais termos internos; o comando sugerido põe aspas em nomes com espaço; o erro do "Guardar como" aparece embaixo do campo; palavras não quebram mais no meio na aprovação; o `envguard run` numa pasta vazia ou na raiz explica o que fazer.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.14. Para testar, prefira a instalação de teste.
* No WSL, atualize também a instalação do WSL: cada lado tem a sua.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.15

## v0.5.0-rc.14 — 21/12/2026

### O que mudou

#### Novidades
* **Renomear arquivo.** Em Projetos, **Renomear…** muda o nome de um arquivo do cofre sem pedir aprovação. O conteúdo e a tag ficam iguais, e o padrão do projeto acompanha o arquivo. Um `.env.example.enc` pode virar `.env.enc` sem excluir e enviar de novo (doc 06 §36).
* **Aviso de nome de modelo no envio.** Ao enviar `.env.example`, `.env.sample`, `.env.template` ou `.env.dist`, a tela Conferir avisa que esse é nome de arquivo modelo e oferece **Guardar como** `.env` (doc 06 §36).
* **Aviso quando o arquivo troca variáveis do sistema.** Se o arquivo traz `PATH`, `NODE_OPTIONS`, `LD_PRELOAD` ou outra variável parecida, o `envguard run` avisa no terminal e na aprovação. O valor do arquivo vence o do terminal e pode mudar qual programa roda, por exemplo outra versão do Node (doc 06 §37).

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.13. Para testar, prefira a instalação de teste.
* No WSL, atualize também a instalação do WSL: cada lado tem a sua.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.14

## v0.5.0-rc.13 — 21/12/2026

### O que mudou

#### Correções
* **Home do Windows com o WSL em rede espelhada.** O Windows reserva para o WSL um bloco de portas que incluía as do EnvGuard, e a home ficava sem a porta dela: abrir de novo, fechar pelo terminal e atualizar na mesma janela não funcionavam. Agora a home usa uma porta reserva quando a dela está bloqueada.
* **Atualizar não deixa mais a janela sem página.** A versão nova recebe a porta exata da antiga; se não houver para onde levar a janela, a home antiga continua aberta e pede para fechar a janela e abrir o EnvGuard de novo.
* **Barra de rolagem no visual do EnvGuard.** Quando o conteúdo não cabe na janela, a barra é fina, arredondada e fica dentro do app, não na borda da janela.

#### Atenção ao atualizar
* A atualização da rc.12 para a rc.13 ainda fecha a home no fim: abra o EnvGuard de novo. Da rc.13 em diante, a versão nova abre na mesma janela.
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.12. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.13

## v0.5.0-rc.12 — 21/12/2026

### O que mudou

#### Correções
* **Editor abre sem esperar o git.** Pela home, o pedido de aprovação usa o que o EnvGuard já guardou do repositório, e abrir o editor não sincroniza o cofre antes; o envio continua em segundo plano.
* **Sem barra de rolagem na home.** A página cabe na janela; só o conteúdo rola quando não cabe.
* **"Fechar o EnvGuard"** no lugar de "Encerrar a home", no menu e nos avisos.
* **Gerar senha, Ligar todas e o limpar do setup voltam a funcionar.**
* **Segundo computador:** Projetos mostra os arquivos do cofre logo depois do setup, sem o aviso de "novo formato".
* **Recuperação:** depois de "Perdi meu computador", o Cofre mostra o próximo passo (tirar o acesso do computador perdido).
* **Conectar o repositório** envia tudo sozinho, sem precisar de "Tentar de novo".
* Textos e visual: nome do projeto sem maiúscula, "1 evento", Procurar na mesma linha, links no visual do EnvGuard, modais sem contorno preto e o aviso do repositório criado uma vez só.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.11. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.12

## v0.5.0-rc.11 — 20/12/2026

### O que mudou

#### Correções
* **Atualizar sem janela a mais.** A aprovação da atualização acontece na janela da home, a versão nova abre nessa mesma janela e a versão antiga encerra. Antes, a versão nova abria numa janela nova e a antiga ficava aberta (doc 06 §29.2).
* **Editor abre rápido.** Abrir o editor ou exportar pela home não espera mais o git uma vez para cada informação do pedido; e uma sincronização feita no último minuto dispensa sincronizar de novo antes de editar.
* **Windows Hello sem QR do celular.** A aprovação com a passkey do computador não oferece mais o QR do celular depois do PIN.
* "Mais 10 minutos" aparece dentro do aviso de prazo do editor, e só quando o prazo está acabando; o "Copiar" da senha da exportação também só aparece com script.
* "Encerrar a home" sempre no menu, também na janela de aplicativo.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.10. Para testar, prefira a instalação de teste.
* Atualizar da rc.10 para esta ainda usa o jeito antigo (abre outra janela); a partir desta versão, a atualização seguinte já abre na mesma janela.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.11

## v0.5.0-rc.10 — 20/12/2026

### O que mudou

#### Novidades
* **Aprovar sem trocar de janela.** Configuração, Excluir, Desinstalar e Regravar pedem a aprovação na própria janela da home e voltam com o resultado; negar diz o que não aconteceu ("Nada foi excluído.", "Nada mudou."). Um código do app já usado não gasta tentativa e mostra quanto falta para o próximo (doc 06 §29).
* **Mais tempo no editor.** O aviso de fim de prazo ganha "Mais 10 minutos", até 3 vezes. A exportação volta sozinha para a home depois do download (doc 06 §29).
* **Do setup direto para a home.** O setup segue para a home na mesma janela, e "Perdi meu computador" continua lá até tirar o acesso do computador perdido. O repositório do cofre pode ser informado já no setup (doc 06 §29, §30).
* **Primeiro uso mais curto.** O instalador oferece pôr o EnvGuard no PATH; a conta no app autenticador leva o nome deste computador; a chave de recuperação tem "Abrir a pasta" e "Já guardei: apagar daqui"; sem janela de aplicativo, a home devolve o terminal e tem "Encerrar a home" (doc 06 §30).
* **Projetos mais fáceis.** Cartões recolhidos com busca ao digitar, "Adicionar arquivo…" no cartão, pasta do projeto novo pelo seletor, aviso de .env sem proteção na pasta do projeto e a oferta de apagar o original que ficou em Downloads (doc 06 §31).
* **Cofre e repositório.** O Cofre fica só com a sincronização e os computadores; procurar pastas e ligar projetos vão para Projetos. Trocar o repositório pela Configuração, com a opção de criar um repositório privado pelo `gh` (doc 06 §32).
* **Exportar e recuperar.** Exportar um arquivo ou um projeto direto da lista, sem zip para um arquivo só, com "Gerar senha". O envio aceita o arquivo exportado, com a senha. A chave de recuperação pode ser colada em "Perdi meu computador", e a chave anterior pode ser apagada (doc 06 §33).
* **Desinstalar num pedido só.** Desinstalar e tirar o acesso deste computador ao cofre numa aprovação; "Remover todos os hooks" (doc 06 §34).
* **WSL com o mesmo cofre.** Depois do setup, a home do WSL espera o acesso dado pelo Windows e abre o "Ligar todas", que propõe as pastas e diz por quê (doc 06 §35).

#### Correções
* Conectar o cofre ao repositório de um projeto é recusado antes da aprovação; antes, o cofre inteiro podia ser enviado para lá.
* Se o envio falhar ao desinstalar com a retirada de acesso, nada muda: este computador continua abrindo o cofre.
* O último uso de um arquivo distingue aberto, editado e executado.
* Erros curtos para comando desconhecido, `run` fora de um projeto e `init` num projeto já protegido.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.9. Para testar, prefira a instalação de teste.
* Algumas telas do manual ainda são as antigas.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.10

## v0.5.0-rc.9 — 20/12/2026

### O que mudou

#### Correções
* **Home mais rápida.** As telas da home não esperam mais o git: abrir uma página e gravar respondem na hora, mesmo com muitos projetos e no Windows. O envio ao repositório do cofre roda em segundo plano, em rodadas que juntam tudo o que estava na fila (doc 06 §25).
* Gravar pela home não fica mais preso enquanto um envio ao repositório está em andamento.
* Sincronizar, Proteger ou Criar o cofre que demoram mais de 10 segundos voltam com o aviso "A operação continua…", e o resultado aparece na próxima tela.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 à rc.8. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.9

## v0.5.0-rc.8 — 19/12/2026

### O que mudou

#### Novidades
* **Sem terminal pelo WSL.** O atalho e o link de aprovação do WSL abrem a home e a aprovação sem uma janela de terminal junto. Um atalho antigo que ainda abria o terminal é refeito sozinho na próxima vez que a home abre (doc 06 §27).
* **Envio com projeto pelo nome.** Em Enviar → Conferir, cada arquivo escolhe o projeto pelo nome, ou "Projeto novo, numa pasta…" (doc 06 §24).
* **Resultado das operações na home.** Mudar o intervalo, criar outra chave de recuperação e desinstalar mostram o resultado na home, e o aviso da operação aberta diz qual é e de qual projeto.
* **Fim do setup na home.** Terminar o setup, ou recuperar o cofre com "Perdi meu computador", abre a home sozinho.

#### Correções
* A auditoria não quebra mais quando a home e o terminal gravam ao mesmo tempo, nem depois de exportar, excluir ou dar e tirar acesso.
* Depois do prazo, a exportação não entrega mais os valores.
* Um computador com acesso não consegue mais sumir de "Computadores com acesso" nem escapar do "Tirar acesso".
* O cofre fica rápido depois de procurar uma pasta grande.
* Nomes de projeto no lugar de caminhos internos do cofre nas aprovações, mensagens, auditoria e exportação; o nome do computador dado no setup em todas as páginas.
* "Projeto novo" e "Adicionar pasta" recusam a raiz, a pasta pessoal e pastas que já têm projetos dentro.
* Os textos falam do método configurado ("o código do app" ou "o login"), sem "ou login" fixo; plurais certos; páginas de "não encontrada" em português; telas estreitas sem rolagem lateral.
* Voltar do navegador não mostra mais uma home antiga.
* Mais de cem ajustes de texto e de comportamento encontrados na bateria de testes desta versão.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1, da rc.6 e da rc.7. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.8

## v0.5.0-rc.7 — 19/12/2026

### O que mudou

#### Novidades
* **Aprovação na mesma janela.** Editar, Exportar e as ações do Cofre pedem a aprovação na própria janela da home e voltam para ela depois; negar volta com "Negado." (doc 06 §27).
* **Nomes que abrem a edição.** Clicar no nome de uma variável abre o editor já nela, com o valor em foco (doc 06 §27).
* **Modais mais fáceis.** Fecham com Esc ou com um clique fora, e o primeiro campo já vem em foco (doc 06 §27).
* **A home fecha com a janela.** Fechar a janela de aplicativo encerra a home, e no WSL, Linux e macOS o `envguard` devolve o terminal. `envguard home --fechar` encerra a home aberta (doc 06 §27).
* **Sem terminal no Windows.** O atalho do menu Iniciar abre a home pelo novo `envguardw.exe`, sem uma janela de terminal junto (doc 06 §27).
* **Setup mais simples.** No passo 2, cada opção mostra só os campos que usa (doc 06 §26).
* **Homebrew e Scoop.** As versões oficiais passam a gerar os pacotes para instalar com `brew` e `scoop`; as versões de teste não (doc 06 §28).
* **Visual único.** Todas as páginas locais usam o mesmo visual.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 e da rc.6 e as correções da rc.2 à rc.5. Para testar, prefira a instalação de teste.
* As aprovações da Configuração ainda abrem numa janela própria.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.7

## v0.5.0-rc.6 — 18/12/2026

### O que mudou

#### Novidades
* **Projetos com nome.** Cada projeto tem um nome, as pastas em cada computador e um arquivo padrão. Tudo isso fica no cofre e é igual em todos os computadores, inclusive no Windows e no WSL. Em Projetos dá para renomear, juntar dois projetos que são o mesmo e adicionar ou remover pastas (doc 06 §24).
* **Seletor de pastas.** Adicionar pasta, Procurar a pasta e Proteger um projeto abrem um seletor que mostra só as pastas, com atalhos para a pasta pessoal e para as pastas do Windows (doc 06 §24).
* **Nome da instalação no título.** O título das páginas mostra qual instalação está aberta, por exemplo "EnvGuard RC" (issue #17).

#### Atenção ao atualizar
* Na primeira abertura, Projetos pede para conferir e gravar os seus projetos no novo formato. Nada é decifrado e os arquivos do cofre não mudam de lugar. Faça isso em cada computador.
* Versão de teste, com as novidades da v0.5.0-rc.1 e as correções da rc.2 à rc.5. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.6

## v0.5.0-rc.5 — 18/12/2026

### O que mudou

#### Correções
* **Procurar a pasta.** No Cofre e em Projetos, o botão abre a busca num modal; antes só rolava a página até o campo, e parecia não fazer nada.
* **Editar e Exportar pela home.** Quando a operação não começa ou para depois da aprovação, a home mostra o motivo, em vez de não acontecer nada.
* **Janela estreita.** A home e o editor se ajustam à largura da janela: as tabelas rolam na horizontal e, em janela pequena, o menu vai para o topo.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 e as correções da rc.2 à rc.4. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.5

## v0.5.0-rc.4 — 18/12/2026

### O que mudou

#### Correções
* **Primeira abertura pelo atalho.** Num computador ainda não configurado, o atalho do menu Iniciar abre a configuração; antes abria a home só com a pendência "Configure este computador".

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 e as correções da rc.2 e da rc.3. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.4

## v0.5.0-rc.3 — 18/12/2026

### O que mudou

#### Novidades
* **Instalação de teste ao lado da principal.** As versões candidatas podem ser instaladas como `envguard-rc`, com chave, cofre, auditoria, porta, link dos avisos e atalho ("EnvGuard RC") próprios, sem tocar na instalação principal. Toda página dela mostra a faixa "Versão de teste". Instaladores próprios: `install-rc.ps1` e `install-rc.sh`, que instalam a versão mais nova contando as RCs (doc 06 §23).

#### Correções
* A dica "instale também do outro lado", no fim dos instaladores, aponta para o mesmo tipo de instalação e, com versão fixada, para a mesma versão; antes apontava sempre para a última versão oficial.
* A dica do `cd` para a subpasta mostrava um caminho errado quando a pasta passava por um link (por exemplo, no macOS).

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1 e as correções da rc.2. Para testar, prefira a instalação de teste.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.3

## v0.5.0-rc.2 — 18/12/2026

### O que mudou

#### Correções
* **Clique no aviso do Windows.** O instalador e a ativação dos avisos avisam o Windows do link `envguard:`, para o clique no aviso abrir a aprovação em vez de "Obter um aplicativo para abrir este link" (doc 06 §19).
* **Janela de aplicativo.** Se o Edge ou o Chrome abre e fecha logo em seguida com erro, a página abre no navegador padrão (doc 06 §18).
* **Arquivo em outra pasta.** Quando `envguard run` não acha o arquivo na pasta atual mas o projeto tem arquivos protegidos numa subpasta, o erro mostra a pasta certa (por exemplo, `cd api`).
* **Instalador.** Num computador já configurado, o instalador indica como abrir a home em vez de pedir o setup de novo.
* **Setup.** "Perdi meu computador" não aparece mais destacado antes de ser escolhido.

#### Atenção ao atualizar
* Versão de teste, com as novidades da v0.5.0-rc.1.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.2

## v0.5.0-rc.1 — 17/12/2026

### O que mudou

#### Novidades
* **Janela de aplicativo.** A home e as aprovações podem abrir numa janela própria do Edge ou do Chrome, sem abas nem barra de endereço, com perfil separado do seu navegador. A escolha fica na home, e "Limpar a janela" apaga esse perfil (doc 06 §18).
* **Avisos de aprovação.** Quando um comando pede aprovação, o Windows, o WSL e o Linux mostram um aviso com o projeto e o que foi pedido; o clique abre a página de aprovação, que fecha sozinha depois. Os avisos são ligados e desligados pela home (doc 06 §19).
* **Windows e WSL no mesmo computador.** Cada lado é uma instalação própria, com nome e porta próprios, mostrados na home, nas aprovações e nos avisos. O setup do WSL oferece usar o mesmo cofre do Windows, e o instalador explica o outro lado (doc 06 §20).
* **Aprovar com passkey.** Além do Google e do app autenticador, é possível aprovar com a passkey deste computador (Windows Hello, Touch ID), do celular ou de uma chave física. O cadastro, a remoção e a escolha da preferida ficam na home e pedem o método já configurado (doc 06 §21).
* **Projetos agrupados e ambiente padrão.** A lista de projetos agrupa os arquivos pela pasta deste computador. "Usar como padrão" escolhe o arquivo usado por `envguard run` sem nome de ambiente, e a aprovação avisa quando o padrão da pasta mudou desde o último uso (doc 06 §22).

#### Correções
* A lista de projetos contava duas vezes o arquivo que aparecia em mais de uma linha.

#### Atenção ao atualizar
* Versão de teste. No Windows, o clique no aviso de aprovação ainda pode abrir "Obter um aplicativo para abrir este link"; a página de aprovação continua abrindo sozinha, como antes.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.2...v0.5.0-rc.1

## v0.4.2 — 17/12/2026

### O que mudou

#### Correções
* **Conectar repositório.** Um endereço recusado agora é avisado na própria página, antes da aprovação; antes, a página dizia que a aprovação tinha aberto e o erro aparecia só no terminal.
* **Aprovações mais claras.** O bloco "Comando" aparece só ao rodar um comando seu; nas outras operações, a página mostra quem pediu. "Remover do cofre" passa a listar os arquivos que saem.
* **Auditoria em português.** Tipos de evento, campos dos detalhes e resumos dos pedidos estão traduzidos; o Início e a coluna "Último uso" usam os mesmos nomes.
* **Exportação.** Recarregar a página depois do download confirma o arquivo e a hora. O alerta do texto puro não mostra mais um código interno.
* **Cofre.** O aviso de conflito cita o botão certo ("Tentar de novo"), o erro do envio diz o que falhou, e as pastas de Procurar continuam na busca depois de ligar outro projeto.
* **Textos e aparência.** "Pedido negado" não repete a palavra; os links "Trocar tag…" seguem o estilo da página e não quebram linha.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.1...v0.4.2

## v0.4.1 — 17/12/2026

### O que mudou

#### Correções
* **Dar acesso a outro computador.** O acesso não chegava ao repositório quando o computador novo tinha sido configurado com a home do outro aberta; agora as mudanças são juntadas e enviadas, e o computador novo só precisa sincronizar.
* **Chave de recuperação no segundo computador.** A configuração com "Já uso o EnvGuard em outro computador" criava uma chave de recuperação que não abria nada. Agora a chave de recuperação é uma só para o cofre, a do primeiro computador, e o computador novo passa a usá-la ao receber o acesso.
* **"Sem nome" na lista de computadores.** A chave de recuperação aparecia no computador novo como um computador sem nome, com o botão "Tirar acesso". Ela não aparece mais na lista.
* **Aprovação da nova chave de recuperação.** "Criar outra" mostrava a aprovação de "Dar acesso ao cofre para outro computador". Agora a aprovação diz "Trocar a chave de recuperação".

#### Atenção ao atualizar
* Se você já configurou um segundo computador, atualize os dois e, no primeiro, abra a home (`envguard`): o cofre passa a registrar a chave de recuperação, e o segundo computador a adota ao sincronizar. A chave de recuperação criada no segundo computador pode ser apagada.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.0...v0.4.1

## v0.4.0 — 16/12/2026

### O que mudou

#### Novidades
* **Excluir arquivos protegidos pela home.** "Excluir…" na linha de um arquivo, num botão do topo para vários (nada vem marcado; para mais de um, digite "excluir N") e em "A organizar". Uma aprovação no navegador vale para o lote. Do cofre, os arquivos saem com um commit e as versões anteriores ficam no histórico; da pasta do projeto, o aviso diz quando o arquivo não está no git e não volta. Para reimportar, use *Enviar arquivos* (doc 06 §16).

#### Correções
* Depois de atualizar pela home, ela reabre na versão nova, e não mais no `envguard.old`.
* "Remover do cofre" não abre mais "Escolher a pasta" para uma entrada que tem remote.
* No macOS e no Windows, arquivos excluídos e arquivos que saem de "A organizar" agora entram no commit do cofre.

#### Atenção ao atualizar
* Vindo da 0.3.0, a home pode reabrir no `envguard.old` uma última vez (a correção vale a partir desta versão). Feche a home e abra `envguard` de novo.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.3.0...v0.4.0

## v0.3.0 — 16/12/2026

### O que mudou

#### Novidades
* **Tags de ambiente.** Cada arquivo protegido tem uma tag (`dev`, `prd`…), sugerida pelo nome e editável. `envguard run dev -- <comando>` e `envguard edit dev` escolhem o arquivo pela tag.
* **"A organizar".** Os arquivos enviados pela home são cifrados na hora e ficam em "A organizar" até você ligá-los a um projeto; dá para trocar a tag pela home (doc 06 §15).

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.2.1...v0.3.0

## v0.2.1 — 16/12/2026

### O que mudou

#### Correções
* O envio pela home não repete destinos, o índice não mostra órfãos por padrão e modelos `.env.example` são aceitos.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.2.0...v0.2.1

## v0.2.0 — 16/12/2026

### O que mudou

#### Novidades
* **Cofre local** (doc 05): os arquivos cifrados ficam num repositório git do usuário, com commit automático e acesso para outros computadores pela home.
* **Home como lugar único de configuração** (doc 06): `envguard` abre a home ou o setup; Projetos, Cofre, Auditoria e Configuração.
* **Enviar arquivos `.env` pelo navegador**, um ou vários.
* **Atualização assinada e desinstalação pela home.**
* Exportação pela home e pelo editor, janela opcional sem reautenticação e chave de recuperação no setup.

#### Correções
* Caminhos do cofre no macOS e no Windows, e a auditoria abre dentro da home.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.1.3...v0.2.0
