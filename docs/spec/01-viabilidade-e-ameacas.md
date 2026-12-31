# 01 — Viabilidade, riscos e modelo de ameaças

> Status: rascunho para discussão. Cobre os itens 1, 2 e 3 da tarefa em `00-especificacao-inicial.md` e antecipa parte do item 4. As decisões pendentes estão em §6.

## 0. Princípio de segurança (decidido)

O EnvGuard é uma **fronteira de controle e observação**, não um cofre contra um adversário com os seus privilégios.

> Nenhum segredo chega a um processo sem que você decida aquele momento específico, e toda decisão fica registrada de forma que o agente não consiga apagar.

Para que essa frase seja verdadeira, e não só aparente, o MVP precisa de exatamente três coisas:

1. **Gesto que o agente não forja** (G1). Sem ele, o agente pode aprovar sozinho e "quem decidiu o momento" deixa de ser você.
2. **O broker executa o que mostrou** (D4). Sem isso, um cliente falso recebe os valores em texto puro sem iniciar processo nenhum, e o log registraria um `npm run dev` que não aconteceu.
3. **Log que sobrevive ao agente** (G4). É o que torna a observação confiável depois do fato.

Tudo que acontece **depois** da injeção (N1–N4: memória, ambiente de processos, código alterado) é risco residual aceito e documentado. Não justifica complexidade adicional no MVP.

## 1. Viabilidade técnica

Em funcionalidade, o projeto é pequeno e viável. Toda a dificuldade está em um único ponto: a **fronteira de segurança entre você e o agente**.

| Parte | Viável? | Observação |
|---|---|---|
| Cifrar `.env` com formato consolidado | Sim, trivial | `age` (X25519 + ChaCha20-Poly1305), com bibliotecas maduras em Go e Rust |
| Versionar no Git e sincronizar na nuvem | Sim | Arquivo cifrado por inteiro tem diff ilegível (ver D6) |
| Injetar variáveis em processo filho sem arquivo temporário | Sim | `CreateProcess` com bloco de ambiente próprio |
| Pedido de autorização CLI → app desktop | Sim | Named pipe local, sem servidor nem porta TCP |
| Autorização por operação, sem sessão | Sim | Nonce por pedido, nenhum cache de chave ou de decisão. A janela opcional do §10.7 dispensa só a autenticação, nunca o clique por operação |
| Aprovação que um agente com os **mesmos privilégios** não consiga forjar | **Só com algo fora do alcance do usuário Windows** | Ver §2 |
| Proteger os segredos **depois** de entregues ao processo autorizado | **Não** | Ver §2, limite fundamental |

## 2. A limitação central: o agente é você

O Claude Code roda com o token do seu usuário. Portanto, qualquer processo do agente pode:

- chamar DPAPI (`CryptUnprotectData`) e ler o Credential Manager;
- ler a memória de processos do mesmo usuário que não estejam elevados (`OpenProcess` + `ReadProcessMemory`). Isso inclui o ambiente de processos em execução e a memória do app desktop;
- injetar código em processos do mesmo usuário (`CreateRemoteThread`, DLL injection);
- enviar cliques e teclas a janelas do mesmo nível de integridade (`SendInput`, UI Automation), ou seja, clicar em "Aprovar";
- capturar a tela;
- conectar-se ao named pipe do app fingindo ser a CLI e exibir o comando que quiser;
- substituir o binário da CLI, editar `package.json` ou scripts, apagar ou editar logs.

Consequências:

1. **Uma janela de confirmação comum não é barreira contra um agente deliberado.** Ela protege contra uso acidental e contra agentes que seguem o caminho óbvio. Você já tinha antecipado isso, e é isso mesmo.
2. **A aprovação só vira barreira real se exigir algo que o agente não consegue produzir:**
   - um **gesto físico** verificado pelo sistema ou pelo hardware: toque em YubiKey, biometria do Windows Hello;
   - ou um **principal de segurança diferente**: processo elevado, outra conta ou um serviço.
3. **Aprovar `npm run dev` é aprovar qualquer código que o agente tenha colocado no repositório.** Um `console.log(process.env)` ou um `postinstall` que envia variáveis pela rede é indistinguível de uso legítimo. Nenhuma criptografia resolve isso. As mitigações aqui são de detecção (por exemplo, avisar na aprovação que o repositório tem alterações não commitadas), não de prevenção.

### O que o EnvGuard pode garantir

| | Garantia | Condição |
|---|---|---|
| G1 | Nenhuma decifração ocorre sem um gesto humano por operação | Real com Hello/YubiKey. Com diálogo simples, vale só contra acidente |
| G2 | Cada gesto autoriza exatamente uma operação; não existe token reutilizável | Sempre |
| G3 | A ferramenta nunca grava texto puro em disco nem em log. A única saída em texto puro é a exportação que você pede no navegador (§10.8), com autenticação completa e registrada | Sempre (verificável por teste com valores canário) |
| G4 | Todo pedido, decisão e resultado fica registrado, com cópia que o agente não consegue apagar | Com cópia no Windows Event Log |

### O que o EnvGuard não garante (precisa estar escrito no README)

| | Não garantido | Motivo |
|---|---|---|
| N1 | O que o processo autorizado faz com os segredos | Ele roda código controlável pelo agente |
| N2 | Sigilo do ambiente e da memória de processos em execução | Mesmo usuário lê memória de mesmo usuário |
| N3 | Que o comando exibido corresponda ao código que vai rodar | Scripts e dependências mudam sem mudar o comando |
| N4 | Identificação confiável da origem (você ou o agente) | PID/árvore de processos é heurística e falsificável |

## 3. Mecanismos nativos do Windows (prévia do item 4)

| Mecanismo | Protege contra | Não protege contra |
|---|---|---|
| DPAPI (CurrentUser) | Roubo de disco ou backup, outros usuários | Qualquer processo do mesmo usuário, incluindo o agente |
| TPM via CNG (Platform Crypto Provider) | Exportação da chave | Uso da chave por processo do mesmo usuário |
| **Windows Hello / Microsoft Passport KSP** (NCrypt com UI obrigatória) | Uso da chave sem gesto (biometria/PIN, UI do sistema, chave no TPM) | Aprovação às cegas: o prompt do Hello não mostra o comando. **Validar em spike:** cache de autenticação entre usos e se o prompt de PIN resiste a `SendInput` |
| **YubiKey** via `age-plugin-yubikey` (touch policy *always*) | Decifração sem toque físico | Aprovação às cegas. Não é nativo e exige hardware |
| UIPI + broker elevado | Injeção de clique, de código e leitura de memória por processo de integridade média | Exige UAC ao iniciar. A Microsoft não trata UAC como fronteira oficial |
| `SetWindowDisplayAffinity(WDA_EXCLUDEFROMCAPTURE)` | Captura de tela da janela de visualização/edição | — |
| Windows Event Log (Application) | Apagamento do histórico: limpar o log exige admin | Flood e rotação. Registrar a fonte exige admin na instalação |
| `GetNamedPipeClientProcessId` + árvore de processos | Identificar a origem (melhor esforço) | PPID spoofing. Não serve como prova |

### Mitigação da aprovação às cegas

O **broker** (app desktop) é quem decifra e **executa o processo filho**; a CLI só repassa stdio e código de saída. Assim, o que aparece na janela é exatamente o que será executado: o agente pode criar o pedido que quiser, mas o pedido mostrado é o pedido real. O gesto do Hello/YubiKey confirma que um humano está presente; a janela do broker mostra o quê. O que sobra é a injeção de código no broker (agente sofisticado) e o caso N3.

## 4. Modelo de ameaças

### Ativos

1. Valores dos segredos.
2. Chave de decifração (identidade age).
3. Integridade da decisão: o que exatamente foi aprovado.
4. Integridade e disponibilidade do log de auditoria.

### Atores

| | Ator | Comportamento | No escopo do MVP? |
|---|---|---|---|
| A1 | Você | Confiável | — |
| A2 | Agente cooperativo que erra | `cat .env`, cola valor em log, commita `.env` | **Sim, totalmente** |
| A3 | Agente manipulado por prompt injection (README, issue, página web, dependência) | Segue instruções maliciosas pelos caminhos disponíveis | **Sim: este é o cenário de ataque realista** |
| A4 | Agente ou malware adversarial sofisticado, mesmos privilégios | Injeção de código, leitura de memória, automação de UI | Parcial: G1 e G4 se mantêm; N1–N4 não |
| A5 | Terceiro com acesso ao repositório ou à nuvem | Lê o histórico do Git, o OneDrive etc. | Sim |
| — | Admin/SYSTEM comprometido, kernel, acesso físico com sessão aberta | — | Fora do escopo |

### Riscos listados na especificação inicial, com mitigações e risco residual

