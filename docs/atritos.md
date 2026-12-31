# Atritos de uso: observações para decidir

Lista viva de pontos em que a pessoa faz mais esforço do que o necessário: passos, cliques, aprovações, esperas, textos ou decisões que poderiam sumir. Cada item tem uma proposta e o esforço estimado. As tabelas são observações; o que o autor decidiu está em "Decisões do autor", no fim. O que foi aprovado vira issue e passa pelo refinamento antes de implementar.

Esforço: **P** (pequeno, horas), **M** (médio, um dia), **G** (grande, precisa de spec).

## Aprovação

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| App autenticador, duas operações seguidas | Cada código vale uma vez. Quem edita e logo depois exporta espera até 30 s pelo próximo código. | Na tela de aprovação, quando o código acabou de ser usado, dizer "aguarde o próximo código (N s)" em vez de recusar. Avaliar se a janela sem reautenticação (`01` §10.7) deveria vir sugerida no setup. | P |
| Configuração | As aprovações da Configuração ainda abrem numa janela própria; Editar, Exportar e Cofre já aprovam na mesma janela (§27.3). | Levar a Configuração para a mesma janela. | M |
| Exportar | Depois do download, a página não volta sozinha à home; é preciso clicar em "Voltar à home". | Voltar sozinha alguns segundos depois do download, sem tirar o botão. | P |

## Instalação e abertura

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Windows atualizado da rc.6 pela home | O atalho continuava abrindo um terminal até reinstalar. | Feito: a home refaz o atalho ao abrir (§27.12). Conferir no Windows. | feito |
| WSL antigo (sem `wslg.exe`) | O atalho do Windows para o WSL ainda abre um terminal. | Na Configuração → Avisos, dizer que o WSL da Microsoft Store abre sem terminal, com o comando `wsl --update`. | P |
| WSL com navegador padrão | A home aberta pelo atalho roda escondida e só fecha em 30 min ou com `envguard home --fechar`. | Mostrar na página um botão "Encerrar a home" quando não há janela própria. | P |
| Instalação no Windows | Instala por comando no PowerShell. | winget (sem mudar o programa) e, depois, Microsoft Store. Adiado pelo autor em 19/12/2026. | M/G |

## Projetos e envio

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Conferir: tag e projeto | Pedia o caminho da pasta em vez do nome do projeto. | Feito: lista com os nomes (§24.12). | feito |

## Da avaliação de jornadas (19/12/2026)

Avaliação no ambiente isolado com dados fictícios. Não tocam decisões de segurança, salvo quando a coluna diz o contrário.

### Prioridades (ganho/esforço)

1. **Home bloqueada por operação abandonada** (P/M): quem fecha a aba do editor ou da aprovação fica até cerca de 10 min com "outra operação ainda está aberta", sem link e sem prazo; a explicação só aparece no terminal. Proposta: no erro, "Voltar à operação aberta" (o editor reabre na mesma URL) e "Cancelar essa operação"; no mínimo, até que horas dura o bloqueio.
2. **"Adicionar arquivo…" no cartão do projeto** (P): hoje "Enviar arquivos" fica dentro de "Proteger um projeto", onde ninguém procura para um projeto que já existe; são 6 passos. Com o projeto já escolhido, seriam 3.
3. **Fim do setup** (P): botão "Abrir a home" em vez de "feche e rode envguard" (3 passos no terminal). Para a chave de recuperação, "Abrir a pasta" e "Já guardei: apagar daqui"; o item do Início sobre a chave também não tem botão hoje.
4. **Busca em Projetos** (P): esconder os projetos que não batem com a busca (hoje eles ficam como "0 arquivos"), filtrar ao digitar, cartões recolhidos por padrão.
5. **Textos depois de agir** (P): nome do projeto em vez de `local/…`; exemplo com a tag real (`envguard run prd -- …`); "reinicie o comando para usar o valor novo" depois de salvar; comando copiável depois de proteger; o instalador dizendo `envguard` em vez de `envguard setup`.

### Primeiro uso

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| `install.sh` | Sem `~/.local/bin` no PATH, é preciso editar o `.bashrc` e abrir outro terminal. | Oferecer acrescentar ao `.bashrc` (s/N) ou mostrar o caminho completo para o primeiro uso. | P |
| Setup, app autenticador | A página diz "Nome da conta no app: EnvGuard", mas o QR grava `EnvGuard:ana@host`. Windows e WSL viram duas contas quase iguais no app. | Mostrar o nome real e incluir o computador ou o lado ("EnvGuard · DEV-2024 · WSL"). | P |
| Setup, primeiro computador | O repositório "é conectado depois, pela home": mais uma pendência, um modal e um código. | Campo opcional do repositório privado no próprio setup. | M |
| `envguard init` na primeira vez | Vira o servidor da home e prende o terminal. | Dizer que a home fica aberta ali, ou abrir a home separada como o atalho. | P/M |
| Depois de "Proteger" | Tudo num parágrafo; a página fica no POST, e recarregar repete o envio. | Caixa curta com bloco copiável `cd … && envguard run -- <comando>`; redirecionar para Projetos. | P |
| `envguard run` fora de projeto | Mesma mensagem para a pasta pessoal e para uma pasta com `.env` ainda não protegido. | Separar os dois casos. | P |

### Dia a dia

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Depois de salvar no editor | Mostra o caminho do cofre e "Adicionadas: nenhuma…"; a busca anterior se perde. | Uma frase com o nome do projeto e "reinicie o comando"; manter o filtro. | P |
| Conferir: tag e projeto | O projeto novo pede a pasta digitada, sem o seletor de pastas; a ajuda tem 4 linhas. | Usar o seletor de pastas; ajuda em uma linha. | P |
| Envio, resultado | "Apague os arquivos originais" deixa a pessoa procurando o arquivo. | Oferecer apagar `~/Downloads/<nome>` quando o conteúdo é o mesmo. | M |
| Run → editar → run | Cada volta pede um código novo. | Sugerir a janela "Sem novo código por" depois da 2ª aprovação em 5 min, com o aviso de risco. Toca o `01` §10.7: só sugere, o padrão continua 0. | P |

### Segundo computador, WSL e Windows

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| WSL com o mesmo cofre do Windows | Cerca de 15 passos e 2 códigos, indo e voltando entre os lados. | O setup do WSL espera o acesso e sincroniza sozinho; depois procura as pastas pelo remote e oferece "Ligar todas". | M |
| Conectar repositório | Obriga a sair para o GitHub e criar o repositório à mão. | Com o `gh` logado, botão "Criar repositório privado". | M |
| Computador novo | Os projetos sem remote pedem "Escolher a pasta" um por um. | "Procurar em ~/src" uma vez, com confirmação em lista. | M |
| Cofre × Projetos | Os projetos aparecem duas vezes, e o Cofre usa termos como "ligação manual" e "local/…". | Cofre só com o estado da sincronização e dos computadores. | P |