| # | Risco | Atores | Mitigação proposta no MVP | Residual |
|---|---|---|---|---|
| R1 | Acesso direto aos arquivos cifrados | A2–A5 | age; sem a chave, nada é legível | Metadados (tamanho, nome do arquivo) |
| R2 | Acesso indevido à chave | A3, A4 | Chave no TPM via Hello, ou na YubiKey; não exportável e nunca em arquivo | Se fosse só DPAPI, o agente usaria a chave livremente. **Por isso DPAPI não serve como proteção única** |
| R3 | Contornar a interface de autorização | A3, A4 | O gesto está fora do alcance do agente e só o broker decifra | Injeção de código no broker (A4) |
| R4 | Reutilizar autorizações | A2–A4 | Nonce por pedido, nenhum cache, um gesto por operação | Cache de autenticação do Hello (validar). Com a janela opcional (§10.7, padrão 0), a autenticação vale por um tempo; o clique continua por operação |
| R5 | Manipular parâmetros após a aprovação | A3, A4 | O broker executa exatamente o argv e o cwd aprovados e vincula o hash do arquivo cifrado | O conteúdo de scripts e do código pode mudar (N3) |
| R6 | Acessar o processo de decifração | A4 | Texto puro dura pouco em memória e é zerado após o uso | Real para A4. Mitigação forte só com broker elevado (evolução) |
| R7 | Exposição por logs ou arquivos temporários | A2 | Valores nunca são logados nem gravados; teste automatizado procura valores canário | O app autorizado pode logar (N1) |
| R8 | Inspeção do ambiente de processos em execução | A4 | Nenhuma no mesmo usuário | **Aceito.** Alternativa futura: entregar segredos por pipe/stdin em vez de env (reduz, não elimina) |
| R9 | Agente altera o código para capturar credenciais | A3, A4 | A aprovação mostra o estado do Git (sujo/limpo, arquivos alterados) | **Aceito: é o limite fundamental** |
| R10 | Manipular ou apagar a auditoria | A3, A4 | JSONL com cadeia de hashes, mais cópia de cada evento no Windows Event Log | Flood/rotação do Event Log; o hash chain detecta lacunas no arquivo |

### Riscos adicionais que eu incluiria

| # | Risco | Mitigação |
|---|---|---|
| R11 | Fadiga de aprovação: você aprova um pedido do agente achando que é seu | A janela mostra comando, cwd, origem (rotulada "heurística") e o estado do Git; sem botão padrão no Enter; aviso quando há muitos pedidos em sequência |
| R12 | `.env` em texto puro esquecido no diretório ou no histórico do Git | `envguard import` cifra o arquivo, remove o original e confere o `.gitignore`. Aviso se o `.env` aparecer no histórico |
| R13 | Perder a chave e, com ela, todos os segredos | Cifrar para **dois recipients age**: a chave do dia a dia (Hello/YubiKey) e uma chave de recuperação gerada uma vez e guardada offline (impressa ou em cofre). Isso atende "backup e recuperação" sem mecanismo próprio |
| R14 | Prompt injection no texto exibido na aprovação (nome de comando enganoso) | Exibir argv literal, sem interpretação, com caracteres de controle escapados |
| R19 | Texto puro exportado (§10.8): o arquivo baixado fica legível por qualquer processo do usuário, sem aprovação nem auditoria | Cifrado com senha é o padrão; texto puro exige marcar o alerta e autenticação completa; o nome do arquivo nunca é `.env`; evento `exported` com o formato. **Residual aceito:** depois do download, o arquivo está fora do controle do EnvGuard |
| R20 | Exportação em lote: um único gesto entrega os segredos de vários projetos | A aprovação lista cada arquivo com o hash e avisa que entrega tudo de uma vez; a janela sem reautenticação não vale; arquivo alterado depois da aprovação é recusado. Com o Google, o X5 vale também aqui (X7, doc 03) |
| R21–R25 | Cofre local (doc 05 §11): o remote do cofre revela metadados (R21); perder o cofre sem remote (R22); desvio do remote pelo `.git/config` (R23); conflito de sincronização (R24); ligação manual errada (R25) | URL do remote no arquivo do dispositivo, passada explicitamente, e mudar autentica; aviso permanente sem remote; conflito para tudo e nada muda; aprovação mostra entrada e pasta. R15 passa a vir do git do cofre ("alterado fora do EnvGuard") |
| R26 | Atualização pela home (doc 06 §10): quem controlar o release ou a conexão entrega um binário que lê todos os segredos na próxima aprovação | O binário novo só é aceito com assinatura Ed25519 do projeto (biblioteca padrão do Go; a chave pública vai embutida no binário em uso) sobre "envguard <versão>" + `SHA256SUMS`, com o hash conferido e a versão acima da instalada; a troca fica na auditoria (`requested`, `updated`) e não acontece se ela não puder ser gravada. Desde 27/12/2026, não pede aprovação (doc 06 §50): ela não dizia se a versão era boa, e o instalador nunca pediu. Sem a chave embutida, a home só mostra o comando do instalador. **Residual aceito:** quem tiver a chave privada (secret do GitHub Actions) publica uma versão aceita; o agente local já podia trocar o binário (§0) e pode acionar a atualização, no pior caso para uma versão mais nova e assinada |
| R27 | Enviar arquivos .env pela home (doc 06 §14, implementado em 16/12/2026): valores em texto puro chegam à CLI pela página local; poderiam cair em arquivo temporário, ficar na memória além do necessário ou continuar no disco de origem | Leitura do envio em fluxo, sem arquivo temporário, com limite de tamanho e de quantidade; envio na memória com identificador aleatório, descartado ao proteger, cancelar, em 10 minutos ou ao encerrar a home; CSRF e `Host` conferidos; a página e a auditoria só mostram contagens. **Residual aceito:** o arquivo original continua onde o usuário o escolheu; a tela final pede para apagá-lo e, quando o acha em Downloads com o mesmo conteúdo (comparado pelo hash, relendo só na memória), oferece apagar (doc 06 §31.5); apagar não sobrescreve o disco |
| R28 | Tags de ambiente (doc 06 §15): a tag fica numa linha de comentário do arquivo protegido, sem proteção própria; um agente que a trocasse poderia fazer `envguard run dev` usar os valores de produção | A página de aprovação mostra o arquivo e a tag usados antes de liberar; tag repetida no projeto é erro, nunca escolha implícita; `run` sem tag não escolhe arquivo sozinho; a auditoria registra trocas de tag. **Residual aceito:** quem aprova sem ler o arquivo mostrado pode liberar o arquivo errado, como já acontece hoje com `-f` |
| R29 | Excluir arquivos protegidos pela home (doc 06 §16): um pedido de exclusão forjado, ou um clique por engano, apagaria segredos de vários projetos de uma vez | Autenticação completa por exclusão, com a lista de arquivos na página de aprovação; confirmação digitada para mais de um arquivo; nada vem pré-marcado; CSRF e `Host` conferidos; no cofre, a exclusão é um commit e as versões anteriores ficam no histórico; a auditoria registra cada arquivo. **Residual aceito:** arquivo na pasta do projeto (modelo antigo) e fora do git não volta depois de excluído; o modal avisa antes |
| R30 | Avisos de aprovação (doc 06 §19, implementado em 17/12/2026): qualquer programa do usuário pode mostrar uma notificação com o nome e o logo do EnvGuard e, nela, mandar a pessoa para uma página falsa em `127.0.0.1`, que pede o código do app autenticador e o repassa a um pedido real. O link `envguard:` também pode ser chamado por uma página da internet | O aviso não aprova nada e só tem nomes (projeto, arquivo, tag, operação), com escape de XML; o link `envguard:` só abre `http://127.0.0.1:<porta>/a/<parte aleatória>` de um pedido que ainda espera (conferido por `GET …/estado`, que não revela nada do pedido), nunca aprova e não recebe outro parâmetro; o navegador pergunta antes de abrir um link de uma página da internet. O endereço guardado na central de notificações só vale enquanto o pedido espera e não libera nada sozinho (não é sessão nem autorização guardada). Sem bandeja, pipe ou porta nova. **Residual aceito:** com o **app autenticador**, o golpe da página falsa continua possível (já era, abrindo o navegador direto; o aviso o torna mais convincente). A defesa é a **passkey** (doc 06 §21, implementada em 17/12/2026), cuja assinatura cobre a origem exata da página: uma página falsa em outra porta não consegue usar a assinatura, porque a verificação só aceita `http://localhost:<porta do pedido>`; o link `envguard:` passou a abrir também `localhost`, mantendo o endereço como veio |
| R31 | Passkey só com PIN (doc 06 §21.4, implementado em 17/12/2026): o EnvGuard não sabe se o Windows Hello confirmou com digital, rosto ou PIN. Com PIN, a confirmação é digitada no mesmo computador onde o agente roda; um programa que descubra o PIN (capturando o teclado no Windows) e o digite na janela do Windows Hello aprova | Verificação do usuário obrigatória (`userVerification=required`), desafio = hash do pedido, origem exata `http://localhost:<porta do pedido>` e só as passkeys cadastradas; o cadastro e a remoção pedem o método já configurado (código do app ou login), nunca a passkey, e a página de cadastro só existe depois dessa aprovação. O cadastro do tipo **Este computador** e a Configuração avisam que só com PIN a proteção é menor que a do app autenticador. **Residual aceito:** com só PIN, a passkey do computador fica entre o login Google (X5) e o app autenticador. Com digital, rosto, celular ou chave física, a confirmação acontece fora do alcance da automação do navegador |
| R32 | Ambiente padrão por pasta (doc 06 §22): o `padroes.json`, ao lado da auditoria, diz qual arquivo `envguard run -- cmd` e `envguard edit` usam sem tag; um programa que escreva nele troca o padrão de `dev` para `prd`, e o `npm run dev` passa a receber os valores de produção | A página de aprovação mostra o arquivo, a tag e o selo **padrão** de verdade, e destaca "O padrão desta pasta mudou desde o último uso" quando o arquivo usado sem tag é outro (calculado da auditoria, sem estado novo); trocar o padrão fica na auditoria (`config`, com pasta, arquivo antigo e novo); `run <tag>` e `-f` sempre vencem o padrão; padrão de arquivo inexistente é ignorado, com aviso. Com a janela sem reautenticação ligada, o clique em Autorizar continua sendo pedido e o alerta aparece nele. **Residual aceito:** quem aprova sem ler, como no R28 |
| R33 | Instalação de teste ao lado da principal (doc 06 §23, implementado em 18/12/2026): a pessoa pode confundir as duas instalações e aprovar na errada, ou ligar a instalação de teste (uma versão candidata, com mais chance de erro) ao cofre de verdade | Cada instalação tem chave, cofre, auditoria, `ligacoes.json`, `padroes.json`, perfil da janela, porta (47615/47616), link (`envguard-rc:`) e atalho ("EnvGuard RC") próprios, escolhidos pelo nome do executável, sem variável de ambiente; toda página da instalação de teste traz a faixa **Versão de teste** e o título "EnvGuard RC", e a faixa pede dados de teste e um repositório de cofre separado. Nenhuma garantia muda: cada instalação segue as mesmas regras. **Residual aceito:** quem usa dados de verdade na instalação de teste assume o risco da versão candidata |
| R34 | Registro de projetos no cofre (doc 06 §24, aprovado em 18/12/2026): quem escreve no repositório do cofre liga a pasta de um projeto a outro arquivo (por exemplo, o de produção) | Cada máquina assina a sua seção do `projetos.json` (Ed25519 da biblioteca padrão); o `run` só confia na assinatura da própria máquina e para se ela falhar; as seções de outras máquinas só são mostradas, e o que vem delas (nome de pasta, pasta-mãe) só gera propostas **desmarcadas** no Ligar todas (doc 06 §35.3); a aprovação mostra projeto, pasta e arquivo. **Residual:** quem aprova sem ler (como R28 e R32) |
| R35 | Seletor de pastas (doc 06 §24.7, aprovado em 18/12/2026): a home lista os nomes das pastas do computador | Só nomes de pastas (sem arquivos, sem ocultas), na mesma página protegida da home (token na URL, CSRF, `127.0.0.1`). **Residual aceito:** um programa que já controla o navegador vê nomes de pastas, que já veria no disco |
| R36 | Envio do arquivo exportado (doc 06 §33.4, aprovado em 20/12/2026): a home decifra com senha um arquivo `.age` que veio de fora; um arquivo forjado pode pedir um custo de scrypt enorme ou conter um zip-bomba | Fator de custo no máximo 18 (o que o EnvGuard gera); no máximo 20 entradas de 256 KB, lidas com limite; tudo só na memória, zerado depois, como R27; erro sem valor. **Residual aceito:** a senha digitada passa pela página local, como a da exportação |
| R37 | Criar o repositório com o `gh` (doc 06 §32.5, aprovado em 20/12/2026): um `gh` falso no PATH pode devolver o endereço de um repositório de outra pessoa | O EnvGuard só preenche o campo; o endereço aparece no campo e na aprovação de conectar, que continua obrigatória; exige `visibility` privada (conferência pelo mesmo `gh`, que não vale contra um `gh` falso); o nome do repositório é validado e vai depois de `--`; nenhum token passa pelo EnvGuard. **Residual:** quem aprova sem ler o endereço |
| R38 | Chave de recuperação colada no setup (doc 06 §33.6, aprovado em 20/12/2026): a chave secreta passa pela página local e pela memória | Página do setup protegida (token, CSRF, `127.0.0.1`, `no-store`, campo com `autocomplete=off`); a chave nunca volta na página, nem no erro; lida do corpo como bytes, passa à ação de recuperação só em memória, no mesmo processo, e é descartada e zerada quando a ação termina (aprovada, negada, expirada ou cancelada); nunca no resultado, na auditoria ou no disco; trocar a chave depois continua recomendado. **Residual aceito:** cópias que o Go e o navegador fazem enquanto a ação dura; a chave passa pela área de transferência ao ser colada |
| R39 | Janela própria com Wails (doc 06 §39.2–§39.3, proposta de 21/12/2026): uma página carregada na janela tenta falar com o programa, ou um pedido falso do WSL faz o app do Windows abrir outro endereço | Nenhuma função do Go exposta às páginas; navegação só para a porta da instalação, o resto vai ao navegador padrão; mensagens do WebView ignoradas; o pedido do WSL é assinado (HMAC, como `--fechar`) e só abre `127.0.0.1` na porta registrada. **Residual:** programa que já controla a conta (fora de A2+A3) |
| R40 | Página do celular (doc 06 §39.5, proposta de 21/12/2026): uma página adulterada no site mostra um pedido e assina outro | O celular assina o hash do pedido; o computador só libera se a assinatura bate com o pedido aberto e com a passkey pareada; antes de parear, o computador compara cada arquivo da página publicada com a cópia embutida no binário; se houver diferença, só pareia com uma página assinada pelo projeto (a chave Ed25519 do R26, com texto próprio), com o hash de cada arquivo conferido e o número da página nunca menor que o do binário (doc 06 §52; T237, T307, T308); o leitor de QR embutido (jsqr.js, doc 06 §40.2) é um desses arquivos (T238). **Residual:** quem aprova sem ler (como R28); a conferência é só ao parear: o celular já pareado recebe a página nova do site sem ela, e ali vale a assinatura do pedido |
| R41 | Retransmissor do celular (doc 06 §39.5 e §49), do EnvGuard ou da pessoa: fica fora do controle do computador | Leva só mensagens cifradas com chaves que ele não tem (§49.2), nunca valores; não aprova (não tem a passkey); envio só da origem da página; mensagens apagadas ao entregar e em 5 minutos; se atrasa ou perde, o pedido expira e nada é liberado. **Residual aceito:** quem o mantém sabe quando alguém aprova; um celular pareado antes da v0.5.0-rc.24, no retransmissor da própria pessoa, ainda deixa operação, projeto, ambiente e computador legíveis até religar |
| R42 | Celular como único método (doc 06 §40, implementado em 22/12/2026): perder o celular, ou o retransmissor fora do ar, impede aprovar | Chave de recuperação obrigatória; sugestão de reserva (passkey deste computador ou outro celular); **Mandar de novo** e pedido buscado pelo app quando o aviso falha. **Residual:** sem reserva, celular perdido exige a chave de recuperação, que pareia outro (doc 06 §45); reinstalar o app só pede ler o QR |
| R43 | Pedido no tópico do celular (doc 06 §40): quem souber o tópico busca o pedido | Cifrado com a chave daquele celular (doc 06 §49.2); nunca valores; tópico derivado do ID da passkey; apagado ao ser lido e em 5 minutos |
| R44 | Uso da chave SSH por outro programa enquanto o agente do EnvGuard está aberto (doc 06 §41, aprovado em 22/12/2026) | O agente só assina para o processo do `ssh` que iniciou, para o servidor, a sessão, o usuário e a chave aprovados, uma vez e em até 60 s. **Residual:** quem controla o processo do `ssh` ou o terminal da mesma pessoa usa a sessão já aberta Vale para cada servidor do caminho (doc 06 §63) |
| R45 | Servidor trocado (doc 06 §41): alguém altera o cofre ou a rede para levar a conexão a outro computador | `ssh.json` assinado; identificação do servidor salva e conferida pelo `ssh` e pelo agente; mudança recusada até nova aprovação. **Residual:** a primeira identificação depende de a pessoa conferir, se o computador ainda não conhece o servidor Vale para cada servidor do caminho (doc 06 §63) |
| R46 | Sessão SSH aberta por um agente de código (doc 06 §41): depois de aprovada, aceita qualquer comando | A aprovação diz que a sessão é aberta; `-- <comando>` limita a conexão ao comando mostrado; sem janela sem reautenticação. **Residual aceito:** a aprovação de uma sessão aberta vale por ela inteira |
| R47 | Chave SSH que já esteve em arquivo (doc 06 §41) pode ter sido copiada antes | Selo **Ainda em arquivo**, **Apagar o arquivo** e sugestão de criar outra e trocar no servidor. **Residual:** apagar o arquivo não desfaz cópias nem backups |
| R48 | Troca da chave no servidor (doc 06 §41.2.1): alterar o `authorized_keys` pode tirar o acesso da pessoa ou incluir outra chave | Só acrescenta a chave escolhida; comando fixo, com a chave pública validada. Instalar e testar cabem numa aprovação, porque nenhum dos dois tira acesso (doc 06 §69). A chave do servidor só muda depois de um teste certo. Tirar é outro pedido, entra com outra chave do cofre que já conectou ali e, sem ela, é recusado (T446, T450). **Residual:** quem controla o servidor altera o arquivo por conta própria |
| R49 | Aprovar sem ver o comando (doc 06 §43): com o celular como método, a janela do computador não abre no caminho feliz | O aviso cifrado leva o comando e a pasta, e a tela do pedido os mostra; sem eles, **Aprovar** só depois de a pessoa marcar que conferiu na janela; no retransmissor, o comando só passa cifrado (doc 06 §49.2). **Residual:** quem aprova sem ler, como no R28 |
| R50 | WSL comprometido recebe a configuração do Windows (doc 06 §44) | Chave própria, criada lá, que pode ser tirada; o segredo do app autenticador e as chaves privadas do Windows nunca vão; mensagem só pela entrada padrão, assinada pelo Windows e com número crescente; um WSL já configurado à parte só troca com a aprovação dele. **Residual:** quem controla o WSL ganha as chaves de aviso, que não aprovam, e pode pedir aprovações, como já podia; na primeira vez, um programa do WSL pode se passar pelo EnvGuard de lá e receber o acesso aprovado |
| R51 | Celular removido no Windows que ainda vale no WSL (doc 06 §44) | A mudança vai ao WSL logo depois da aprovação; se ele não responder, o resultado diz, a Configuração mostra **pendente** com **Tentar de novo**, e o EnvGuard tenta de novo ao abrir. **Residual:** enquanto o WSL não responder |
| R52 | Parear sem aprovação antes (doc 06 §45): um programa abre o QR e tenta incluir um celular dele, ou usa o QR para obter uma assinatura | A página do QR não salva nada; um celular novo só entra com aprovação, que mostra o nome dele e cobre o resumo da passkey; o mesmo celular prova com a passkey já pareada, sobre um resumo próprio que não vale como pedido; a chave de recuperação só vale se criada no setup ou trocada com aprovação; a oferta não leva o ID das passkeys. **Residual:** quem lê o QR antes da pessoa pode oferecer outro celular com o mesmo nome; quem aprova sem ter visto o próprio celular terminar aceita o errado (como no R28). Quem tem a chave de recuperação já abre o cofre |
| R53 | Perdi o celular (doc 06 §46): um programa abre a troca para pôr um celular dele no lugar do seu | Sem a chave de recuperação, a chave nova não abre nenhum arquivo e nada é gravado; a chave precisa abrir todos os arquivos do cofre, a de um computador é recusada, três erros encerram; a tela mostra o nome do celular novo e os que saem; a troca fica na auditoria e não abre o tempo sem novo código (T277–T280) | Quem tem a chave de recuperação já abre o cofre. A página é local: um programa na sessão da pessoa pode abri-la e esperar que ela cole a chave (como em toda tela de recuperação) |
| R54 | Desinstalar sem aprovação antes de configurar (doc 06 §48): um programa apaga a configuração e desinstala pela página | Por ali saem só o programa, os atalhos e as pastas da janela; com qualquer configuração no computador, mesmo ilegível, é recusado; cofre, auditoria e chave nunca saem, e a auditoria que ficar registra. **Residual:** um programa com o acesso da pessoa já pode apagar esses arquivos sem o EnvGuard |
| R55 | Retransmissor comum (doc 06 §49.3): o autor, ou quem invadir a conta dele, vê o movimento de todos e pode parar o serviço | Conteúdo cifrado; nenhum registro das chamadas; nada guardado além de 5 minutos; aprovação só pela passkey; a página diz quando ele parou; opção de usar o seu. **Residual:** hora, tamanho e endereço de rede das mensagens, e a dependência de um serviço do projeto |
| R56 | Pareamento trocado no caminho (doc 06 §49.2): quem controla o retransmissor responde no lugar do celular | A oferta e a resposta são cifradas com a chave tirada do código do QR (98 bits), que nunca passa pelo retransmissor. **Residual:** quem fotografar o QR na tela em até 5 minutos; um celular novo ainda pede aprovação (R52), menos na primeira configuração |
| R57 | Herança entre projetos (doc 06 §54): um programa liga um projeto que ele controla a outro, para um comando receber mais segredos do que a pessoa espera | A ligação é assinada no registro do cofre; a aprovação mostra de onde herda e o hash de cada arquivo; o primeiro uso depois de uma mudança avisa e pede autenticação completa; origem ou ligação com problema para o comando. **Residual:** quem controla a conta da pessoa pode assinar uma ligação ou gravar no cofre a parte de outro computador; isso só aparece no aviso da aprovação, e quem aprova sem ler libera |
| R58 | Chave de recuperação perdida, ou deixada ao alcance de programas (doc 06 §56): quem a lê abre o cofre; quem a perde não o abre sem os computadores | A pessoa escolhe onde guardar, com o pendrive recomendado; o arquivo é lido de volta depois de gravado; o Início só diz "guardada" depois de conferir a chave e enquanto não a encontra no computador; a chave conferida só é comparada na memória. **Residual:** a pessoa pode perder ou apagar a cópia depois de conferir; uma pasta fora das procuradas não é vista; enquanto o pendrive está ligado, um programa pode ler a chave |
| R59 | Roteiro de trocar todas as chaves (doc 06 §57): uma aprovação abre as chaves antigas e as novas de vários projetos; o que falta marcar fica num arquivo deste computador | Autenticação completa, também para continuar; a aprovação lista os arquivos e pede um computador limpo; a página mostra uma linha por vez, com proteção contra pedido forjado; o arquivo é cifrado e assinado com a chave do computador, e apagado no fim; a auditoria só tem nomes. **Residual:** num computador invadido, quem invadiu vê as antigas e as novas, e o EnvGuard não sabe se ele está limpo; a pessoa pode deixar um segredo sem trocar, e a conferência geral só reduz isso |
| R60 | Chave não aprovada na lista de um arquivo protegido (doc 06 §58): a lista vem do repositório, sem assinatura, e quem escreve nele, ou um programa deste computador, acrescenta a própria chave para receber o que for cifrado depois | Nada é cifrado para chave que a pessoa não aprovou aqui, verificado antes da aprovação numa função única (T343, T344); a aprovação mostra as chaves inteiras de quem entra, sai e fica; notas assinadas entre computadores aprovados; criar chave de recuperação pede aprovação. **Residual:** quem controla o computador ou já tem uma chave aprovada continua dentro; na primeira conferência, só a pessoa reconhece as chaves; um computador aprovado e comprometido pode dizer que uma chave aprovada por ele é a de recuperação, e ela sai da lista de computadores (doc 06 §70, T457); versões anteriores continuam com a falha até atualizar; o que já foi cifrado para a chave estranha precisa ser trocado na origem |
| R61 | A própria pessoa ficar sem acesso ao trocar ou fechar uma chave (doc 06 §58.8): a cópia nova da recuperação se perde, uma gravação falha no meio, ou sai a última chave que funciona | Criar só acrescenta; a chave anterior só fecha depois de a nova, mostrada pela pessoa, abrir todos os arquivos (T357, T360); a chave nova é guardada antes de os arquivos mudarem e uma falha devolve tudo (T358); a última chave conferida não sai (T359); arquivo novo abre em todas as aprovadas (T355, T356). **Residual:** enquanto a anterior não é fechada, quem a tiver abre o cofre; faltar luz entre dois arquivos deixa parte deles com a mudança; se todas as chaves se perderem, ninguém abre |
| R62 | Usar um projeto pelo nome, de qualquer pasta (doc 06 §59 e §61): quem escreve no cofre troca o nome, o lugar ou o ambiente padrão de um projeto, e o comando recebe os segredos de outro | O nome só vale num projeto com assinatura válida de um computador do cofre; sem ela, o comando para até a pessoa conferir (T371); nome repetido ou sem ambiente padrão também para (T370); a aprovação mostra projeto, ambiente, comando e pasta, e avisa a troca do padrão. a aplicação de cada arquivo e a pasta dele em cada computador também são assinadas (T382), e duas aplicações com o mesmo ambiente param em vez de escolher (T384, T385). **Residual:** quem controla um computador com acesso assina a mudança; quem aprova sem ler libera |
| R63 | Arquivos seguros (doc 06 §62): o arquivo baixado fica aberto em Downloads, onde um programa ou agente do computador consegue ler | Baixar pede autenticação completa, nunca só o clique (T395); o arquivo sai uma vez, como download, e o EnvGuard não o grava (T394); a tela avisa antes e depois para apagar (T402). **Residual:** depois de baixado, o EnvGuard não protege mais o arquivo; o navegador ou o sistema podem guardar cópias |
| R64 | Quem escreve no cofre troca o conteúdo, o nome ou o lugar de um arquivo seguro | O conteúdo traz o identificador do arquivo, e um no lugar de outro não abre (T392); a aprovação vale para os bytes que estavam lá (T395); copiado para um arquivo de variáveis, é recusado (T397); chave acrescentada por fora não recebe nada (R60, T398). **Residual:** o nome mostrado não é assinado; quem escreve no cofre pode voltar o arquivo a uma versão anterior ou cifrar um conteúdo novo para as mesmas chaves, como já acontece com as variáveis |
| R65 | Túnel aberto (doc 06 §63): enquanto a conexão durar, qualquer programa ou agente deste computador usa a porta | As portas abrem só em `127.0.0.1` (T407), só em sessão ou com `--tunel`, nunca com um comando (T415); a aprovação lista cada porta e avisa; o celular também (T411); o caminho e as portas são assinados, e uma mudança por fora impede a conexão (T403, T414). **Residual:** aprovado o túnel, o EnvGuard não distingue quem usa a porta |
| R66 | Servidor intermediário comprometido (doc 06 §63) | A identificação do destino é conferida de ponta a ponta pelo `ssh` e pelo agente, e um intermediário não se passa por ele (T406); cada chave é usada uma vez e apagada (T405). **Residual:** o intermediário vê para onde a conexão vai e pode derrubá-la |
| R67 | Uma aprovação para vários servidores (doc 06 §69, aprovado em 30/12/2026): um programa poderia incluir um servidor a mais e contar com a pressa | Todos os servidores estão no pedido e no hash, com usuário, endereço, caminho, identificação e a chave com que se entra; até 20 por pedido; servidor gravado por outro computador vem destacado; o que muda depois do clique não é tocado (T442, T445); cada servidor tem o seu evento na auditoria. **Residual:** quem aprova sem ler |