### Exportar e recuperar

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Exportar… | Vem tudo marcado; para mandar um arquivo, desmarca-se o resto. | "Exportar…" também no arquivo e no projeto. | P |
| Arquivo exportado | `.zip.age` com caminhos do cofre; quem recebe precisa do `age`, descompactar e enviar cada arquivo. | Um arquivo só sem zip; "Gerar senha"; o envio aceitar `.age` com a senha, decifrando em memória. Este último toca a regra de nada em texto puro no disco. | M |
| Perdi meu computador | O setup pede o caminho do arquivo da chave; quem a guardou no gerenciador de senhas precisa criar o arquivo antes. | Aceitar colar a chave, além do caminho. | P/M |

### Desinstalar

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Projetos com hook | "Remover hook" um por projeto; para deixar o EnvGuard, a pessoa exporta e copia cada `.env` à mão. | "Remover todos os hooks"; "Devolver o .env a cada pasta" toca o `01` §10.8 (a CLI nunca grava o arquivo) e pediria autenticação completa. | P/M |
| Windows + WSL | Duas desinstalações; o outro lado continua dando acesso a um computador que não existe mais. | Oferecer "Tirar o acesso deste computador do cofre" ao desinstalar. | P |

## Da bateria de QA (19/12/2026): decisões de produto

Itens que a bateria achou e que pedem decisão do autor antes de mudar.

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| `.env` esquecido na pasta (modelo do cofre) | Com o cofre, o `.env.enc` não fica na pasta do projeto. Um `.env` em texto puro deixado ali (ou numa pasta nova) nunca aparece como aviso nem pendência. | Procurar `.env` em texto puro nas pastas registradas dos projetos e mostrar no Início "há um .env sem proteger em …", com Proteger. | M |
| Excluir | Ainda aprova numa janela nova, e a home não mostra o resultado; ao negar aparece "Nada foi liberado", que não faz sentido para uma exclusão. | Aprovar na mesma janela (§27.3), como Editar e Exportar. | M |
| Repositório do cofre | Depois de conectado, não há como trocar o endereço pela home. O endereço aceita o repositório de trabalho de um projeto. | "Trocar repositório" na Configuração, recusando o repositório de um projeto. | M |
| Chave de recuperação nova | A chave antiga continua em `~/` e ainda abre o histórico do repositório. | Depois de criar outra, oferecer apagar a antiga e explicar o histórico. | P |

## Do reteste (19/12/2026)

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Editor → Baixar… | O editor já foi aprovado, mas baixar o mesmo arquivo pede um segundo código, numa janela nova. É o que a spec diz hoje (§27.13). | Baixar o arquivo aberto no editor sem nova aprovação, já que os valores estão na tela. Toca o `01` §10.8, que pede autenticação completa em toda exportação. | P (decisão) |
| Depois do download | Até clicar em "Voltar à home", a exportação segura a home por até 10 min. | Liberar a home assim que o download termina. | P |
| Editor expirando | No aviso de 2 minutos, não há como estender o prazo, e o que foi digitado se perde. | Botão "Mais 10 minutos" no aviso. Toca o prazo da operação: a aprovação continua uma só. | P/M |
| Aprovação pela home | "Negar" e "← Voltar para a home (sem aprovar)" parecem a mesma coisa. | Um só caminho ("Negar e voltar"), ou explicar a diferença. | P |
| Desinstalar → tudo | Duas aprovações seguidas: desinstalar e tirar o acesso. | Um pedido só, mostrando as duas ações. | M |
| Verificar atualização | A resposta é "Recarregue a página em alguns segundos". | A página mostra o resultado sozinha. | P |
| Cofre logo depois de gravar | Por um instante aparecem "1 alteração ainda não enviada" e "Tentar de novo", porque o envio é em segundo plano. | Mostrar "Enviando…" enquanto o envio estiver em andamento. | P |
| Procurar no Cofre | As pastas procuradas ficam até a home fechar, e não há como esquecê-las. | "Esquecer" em cada pasta procurada. | P |
| Terminal | Um comando desconhecido imprime a ajuda inteira, e o erro some no topo. | Só o erro e "envguard help". | P |
| `init` num projeto já protegido | Abre a home e o modal só para mostrar um erro. | Avisar direto no terminal. | P |
| `run`/`init` com o setup aberto | Dizem "ainda não foi configurado" e não reabrem a configuração. | Reabrir a página do setup que está aberta. | P |
| Perdi meu computador | Três janelas em sequência: setup, aprovação e home. | Aprovar na mesma janela do setup. | M |
| Setup, passo 2 → 1 | Quem volta e continua digita de novo o código do app, que já foi verificado. | Lembrar a verificação enquanto o setup estiver aberto. | P |
| Último uso "· editor" | Aparece mesmo quando a pessoa só abriu o editor e cancelou. | Distinguir "editado" de "aberto". | P |
| Projetos com muitos itens | Todos os cartões vêm abertos, e a página fica muito longa. | Recolher por padrão (já está entre as prioridades). | P |

## Do teste da v0.5.0 (20/12/2026)

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Toda a home | A navegação fica lenta em todas as páginas, e piora com o número de projetos: cada página chamava o git várias vezes por arquivo do índice (com 3 projetos, 34 chamadas no Início, 15 em Projetos, 19 no Cofre), e cada chamada custa dezenas de milissegundos no Windows. | Feito: o git é chamado no máximo uma vez por repositório e por pergunta; o repositório e o remoto de cada pasta ficam guardados na memória até a configuração do repositório mudar; o Início monta o índice uma vez. Com 3 ou 6 projetos: 4 chamadas no Início e no Cofre (o estado do cofre), nenhuma em Projetos e Configuração. | Feito |
| Toda a home, depois de gravar | Com o envio do cofre em andamento (rede lenta ou sem resposta), uma gravação pela home (Renomear, Usar como padrão) esperava o envio terminar: até 20 s, porque a gravação e o envio usavam a mesma trava. E as páginas ainda perguntavam ao git o estado do cofre (6 chamadas no Início e no Cofre, 32 em Desinstalar, com repositório). | Feito (decisão do autor, 20/12/2026: "nada na tela deveria consultar o git diretamente"): duas filas na home (doc 06 §25.8). A página grava, registra o evento e responde; só a fila do git roda git, em rodadas a cada 2 s, sem segurar a gravação durante a rede. Nenhuma chamada ao git nas páginas e nas ações; gravar com o envio parado leva milissegundos. Uma mudança feita fora da home aparece na página depois de uma rodada (a página seguinte). | Feito |
| Home, Usar como padrão ou Adicionar pasta numa pasta nova | Uma ação que grava a partir do que o git diz sobre uma pasta que a home ainda não conhecia pergunta pela fila do git e, com a rede parada, espera a rodada em andamento (até 40 s). Pastas já vistas pela home respondem na hora. | Avaliar com o autor: aceitar, ou deixar só essa pergunta local (sem rede) rodar fora da fila. | Pequeno |