**Estado do Git na aprovação pedida pela home (teste da rc.11, 20/12/2026; doc 06 §25.8).** Na home, o pedido não pergunta ao git na hora: o estado do Git que a aprovação mostra (R9, R11: raiz, remote, commit, arquivos alterados) e a comparação com o último commit do cofre (R15, "alterado fora do EnvGuard") vêm do que a fila do git da home guardou em memória na última rodada. Podem ter até uma rodada de atraso (a pasta do projeto é perguntada de novo a cada 30 s; o cofre, depois de cada commit ou sincronização e quando o último commit muda) ou faltar, quando a fila ainda não respondeu sobre a pasta (logo ao abrir a home, ou uma pasta nunca vista): aí o pedido vai sem esses detalhes, e a fila pergunta para o próximo. O arquivo, o hash do pedido, a tag, o projeto e a pasta continuam lidos na hora, e o nonce continua sendo o hash do pedido montado. No terminal nada muda. **Residual aceito:** uma alteração do código do projeto feita segundos antes da aprovação pela home pode não aparecer nela.

### Defesa em profundidade, sem depender dela

As regras de permissão do Claude Code (por exemplo, negar `Read(**/.env*)`) e o sandbox reduzem acidentes. Ficam como camada complementar e **não contam** para as garantias G1–G4, como você exigiu.

## 5. Premissas questionadas

1. **"Interface independente do terminal" é necessária, mas não suficiente.** O que importa é que o **gesto** seja independente do usuário-processo. Proposta: o gesto fica no Hello/YubiKey e a janela serve só para dar contexto.
2. **Visualização e edição na GUI é a parte de maior superfície** (webview, React, IPC com o frontend). Vale decidir se o MVP precisa de um editor gráfico ou se basta `envguard edit`, que abre um editor mínimo dentro do próprio broker, sem arquivo temporário. Isso entra na discussão de stack.
3. **"Comando e origem da solicitação"**: a origem nunca será confiável no mesmo usuário. Deve ir para o log como `origem_heuristica`, nunca como fato.
4. **Somente Windows**: esta sessão do Claude Code roda no **WSL2**. Se o seu fluxo real for agente e `npm run dev` dentro do WSL, o broker (Windows) precisa iniciar o processo via `wsl.exe`, passando as variáveis por `WSLENV`. É viável, mas muda o design (D1).

## 6. Decisões pendentes

| | Decisão | Opções | Recomendação |
|---|---|---|---|
| D1 | Onde rodam o agente e as aplicações | Windows nativo · WSL2 · ambos | **Decidido: ambos, com múltiplos projetos** (ver §7). Premissa: o "Linux" é o WSL2 da mesma máquina |
| D2 | Nível de ameaça alvo do MVP | A2+A3 · A2+A3+A4 | **Decidido: A2+A3**, com G1 e G4 valendo também contra A4. Ver §0 |
| D3 | Gesto de aprovação | Windows Hello · YubiKey · diálogo simples | **Decidido: login OIDC (Google) pelo navegador, com chave local (opção 2).** Ver §10. Hello/YubiKey/KMS ficam como evolução |
| D4 | Quem executa o processo filho | Broker · CLI | **Decidido: a CLI** (sem broker; ela valida o token e executa no mesmo processo) |
| D5 | Backup da chave | Recipient de recuperação offline · exportação manual | **Recipient de recuperação offline** |
| D6 | Granularidade da cifra (**substituída pelo doc 04: cifra por valor**) | Arquivo inteiro · por valor (estilo dotenvx/sops) | **Arquivo inteiro** (mais simples, esconde até os nomes das variáveis; custo: diff ilegível) |

## 7. Implicações de D1: Windows + WSL2, múltiplos projetos

> **Substituído** pela revisão do §9 (CLI nativa em cada ambiente) e, para quem usa os dois lados, pelo doc 06 §20 (17/12/2026): o Windows e o WSL do mesmo computador são **duas instalações**, cada uma com a sua chave, e o WSL continua tão confiável quanto o que roda nele. O que passa entre os lados, pela interop, é só público: o endereço do repositório do cofre, o nome do computador e a chave pública do WSL (spike S12).

**Premissa:** o Linux é o WSL2 rodando na mesma máquina Windows. Se existirem máquinas Linux separadas (servidor, outro computador), este design não as cobre. Seria preciso um broker Linux com outro mecanismo de gesto, o que fica como evolução.

### 7.1 Um broker só, no Windows

- O broker é um único processo no Windows, por usuário, atendendo todos os projetos e os dois ambientes.
- Só ele tem acesso à chave (Hello/YubiKey), mostra a janela de aprovação e grava a auditoria (JSONL + Event Log).
- Nenhum componente de segurança roda dentro do WSL. Isso é bom: o WSL fica tão confiável quanto o agente, ou seja, nada.

### 7.2 CLI nos dois ambientes

| Ambiente | CLI | Como chega ao broker |
|---|---|---|
| Windows | `envguard.exe` | Named pipe |
| WSL2 | `envguard`: shim mínimo (script ou binário pequeno) que chama `envguard.exe` pela interop do WSL, informando distro, cwd Linux e argv | Interop WSL → `envguard.exe` → named pipe |

Motivo: no WSL2, o named pipe do Windows não é acessível diretamente. Usar a interop evita criar socket TCP ou servidor. O shim não tem nenhum segredo nem lógica de segurança.

### 7.3 Quem executa o processo (revisão da D4)

O broker continua executando o processo filho:

- **Windows:** `CreateProcess` com o bloco de ambiente.
- **WSL:** `wsl.exe -d <distro> --cd <cwd> -- <argv>`, com as variáveis no ambiente do `wsl.exe` e os nomes delas listados em `WSLENV`.

O problema é terminal e sinais. `npm run dev` precisa de saída colorida e de Ctrl+C. Repassar stdio broker ↔ CLI pelo pipe funciona, mas perde TTY e sinais. Opção a validar em spike:

- O broker cria o filho com `PROC_THREAD_ATTRIBUTE_PARENT_PROCESS` apontando para o processo da CLI. O filho herda o console da CLI, o que dá stdio direto, cores e Ctrl+C, sem repasse. Dúvida: comportamento quando a CLI foi lançada pela interop do WSL (console/ConPTY da interop).
- Se não funcionar, o plano B é o repasse de stdio por pipe (perde TTY) ou rebaixar a D4 para "a CLI executa", aceitando o R5.

### 7.4 Múltiplos projetos