## Do teste da rc.14 em ambiente isolado (21/12/2026)

| Onde | Atrito | Proposta | Esforço |
|---|---|---|---|
| Enviar arquivos | Cada envio já cifra e guarda em "A organizar" ao clicar em Continuar; quem fecha o Conferir e tenta de novo acumula `-2`, `-3`… | Guardar só ao confirmar, ou reaproveitar o arquivo da tentativa anterior | M |
| Enviar com nome que o projeto já tem | O conflito só aparece depois de guardar; o arquivo fica em "A organizar" e a pessoa precisa Ligar e depois Renomear | Apontar o conflito na linha do Conferir, antes de guardar | P |
| Projetos, depois de renomear | O nome antigo vira "N arquivos que não existem mais estão escondidos" | Não contar como sumido o que foi renomeado | P |
| Aprovação pelo terminal | "Pedido por sh sh bash 2.1.353-c6b40d2 server Relay(1860)": a cadeia de processos é ruído | Mostrar só o comando pedido e o programa que o chamou | P |
| Editor ou aprovação fechados sem concluir | A operação fica aberta e segura a próxima ação até cancelar ou expirar (~10 min) | Cancelar sozinha quando a janela fecha | M |
| Início | "Tudo certo" mesmo com o envio ao repositório pendente ou falhando; só o Cofre mostra, sem o motivo | Item no Início com o motivo e "Tentar de novo" | P |
| Segundo computador sem acesso | Botões Editar em arquivos que este computador ainda não lê | Esconder ou explicar até ter acesso | P |
| Conferir a 420 px | A tabela perde os cabeçalhos e o número de variáveis fica solto | Rótulo na própria célula em telas estreitas | P |
| Configuração | Não há como renomear o computador; nome longo é cortado em 60 caracteres sem aviso | "Mudar" o nome na Configuração; avisar o corte no setup | P |
| Exportar | Alerta vermelho do texto puro aparece com "Cifrado" marcado; Baixar fica no fim de uma página longa | Alerta só no texto puro; botões fixos no rodapé | P |
| "Já guardei: apagar daqui" no Início | Leva para a Configuração em vez de confirmar ali | Confirmar no próprio Início | P |
| Setup cancelado | "Pode fechar esta janela" não diz como recomeçar | Dizer "rode envguard de novo" | P |
| Importar zip | Arquivos importados chegam como `.env.enc`, `.env-2.enc`, `.env-3.enc` | Usar o nome do arquivo de dentro do zip | P |

## Do teste do autor com um projeto real (21/12/2026)