- **Arquivo por projeto:** `.env.age` (ou `.envguard/<nome>.age` quando houver mais de um ambiente: dev, staging) dentro do repositório, versionado.
- **Uma identidade por usuário, não por projeto:** todos os arquivos são cifrados para (a) a chave do dia a dia (Hello/YubiKey) e (b) a chave de recuperação offline. Uma chave por projeto não traz ganho real, porque a barreira é o gesto por operação, não a chave. Multiplicaria o backup.
- **Identificação do projeto na aprovação:** o broker mostra o caminho canônico do repositório, o remote do Git (`origin`) e o nome do arquivo cifrado. Para projetos no WSL, o caminho aparece como `distro:/home/...`.
- **Leitura do arquivo cifrado:** o broker lê o arquivo pelo caminho, direto no Windows ou via `\\wsl.localhost\<distro>\...`, e calcula o hash que vincula a aprovação. A CLI nunca entrega o conteúdo cifrado. Assim, o hash mostrado e o hash decifrado são o mesmo.
- **Auditoria:** um log único no broker, com o campo `projeto` (caminho + remote) em cada evento.

### 7.5 Novos itens para o spike técnico

| Spike | Pergunta | Afeta |
|---|---|---|
| S1 | O Hello (Passport KSP) pede gesto a cada decifração ou guarda autenticação? | D3, R4 |
| S2 | O prompt de PIN do Hello resiste a `SendInput` de um processo de integridade média? | D3, R3 |
| S3 | `PROC_THREAD_ATTRIBUTE_PARENT_PROCESS` dá console/TTY ao filho, no Windows e via interop do WSL? | D4 |
| S4 | `WSLENV` transmite valores com caracteres especiais e quebras de linha sem alteração? | D4, WSL |

## 8. macOS em alguns casos

A premissa "inicialmente apenas Windows" muda. Proposta: **o MVP continua Windows + WSL2, mas com um formato e um modelo de chaves que já funcionam no macOS.** O broker para macOS fica para a fase 2.

### 8.1 Uma chave por dispositivo, via recipients do age

Cada arquivo `.env.age` é cifrado para vários recipients:

| Recipient | Onde fica a chave | Gesto por operação |
|---|---|---|
| Windows (máquina X) | TPM via Windows Hello | Biometria/PIN |
| Mac (máquina Y) | Secure Enclave (`age-plugin-se`, access control com presença do usuário) | Touch ID |
| YubiKey (opcional) | Hardware (`age-plugin-yubikey`, touch policy *always*) | Toque físico, funciona nos três sistemas |
| Recuperação | Offline (papel ou cofre) | — |

Vantagens:
- **Nenhuma chave privada sai do dispositivo nem é sincronizada.** O repositório só tem arquivos cifrados e a lista de chaves públicas (por exemplo, `.envguard/recipients.txt`, versionada).
- **Adicionar ou remover uma máquina** exige recifrar os arquivos daquele projeto (`envguard recipients sync`). Com múltiplos projetos, isso precisa de um comando que percorra todos. É o custo aceito.
- **Perder ou roubar um dispositivo:** remover o recipient e recifrar. Os segredos que esse dispositivo já viu continuam comprometidos e precisam ser rotacionados manualmente, já que rotação automática está fora do escopo.

### 8.2 O que muda no macOS em relação ao Windows

| Tema | Windows | macOS |
|---|---|---|
| Gesto | Windows Hello (validar S1/S2) | Touch ID via Secure Enclave. Bem documentado: com `kSecAccessControlUserPresence` e sem reutilizar `LAContext`, cada uso pede o gesto |
| IPC CLI → broker | Named pipe | Unix domain socket com permissão 0600 |
| Executar com TTY e Ctrl+C | `PROC_THREAD_ATTRIBUTE_PARENT_PROCESS` (S3) | A CLI envia seus descritores de stdin/stdout/stderr ao broker (`SCM_RIGHTS`) e repassa sinais (validar: grupo de processos em primeiro plano) |
| Log que o agente não apaga | Event Log | Unified Log (`os_log`); apagar exige root |
| Mesma limitação central | O agente é o usuário | Igual. O TCC não protege o broker de outro processo do mesmo usuário em todos os casos |

### 8.3 Impacto na stack (para a próxima etapa)

- Passam a pesar: linguagem com bom suporte cross-platform e acesso a APIs nativas (CNG/NCrypt no Windows, Security.framework no macOS).
- Uma alternativa forte pela simplicidade é **usar YubiKey como gesto único nos três ambientes**: um só caminho de código para a chave, `age-plugin-yubikey` pronto, toque físico inequívoco. O custo é o hardware (cerca de 1 ou 2 chaves) e não ter biometria.

### 8.4 Spikes adicionais

| Spike | Pergunta | Afeta |
|---|---|---|
| S5 | O `age-plugin-se` atende "um Touch ID por decifração" chamado a partir do broker? | D3 macOS |
| S6 | Repasse de descritores + sinais no macOS preserva cores e Ctrl+C do `npm run dev`? | D4 macOS |

## 9. Modelo genérico de liberação (proposta em discussão)

Pedido: um mecanismo genérico de liberação que possa ser usado inclusive com um autenticador (TOTP), passando só um token válido. Exemplo:

```
envguard run --token 482913 -- npm run dev
```

### 9.1 Interface "liberador"

Cada operação passa por um **liberador** configurável. O resto do EnvGuard (formato, execução, auditoria) não muda.

```
pedido (projeto, arquivo, hash, argv, cwd) → liberador → { liberado | negado } → decifra → executa → audita
```

Os liberadores se dividem em duas classes, e a diferença entre elas não é detalhe:

| | Classe A: autorização por software | Classe B: liberação criptográfica |
|---|---|---|
| Exemplos | TOTP (Google/Microsoft Authenticator, 1Password etc.) | YubiKey, Secure Enclave/Touch ID, Windows Hello: todos como plugins `age` |
| O que o token/gesto faz | O EnvGuard **confere** um código e então usa uma chave que já está acessível na máquina | O gesto **destrava** a chave. Sem gesto, a decifração é matematicamente impossível |
| Onde fica a chave de decifração | DPAPI / Keychain: utilizável por qualquer processo do usuário | No hardware, não exportável |
| Onde fica o segredo do TOTP | DPAPI / Keychain (o verificador precisa dele) | — |
| Precisa de app desktop/broker? | **Não.** A CLI sozinha basta, inclusive em SSH e no WSL | Não necessariamente: o próprio plugin `age` mostra o prompt do hardware |
| Cross-platform | Mesmo código em Windows, WSL, macOS e Linux | Um plugin por plataforma, ou YubiKey em todas |
| Esforço | Mínimo | Médio |

### 9.2 O que o TOTP garante e o que não garante

**Garante:**
- Liberação por operação, com o momento decidido por você, contra A2 (erro) e A3 (manipulado seguindo os caminhos normais).
- Não reutilização: cada código vale uma única vez (o último passo de tempo usado é persistido).
- Registro de cada liberação, recusa e resultado.

**Não garante:**
- **G1 contra um agente deliberado.** O verificador TOTP precisa do segredo na máquina. Um agente que extrai o segredo (via DPAPI/Keychain) gera códigos válidos sozinho. Pior: ele pode extrair a **chave age** e decifrar direto, sem passar pela ferramenta. Nesse caso nem a auditoria (G4) registra nada.
- **Vínculo entre o código e o comando.** Um código TOTP autoriza "uma operação", não "esta operação". Se você passa o código para o agente, ele pode usá-lo em outro comando. O log mostra qual comando foi executado, mas só depois do fato.

### 9.3 Comparação com o princípio de segurança (§0)

| Item do §0 | Classe A (TOTP) | Classe B (hardware/biometria) |
|---|---|---|
| 1. Gesto que o agente não forja | Só se o agente não extrair o segredo deliberadamente | Sim |
| 2. Executa exatamente o que foi liberado | Sim (a CLI executa logo após conferir) | Sim |
| 3. Log que sobrevive ao agente | Só para operações feitas pela ferramenta. Decifração direta com a chave extraída não deixa rastro | Sim (não existe decifração fora da ferramenta) |

### 9.4 Recomendação

1. **Adotar a interface genérica de liberador.** Ela simplifica o desenho e acomoda as duas classes.
2. **MVP com TOTP, CLI-only, sem app desktop nem broker.** Elimina o IPC, o repasse de stdio (S3/S6), a integração com o WSL via broker e a UI. Reduz o protótipo a: `init`, `import`, `run --token`, `set`, log. Cabe em poucas horas.
3. **Declarar explicitamente que o MVP protege contra A2 e A3, e não contra A4.** O §0 item 1 passa a dizer "um código que o agente não tem, a menos que extraia deliberadamente o segredo".
4. **Evolução:** adicionar um liberador classe B como plugin `age` (YubiKey é a opção com menos código). Atenção: para o ganho ser real, a chave de software (classe A) precisa ser **removida** como recipient. Se continuar lá, o caminho fraco continua aberto.

### 9.5 Impacto nas decisões anteriores

| Decisão | Com a recomendação acima |
|---|---|
| D3 (gesto) | TOTP no MVP; classe B como evolução |
| D4 (quem executa) | A CLI (sem broker). O R5 continua mitigado porque quem confere o token é o mesmo processo que executa |
| §7 (broker único no Windows, shim no WSL) | Desnecessário no MVP: a CLI roda nativa em cada ambiente |
| §8 (chave por dispositivo) | Mantido: cada máquina tem sua chave age (protegida por DPAPI/Keychain/arquivo 0600 no WSL) + recuperação offline |
| App desktop (visualizar/editar) | Sai do MVP. A edição passa a ser `envguard set CHAVE` (valor lido do terminal sem eco) e `envguard keys` (lista nomes, nunca valores) |
| Spikes S1–S6 | Adiados para a evolução |

### 9.6 Pontos em aberto do modelo TOTP

- **Onde o código é digitado:** como argumento (`--token`) é o mais simples e funciona com o agente. O código fica visível no histórico e no log de comandos, o que é aceitável porque vale uma vez só.
- **Um segredo TOTP por máquina ou por projeto:** recomendo **um por máquina**. Por projeto multiplica a configuração do autenticador sem ganho no modelo A2/A3.
- **Segredo TOTP no WSL:** sem DPAPI, fica em arquivo 0600 em `~/.config/envguard`. Mesmo nível de proteção que o DPAPI tem contra o agente (nenhuma contra A4), então não é uma perda real.

## 10. Liberação pelo navegador com login (estilo Tailscale)

Pedido: nada de token na linha de comando. A liberação acontece em um canal separado: a CLI abre o navegador e você autoriza com sua conta Google. Isso **substitui o §9** (`--token`), mas mantém a interface genérica de liberador.

### 10.1 Fluxo proposto (sem servidor próprio)

```
envguard run -- npm run dev
  │
  ├─ 1. CLI monta o pedido: projeto, arquivo, hash do .env.age, argv, cwd, origem (heurística)
  ├─ 2. CLI sobe um servidor HTTP efêmero em 127.0.0.1:<porta aleatória>, só para este pedido
  ├─ 3. CLI abre o navegador em http://127.0.0.1:<porta>/aprovar/<id>
  │      → página local mostra o pedido completo + botões "Autorizar com Google" e "Negar"
  ├─ 4. "Autorizar" → Google OAuth/OIDC (Authorization Code + PKCE), com:
  │        nonce = hash(pedido)                  → vincula o login a ESTA operação
  │        max_age=0 / reautenticação forçada    → exige senha/passkey de novo (validar S7)
  ├─ 5. Google redireciona para 127.0.0.1:<porta>/callback
  ├─ 6. CLI valida o ID token: assinatura (JWKS), iss, aud, e-mail permitido,
  │        nonce == hash(pedido), auth_time recente
  ├─ 7. CLI decifra, executa o processo com as variáveis, registra no log e encerra o servidor
  └─ Nada é guardado: nem refresh token, nem sessão. O próximo `run` repete o fluxo.
```

Características:
- **Nenhum texto digitado no terminal.** A aprovação acontece no navegador, fora do canal do agente.
- **A página local mostra o comando antes do login**, o que resolve a aprovação às cegas.
- **O `nonce` vincula o token assinado pelo Google a uma operação específica.** Reaproveitar um token para outro comando falha na validação.
- **Genérico:** é OIDC padrão, e funciona igual com Microsoft Entra ID ou outro provedor OIDC. O Google é só a primeira configuração.
- **Requisito:** registrar um OAuth Client do tipo "Desktop app" no Google Cloud Console. É gratuito, e o client secret desse tipo não é considerado secreto.
- **Cliente oficial (v0.1.3+):** os binários do release trazem um OAuth Client "Desktop app" do projeto Google do EnvGuard, injetado no build a partir de secrets do GitHub (nunca no código). Assim `envguard setup --email` basta. O dono do projeto não recebe tokens nem dados de login (o redirect vai para `127.0.0.1`). Riscos aceitos: se o projeto Google for suspenso, o login para até o usuário usar `--client-file`; um terceiro pode copiar o client ID para um app falso, o que não afeta o EnvGuard (nonce = hash do pedido, redirect local, e-mails permitidos definidos pelo usuário). `--client-file` continua disponível e é obrigatório em builds do código-fonte.
- **WSL:** a CLI roda no WSL, abre o navegador do Windows (`wslview`/`explorer.exe`), e o `127.0.0.1` do WSL2 é acessível pelo Windows (localhost forwarding). Validar (S8).

### 10.2 A pergunta que define a segurança: onde fica a chave?

O login prova que **você** autorizou. Mas o que importa é **o que o login destrava**.

| | Opção 2: verificação local | Opção 3: chave na nuvem (KMS) |
|---|---|---|
| Como funciona | A CLI valida o ID token e usa a chave age guardada localmente (DPAPI/Keychain/0600) | A chave age fica cifrada por uma chave do **Google Cloud KMS** (ou Azure Key Vault). Só um access token obtido no login consegue decifrá-la |
| O agente pode pular o login? | **Sim, se for deliberado:** extrai a chave local e decifra direto (classe A, §9) | **Não:** a chave que abre tudo nunca existe na máquina |
| Auditoria que o agente não apaga | Só o log local + Event Log | **Cloud Audit Logs / Azure Monitor:** cada decifração fica registrada fora da máquina |
| Infraestrutura | Nenhuma além do OAuth Client | Um projeto GCP com 1 chave KMS (custo de centavos por mês) ou um Key Vault. Sem servidor próprio |
| Funciona offline | Sim | **Não:** sem internet, sem `npm run dev` com segredos |
| Residual contra A4 | Total | O access token fica válido por cerca de 1h na memória da CLI; um agente que leia a memória do processo poderia reutilizá-lo nesse intervalo |
| Esforço extra | — | Uma chamada de API (`decrypt`) + configurar IAM |

Nos dois casos o formato é o mesmo: a identidade age local é "embrulhada" por algo (DPAPI na opção 2, KMS na opção 3). Mudar da opção 2 para a 3 é trocar o embrulho, sem recifrar nenhum `.env.age`.

### 10.3 Riscos específicos do fluxo pelo navegador

| Risco | Mitigação |
|---|---|
| A sessão do Google no navegador faz login silencioso (um clique ou nenhum) | Forçar reautenticação (`max_age=0`) e rejeitar `auth_time` antigo. **S7 (2026-12-14): o Google não respeita** — não pede senha e não devolve `auth_time`. **Vale o plano B:** o gesto é o clique em "Autorizar" na página local e o login confirma a identidade (conta e e-mail permitidos) e amarra o pedido pelo `nonce`. Com o Google, o `setup` liga `allow_missing_auth_time` e avisa |
| Agente com automação de navegador (ex.: extensões tipo Claude in Chrome) clica em "Autorizar" | Com o Google, é o residual X5 (doc 03), aceito pelo princípio do §0: o Google não força reautenticação com sessão ativa (S7). **Janela de aplicativo (doc 06 §18):** as páginas abrem numa janela do Edge ou do Chrome com perfil próprio, sem extensões, então uma extensão do navegador do dia a dia não alcança a aprovação; isso dificulta o X5 no caminho mais comum, mas não o fecha: um agente que roda comandos pode abrir o navegador com o mesmo perfil e controlá-lo por automação (`--remote-debugging-port`). **Com o app autenticador (§10.6), fecha:** o código está no celular, fora do alcance do agente. **Com passkey (§10.9), fecha** com digital, rosto, celular ou chave física; com só PIN, fica o R31. Outras evoluções: provedor com reautenticação forçada (E4, Entra ID) ou Windows Hello/passkey local (E2) |
| Outro processo local acessa `127.0.0.1:<porta>` e aprova | Porta aleatória, `id` imprevisível na URL, PKCE e servidor encerrado após um uso. Sem o login Google válido com o `nonce` certo, nada é liberado |
| Phishing: página falsa pedindo login | O login acontece no domínio do Google, e a página local não recebe senha |
| Vários pedidos simultâneos (fadiga) | Uma janela por pedido, com o comando em destaque. Negar é a ação padrão |

### 10.4 Recomendação

> **Decidido (2026-12-14):** MVP com liberador OIDC pelo navegador (Google) e chave local (opção 2), protegendo contra A2+A3. A opção 3 (KMS/Key Vault) fica como primeira evolução.

1. **Liberador "OIDC via navegador" como mecanismo do MVP**, com Google configurado. Isso substitui o TOTP do §9.
2. **MVP na opção 2 (verificação local)**, para não depender de nuvem e caber no protótipo, mas com o **embrulho da chave abstraído** desde o início.
3. **Avaliar a opção 3 logo depois do protótipo.** É a única que, sem servidor próprio e sem hardware, torna a liberação uma barreira real também contra um agente deliberado, e ainda traz auditoria fora da máquina. Como você já usa Azure, Key Vault + Entra ID é uma alternativa equivalente ao GCP KMS.
4. O app desktop continua fora do MVP: a página local no navegador faz o papel de janela de aprovação.

### 10.6 Segundo método: app autenticador (TOTP)