| Atrito | O que muda |
|---|---|
| Depois de aprovar um `run`, o terminal não diz nada; só a negação aparece. | Linha "EnvGuard: aprovado. Rodando … com N variáveis de …" (issue #31, T218). |
| A palavra "home" ainda aparece para quem usa (páginas, terminal, manual), mas não existe mais uma "home": existe o app EnvGuard como um todo. | Trocar "home" por "o EnvGuard" / "o app" em todo texto para o usuário e no manual; `envguard home` continua só como comando interno. `TestNoJargonInUserText` passa a recusar "home". Entra no refinamento da leva Wails + celular (decisão do autor, 21/12/2026). |
| A página de aprovação mostra todos os métodos de uma vez (passkey com Windows Hello, código do app autenticador, e o celular viria a seguir), além dos detalhes do pedido: muita leitura para uma confirmação. | Padrão de mercado: só o método padrão, escolhido na Configuração, com um botão. "Usar outro método" leva a uma tela com os métodos disponíveis. Detalhes do pedido continuam recolhidos. Entra no refinamento da leva Wails + celular (decisão do autor, 21/12/2026). |
| No teste da aprovação pelo celular (S13), o autor aprovou sem conferir o código de conferência. | O celular mostra operação, projeto e computador, ou pede que se toque no código certo entre três (a decidir no S13). |
| Com a ligação do WSL com o Windows caída, `envguard` diz que abriu a janela, mas nada abre. | Avisar que não abriu, mostrar o endereço e sugerir `wsl --shutdown` (a decidir). |

## Da implementação da aprovação pelo celular (22/12/2026)

| Atrito | O que muda |
|---|---|
| Criar o retransmissor pede conta na Cloudflare, criar o worker, colar o código e associar um KV: é o passo mais longo de todo o EnvGuard, e só existe porque o projeto não tem servidor. | Por ora, o passo a passo no modal, com o código pronto e o nome fixo, para colar só o subdomínio. A decidir: um botão "Implantar na Cloudflare" (precisa de um repositório com o worker) ou um retransmissor oferecido pelo projeto, que muda "sem servidor". |
| No iPhone, o app instalado não vê o que o Safari guardou nem tem leitor de QR na página: o código precisa ser digitado. | A tela do Safari mostra o código antes de instalar, e o código tem 8 caracteres sem 0/O e 1/I/L. A decidir: ler o QR por uma biblioteca na página (aumenta o que precisa ser conferido, R40). |
| Parear pede dois toques no celular (passkey, depois avisos), porque o iPhone exige um gesto da pessoa para cada permissão. | O botão muda de "Parear" para "Ligar os avisos" depois da passkey. |
| No setup, "Escaneie o código com o app do seu celular" levou o autor a abrir o app do EnvGuard no celular, que só pareia; ele usou a câmera, e o iPhone abriu "Adicionar Código de Verificação" do app Senhas, sem dizer que isso serve (teste da rc.16). | O setup nomeia os apps autenticadores, diz que não é o app do EnvGuard e ensina o caminho do iPhone (câmera → **+** → app Senhas). Resolvido no doc 06 §40 (#32): o celular passa a ser o método recomendado do setup, e o app lê o QR sozinho. |
| A página do celular muda com as versões; uma versão antiga do EnvGuard deixa de parear quando a página publicada muda (aprovar continua). | Mensagem diz que a página não é a desta versão; atualizar resolve. Desde a issue #46 (doc 06 §52), uma página mais nova assinada pelo projeto é aceita. |

## Decisões do autor (20/12/2026)

O autor revisou os itens abertos um a um e aceitou as recomendações: **S** entra na próxima leva, para testar tudo de uma vez; **N** não será feito.

| # | Item | Decisão |
|---|---|---|
| 1 | Operação abandonada segura a home: "Voltar à operação" e "Cancelar" | S |
| 2 | Código do app já usado: "aguarde o próximo código" | S |
| 3 | Configuração aprova na mesma janela | S |
| 4 | Excluir aprova na mesma janela, com o texto certo ao negar | S |
| 5 | "Perdi meu computador" aprova na janela do setup | S |
| 6 | Um só caminho na aprovação: "Negar e voltar" | S |
| 7 | Desinstalar tudo num pedido só | S |
| 8 | Editor → Baixar sem nova aprovação (toca `01` §10.8) | N |
| 9 | Editor: "Mais 10 minutos" no aviso de prazo | S |
| 10 | Sugerir a janela sem novo código depois de 2 aprovações | N |
| 11 | Instalador oferece pôr `~/.local/bin` no PATH | S |
| 12 | Nome da conta no app autenticador com computador e lado | S |
| 13 | Campo do repositório privado no setup | S |
| 14 | `init` na primeira vez abre a home separada | S |
| 15 | Comando copiável depois de Proteger | S |
| 16 | `run` fora de projeto: separar os casos | S |
| 17 | Chave de recuperação: "Abrir a pasta" e "Já guardei: apagar daqui" | S |
| 18 | Setup, passo 2 → 1 lembra a verificação | S |
| 19 | `run`/`init` reabrem o setup aberto | S |
| 20 | WSL antigo: aviso com `wsl --update` | S |
| 21 | Botão "Encerrar a home" | S |
| 22 | Comando desconhecido: só o erro e "envguard help" | S |
| 23 | `init` em projeto protegido avisa no terminal | S |
| 24 | Busca em Projetos filtra, esconde e recolhe | S |
| 25 | "Adicionar arquivo…" no cartão do projeto | S |
| 26 | Depois de salvar no editor: frase curta, "reinicie", busca mantida | S |
| 27 | Enviar arquivos: seletor de pastas no projeto novo | S |
| 28 | Oferecer apagar o original em Downloads | S |
| 29 | Cofre só com sincronização e computadores | S |
| 30 | "Enviando…" no Cofre | S |
| 31 | "Esquecer" pasta procurada | S |
| 32 | Último uso: "aberto" × "editado" | S |
| 33 | Verificar atualização mostra o resultado sozinha | S |
| 34 | Aviso de `.env` sem proteção nas pastas dos projetos | S |
| 35 | Oferecer apagar a chave de recuperação antiga | S |
| 36 | "Trocar repositório" na Configuração | S |
| 37 | "Exportar…" por arquivo e por projeto | S |
| 38 | Exportado sem zip, "Gerar senha", envio aceita `.age` só em memória | S |
| 39 | "Perdi meu computador" aceita colar a chave | S |
| 40 | "Remover todos os hooks" | S |
| 41 | Devolver o `.env` a cada pasta ao desinstalar (texto puro no disco) | N |
| 42 | Oferecer "Tirar o acesso deste computador" ao desinstalar | S |
| 43 | Setup do WSL espera o acesso, sincroniza e oferece "Ligar todas" | S |
| 44 | "Criar repositório privado" com o `gh` logado | S |
| 45 | Computador novo: "Procurar em ~/src" com confirmação em lista | S |
| 46 | Depois de exportar, liberar a home e voltar sozinha | S |
| 47 | Textos com a tag real; instalador diz `envguard` | S |
| 48 | Fila do git responde perguntas locais durante um envio | S |

## Da jornada simulada do celular (22/12/2026, doc 06 §40)

Feita por escrito antes das telas, como o autor pediu depois do achado do app autenticador: da instalação à primeira aprovação, no Windows e no iPhone.

| Onde | Atrito | Decisão |
|---|---|---|
| Pareamento, primeira vez | Instalar o app na tela de início leva minutos; o código vencia em 5 e a pessoa voltava a um QR morto. | O QR se renova sozinho enquanto a página espera; um código já lido vale até o fim dos seus 5 minutos. |
| iPhone, depois de instalar | O Safari e o app não dividem dados: a pessoa precisa ler o QR de novo, agora pelo app, e não sabia disso. | A página do Safari diz "abra pelo ícone e toque em Ler o QR; o QR continua na tela do computador". |
| App sem pareamento | Abria em "Nenhum pedido agora", e a câmera não aparecia no iPhone. | Abre em "Parear com o computador" com **Ler o QR**; leitor embutido no iPhone. |
| Celular como único método | Sem aviso (modo foco, avisos desligados), a página não tinha outra saída. | **Mandar de novo** e o pedido buscado pelo app ao abrir. |
| Celular perdido | Com o celular como único método, sobrava só a chave de recuperação. | O Início sugere a passkey deste computador como reserva; remover o único celular é recusado. |
| Retransmissor | Criar o worker na Cloudflare é o passo que mais pesa. | **Implementado em 25/12/2026** (issue #43, doc 06 §49): o do EnvGuard já escolhido, ou o da pessoa, com documentação. Falta pôr o comum no ar. |

## Do teste da rc.17 no Windows (22/12/2026)

| Onde | Atrito | Decisão |
|---|---|---|
| Instalador do Windows | Com um `envguardw.exe` rodando em segundo plano (o `--fechar` dizia que o EnvGuard não estava aberto), o `install.ps1` parava em "Não é possível criar um arquivo já existente". | Corrigido: o instalador renomeia o programa em uso para `.old.exe`. A investigar: qual processo ficou rodando sem o `--fechar` ver. |
| Setup, retransmissor | O endereço como a Cloudflare mostra, sem `https://`, era recusado; o worker do spike respondia 404 e a tela dizia "não respondeu". | Corrigido: aceita sem `https://`, e o 404 diz que o worker não é o retransmissor do EnvGuard. |
| Cloudflare | Worker publicado pelo wrangler não deixa editar o código pelo painel; "Bindings" não fica em Settings no painel atual. | **Corrigido em 25/12/2026** (issue #43): o passo a passo de colar código saiu; o worker é publicado pelo botão ou pelo terminal, já com o armazenamento. |
| Duas instalações | O autor não sabia qual instalação (principal, de teste, WSL) tinha aberto o setup; o comando passado instalou a RC na principal. | A pensar: mostrar o nome da instalação e a versão no cabeçalho de toda página; nas instruções de teste, sempre o `install-rc`. |
| Desinstalar | No fim da desinstalação, a janela não fecha sozinha. | Corrigido na issue #42 (doc 06 §48), 24/12/2026; falta conferir no Windows de verdade. |
| Desinstalar | Uma instalação ainda não configurada não pode ser desinstalada pela janela; foi preciso apagar à mão. | Corrigido na issue #42 (doc 06 §48), 24/12/2026; falta conferir no Windows de verdade. |
| Desinstalar, Windows | Depois de "Remover tudo" nas duas instalações, ficaram o `envguardw.exe` e o `envguard-janela.exe` (em uso) e, em `%LOCALAPPDATA%`, o `home.log` e as pastas `janela`, `janela-wsl` e `navegador`. Sem chave nem cofre. | Corrigido na issue #42 (doc 06 §48), 24/12/2026; falta conferir no Windows de verdade. |

## Do teste da rc.18 no Windows com o iPhone (24/12/2026)

| Onde | Atrito | Decisão |
|---|---|---|
| Setup, celular | **Problema 1 (grave).** A configuração expirou depois de o celular já estar pareado. O celular ficou parado em "Celular pareado", o computador perdeu o pareamento e, ao abrir de novo, tudo começava do zero. O autor precisou apagar o ícone do iPhone e refazer tudo. Causa: o setup tem um prazo único de 10 minutos, que não recomeça a cada passo, e só grava no fim. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: o prazo conta da última ação, e não do começo; avisar antes de expirar; ao abrir de novo, o celular oferece ler outro QR sem reinstalar o ícone. Guardar o pareamento antes do fim do setup precisa de decisão (estado novo). |
| Setup, fim | **Problema 2 (grave).** No fim da configuração apareceu um erro do navegador, sem código, e a janela fechou; o autor reabriu pelo terminal. A configuração foi salva. Causa do fechamento: a janela (`ServerWatch`, `janela/main.go`) vigia só a porta da configuração; quando ela passa para o EnvGuard, em outra porta, a antiga para e a janela se fecha. Causa provável do erro (não reproduzida): em `…/seguir`, um pedido cancelado já encerra o servidor da configuração, antes de o EnvGuard estar pronto (aqui levou 3 s); um clique em "Ir para o EnvGuard" nesse intervalo cai numa porta fechada. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: a janela acompanha a porta nova; o servidor da configuração só para depois de levar a janela; teste com o programa da janela de verdade. |
| App do celular, segundo pedido | **Problema 3 (grave).** A primeira aprovação de SSH pelo iPhone funcionou. Na segunda, tocar no aviso não abriu o pedido; ele só apareceu ao fechar e abrir o app. Causa provável (falta confirmar num iPhone): com o app já aberto, só o recado do aviso (`postMessage`) e a volta ao app (`visibilitychange`) atualizam a tela, e o iPhone pode perder os dois com o app suspenso; o toque só tenta focar a janela, sem alternativa; e a tela espera a rede antes de mostrar o pedido que o aviso já guardou. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: mostrar primeiro o pedido guardado e depois buscar na rede, com prazo; atualizar também em `pageshow` e `focus` e, com o app na tela, de poucos em poucos segundos; no toque, abrir o app se o foco falhar. |
| Aprovação pelo celular, janela no computador | **Problema 4 (atrito grande).** O fluxo funciona, mas cada pedido abre também uma janela no computador, além do app do celular. Pedido do autor: no caminho feliz, só o celular; a janela do computador abre apenas quando algo sai do normal. | **Implementado em 24/12/2026** (issue #35, doc 06 §43), falta conferir no teste. A refinar (issue, doc 06 e Figma antes do código): o terminal diz que o pedido foi para o celular; a janela abre só se o aviso não sair, se ninguém responder em alguns segundos ou se a pessoa pedir (Mandar de novo, reserva). Conferir na especificação que nenhuma garantia depende da janela. |
| Chaves SSH, instalar a chave nova | **Problema 5.** O autor não achou onde instalar a chave: é um link pequeno e cinza, dentro do quadro da chave antiga. O nome muda conforme o estado (Instalar no servidor / Instalar outra chave), e o texto de ajuda da tela cita o que não está ali. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: um nome só, com destaque de botão; e, na chave nova sem servidor, oferecer "Instalar num servidor que já uso". **Refeito em 30/12/2026** (issue #60, doc 06 §69, v0.7.0-rc.9): **Levar aos servidores** é o botão principal da chave; falta conferir com servidores reais. |
| Chaves SSH, teste | **Problema 6.** Depois de conectar pelo terminal com `ssh`, a tela ainda pede "Testar a conexão" e não mostra "Conectou". | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: a conexão que deu certo pelo terminal também vale como teste. |
| Chaves SSH, comando | **Problema 7.** Na instalação de teste, a tela mostra `envguard ssh servidor`, que ali não existe: o comando é `envguard-rc` (ou `eg-rc`). | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: mostrar o comando da própria instalação. |
| `ssh` com comando | **Problema 8.** `eg-rc ssh servidor hostname` recusa e manda digitar de novo com `--`, citando `envguard` em vez do comando da instalação. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A pensar: aceitar sem o `--`, como o ssh faz; no mínimo, mostrar o comando certo da instalação, pronto para copiar. |
| WSL, abrir a configuração | **Problema 9 (grave).** Com o EnvGuard do Windows fechado, `eg-rc` no Ubuntu diz "a configuração abriu na janela do EnvGuard", e nada abre. Causa: o Windows deixou o arquivo `janela-wsl` ao fechar; o WSL conclui que ele está aberto, não recebe resposta e escreve o endereço só no `home.log`; o terminal anuncia sucesso sem conferir. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: o Windows apaga o arquivo ao fechar; sem resposta, o WSL abre a janela do Edge, como faz sem o arquivo; e o terminal só diz que abriu depois de abrir, ou mostra o endereço. |
| WSL, janela do Windows | **Problema 10 (grave).** Mesmo com o EnvGuard do Windows aberto, o WSL não mostra a janela. Causa: neste computador (WSL com rede espelhada), o Windows usa a porta reserva (23615, controle 23715), mas o WSL só procura na principal (47715), em `askWindowsApp`. Assim, a janela do WSL nunca abre aqui. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: o WSL tenta também a porta reserva, com teste dos dois casos; sem resposta, cai para a janela do Edge. |
| WSL como anexo do Windows | **Pedido 11 (do autor).** O WSL deveria ser um anexo do Windows: ao instalar no Windows, uma única pergunta ("Usar também no WSL?") e o resto transparente, inclusive o pareamento do celular e o cofre. Hoje são duas instalações, dois setups, dois pareamentos e um "Dar acesso". | **Implementado em 24/12/2026** (issue #36, doc 06 §44), falta conferir no teste. A refinar (issue, doc 06 e Figma antes do código); revisa a decisão do doc 06 §20, que trata Windows e WSL como computadores separados. Ideia inicial: o Windows instala e configura o WSL; o WSL cria a própria chave, e uma aprovação só, no Windows, dá o acesso ao cofre e leva a configuração do celular. A decidir: como passar a configuração entre os lados sem deixar chave em arquivo; mais de uma distribuição; atualizar e desinstalar os dois juntos; o que fazer quando a integração do WSL trava. Conferir as garantias e os riscos no doc 01. |
| Setup, retransmissor | Com o endereço errado, a tela diz só "O retransmissor não respondeu", sem mostrar o endereço que tentou. | **Corrigido em 24/12/2026** (issue #37), falta conferir no teste. A corrigir: mostrar o endereço tentado e a diferença entre nome que não existe e falta de resposta. |
| Setup, cofre | Quem recomeça do zero não consegue usar o repositório do cofre antigo: o setup pede um vazio, e o GitHub não deixa apagar o ramo principal. Só excluindo e criando de novo. | A pensar: o setup oferecer "Começar um cofre novo neste repositório", com confirmação do que se perde. |

## Do teste da rc.19 no Windows com o iPhone (24/12/2026)

| Onde | Atrito | Decisão |
|---|---|---|
| App do celular, depois de atualizar | **Problema 12 (grave).** Ao fechar e abrir o app, ele voltou para "Parear com o computador", como se nunca tivesse sido pareado. A tela aparece quando a lista de computadores do app está vazia ou quando sobrou um pareamento começado. Causa confirmada pelo autor: ele apagou o ícone e adicionou de novo; o iPhone apaga junto os dados do app e os avisos. O app não explica isso. | **Corrigido em 24/12/2026** (issue #39, doc 06 §45), falta conferir no teste: o mesmo celular religa ao ler o QR, e **Cancelar** volta para a tela de antes. A investigar: conferir se o aviso ainda chega e aprova sem parear de novo. A pensar: o app refazer a lista a partir de um pedido que chega pelo aviso, e **Cancelar** da câmera voltar para a tela em que estava. |
| Celular como único método, app perdido | **Problema 13 (grave).** Quem reinstala o ícone precisa parear de novo, e parear pede a aprovação do próprio celular. Sem a reserva, a pessoa fica presa, mesmo com o cofre e o computador em ordem. | **Corrigido em 24/12/2026** (issue #39, doc 06 §45), falta conferir no teste. Pendente: pedir a reserva já no setup. A decidir: aprovar o novo pareamento com a chave de recuperação; pedir a reserva já no setup; e avisar no app para não apagar o ícone. |
| Parear um celular, janela | **Problema 14.** Parear pedia aprovação antes de mostrar o QR, mesmo com o retransmissor já configurado; e a janela dizia sempre "Pede o celular antes", mesmo com o Windows Hello cadastrado. | **Corrigido em 24/12/2026** (issue #39, doc 06 §45), falta conferir no teste. |
| Parear um celular, religar (rc.20) | **Problema 15.** Celular em "Esperando o computador" e computador em "Esperando o celular", para sempre: a resposta que não conferia era descartada calada. | **Corrigido em 24/12/2026** o silêncio (doc 06 §45.2, T275, T276). A causa no iPhone falta confirmar com o autor. |
| App do celular, religar (rc.21) | **Problema 16.** O iPhone mostrou 4 chaves do EnvGuard: cada instalação refeita do computador deixa uma, todas com o nome "EnvGuard · computador". Não dá para saber qual é a atual; a pessoa escolhe no palpite. | **Corrigido em 24/12/2026** (issue #40, doc 06 §46.2 e §46.3), falta conferir no teste. Causa confirmada no teste: a chave do pareamento foi trocada por outra mais nova do mesmo computador. |
| Celular como único método, chave perdida (rc.21) | **Problema 17 (grave).** Sem a chave do iPhone, não há como aprovar nada nem parear outro celular; a única saída era refazer a configuração à mão. | **Corrigido em 24/12/2026** (issue #40, doc 06 §46), conferido pelo autor na rc.22 com o iPhone: a chave de recuperação liberou o celular, e ele voltou a aprovar. |
| Configuração → Recuperação, Incluir | **Problema 18.** **Incluir** a chave de recuperação em todos os arquivos sempre falhava, com "essa é a chave de recuperação, não a de um computador". | **Corrigido em 24/12/2026**, com teste. |
| Início, Usar no Ubuntu (rc.22) | **Problema 19.** Depois de aprovar no celular, a janela diz só "Operação aberta: usar o EnvGuard no WSL (já aprovada)". Não diz que está trabalhando, em que passo está nem quando terminou; parece parada. No Ubuntu, a configuração tinha chegado em uns 20 segundos. | Corrigido na issue #41 (doc 06 §47), 24/12/2026: a janela mostra os passos e o resultado; falta conferir no aparelho. |
| Página do projeto (rc.22) | **Problema 20.** Quem quis instalar a versão de teste num Ubuntu de outro notebook não achou o link: a página não falava dela, e o link do manual dava 404 (só existe a partir de uma versão oficial). | Corrigido em 24/12/2026: seção **Versão de teste** na página, e links que funcionam na página, no manual e na instalação. |
| Depois de atualizar pela janela, `--fechar` | **Problema 21.** Às vezes, no Windows, `envguard --fechar` dizia que o EnvGuard não estava aberto: ao encerrar, a versão antiga apagava a chave que a nova acabara de gravar. Achado nos testes. | **Corrigido em 25/12/2026**: a chave sai antes de a porta ser liberada, com teste. |
| Parear, depois de publicar a rc.24 | **Problema 22 (grave).** Num segundo Linux, parear falhava com "a página do celular publicada (app.js) não é a desta versão do EnvGuard". A página no ar já era a da rc.24, e só a versão mais nova pareia; a mensagem não dizia para atualizar. Depois da versão final, cada mudança na página impediria de parear quem ainda não atualizou. | **Mensagem corrigida em 27/12/2026**, com teste: ela diz para atualizar, e falha de rede deixou de aparecer como página diferente. Causa confirmada pelo autor: versão anterior; atualizar e parear de novo resolveu. **Decisão do autor (27/12/2026):** não tratar entre versões de teste. **Corrigido em 27/12/2026** (issue #46, doc 06 §52): a página é uma só, e o EnvGuard aceita uma mais nova assinada pelo projeto. |
| Janela do EnvGuard, barra de tarefas (rc.24) | **Problema 23.** A janela aparecia sem o ícone do EnvGuard na barra de tarefas do Windows e na barra do Ubuntu. No Windows, o `envguard-janela.exe` era compilado sem ícone; no Ubuntu, a janela da versão de teste se apresentava como `envguard`, e o atalho é `envguard-rc`. | **Corrigido em 27/12/2026**, com teste (T301). Conferido na janela real do Windows; falta conferir no Ubuntu. No Mac, a janela não é um `.app` e deve ter o mesmo defeito: corrigir com um Mac disponível. |
| Ubuntu, menu de aplicativos (rc.25) | **Problema 24 (grave).** O atalho do EnvGuard no menu do Ubuntu não abria nada: chamava `envguard home`, comando que saiu na v0.5.0. Achado ao investigar o ícone. | **Corrigido em 27/12/2026**, com teste (T302): o atalho novo chama `app`, e o antigo volta a funcionar ao atualizar. A sessão aberta do Ubuntu continuava usando o atalho antigo da memória; a rc.26 aceita os dois. Conferido pelo autor no Ubuntu em 27/12/2026. |
| Depois de atualizar pela janela | **Observação 25.** A janela aberta continua sendo o programa da versão anterior até ser fechada: uma correção na própria janela (como o ícone) só aparece ao fechar e abrir de novo. | A pensar: a versão nova abrir a própria janela e fechar a antiga. |
| Ubuntu, barra lateral e menu (rc.25) | **Problema 26.** O escudo não aparece mesmo com o arquivo instalado no lugar certo. Reproduzido com o GTK: um programa já aberto só procura ícones novos quando a data da pasta do tema muda, e o instalador não a mudava. | **Corrigido em 27/12/2026** no instalador, com teste (T303). Conferido pelo autor no Ubuntu: com a data da pasta mudada, o escudo apareceu no menu e na janela. |
| Abrir o EnvGuard (rc.25) | **Problema 27.** A versão nova só aparecia em Configuração → Versão: quem não entrava lá não ficava sabendo. Pedido do autor. | **Corrigido em 27/12/2026** (issue #45, doc 06 §51): aviso no topo das telas e marca no menu, com testes (T304 a T306). |
| Procurar versão nova, com muitas versões publicadas | **Problema 28 (grave).** O EnvGuard recusava a lista de versões do GitHub acima de 1 MB. Com 30 versões de 20 arquivos ela passa disso (881 KB em 27/12/2026, antes da rc.28): ninguém mais veria atualização. | **Corrigido em 27/12/2026**, antes da v0.5.0 final, com teste (T310). **Continua valendo** para a v0.4.0 à v0.4.2 e as rc: antes de a lista passar de 1 MB, tirar do GitHub as versões de teste antigas, com o OK do autor. |

## Avaliação das telas na v0.5.0 (27/12/2026)

Pedido do autor: as funções servem, mas as telas deixam dúvidas, principalmente em Projetos. Avaliado nas telas geradas com três projetos fictícios. Nada foi mudado no código.

| Onde | Atrito | Decisão |
|---|---|---|
| Projetos, projeto aberto | **Problema 29 (grave).** Um projeto com 3 arquivos mostra 24 ações, quase todas como links iguais e sempre à vista. O uso diário (Editar) disputa espaço com ações raras (Juntar com outro, Trocar tag). | Resolvido no doc 06 §53 (#47): uma página por projeto, com o uso diário à vista e o resto em **Mais ações**. |
| Projetos | **Problema 30 (grave).** A tela não diz como usar o projeto: o comando `envguard run` só aparece logo depois de proteger. | Resolvido no doc 06 §53 (#47): o comando pronto para copiar, na página do projeto. |
| Projetos, nomes | **Problema 31.** O mesmo nome vale para coisas diferentes: Exportar… em três níveis (página, projeto, arquivo), Renomear em dois, e Remover, Remover do cofre… e Excluir… sem dizer o que se perde em cada um. "Ligar todas" não diz o quê. | Resolvido no doc 06 §53 (#47): o nome da ação diz o objeto (Excluir o projeto do cofre). |
| Projetos, lista fechada | **Problema 32 (grave).** Um projeto com `.env` sem proteção aparece igual aos outros: o aviso só surge ao abrir o cartão. O Início avisa. | Resolvido no doc 06 §53 (#47): o estado e a ação que resolve, na própria linha. |
| Projetos, topo | **Problema 33.** Duas buscas parecidas (Buscar e Procurar projetos em…) e quatro botões antes do primeiro projeto; em 1100 px, a explicação fica espremida em sete linhas. | Resolvido no doc 06 §53 (#47): uma busca; procurar pastas vai para dentro de Proteger um projeto. |
| Projetos, palavras | **Problema 34.** "Tag", "A organizar", "registro" e "ligar" são termos de quem fez o programa. | Resolvido no doc 06 §53 (#47): ambiente, arquivos sem projeto, escolher a pasta. |
| Chaves SSH | **Problema 35.** O mesmo excesso: um servidor já conectado ainda mostra até seis ações, e Instalar no servidor continua em destaque. | **Implementado em 30/12/2026** (issue #60, doc 06 §66 e §69, v0.7.0-rc.9): cada servidor mostra só o próximo passo, e o resto fica no **⋯**; falta conferir no teste. |
| Configuração e Cofre | **Problema 36.** A chave deste computador fica em Recuperação, mas serve para dar acesso, que se faz no Cofre; o repositório aparece nas duas telas. | **Implementado em 31/12/2026** (issue #63, doc 06 §71), falta conferir no teste. |
| Início, chave de recuperação (rc.2) | **Problema 37 (grave).** O item fica verde só porque o arquivo saiu de Downloads, mesmo que esteja em outra pasta ou tenha sido apagado sem cópia. Com a versão de teste ao lado, não dá para saber de qual instalação é cada arquivo. Achado do autor. | **Implementado em 28/12/2026** (issue #50, doc 06 §56), falta conferir no teste. |
| Início e Configuração, no WSL ligado pelo Windows | **Problema 38 (grave).** O WSL diz que a chave de recuperação está fora do computador sem olhar as pastas do Windows, onde ela foi criada. E **Criar outra** no WSL pode ser desfeito pela próxima configuração enviada pelo Windows. Achado lendo o código, a pedido do autor; não reproduzido. | **Implementado em 28/12/2026** (issue #50, doc 06 §56), falta conferir no teste. |
| Conferir a chave, no Windows (v0.6.0) | **Problema 39 (grave).** Escolher um arquivo, ou cancelar a escolha, fecha a janela sem aviso. Vale para qualquer escolha de arquivo na janela do Windows, também em **Enviar arquivos**. Achado do autor. Causa: defeito do Wails (wails#6745), que encerra o programa quando a página não aceita o foco. | **Corrigido em 28/12/2026**, com teste (T335) e conferido com a caixa de arquivo de verdade numa página de teste. |
| Trocar as chaves depois de uma invasão | **Problema 40 (grave).** Não havia como trocar todas: era abrir cada ambiente e gerar uma por vez, sem saber o que faltava. Achado do autor. | **Implementado em 28/12/2026** (issue #51, doc 06 §57), falta conferir no teste. |
| Dar acesso e salvar | **Problema 41 (grave).** Uma chave que a pessoa não aprovou podia entrar na lista de um arquivo pelo repositório e receber o que fosse salvo depois, sem aviso. Achado a partir de uma pergunta do autor. | **Corrigido em 28/12/2026** (doc 06 §58), falta conferir no teste. |
| Conferir quem tem acesso | **Problema 42.** Cada computador já existente pede a conferência uma vez, e comparar chaves longas cansa. Se um computador que ainda não gravou nada no registro der acesso a um terceiro, este aqui avisa de uma chave que a pessoa já aprovou lá. | A acompanhar no teste; a segunda entrega (§58.8) pode juntar a assinatura à chave que se copia. |
| Projeto novo com outro computador | **Problema 43 (grave).** O projeto criado aqui não abria no outro computador, mesmo com acesso ao cofre. Achado ao conferir a regra do autor no código. | **Corrigido em 28/12/2026** (doc 06 §58.8), falta conferir no teste. |
| Criar outra chave de recuperação | **Problema 44 (grave).** A antiga era fechada antes de a pessoa provar que guardou a nova; perder o arquivo novo deixava sem recuperação. Regra do autor. | **Corrigido em 28/12/2026** (doc 06 §58.8), falta conferir no teste. |
| Enviar arquivos e projetos (rc.1 da v0.7.0) | **Problema 45.** O campo "Projeto" queria uma pasta, o projeto era pedido arquivo por arquivo, e o erro aparecia embaixo de Ambiente. Achado do autor. | Resolvido no doc 06 §59 (#53): projeto é um cadastro com nome, o envio não pergunta o projeto, e cada erro fica no seu campo. Falta conferir no teste. |
| Cofre, no outro computador | **Problema 46 (grave).** Depois de criar outra chave de recuperação, o outro computador mostra a chave **nova** como um computador "Sem nome", com **Tirar acesso**, até a anterior ser fechada. A anterior também pode aparecer assim, inclusive em **Perdi meu computador**. Achado ao refazer as telas do manual; reproduzido em 30/12/2026. | **Corrigido em 31/12/2026** (issue #62, doc 06 §70), falta conferir no teste. |
| Usar um segredo depois de perder o acesso | **Problema 47.** `run` pede a aprovação e só depois falha, com o texto técnico em inglês; `edit` manda conferir quem tem acesso, o que não resolve. Achado ao refazer as telas do manual; reproduzido em 30/12/2026. | **Corrigido em 31/12/2026** (issue #62, doc 06 §70), falta conferir no teste. |
| Começar um projeto sem `.env` | **Problema 48.** Para guardar o primeiro segredo era preciso escrever antes um `.env` em texto puro, o que o EnvGuard quer evitar. Achado do autor. | Resolvido no doc 06 §60 (#54): **Criar arquivo**, no projeto e na aba Arquivos. |
| Novo projeto, voltando do seletor de pastas | **Problema 49.** O modal **Proteger uma pasta** abria por cima de **Novo projeto**. Achado ao testar o §60. | **Corrigido em 28/12/2026**, com teste. |
| Arquivos e projetos (v0.7.0-rc.2) | **Problema 50.** Um arquivo sem projeto não pode ser editado, e um projeto com site e API não aceita dois `dev`. Achado do autor. | **Resolvido** no doc 06 §61 (#55): a aplicação e a pasta são do arquivo, e a aba Variáveis tem **Editar valores** nos arquivos sem projeto. |
| Abrir depois de atualizar, no Windows (v0.7.0-rc.4) | **Problema 51 (grave).** Os projetos e as chaves SSH sumiam da janela, e a pessoa achava que tinha perdido tudo. O cofre estava completo. Achado do autor. | **Corrigido em 29/12/2026** (doc 06 §64), com teste; falta conferir na instalação do autor. |
| Terminal do WSL, com o Windows em uso | **Problema 52.** O projeto e o servidor criados no Windows não apareciam no WSL. | **Corrigido em 29/12/2026** (doc 06 §64). Fica aberto: um valor editado no Windows não chega ao `run` do WSL até sincronizar, e nada avisa. |
| Página do projeto (v0.7.0-rc.4) | **Problema 53.** Com muitos arquivos de variáveis, é preciso rolar a página inteira para chegar a Arquivos seguros e Chaves SSH. Achado do autor. | **Implementado em 29/12/2026** (doc 06 §65, #58): abas, aplicações que recolhem e busca; falta conferir na instalação do autor. |
| Página do projeto (v0.7.0-rc.6) | **Problema 54.** As abas do projeto têm o nome das de Segredos, mas não as ações. Não dá para criar ou trazer uma chave ali, e a pessoa sai do projeto sem querer. Achado do autor. | **Implementado em 29/12/2026** (doc 06 §66, #59); falta conferir na instalação do autor. |
| Excluir um projeto (v0.7.0-rc.7) | **Problema 55.** Um projeto sem arquivos não podia ser excluído: "não está no cofre". Achado do autor. | **Corrigido em 29/12/2026** (doc 06 §67), com teste de todas as ações do projeto vazio. |
| Navegar no Windows (v0.7.0-rc.7) | **Problema 56.** Cada clique demorava mais de um segundo num cofre com muitos projetos. Achado do autor. | **Corrigido em 29/12/2026** (doc 06 §67), medido com um cofre fictício; falta conferir na instalação do autor. |
| Lista de projetos (v0.7.0-rc.8) | **Problema 57.** "Protegido" só aparecia em projetos com variáveis, e um projeto só com chaves SSH parecia desprotegido. Achado do autor. | **Corrigido em 29/12/2026** (doc 06 §68): o selo saiu. |