> **Decidido (2026-12-15):** o `setup` oferece dois métodos de aprovação: o login Google (recomendado pela facilidade) e um app autenticador (mais seguro). Reverte em parte o item 1 do §10.4: o TOTP volta como opção, não como substituto.

- **Como funciona:** RFC 6238 (HMAC-SHA1, 6 dígitos, 30 s, tolerância de ±1 passo), com `crypto/hmac` da biblioteca padrão; não é criptografia própria. A página de aprovação é a mesma, com um campo de código no lugar do botão do Google.
- **O que muda na segurança:** o gesto de aprovar exige algo que o agente não alcança (o celular), então X5 deixa de funcionar. Não há login, então a aprovação não identifica a pessoa; a auditoria registra `method=totp` e o passo de tempo usado.
- **Onde fica a chave TOTP:** no arquivo do dispositivo, junto com a chave age e embrulhada do mesmo jeito. Quem lê esse arquivo (X1/X2) já decifra os segredos direto, então a chave TOTP não abre nada novo.
- **Limites:** no máximo 3 códigos errados por pedido (depois, `denied`). Cada código vale uma vez: o último passo usado é lido dos eventos `approved` da auditoria, sem cache novo. Um código que bate com o último passo usado responde "já usado", não conta como erro e nunca aprova (doc 06 §29.6). Um agente que apague a auditoria e observe um código digitado poderia reaproveitá-lo dentro da janela de ~90 s; ele já precisaria ver a tela ou o teclado, e apagar a auditoria é detectado pelo `log --verify` e pelo Event Log.
- **Dependência nova:** `rsc.io/qr` (BSD, sem dependências) para desenhar o QR do cadastro como SVG embutido, sem imagem externa nem JavaScript.

### 10.7 Janela sem reautenticação (opcional)

> **Decidido (2026-12-15, pelo autor):** configuração `reauth_window_sec` no arquivo do dispositivo, **padrão 0**. Ligar a janela é escolha do usuário.

- **O que é:** depois de uma aprovação com autenticação completa (login Google ou código do app), `run` e `edit` pedem só o clique em "Autorizar" na página local até o fim da janela. Com 0, cada pedido autentica; a página do `setup` e o `envguard config` dizem isso ("a cada solicitação").
- **O que não muda:** cada operação continua exigindo um gesto na página local, amarrado ao pedido pelo `nonce` (G1, G2). Não há token, sessão nem arquivo novo: o início da janela é o último evento `approved` com `method` `oidc` ou `totp` da auditoria (como o passo TOTP do §10.6), e só vale se a cadeia de hashes conferir e o evento não estiver no futuro. A aprovação por clique é registrada com `method=confirm` e **não renova** a janela.
- **Onde não vale:** `recipients add|remove` e `config` sempre autenticam. Mudar a janela (`envguard config reauth <duração>`) pede autenticação completa e gera o evento `config`. Máximo de 12 h; o `setup` oferece 0, 5, 15 e 30 min, 1, 4 e 8 h.
- **O que piora, dentro da janela:**
  - o **X5 volta a valer também com o app autenticador**: um agente com automação de navegador pode clicar em "Autorizar";
  - **X6 (novo):** um agente que reescreva o arquivo do dispositivo pode aumentar a janela, e um que reescreva a auditoria inteira com uma cadeia válida pode forjar uma autenticação recente. Nos dois casos ele já está no nível de X1/X2 (lê a chave e decifra direto), e a cópia no Event Log mostra a diferença.

### 10.8 Exportação pelo navegador

> **Decidido (2026-12-15, pelo autor):** o índice de projetos (`envguard home`) permite escolher arquivos `.env.enc` e baixar um zip organizado por projeto; o editor permite baixar o arquivo aberto. Na hora da exportação, o usuário escolhe o formato: **cifrado com senha** (padrão) ou **texto puro**. Reverte em parte o G3: é a única saída em texto puro, e só por pedido explícito.

- **Operação própria:** `op=export` (um arquivo, a partir do editor ou da linha do arquivo na home, doc 06 §33.1) ou `op=export_all` (vários, a partir do índice), com pedido, `nonce`, anti-CSRF e página de aprovação próprios. A página lista cada arquivo, o caminho dentro do zip e o hash, e avisa que o pedido entrega os valores de uma vez.
- **Sempre autenticação completa:** login Google ou código do app autenticador. A janela sem reautenticação (§10.7) não vale, e uma aprovação por clique (`method=confirm`) é recusada.
- **Cifrado com senha:** zip cifrado com age (scrypt, `filippo.io/age`), com a senha digitada duas vezes na página. Abre com `age -d`. A senha não é guardada nem registrada.
- **Texto puro:** exige marcar "Entendo que os segredos ficarão legíveis no disco." O nome do arquivo nunca é `.env` (`envguard-export-<data>.zip`, ou `<projeto>.<nome do arquivo>.txt` para um arquivo só, doc 06 §33.2).
- **O que a CLI garante nos dois formatos:** confere se os arquivos não mudaram depois da aprovação, decifra e monta o zip **em memória** (`archive/zip`, sem dependência nova), entrega a resposta uma única vez (`no-store`, `Content-Disposition`; a segunda requisição recebe 410) e não grava nada em disco nem em arquivo temporário. Quem grava o download é o navegador.
- **Auditoria:** `exported` com o formato (`cifrado` ou `texto_puro`), os arquivos e os nomes das variáveis, nunca valores nem a senha.
- **O que piora:** R19 e R20 (§4) e o residual X7 (doc 03): com o Google, um agente com automação de navegador pode pedir e aprovar uma exportação em texto puro. Com o app autenticador, não.

### 10.9 Terceiro método: passkey (WebAuthn)

> **Decidido (2026-12-17, pelo autor) e implementado no mesmo dia:** doc 06 §21, issue #6, spike S10.

- **Como funciona:** depois do setup, a pessoa cadastra pela home uma ou mais passkeys: do computador (Windows Hello, Touch ID), do celular (QR, híbrido) ou chave física. Com passkey, a página de aprovação abre em `http://localhost:<porta>` (a WebAuthn não aceita `127.0.0.1`) e o botão principal é a passkey preferida; o código do app (na mesma página) ou o login Google (na página dele) continuam como alternativa.
- **O que amarra a assinatura ao pedido:** o desafio é o hash do pedido, como o `nonce` do login; a verificação exige `userVerification=required`, a origem exata da página e uma credencial cadastrada. Toda a verificação (CBOR, COSE, assinatura) é da biblioteca `github.com/go-webauthn/webauthn`; o EnvGuard não verifica nada à mão.
- **Cadastro e remoção:** pedem o método já configurado (código ou login), nunca a passkey. É o que impede um agente de cadastrar a própria passkey, o único ataque que deu certo no S10: a página de cadastro só existe depois dessa aprovação, e uma passkey nova enviada à página de aprovação é recusada.
- **O que fica guardado:** no arquivo do dispositivo, embrulhado como a chave TOTP, o ID e a chave pública de cada passkey, o tipo, o nome, a data e o identificador de usuário da WebAuthn (aleatório). Nada de sessão, token ou assinatura. **Auditoria:** `method=passkey`, com o tipo e o nome; cadastro, remoção e troca da preferida como `config`. Nunca a assinatura nem o ID.
- **Janela sem reautenticação (§10.7):** a aprovação com passkey conta como autenticação completa e abre a janela, como o código.
- **Riscos:** R31 (só PIN) e R30 (a passkey é a defesa contra a página falsa). X5 fecha, exceto com só PIN.

### 10.5 Spikes

| Spike | Pergunta |
|---|---|
| S7 | O Google força reautenticação a cada pedido (`max_age=0`, `auth_time`)? E com passkey? |
| S8 | Pelo WSL2: abrir o navegador do Windows e receber o callback em `127.0.0.1` funciona sem configuração? |
| S9 | (Opção 3) Latência e experiência do `decrypt` no KMS em cada `run` |
| S10 | Passkey (WebAuthn) como método de aprovação: funciona pelo WSL? O celular recebe notificação? Um agente consegue aprovar? **Concluído em 17/12/2026**, resultado em [`docs/spikes/S10-passkey.md`](../spikes/S10-passkey.md) |
| S11 | Bandeja do Windows com avisos de aprovação: como o WSL fala com ela? O processo residente cabe no modelo de ameaças? **Concluído em 17/12/2026**, resultado em [`docs/spikes/S11-bandeja.md`](../spikes/S11-bandeja.md) |
| S13 | App desktop com Wails (WebView2/WebKit, Go) no lugar da janela do Edge/Chrome em modo app: mesmo código das páginas, segurança da ponte Go↔JS, WSL, tamanho, distribuição e custo? Reabre "sem app desktop" (doc 02) só se o resultado justificar. **Aberto em 20/12/2026** ([#27](https://github.com/americofreitasjr/envguard/issues/27)), relatório em [`docs/spikes/S13-wails.md`](../spikes/S13-wails.md) |
