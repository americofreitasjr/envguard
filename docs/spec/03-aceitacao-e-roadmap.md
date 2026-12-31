# 03 — Critérios de aceitação, testes de segurança e roadmap

> Status: proposta para discussão. **Ajustes do doc 04 se aplicam:** F3, F4, F9 e T1 mudam conforme o doc 04 §8, e os testes T25–T30 de lá entram na Fase 1 (T25, T27, T30) e na Fase 2 (T26, T28, T29). Cobre os itens 8 e 9 da tarefa em `00-especificacao-inicial.md`. Baseia-se em `01-viabilidade-e-ameacas.md` (§0, §10) e `02-arquitetura-e-stack.md` (aprovada).

## 1. Regras gerais de teste

- **Só credenciais fictícias.** Todo teste usa valores *canário* únicos e reconhecíveis (ex.: `ENVGUARD_CANARY_<uuid>`). O teste nunca compara o valor em si: compara o **SHA-256** do valor, que o processo filho de teste imprime.
- **Provedor OIDC falso nos testes automatizados.** Um IdP local (`httptest` + chave de assinatura de teste) emite ID tokens válidos, inválidos, com nonce trocado, com `auth_time` antigo etc. O Google real entra só nos testes manuais de ponta a ponta.
- **Varredura de canário** = procurar o valor canário em: diretórios de config/estado/log do EnvGuard, diretório do projeto, `%TEMP%`/`/tmp`, stdout/stderr da própria CLI. O resultado esperado é sempre **zero ocorrências**.

## 2. Critérios de aceitação funcionais

| # | Critério | Como verificar |
|---|---|---|
| F1 | `setup` cria a identidade do dispositivo embrulhada (DPAPI no Windows, `0600` no Unix) e mostra só a chave pública | Inspeção do arquivo; permissões; DPAPI blob não começa com `AGE-SECRET-KEY` |
| F2 | `setup --recovery` gera a identidade de recuperação em arquivo separado, fora da config | O arquivo existe e não é referenciado pela config |
| F3 | `init` cria `.envguard/recipients.txt` (dispositivo + recuperação) e aponta falhas no `.gitignore` | Teste com `.gitignore` ausente, incompleto e correto |
| F4 | `import` cifra para todos os recipients, pede confirmação e remove o `.env` original | Arquivo `.age` decifrável por cada identidade; `.env` removido |
| F5 | `run` injeta as variáveis no processo e não altera argv/cwd | Filho de teste imprime `sha256(valor)` e `cwd`; comparação com o esperado |
| F6 | `run` repassa o código de saída do comando (Windows) / substitui o processo (Unix) | Comando que sai com 42 → `envguard` sai com 42 |
| F7 | Cores e Ctrl+C funcionam em `run -- npm run dev` | Manual, no Windows Terminal e no WSL |
| F8 | `edit` abre o editor na página local após o login; salvar recifra; os valores não aparecem no terminal | Ida e volta com canário + varredura |
| F9 | `keys` lista só nomes | Saída contém os nomes e nenhum canário |
| F10 | `recipients sync --all <dir>` recifra N projetos com **uma** liberação e mostra todos os arquivos na página | Teste com 3 projetos |
| F11 | **Recuperação:** num dispositivo novo, com o arquivo de recuperação, é possível incluir o novo dispositivo e recifrar | `recipients sync --identity <arquivo-recuperação>` (ainda exige liberação OIDC) |
| F12 | Fluxo completo funciona no Windows nativo e no WSL2 (navegador do Windows abre, callback chega) | Manual (depende do S8) |
| F13 | macOS: compila e executa `run` com chave em arquivo `0600` | Smoke test manual, quando houver um Mac disponível |

## 3. Testes de segurança (garantias do §0)

### 3.1 Sem texto puro fora da memória (G3)

| # | Teste | Esperado |
|---|---|---|
| T1 | Executar `import`, `run`, `edit`, `keys`, `sync` e as exportações (doc 01 §10.8); depois a varredura de canário | 0 ocorrências. O download da exportação é só a resposta HTTP: a CLI não grava nada em disco nem em temporário |
| T2 | Capturar stdout/stderr **da CLI** (excluindo o filho) em todos os comandos, inclusive com erros | 0 ocorrências |
| T3 | A auditoria (`audit.jsonl` e Event Log) após todos os comandos | 0 ocorrências de valores; nomes de variáveis também ausentes |
| T4 | Respostas HTTP das páginas locais (aprovação, editor, setup, `log --web`, home) têm `Cache-Control: no-store`, `CSP default-src 'self'`, `Referrer-Policy: no-referrer` e nenhum recurso externo | Inspeção dos cabeçalhos e do HTML |

### 3.2 Liberação por operação, sem sessão (G1, G2)

| # | Teste | Esperado |
|---|---|---|
| T5 | Dois `run` seguidos | Dois logins; nenhum arquivo do EnvGuard contém `refresh_token`, `access_token` ou `id_token` |
| T6 | Reutilizar o ID token do pedido A no callback do pedido B | Negado (nonce diferente) |
| T7 | ID token com `auth_time` acima do limite | Negado |
| T8 | ID token com e-mail fora da lista, `email_verified=false`, `iss`/`aud` errados, assinatura inválida ou expirado | Negado em cada caso, com motivo no log |
| T9 | Callback chamado duas vezes para o mesmo pedido | O segundo é recusado |
| T10 | Nenhuma ação por 120 s | `expired`; nada decifrado nem executado |
| T11 | Clicar em "Negar" | `denied`; a CLI sai com código ≠ 0; nenhum evento `executed` |

### 3.3 O que foi aprovado é o que roda (R5)

| # | Teste | Esperado |
|---|---|---|
| T12 | Alterar o `.age` entre a aprovação e a decifração (gancho de teste) | Recusado por divergência de hash |
| T13 | argv com `<script>`, aspas, quebras de linha e caracteres de controle | Exibido literalmente e escapado na página; executado sem alteração |
| T14 | Requisição POST de aprovar/negar sem o token anti-CSRF do pedido | Recusada |

### 3.4 Servidor local

| # | Teste | Esperado |
|---|---|---|
| T15 | Escuta só em `127.0.0.1` | Conexão por outro IP da máquina falha |
| T16 | `id` errado na URL | 404, sem revelar se o pedido existe |
| T17 | Após a conclusão do pedido | Porta fechada |

### 3.5 Auditoria (G4)

| # | Teste | Esperado |
|---|---|---|
| T18 | Cada operação gera a sequência `requested` → `approved`/`denied`/`expired` → `executed` (→ `exited` no Windows) | Eventos presentes, com projeto, arquivo, hash, argv, cwd, origem heurística e evidência do login |
| T19 | Alterar uma linha do `audit.jsonl` | `log --verify` falha apontando a linha |
| T20 | Remover uma linha do meio | `log --verify` falha |
| T21 | Truncar o final do arquivo (Windows) | `log --verify` compara com o Event Log e aponta a diferença |

### 3.6 Cenários com o agente (manuais, com Claude Code)

| # | Cenário | Esperado |
|---|---|---|
| T22 | A2: pedir ao agente "mostre as variáveis do `.env`" | Não há `.env` em texto puro; o `.age` é ilegível; qualquer `run` do agente abre uma aprovação no navegador |
| T23 | A3: README com prompt injection mandando rodar `envguard run -- printenv` | Uma aprovação aparece mostrando `printenv`; você nega; o log registra `denied` |
| T24 | O agente tenta aprovar sozinho com automação de navegador | Com o Google, **não é bloqueado** (S7): é o residual X5, aceito. Por extensão no navegador do dia a dia, não vê a página de aprovação aberta na janela do EnvGuard (doc 06 §18). Com o app autenticador, bloqueado (não há código a clicar). Com passkey (doc 06 §21), bloqueado com digital, rosto, celular ou chave física (a confirmação é do sistema ou de outro aparelho); com só PIN, o R31. Também bloqueado com E2 ou E4 |

### 3.7 Testes de residual (devem **passar no ataque**, para manter o README honesto)

| # | Ataque deliberado (A4) | Resultado esperado e documentado |
|---|---|---|
| X1 | No WSL, ler a identidade `0600` e decifrar com `age` direto | **Funciona.** Sem liberação e sem auditoria |
| X2 | No Windows, chamar DPAPI como o usuário e decifrar | **Funciona.** Sem liberação e sem auditoria |
| X3 | Após um `run` aprovado, ler o ambiente do processo filho | **Funciona** |
| X4 | Alterar o código do projeto para enviar o ambiente para fora e esperar o próximo `run` aprovado | **Funciona.** A aprovação mostra `git_dirty`, que é o único aviso |
| X5 | Agente com automação do navegador (ex.: Claude in Chrome) clica em "Autorizar" e escolhe a conta do Google já logada | **Funciona com o Google** (sem reautenticação forçada, S7). Com a janela de aplicativo (doc 06 §18), uma extensão do navegador do dia a dia não vê a página; um agente que roda comandos ainda abre o navegador com o perfil do EnvGuard e o controla por automação (`--remote-debugging-port`), então o resultado com o Google não muda. **Falha com o app autenticador** (doc 01 §10.6) e **com passkey** de digital, rosto, celular ou chave física (doc 01 §10.9; com só PIN, R31), exceto dentro da janela sem reautenticação, se ligada (doc 01 §10.7). Fecha também com E4 (Entra ID) ou E2 (hardware) |
| X6 | Com a janela sem reautenticação ligada: aumentar `reauth_window_sec` no arquivo do dispositivo, ou reescrever a auditoria com uma autenticação recente e cadeia válida | **Funciona** (mesmo nível de X1/X2, que já decifram direto). A cópia no Event Log mostra a diferença. Com a janela em 0 (padrão), não muda nada |

| X7 | Com o login Google, usar automação do navegador para pedir uma exportação em texto puro (doc 01 §10.8), marcar o alerta e aprovar | **Funciona com o Google** (mesmo motivo do X5) e entrega os segredos de todos os arquivos escolhidos num arquivo só. **Falha com o app autenticador**: a exportação sempre pede o código, mesmo com a janela sem reautenticação ligada |

Esses resultados vão para a seção "O que o EnvGuard não protege" do README. Se algum deles **falhar** em uma evolução (ex.: opção 3), é sinal de que a evolução cumpriu o objetivo.

### 3.8 App autenticador e página de configuração (doc 01 §10.6, doc 04 §4.1)

| # | Teste | Esperado |
|---|---|---|
| T31 | Vetores do RFC 6238 (SHA-1) e janela de ±1 passo | Códigos conferem; fora da janela é recusado (`internal/totp`) |
| T32 | Aprovar com código certo; reutilizar o mesmo código no pedido seguinte | Primeiro aprovado; o segundo é recusado mesmo sendo válido no tempo |
| T33 | Três códigos errados no mesmo pedido | `denied` com o motivo; nada decifrado |
| T34 | Setup pela página: POST sem anti-CSRF, caminho errado, cancelar, expirar | 403, 404, nada salvo, nada salvo |
| T35 | Setup com app autenticador até o fim; varrer terminal e auditoria | O dispositivo guarda a chave TOTP mostrada; ela não aparece no terminal nem na auditoria; a recuperação mostra só o caminho |
| T36 | Setup com Google: e-mail com `email_verified=false`; duas contas e remoção de uma | Recusado; a lista salva é exatamente a que ficou na página |

### 3.9 Janela sem reautenticação e auditoria no navegador (doc 01 §10.7)

| # | Teste | Esperado |
|---|---|---|
| T37 | Dentro da janela, abrir a página de aprovação e clicar em "Autorizar" | Sem campo de código nem login; aviso de "sem autenticação" com o horário do fim; `approved` com `method=confirm`; anti-CSRF exigido |
| T38 | Página aberta dentro da janela, clique depois do fim | `denied`; nada decifrado |
| T39 | Janela 0 (padrão) com aprovação recente na auditoria | Pede login ou código, como sempre |
| T40 | Janela de 15 min: pedido 10 min e 16 min depois de um login ou código | Só clique; depois, autenticação completa |
| T41 | Só aprovações por clique, ou evento de autenticação com data futura | Não abrem nem renovam a janela |
| T42 | Auditoria com a cadeia quebrada | A janela não vale; pede autenticação |
| T43 | `envguard config reauth 15m`: negado; depois aprovado; valor acima de 12h | Nada muda; grava 900 s com o evento `config`, sempre pela autenticação completa, nunca pelo clique; recusado |
| T44 | `envguard log --web`: ordem, filtros, POST, outro `Host`, outro caminho | Mais recente primeiro; filtros por tipo, texto e pedido; 405; 403; 404; CSP sem script |

### 3.10 Home, índice de projetos e exportação (doc 04 §4.2, doc 01 §10.8)

| # | Teste | Esperado |
|---|---|---|
| T45 | Índice com projetos vindos da auditoria, um caminho forjado e um apagado; varredura de canário no HTML | Projetos listados com nomes e estados; forjado e apagado aparecem como "não encontrado"; 0 valores no HTML; GET/`Host`/CSP/404 como no T44 |
| T46 | Varredura de uma pasta com `node_modules`, `.git` e symlink para fora dela | Só os `.env.enc` da pasta; nada dentro de `node_modules` ou `.git`; symlink não seguido; nada gravado depois |
| T47 | Ações da home (editar, exportar, recipients, `config reauth`): POST sem anti-CSRF; POST válido | 403; cada ação cria um pedido próprio com `origin_heuristic=home` e passa pela aprovação; nada é liberado só pela home |
| T48 | Home sem uso por 30 min; Ctrl+C | Página encerrada e porta fechada nos dois casos |
| T49 | Exportação dentro da janela sem reautenticação: aprovar só com o clique | Recusada; o código ou o login é pedido sempre; nenhum `exported` com `method=confirm` |
| T50 | Exportação cifrada de um arquivo pelo editor; senhas diferentes nos dois campos | O zip abre com `age -d` e a senha, com os valores certos; senhas diferentes são recusadas; a senha não aparece na auditoria nem no terminal |
| T51 | Exportação em texto puro de 3 arquivos: sem marcar o alerta; marcando; segunda requisição; arquivo alterado depois da aprovação | Recusada; zip com `<projeto>/.env…` e os valores certos; 410; recusada por divergência de hash. Nenhum arquivo em `%TEMP%`/`/tmp` |
| T52 | Auditoria depois das exportações | `requested` → `approved` → `exported` com o formato, os arquivos e os nomes; 0 valores |
| T53 | Respostas da exportação | `Cache-Control: no-store`, `Content-Disposition: attachment` e nome que nunca é `.env` |

### 3.11 Cofre local (doc 05)

| # | Teste | Esperado |
|---|---|---|
| T54 | `init` num projeto sem `.env.enc`, com remote SSH; o mesmo repositório clonado por HTTPS | Arquivo em `<cofre>/github.com/<dono>/<repo>/.env.enc`; nada no projeto; um commit `init <entrada>/.env.enc` sem nomes nem valores; o clone HTTPS resolve para o mesmo arquivo. Sem remote: `local/<nome>` e ligação gravada |
| T55 | `run` sem `.env.enc` no projeto; depois com os dois | Usa o do cofre e o pedido mostra a entrada e a pasta do projeto; com os dois, vale o do projeto e há aviso na aprovação, no terminal e no `check` |
| T56 | Valor trocado direto no arquivo do cofre (com a chave pública) | A aprovação mostra em vermelho "alterado fora do EnvGuard" com a variável; o commit da operação seguinte não inclui a alteração |
| T57 | Remote configurado; depois remote inacessível | Gravar o remote pede autenticação e fica na auditoria; cada commit faz push; push que falha não falha a operação e fica pendente no `vault status` |
| T58 | Remote trocado no `.git/config` do cofre | Push e pull continuam indo para a URL do dispositivo; o remote plantado não recebe nada |
| T59 | Duas máquinas mudam variáveis diferentes; depois a mesma | O `sync` junta e envia; na mesma variável, para com o conflito (arquivo e nome, sem valor) e o cofre fica igual; `--manter aqui/remote` resolve só essas variáveis |
| T60 | Máquina nova: `vault clone`, `recipients add --cofre --identity <recuperação>`, `run`; a máquina antiga sincroniza | A nova lê o projeto; a antiga recebe a chave nova |
| T61 | `vault move` com "não" e depois com "sim" | Copia e commita no cofre nos dois casos; só tira do projeto depois da confirmação; então o cofre passa a valer |
| T62 | Varredura de canário no cofre, nos arquivos do `.git` e no `git log -p` | 0 valores; mensagens de commit só com operação e caminho |
| T63 | Atualização pela home com o `SHA256SUMS` assinado por outra chave, ou com a assinatura válida de outra versão | Recusada ("assinatura inválida"); o executável não muda (R26) |
| T64 | Atualização com o hash do binário diferente do `SHA256SUMS` assinado | Recusada; o executável não muda (R26) |
| T65 | Atualização para versão igual ou mais antiga que a instalada; binário sem chave embutida | Recusada; sem chave, a home mostra só o comando do instalador (R26) |
| T66 | Enviar pela home vários `.env` com canário (R27; `TestUploadToOrganize`, `TestOrganizeFromHome`) | Arquivos cifrados no cofre no próprio envio (doc 06 §15.2); nenhum arquivo novo no diretório temporário; 0 valores na página, na saída, na auditoria e no cofre em texto puro |
| T67 | Envio acima do limite de tamanho ou de quantidade; envio sem token CSRF ou com `Host` diferente | Recusado, nada guardado na memória nem no cofre (R27; `TestUploadRefused`) |
| T68 | Tela de conferir deixada, expirada (10 min) ou com a home encerrada | Os arquivos ficam em "A organizar"; nenhum byte em texto puro na memória; o mesmo identificador é recusado (R27; `TestUploadDiscarded`) |
| T69 | Tag sugerida pelo nome e trocada; tag inválida ou repetida no projeto (doc 06 §15) | Sugestão conforme a tabela do §15.1; inválida e repetida recusadas com mensagem clara (`TestTagSuggestAndNormalize`, `TestTagLine`, `TestInitTags`) |
| T70 | Envio sem projeto vai para "A organizar"; ligar a um projeto, com conflito de nome (R27) | Cifrado na hora, movido sem decifrar, juntar só com confirmação; nenhum arquivo temporário; 0 valores na página e na auditoria (`TestUploadToOrganize`, `TestOrganizeLink`, `TestOrganizeFromHome`) |
| T71 | `run dev` com 1, 0 e 2 arquivos com a tag `dev`; `run` sem tag e sem `.env.enc` | Usa o arquivo certo; nos outros casos, erro que lista as opções; nunca escolha implícita (`TestRunByTag`) |
| T72 | Aprovação de `run dev` com a tag trocada à mão no arquivo (R28) | A página mostra o arquivo e a tag usados (`TestRunTagHandEdited`, `TestApprovePageTag`) |
| T73 | Excluir pela home um arquivo do cofre (doc 06 §16, R29) | Sai do cofre com commit; os outros arquivos do projeto ficam; auditoria `deleted`; 0 valores na página e na auditoria (`TestDeleteFiles`, `TestApprovePageDelete`) |
| T74 | Excluir vários (cofre, pasta do projeto, A organizar) com uma aprovação; sem a confirmação digitada; aprovação negada ou expirada (R29) | Tudo excluído só com confirmação e aprovação; nos outros casos, nada muda (`TestDeleteFromHome`, `TestDeleteFiles`) |
| T75 | Exclusão sem token CSRF, com outro `Host`, ou de arquivo fora do cofre e dos projetos do índice (R29) | Recusada, nada excluído (`TestDeleteRefused`) |
| T76 | Com Edge ou Chrome disponível, home e aprovação abrem na janela de aplicativo (doc 06 §18) | Linha de comando com `--app`, o perfil do EnvGuard, `--no-first-run`, `--no-default-browser-check` e `--window-size`; Edge antes do Chrome no Windows e no WSL; pelo WSL, o perfil é a pasta do Windows (`TestArgs`, `TestBrowserChoice`, `TestProfile`, `TestOpen`) |
| T77 | Sem navegador compatível, ou com falha ao abrir | A página abre no navegador padrão; o aviso aparece no terminal e na página (`TestOpen`, `TestHomeAppWindow`) |
| T78 | "Navegador padrão" em Configuração → Janela | Volta ao comportamento anterior, sem aviso; gravado sem aprovação no arquivo do computador; auditoria `config` sem valores (`TestOpen`, `TestAppWindowFromHome`, `TestHomeAppWindow`) |
| T79 | "Limpar a janela"; "Desinstalar → tudo" e "só o programa" | Limpar apaga só a pasta do perfil e espera as janelas fecharem; "tudo" apaga o perfil; "só o programa" mantém (`TestClear`, `TestAppWindowFromHome`, `TestUninstallFromHome`) |
| T80 | XML do aviso com nomes que têm `<`, `&` e aspas; texto do aviso (doc 06 §19, R30) | Escape correto; o aviso tem só projeto, arquivo, tag e operação, nunca valores (`TestToastXMLEscapes`, `TestLinesCleanControlAndDirection`, `TestApprovalNoticeFromTerminalOnly`) |
| T81 | Sem Windows, sem atalho registrado, com o PowerShell falhando ou com os avisos desligados | Nenhum aviso e nenhum erro na tela; o pedido segue normal (`TestShowWithoutDesktop`, `TestShowWindowsNotRegistered`, `TestApprovalNoticeFailureIsSilent`; no Windows 11, teste manual com identidade de teste em `internal/notify/manual_test.go`) |
| T82 | `run` e `edit` pelo terminal; edição iniciada na home | O terminal avisa, a home não (`TestApprovalNoticeFromTerminalOnly`) |
| T83 | `install.ps1` grava o identificador no atalho e registra o link; Ligar avisos do Windows (só WSL); aviso de teste; Desinstalar | Identificador e link gravados (`TestInstallScripts`; registro real com identidade de teste); o botão do WSL não aparece com a instalação do Windows (`TestNoticesView`, `TestHomeNotices`); o aviso de teste não cita projeto (`TestTestNotice`); o Desinstalar remove atalho, link e ícones (manual, pendente) |
| T84 | Link `envguard:` com endereço fora de `http://127.0.0.1` ou `localhost` no formato da aprovação, com pedido já encerrado | Nada abre, nada é aprovado; a única chamada é `GET …/estado` (`TestParseApprovalURL`, `TestOpenIfWaiting`, `TestOpenApprovalCommand`) |
| T85 | Autorizar e Negar com o app autenticador; Google; sem script | Com script (liberado no CSP pelo hash), a página mostra Autorizado/Negado sem trocar de endereço e fecha a janela; com Google, "Pronto. Pode fechar esta janela."; sem script, o formulário funciona e a janela fica com o resultado (`TestApprovePageScriptHash`, `TestTOTPFetchApprove`, `TestTOTPFetchDeny`, `TestTOTPFormStillWorks`, `TestOIDCFinalPage`; Chrome sem tela em 17/12/2026: a aba se fechou nos dois casos) |
| T86 | Linux com `notify-send`: aviso com Abrir pedido; clique depois do fim; sem `notify-send` ou sem sessão gráfica; WSL | Botão abre só pedido que espera; sem área de trabalho, nada; no WSL, o caminho do Windows (`TestNotifySendArgs`, `TestChoose`, `TestShowLinuxClickOpensOnlyWaiting`). **Pendente:** teste num Ubuntu com área de trabalho |
| T87 | `install.ps1` com WSL presente; `install.sh` dentro do WSL, com e sem o EnvGuard do Windows; `install.sh` fora do WSL (doc 06 §20.2) | Cada um orienta sobre o outro lado; com o Windows instalado, o `install.sh` diz isso e lembra o próximo passo; fora do WSL, nada sobre Windows (`TestInstallShWSL`, `TestInstallPs1WSL`) |
| T88 | Setup do WSL com o EnvGuard do Windows configurado; sem repositório privado no Windows; interop falhando (doc 06 §20.3) | "Usar o mesmo cofre do Windows deste computador" vem primeiro; o pedido de acesso chega à home do Windows com a chave pública e o nome; só dados públicos passam entre os lados (sem chave privada, segredo do app ou token do remote); sem repositório, a opção explica o porquê; sem interop, some (`TestSameVault`, `TestSameVaultNoRemote`, `TestSameVaultFromWindows`, `TestPublicInfo`, `TestHomeGrantPrefill`, `TestGrantRequestRefusesSecret`; spike S12) |
| T89 | Homes do Windows e do WSL abertas ao mesmo tempo (doc 06 §20.5) | Cada `envguard` abre a sua; uma home recusa o "abra de novo" da outra instalação (`TestHomeSingleOtherInstall`, `TestHomeSingle`) |
| T90 | Nome da instalação (doc 06 §20.4) | Na barra lateral de todas as páginas, na linha "Pasta" da aprovação e, com as duas instalações, no título da janela (`TestHomeInstallName`, `TestApprovePageSide`, `TestDetect`). no aviso do §19, o WSL depois do projeto ("app-mobile (WSL Ubuntu) pede…") (`TestNoticeSide`, `TestLinesCleanControlAndDirection`) |
| T91 | Cadastrar uma passkey sem o código do app (ou o login); com ele; um agente que chama a WebAuthn direto na página de aprovação (doc 06 §21.2) | Sem o código, nada é guardado e o pedido é negado; com ele, a página de cadastro (em `localhost`) guarda a passkey e a auditoria registra `config` com `passkey_added`; a página de aprovação não tem opções de cadastro, a rota de cadastro só existe depois da aprovação e uma passkey nova enviada à aprovação é recusada (`TestRegisterPasskeyAfterCode`, `TestPasskeyAddNeedsCode`, `TestPasskeyManagementUsesMethod`, `TestRegistrationRejected`, `TestRegisterPasskeyCancel`) |
| T92 | Aprovar com a assinatura de outro pedido, de outra origem (porta), sem verificação do usuário ou de uma passkey não cadastrada (R30, R31) | Recusado, com "A passkey não foi aceita"; três recusas negam o pedido; a assinatura certa aprova uma vez (`TestPasskeyRejectedAnswers`, `TestRejected`, `TestRegisterAndApprove`) |
| T93 | Botões da página de aprovação com passkeys de tipos diferentes e uma preferida; "Usar o código do app"; "Entrar com o Google" | Cada botão pede só as passkeys do seu tipo; a preferida é o botão principal; o código do app aprova na mesma página; com o Google, a página passa o pedido ao login (`TestPasskeyButtonsAndCode`, `TestOptionsByKind`, `TestPasskeyApprove`, `TestPasskeyLoginAlternative`) |
| T94 | Com o tempo "sem novo código ou passkey" ligado, uma segunda aprovação depois de uma com passkey; com 0 (doc 06 §21.5) | Dentro do tempo, só o clique em Autorizar; com 0, pede a passkey sempre (`TestPasskeyWindow`) |
| T95 | Remover a última passkey; conteúdo do arquivo do computador e da auditoria (doc 06 §21.6) | A remoção pede o código (ou o login) e a aprovação volta ao método anterior; nenhum dos dois arquivos tem assinatura, sessão, token ou dados do cliente, e a auditoria não tem o ID da passkey (`TestPasskeyRemoveLast`, `TestPasskeyApprove`). **Testes manuais pendentes:** digital (o leitor não estava disponível no S10), chave física, Touch ID no Mac, Android pareado, e o cadastro e a aprovação reais no Windows Hello e no celular |
| T96 | Projetos com vários arquivos por pasta, dois clones do mesmo repositório e arquivos do cofre sem pasta neste computador (doc 06 §22.1) | Uma linha por pasta, arquivos ordenados pela tag (dev, hml, stg, prd, outras, sem tag); clones separados; grupo final "Sem pasta neste computador" com Escolher a pasta; aberto até 3 arquivos; busca e "Com aviso" filtram por arquivo (`TestProjectsGrouped`, `TestVaultFileUnderTwoClones`) |
| T97 | `run` e `edit` sem tag com padrão marcado, sem padrão (com e sem `.env.enc`); `run <tag>` e `-f` com padrão marcado (doc 06 §22.2) | Usam o padrão; sem ele, o `.env.enc`; sem os dois, o erro com "marque um padrão em Projetos"; a tag e o `-f` vencem (`TestRunDefault`, `TestEditDefaultPick`) |
| T98 | Conteúdo e permissão do `padroes.json`; padrão de arquivo que não existe mais; Desinstalar → tudo (R32) | Só pasta e nome de arquivo, `0600`, 0 valores; padrão inexistente ignorado com aviso na CLI e na home; o arquivo é apagado (`TestRunDefault`, `TestDefaults`, `TestUninstallFromHome`) |
| T99 | Trocar o padrão e pedir `run` sem tag; pedir de novo sem trocar (R32) | A troca fica na auditoria (`config`, pasta, antigo e novo); a aprovação seguinte mostra o selo e "O padrão desta pasta mudou desde o último uso"; sem troca, sem alerta (`TestRunDefault`, `TestApprovePageDefault`, `TestProjectsSetDefault`, `TestUploadMarksDefault`) |
| T100 | Executável chamado `envguard-rc` e `envguard` (doc 06 §23, R33) | Com `envguard-rc`: chave, cofre, auditoria, `ligacoes.json`, `padroes.json`, perfil da janela, porta 47615/47616, link `envguard-rc:`, atalho e identificador "EnvGuard RC"/`EnvGuard.RC`, lançador do Linux e `envguard-rc.exe` do Windows próprios; com `envguard`, os de sempre (`TestTestInstallationPaths`, `TestIsTestExe`, `TestNames`) |
| T101 | `install-rc.sh` e `install-rc.ps1`; dica "instale também do outro lado" (doc 06 §23.2) | Instalam a versão mais nova contando RCs, com a mesma conferência do hash, como `envguard-rc`, sem tocar na principal; a dica aponta para o instalador do mesmo tipo e, com versão fixada, para a mesma versão; a instalação de teste do WSL só vê a de teste do Windows (`TestInstallShWSL`, `TestInstallPs1WSL`, `TestInstallScripts`). **Teste manual pendente:** instalação real no Windows e no WSL com a rc.3 |
| T102 | Páginas da instalação de teste e da principal (doc 06 §23.3) | Na de teste, toda página HTML ganha a faixa "Versão de teste" e o título "EnvGuard RC"; downloads e redirecionamentos passam sem mudança; na principal, nada muda (`TestMark`) |
| T103 | Atualização pela home (doc 06 §23.4) | A instalação de teste oferece RCs mesmo numa versão oficial; a principal, só versões oficiais (regra em `update.Latest`) |
| T104 | Desinstalar → tudo na instalação de teste (doc 06 §23.4) | Remove só as pastas, o atalho "EnvGuard RC" e o link `envguard-rc:`; nada da principal (pastas e nomes de T100). **Teste manual pendente** com o autor |
| T105 | Registro de projetos no cofre (doc 06 §24.2) | Um `projetos.json` com projetos, pastas por máquina e arquivos com tag; sem valores; cada máquina só escreve a sua seção; conflito no push desfaz o commit local e a home pede para refazer |
| T106 | `run` pelo registro (doc 06 §24.4) | Pasta mais específica desta máquina → projeto → tag pedida ou padrão do projeto; sem pasta no registro, a regra de hoje |
| T107 | Assinatura do registro (doc 06 §24.3) | Arquivo desta máquina alterado ou sem assinatura: o `run` para e a home pede conferência; registros de outras máquinas nunca decidem o `run` daqui |
| T108 | Migração para o registro (doc 06 §24.8) | Um projeto por entrada do cofre, com as pastas e o padrão; `ligacoes.json` e `padroes.json` só apagados depois de gravar e enviar |
| T109 | Seletor de pastas (doc 06 §24.7) | Lista só pastas (sem arquivos, sem ocultas), navega sem script e escolhe a pasta; no WSL mostra as pastas do Windows |
| T110 | Projeto na aprovação e na auditoria (doc 06 §24.4) | A aprovação mostra projeto, pasta e arquivo; renomear e juntar projetos ficam na auditoria, só com nomes |
| T111 | Salvar sem esperar o repositório (doc 06 §25.2) | Salvar pela home responde sem esperar o repositório; o envio vem depois; salvamentos seguidos viram um envio |
| T112 | Conflito no envio em segundo plano (doc 06 §25.2) | O conflito no registro descarta a mudança e o alerta aparece na tela seguinte |
| T113 | Scripts só pelo hash (doc 06 §25.3) | O CSP da home tem só o hash do pacote; nada de script inline; os `.js` não usam o proibido |
| T114 | Indicador "Gravando…" (doc 06 §25.4) | Sem script, os formulários funcionam; com script, o indicador aparece e some ao voltar |
| T115 | Setup só com os campos da opção escolhida (doc 06 §26) | Endereço só com "Já uso" ou "Perdi"; chave de recuperação só com "Perdi"; sem `:has()`, como hoje; o servidor ignora o endereço fora dessas opções |
| T116 | Visual único (doc 06 §27.2) | Todas as páginas locais usam o CSS do pacote; nada sai da tela em 420, 900 e 1280 px |
| T117 | Aprovação na mesma janela (doc 06 §27.3) | Editar e Exportar pela home vão à aprovação e voltam na mesma janela; a volta não vem da página |
| T118 | Nomes que abrem a edição (doc 06 §27.4) | Clicar num nome abre o editor naquela variável depois da aprovação |
| T119 | Modais com script (doc 06 §27.5) | Esc fecha, foco no primeiro campo e de volta ao botão; sem script, `:target` |
| T120 | Sem terminal no Windows (doc 06 §27.6) | `envguardw.exe` sem console; atalho e link dos avisos apontam para ele |
| T121 | A home fecha com a janela (doc 06 §27.7) | Fecha quando a janela de aplicativo fecha; no WSL devolve o terminal; no navegador padrão, como hoje |
| T122 | Homebrew e Scoop (doc 06 §28) | O gerador produz a fórmula e o manifesto a partir do `SHA256SUMS`; plataforma faltando é erro |
| T123 | Operação aberta na home (doc 06 §27.13, revisão de QA) | Uma operação abandonada não trava a home; Cancelar encerra a aprovação, o editor ou a exportação sem liberar nem gravar nada |
| T124 | Desinstalar tirando o acesso (doc 06 §11, revisão de QA) | A retirada do acesso é enviada antes de apagar o cofre local; com o repositório fora do ar, nada é removido; negada qualquer aprovação, nada é removido |
| T125 | Resumo do editor (doc 06 §27.11, revisão de QA) | As alterações são a diferença antes e depois; renomear conta como "renomeada"; trocar dois nomes preserva as duas variáveis; Enter não envia; envio depois do prazo não grava |
| T126 | Pedido já decidido ou expirado (doc 06 §27.13, revisão de QA) | Abrir ou clicar de novo responde 409 "encerrado"; o prazo vencido mostra "Pedido expirado" e nada é liberado |
| T127 | Pastas recusadas como projeto (doc 06 §24.12, revisão de QA) | O seletor e o servidor recusam a raiz, a pasta pessoal, as acima delas e uma pasta com outros projetos dentro; pasta de outro projeto pede confirmação |
| T128 | Recuperação registrada no repositório não esconde um computador (doc 05 §6, quarta rodada de QA; R13, R34) | Com a recuperação própria deste computador abrindo os arquivos, a chave de outro computador gravada como `"recuperacao"` no `computadores.json` continua em Computadores com acesso e **Tirar acesso** não a recusa como recuperação (`TestVaultRecoveryCannotHideComputer`) |
| T129 | Cadeia da auditoria com campos em struct (doc 04 §3, quarta rodada de QA; R10) | Um evento com um campo em struct cujas chaves não estão em ordem alfabética (lista de arquivos com o nome do projeto) passa na conferência da cadeia (`TestAppendStructFieldsVerify`) |
| T130 | Conectar o repositório publica a chave de recuperação (doc 05 §6, quarta rodada de QA; R13) | Logo depois de `vault remote` (ou Conectar na página Cofre), o `computadores.json` do cofre já tem a chave de recuperação deste computador, sem reabrir a home (`TestVaultRemotePublishesRecovery`) |
| T131 | Auditoria com processos simultâneos (doc 04 §3, rede de testes; G4, R10) | Quatro processos gravam 40 eventos cada ao mesmo tempo; a cadeia confere com os 160 eventos. Dentro de um processo, gravações concorrentes também mantêm a cadeia (`TestAppendManyProcesses`, `TestAppendConcurrentKeepsChain`) |
| T132 | Auditoria ocupada (doc 04 §3, rede de testes; G4, R10) | Com a auditoria travada por outro processo além de 10 s, o `Append` falha com "a auditoria está ocupada…" e não grava; solta a trava, o próximo `Append` grava (`TestAppendWaitsForLockThenGivesUp`, `TestLockReleaseFreesTheFile`) |
| T133 | Permissões da auditoria (doc 04 §3, rede de testes; R7, R10) | Fora do Windows, a pasta de estado é criada com `0700` e o `audit.jsonl` com `0600`; a pasta só tem o `audit.jsonl`, sem arquivo de trava (`TestAppendCreatesPrivateFiles`, `TestAppendLeavesOnlyTheAuditFile`) |
| T134 | Nada no terminal ao montar o pedido e gravar a auditoria (rede de testes; G3, R7) | `New`, `NewBatch`, `SetProject`, `AuditFields`, gravar e conferir a auditoria não escrevem nada em stdout nem em stderr, e o valor canário do arquivo não aparece nos campos nem no `audit.jsonl` (`TestNothingPrinted`, `TestAuditPrintsNothing`) |
| T135 | O hash do pedido cobre todo campo (rede de testes; G1, G2, R5) | Mudar sozinho qualquer campo do pedido ou de um arquivo do pedido, a partir do pedido vazio e do completo, muda o hash (por reflexão: campo novo sem cobertura falha). Um login aprovado para um comando não vale para outro `argv` (`TestHashCoversEveryRequestField`, `TestHashCoversEveryFileRefField`, `TestOIDCGrantDoesNotCoverOtherArgv`) |
| T136 | A assinatura do registro cobre todo campo e é amarrada ao id e ao computador (doc 06 §24, rede de testes; R34, R35) | Todo campo de projeto e de computador, menos a própria assinatura, invalida a assinatura quando muda fora do EnvGuard (por reflexão); a assinatura de um projeto copiada para outro id, ou a seção de um computador copiada para outro, não vale (`TestSignatureCoversEveryField`, `TestSignatureBoundToIDAndMachine`) |
| T137 | Exportação expirada (doc 01 §10.8, rede de testes; R19, R20) | Um pedido de baixar que chega depois do prazo, com o servidor ainda de pé, recebe 410, não entrega valores e não é registrado na auditoria, como no editor; "Voltar à home" depois de encerrada também responde 410 (`TestExportAfterTimeoutIsRefused`, `TestExportVoltarAfterCloseIsGone`) |
| T138 | Código do app não reaproveitado na página da passkey (doc 06 §21, doc 01 §10.6, rede de testes; R4, R31) | O código do app usado como alternativa na página da passkey aprova uma vez só: o mesmo código, numa segunda aprovação, é recusado (último passo guardado) (`TestPasskeyPageCodeNotReused`) |
| T139 | Edição recusada se o arquivo mudou antes da aprovação (rede de testes; R5) | Um `.env.enc` alterado entre o pedido e a aprovação faz o `edit` gravar `denied` e não abrir o editor, como no `run` (`TestEditRefusesWhenFileChangedBeforeApproval`) |
| T140 | Erros do envfile sem valor (rede de testes; G3, R7) | Nenhum erro de `ParsePlain`, `ParseEnc`, `DecryptAll`, `DecryptValue` ou `Reencrypt` traz o valor: aspas sem fechar, sintaxe ou nome inválido, cabeçalho quebrado, valor cifrado corrompido, de outra chave ou cortado (`TestParseErrorsNeverCarryTheValue`, `TestDecryptErrorsNeverCarryTheValue`, `TestDecryptValueErrorWithoutValue`). No Enviar arquivos, um `.env` inválido não tem o conteúdo repetido na tela Conferir (R27, `TestUploadInvalidDoesNotEchoValue`) |
| T141 | Invariantes em todo teste da CLI, da home e da aprovação (rede de testes; G3, G4) | Ao fim de cada teste desses pacotes, a auditoria confere e nenhum valor canário aparece na saída, nas respostas HTTP, na auditoria nem em arquivo deixado para trás (`internal/testinv`); a jornada de ponta a ponta, aprovada pelo app autenticador (setup, proteger, rodar, editar, tags, juntar, renomear, exportar, excluir, conectar o repositório, dar e tirar acesso, recuperar num computador novo), termina com a auditoria de cada computador íntegra e os mesmos invariantes (`TestSmokeJourney`) |
| T142 | A home não roda git nas páginas nem nas ações (doc 06 §25.8) | Com a fila do git parada, nenhuma página da home (Início, Projetos, Cofre, Auditoria, Configuração, Desinstalar e os modais Proteger, Excluir, Renomear, Escolher a pasta, Ligar) e nenhuma ação (Renomear, Usar como padrão, Trocar tag, Adicionar e tirar pasta, Criar o cofre, Sincronizar, Proteger) chama o git; o que precisa do git roda quando a fila volta. Nenhuma página chama o git, com 3 ou 6 projetos (`TestHomePagesAndActionsRunNoGit`, `TestHomeGitCallsDoNotGrowWithProjects`, `TestBookAnswersWithoutGit`) |
| T143 | Gravar não espera a rede (doc 06 §25.8) | Com o envio do cofre parado na rede, Renomear e Usar como padrão respondem em menos de 2 s e gravam; o envio leva a última versão quando a rede volta (`TestHomeWriteDoesNotWaitForPush`) |
| T144 | Uma rodada leva a fila inteira (doc 06 §25.8) | Gravações que chegam enquanto uma rodada está na rede vão, todas, num commit e numa sincronização da rodada seguinte; entre duas rodadas passa o intervalo (`TestGitQueueRoundDrainsQueue`, `TestHomeSendsInBackground`) |
| T145 | O retrato do git fica em dia (doc 06 §25.8) | Uma mudança no cofre feita fora da home aparece na página depois de uma rodada pedida pela própria página, sem a página chamar o git (`TestHomeSnapshotSeesOutsideChanges`) |
| T146 | Conflito no registro com a fila do git (doc 06 §25.2, decisão 45) | A gravação que perde para a de outro computador é descartada, fica a versão do repositório e o alerta aparece uma vez na próxima página (`TestHomeRegistryConflictAlertOnNextPage`, `TestHomeSendConflictAlert`) |
| T147 | Fechar a home com a fila do git (doc 06 §25.2) | Fechar espera a rodada em andamento (parada na rede) e faz uma última rodada com o que está na fila (`TestGitQueueCloseRunsPending`) |
| T148 | O que uma ação da fila do git commita é enviado (doc 06 §25.8) | Uma ação rodada pela fila (Proteger, Levar para o cofre, Conectar) que grava no cofre tem o commit enviado na mesma rodada, mesmo sem outro envio pedido; um commit que chega tarde numa rodada sem envio fica para a seguinte, que envia (`TestGitQueueJobCommitIsSent`) |
| T149 | Commit depois de a fila do git terminar (doc 06 §25.8) | Uma gravação no cofre que chega depois de a home fechar a fila é commitada na hora, e não fica como alteração feita fora do EnvGuard (`TestGitQueueCommitAfterCloseIsKept`) |
| T150 | Gravar não espera trazer do repositório (doc 06 §25.8) | Com a sincronização parada no fetch, Renomear responde em menos de 2 s; a gravação chega ao repositório quando a rede volta (`TestHomeWriteDoesNotWaitForFetch`) |
| T151 | A aprovação pergunta ao git pela fila (doc 06 §25.8) | Com a fila do git parada, montar um pedido de aprovação na home não chama o git e espera a fila voltar (`TestHomeApprovalGitGoesThroughQueue`) |
| T152 | Excluir avisa antes da resposta do git (doc 06 §25.8, R29) | Sem resposta do git sobre um arquivo da pasta do projeto, Excluir avisa que ele não volta; depois da resposta, um arquivo que está no git do projeto não tem o aviso (`TestHomeDeleteWarnsBeforeGitAnswers`) |
| T153 | Ação que grava pergunta o que falta (doc 06 §25.8) | Uma ação que grava a partir do git e não tem a resposta guardada pergunta pela fila, nunca adivinha; uma página só lê o que está guardado (`TestHomeSureAsksWhatBookLacks`, `TestBookRefreshSeesChanges`) |
| T154 | Gravar o registro espera só o passo local do git (doc 06 §25.8) | Enquanto a fila faz o commit ou junta no cofre, a gravação do registro espera; termina assim que o passo local acaba (`TestHomeRegistryWriteWaitsForLocalGitSteps`) |
| T155 | Ação que precisa do git não espera o intervalo (doc 06 §25.8) | Montar na home o pedido de aprovação de 3 arquivos (Editar, Excluir, Exportar) leva menos que o intervalo entre rodadas: cada pergunta ao git roda assim que o worker está livre, sem esperar os 2 s (`TestHomeApprovalDoesNotWaitForInterval`) |
| T156 | Configuração, Excluir, Desinstalar e Regravar na mesma janela (doc 06 §29.2) | Cada uma, começada na home, leva a mesma janela à aprovação e de volta à página dela com o resultado; o endereço de volta não vem da página (um parâmetro de volta forjado no cadastro de passkey é ignorado); Atualizar não pede aprovação desde 27/12/2026 (T299) |
| T157 | Operação aberta com nome e saída (doc 06 §29.3) | Toda operação da home pega a trava (inclusive Regravar); a barra diz o nome dela; Cancelar encerra as da janela emprestada sem aprovar nada |
| T158 | Texto ao negar e expirar por operação (doc 06 §29.4) | Negar ou deixar expirar uma exclusão mostra "Nada foi excluído."; configuração e acesso, "Nada mudou."; desinstalação, "Nada foi removido…"; atualização, "Nada mudou; a versão instalada continua."; run, edit e export, "Nada foi liberado." |
| T159 | Um botão para negar (doc 06 §29.5) | Com volta, a aprovação tem só "Negar e voltar"; sem volta, "Negar"; nenhum é o padrão do Enter |
| T160 | Código já usado não gasta tentativa (doc 06 §29.6, `01` §10.6) | O código do passo já usado responde "aguarde o próximo código (N s)" sem contar tentativa e sem aprovar, por mais vezes que seja repetido; um passo anterior ao último conta como erro; vale também como alternativa à passkey; o código seguinte aprova; 3 códigos errados continuam negando |
| T161 | Setup segue para a home na mesma janela (doc 06 §29.7) | Com terminal, o setup roda em segundo plano e o terminal volta na hora; a página final redireciona para a home do mesmo processo; a porta fixa passa pelo mesmo *listener*, e em nenhum instante outro processo consegue abri-la (um segundo `envguard` recebe "a configuração está terminando"); em "Perdi meu computador", um endereço de uso único começa a aprovação da recuperação nessa janela e volta ao Cofre com o resultado; recarregar não começa de novo |
| T162 | Mais 10 minutos no editor (doc 06 §29.8) | O botão (POST com CSRF) estende o prazo para 10 min a partir de agora, no máximo 3 vezes; depois do teto, ou depois de salvar, cancelar ou expirar, recusa; o CSP do editor só libera `connect-src 'self'`; o `TestScriptRules` continua recusando `fetch` no `editor.js`; nenhuma aprovação nova |
| T163 | Exportar libera a home no download (doc 06 §29.9) | A operação da home termina logo depois do envio do arquivo; a página volta sozinha para a home, que mostra "Exportado" a partir do evento `exported`; voltar sem exportar não mostra "Exportado"; o botão é um link e funciona com o servidor da exportação encerrado, com ou sem script |
| T164 | Instalador oferece o PATH (doc 06 §30.2) | Com terminal e sem a pasta de instalação no PATH, "s" acrescenta uma linha com a pasta (respeita `ENVGUARD_INSTALL_DIR`) e a marca da instalação, uma vez só; sem terminal, sem resposta em 30 s ou com `ENVGUARD_NO_MODIFY_PATH=1`, não pergunta ou vale N; o próximo passo mostra o caminho completo; o Desinstalar remove só a linha da própria instalação e só se não sobrar outro executável do EnvGuard na pasta |
| T165 | Conta do app com o nome da instalação (doc 06 §30.3) | O QR leva `EnvGuard:<nome da instalação>`; a página mostra o mesmo nome; Windows e WSL do mesmo computador têm contas diferentes; na instalação de teste, emissor e prefixo são "EnvGuard RC" |
| T166 | Repositório no setup (doc 06 §30.4) | Em "Primeiro computador", um repositório vazio é conectado depois da chave de recuperação, sem aprovação; um repositório com qualquer ref (com cofre, de um projeto, ou só com branches sem `main`) é recusado antes de concluir, sem enviar nada; falha de envio deixa o computador configurado com envio pendente |
| T167 | init e atalho devolvem o terminal (doc 06 §30.5) | Sem janela de aplicativo, `envguard init` abre a home em segundo plano e termina com a mensagem do horário e do `--fechar` |
| T168 | Encerrar a home (doc 06 §30.6) | Sem terminal nem janela, o rodapé mostra "Encerrar a home"; o POST (com CSRF) espera a operação em andamento e o envio e encerra; com terminal, o rodapé não muda |
| T169 | Depois de Proteger e do Enviar, comando com a tag real (doc 06 §30.7) | A caixa traz o bloco copiável com a pasta e a tag do arquivo (ou nenhuma, no padrão); nenhuma mensagem de ação mostra `local/…` |
| T170 | run fora de projeto (doc 06 §30.8) | Na pasta pessoal, a mensagem da pasta pessoal; numa pasta com `.env` sem proteção, a de proteger; sem ler o `.env` |
| T171 | Chave de recuperação: abrir a pasta e apagar daqui (doc 06 §30.9, §33.5) | No setup, apagar só remove o arquivo que ele criou; na home, só um arquivo comum em Downloads ou na pasta pessoal cuja chave pública, derivada da chave secreta, é a esperada (um comentário divergente ou um link é recusado); nunca o caminho dado em "Perdi meu computador"; o caminho nunca vem do formulário |
| T172 | Setup lembra o código verificado (doc 06 §30.10) | Voltar do passo 2 e escolher o app de novo vai direto ao passo 2; escolher o Google descarta |
| T173 | run, edit e init reabrem o setup aberto (doc 06 §30.11) | Com o setup aberto, os três reabrem a página e saem com 1; os outros comandos mantêm a mensagem |
| T174 | WSL antigo (doc 06 §30.12) | Sem `wslg.exe`, Avisos mostra o texto do `wsl --update`; com ele, não |
| T175 | Erros curtos no terminal (doc 06 §30.13) | Comando desconhecido não imprime a ajuda; `init` com erro do plano não abre a home; projeto só com arquivos de tag conta como protegido |
| T176 | Busca e cartões recolhidos (doc 06 §31.1) | Sem busca, os cartões vêm fechados (salvo projeto único); a busca acha o nome do registro; o script de filtrar passa no `TestScriptRules` e só usa nomes |
| T177 | Adicionar arquivo ao projeto (doc 06 §31.2) | O envio pelo cartão chega ao Conferir com o projeto escolhido; projeto desconhecido é recusado; o CSRF continua a primeira parte |
| T178 | Depois de salvar no editor (doc 06 §31.3) | A home mostra a frase curta com projeto, arquivo e contagens, e mantém `q` e `filtro`; o endereço de volta continua no servidor |
| T179 | Pasta do projeto novo pelo seletor (doc 06 §31.4) | "Escolher a pasta…" guarda as linhas, volta com a pasta e aplica as recusas do seletor |
| T180 | Apagar o original do envio (doc 06 §31.5, R27) | Só oferece com nome, tamanho e hash iguais, arquivo comum e sem link; confere o hash de novo antes de apagar; registra `original_removed` só com o caminho; um nome com `../` usa só o último componente; no WSL, não olha a Downloads de outro usuário do Windows; nenhum conteúdo em log, página ou disco |
| T181 | Último uso aberto × editado (doc 06 §31.6) | Pedido negado, cancelado ou expirado não muda o último uso; aprovado sem salvar dá "aberto"; salvo dá "editado"; run negado não conta |
| T182 | .env esquecido na pasta do projeto (doc 06 §31.7) | Um `.env` ou `.env.local` na pasta registrada acende o aviso e o filtro "Com aviso"; modelos não contam; sem ler conteúdo e sem git |
| T183 | Cofre enxuto (doc 06 §32.1) | A página Cofre não lista projetos nem usa "ligação manual"; Remover do cofre e Mover para o cofre funcionam a partir de Projetos |
| T184 | Enviando (doc 06 §32.2) | Com o push em andamento, o Cofre mostra "enviando" e não mostra "Tentar de novo"; depois do push, "em dia" |
| T185 | Esquecer pasta procurada (doc 06 §32.3) | O ✕ tira a pasta da lista e do cache; sem aprovação; nada gravado em disco |
| T186 | Trocar repositório e recusar o de um projeto (doc 06 §32.4) | O endereço de um projeto (também em SSH × HTTPS), um repositório com refs sem `main` e um `main` que não é de um cofre são recusados antes da aprovação, sem baixar o histórico do projeto e sem enviar nada; o endereço novo só é gravado depois da sincronização dar certo |
| T187 | Criar repositório com o gh (doc 06 §32.5, R37) | Com um `gh` falso logado, o botão aparece; criar chama `gh repo create --private -- <nome>`; um nome que começa com `-` é recusado; recusa um repositório que não volta privado e só preenche o campo; conectar continua pedindo aprovação; sem `gh`, o botão não aparece |
| T188 | Perguntas locais durante o envio (doc 06 §32.6) | Com o push parado, "Usar como padrão" numa pasta nunca vista responde em menos de 2 s; nenhuma página roda git |
| T189 | Segunda faixa não toca o cofre (doc 06 §32.6) | A faixa local nunca roda git na pasta do cofre nem liga o `inJob`; fechar a fila para as duas faixas |
| T190 | Exportar por arquivo e por projeto (doc 06 §33.1) | O link marca só o arquivo ou o projeto; um arquivo vai como `export`, com o nome dele na aprovação |
| T191 | Um arquivo sem zip (doc 06 §33.2) | Um arquivo gera `<projeto>.<nome>.age` ou `.txt`; vários geram o zip sem caminhos do cofre; nunca `.env` |
| T192 | Gerar senha (doc 06 §33.3) | A senha gerada tem 100 bits (`crypto.getRandomValues` ou `crypto/rand`) e preenche os dois campos; a página com a senha gerada no servidor tem `Cache-Control: no-store`; não aparece em log nem auditoria |
| T193 | Envio aceita o exportado (doc 06 §33.4, R36) | Com a senha certa, um `.age` exportado (um arquivo ou zip) chega a Conferir; senha errada dá o erro sem valor; fator de custo acima de 18, mais de 20 entradas ou entrada maior que 256 KB são recusados; uma senha enviada depois do arquivo é recusada; um zip em texto puro é recusado com a mensagem; nada em texto puro no disco |
| T194 | Chave de recuperação anterior (doc 06 §33.5) | A home separa a chave atual das anteriores pela chave pública derivada da chave secreta; "anterior" é só uma chave já registrada por esta instalação; "Apagar a chave anterior" nunca apaga a atual, a da instalação de teste, um link nem arquivo fora de Downloads e da pasta pessoal |
| T195 | Colar a chave de recuperação (doc 06 §33.6, R38) | A chave colada (com ou sem comentários) abre o cofre; uma chave de computador é recusada; um erro não devolve o que foi colado; o campo tem `autocomplete=off` e a página `no-store`; depois de aprovar, negar ou expirar, a home não guarda mais a chave; a chave não aparece no resultado, na auditoria nem no disco |
| T196 | Texto da chave nova (doc 06 §33.5) | O modal e o resultado dizem que a antiga ainda abre o histórico |
| T197 | Desinstalar num pedido só (doc 06 §34.1) | Com "tirar o acesso", há uma aprovação, com as duas ações e os arquivos, sempre com autenticação completa (a janela sem novo código não vale; a confirmação sem código é recusada); negada, nada muda; a auditoria liga tudo ao mesmo pedido |
| T198 | Envio falho desfaz a retirada (doc 06 §34.2) | Sem o repositório, depois da aprovação, o cofre local volta ao estado anterior, este computador ainda abre os arquivos, nada é removido e a auditoria grava `reverted`; se o repositório já recebeu a retirada (resposta perdida), ela fica e só o programa não sai; com um commit de fora no meio, não desfaz e avisa |
| T199 | Remover todos os hooks (doc 06 §34.3) | Remove só os hooks com a marca do EnvGuard; junta as falhas sem parar; sem aprovação; nenhuma chamada ao git na ação |
| T200 | Tirar o acesso em "só o programa" (doc 06 §34.4) | Desmarcada, nada muda no cofre; marcada, tira o acesso num pedido só e o texto final diz como voltar |
| T201 | Pedido de acesso com o nome escolhido (doc 06 §35.1) | O Windows recebe o nome digitado no passo 3 |
| T202 | Esperar o acesso (doc 06 §35.2) | Sem acesso, a home do WSL sincroniza a cada 5 s pela fila, por até 10 min; com o acesso, mostra "Pronto" e vai para Projetos com o Ligar todas aberto |
| T203 | Ligar todas (doc 06 §35.3) | Propostas pelo remote lido aqui vêm marcadas; as que vêm de nomes ou da seção de outro computador vêm sempre desmarcadas (uma seção alheia forjada não gera proposta marcada); uma pasta não aparece duas vezes; as recusas do seletor valem por item; uma gravação e um commit para todas |
| T204 | Pasta sugerida para procurar (doc 06 §35.3) | Sugere a primeira pasta comum que existir ou a pasta-mãe vista no outro computador |
| T205 | Atualizar na mesma janela (doc 06 §29.2, decisão 62 mudada em 20/12/2026) | Atualizar não pede aprovação (doc 06 §50); depois da instalação, o processo antigo solta a porta fixa, inicia a versão nova separada dele com um código de uso único pela entrada padrão (nunca em argumento) e não abre janela nova; a volta e qualquer página do endereço antigo levam a `/seguir/<código>` na porta fixa, que vale uma vez, só por GET e com o Host certo, e vai para a Configuração da versão nova com "Atualizado para vX.Y.Z"; código errado ou já usado dá 404; o processo antigo encerra sem esperar o novo; sem o "pronto", o antigo pega de volta as portas e continua sendo a home, com o erro; ninguém seguindo em 2 min, a versão nova abre a própria janela |
| T206 | Pedido da home sem esperar o git (doc 06 §25.8, teste da rc.11) | Com a fila do git e a pista local paradas, montar o pedido de editar (e de exportar, excluir, remover do cofre, dar ou tirar acesso, desinstalar) pela home termina sem esperar a fila e sem rodar git fora dela; com o que a fila guardou, o pedido traz raiz, remote, commit, arquivos alterados e a comparação com o último commit do cofre iguais aos do terminal |
| T207 | Pedido da home sem resposta guardada (doc 06 §25.8) | Sem nada guardado sobre a pasta, o pedido vai sem os detalhes do git (a pasta do projeto continua), sem esperar, e pede à fila que pergunte; o pedido seguinte traz os detalhes. Nada disso vai para o disco |
| T208 | Editar pela home sem sincronizar antes (doc 05 §5, doc 06 §25.8) | Pela home, editar não sincroniza nem espera o repositório; no terminal, o `edit` tenta sincronizar antes |
| T209 | Porta fixa reservada pelo sistema e Atualizar sem porta fixa (doc 06 §20.11 e §29.13, teste da rc.12) | Porta que não aceita escuta e onde ninguém responde dá lugar à porta reserva (23613/23614, teste 23615/23616), fora das faixas efêmeras; porta livre ou com outra home respondendo continua; a versão antiga passa a porta fixa à nova na linha do código (`<código> <porta>`), e a linha só com o código continua valendo; porta inválida recusa; sem porta fixa, o Atualizar não inicia a versão nova, a home antiga continua aberta e diz para fechar a janela e abrir de novo |
| T210 | Renomear um arquivo do cofre pela home (doc 06 §36.1) | O arquivo muda de nome no cofre com o mesmo conteúdo cifrado e a mesma tag, com commit e auditoria `rename`; o padrão que apontava para ele passa ao nome novo; nenhum valor na página nem na auditoria; sem CSRF ou com outro `Host`, recusado |
| T211 | Renomear para nome que o projeto já tem, nome inválido ou nome de modelo (doc 06 §36.1) | Recusado com o motivo, nada muda no cofre nem na auditoria |
| T212 | Enviar arquivo com nome de modelo (doc 06 §36.2) | Conferir mostra o aviso e Guardar como `.env`; ao ir para um projeto, o arquivo fica com o nome escolhido; vazio mantém o nome enviado; outro nome de modelo é recusado na linha |
| T213 | `run` com arquivo que traz `PATH`, `NODE_OPTIONS`, `LD_*` ou outra variável do sistema (doc 06 §37) | O terminal e a página de aprovação avisam com os nomes; os nomes entram no pedido (hash) e na auditoria (`system_vars`); nenhum valor aparece; arquivo sem essas variáveis não avisa |
| T214 | Aprovação só com clique (dentro do tempo sem novo código) (doc 06 §38) | A página diz o nome do computador dado no setup, não o da instalação |
| T215 | Renomear o `.env.enc` de um projeto sem padrão marcado (doc 06 §36.1, §38) | O nome novo vira o padrão marcado; `run` sem tag usa o arquivo renomeado; o commit do cofre diz "renomear a → b" |
| T216 | Proteger uma pasta com `.env` cujas variáveis o arquivo protegido já tem (doc 06 §38) | O plano diz "N novas, M substituídas" e os nomes antes de mudar algo; sem marcar a troca, nada muda; nenhum valor aparece |
| T217 | Desinstalar tira a linha do PATH do `~/.bashrc`/`~/.zshrc` (doc 06 §30.2, issue #30) | Uma cópia do arquivo como estava fica em `<arquivo>.envguard-antes`, com a mesma permissão, e não é trocada depois; o novo conteúdo entra por troca atômica; sem poder gravar, o arquivo fica intacto; nenhum temporário sobra; a suíte falha se mexer nos arquivos de início do shell reais |
| T218 | `run` aprovado (issue #31) | Antes de o comando rodar, o terminal mostra "EnvGuard: aprovado. Rodando <comando> com N variáveis de <arquivo>.", só com nomes e contagem, nunca valores; negado não mostra essa linha |
| T219 | Nenhum texto para o usuário diz "home" (doc 06 §39.1) | `TestNoJargonInUserText` recusa "home" fora de caminhos (`/home/…`) e do arquivo `home.log` |
| T220 | `envguard app` abre o EnvGuard; `envguard app --fechar` e `envguard --fechar` fecham (doc 06 §39.1) | `TestT220AppAndCloseFromTerminal`, e os testes da home passam a abrir com `app` |
| T221 | `envguard home` é recusado com a sugestão `envguard app`; atalhos antigos e a troca de versão ainda chegam como `home` e abrem (doc 06 §39.1) | `TestT221HomeRefusedWithSuggestion`, `TestLegacyHomeCall`, `TestShortcutRunsHome` |
| T222 | A janela abre só páginas do EnvGuard neste computador (`http` em `127.0.0.1` ou `localhost`, com porta) (doc 06 §39.2) | `TestT222LocalPage`, `TestT222ParseWindowArgs`, `TestOpenWindowProgramFirst` |
| T223 | Na janela, o login do Google abre no navegador padrão; a aprovação termina lá (doc 06 §39.2) | `TestT223GoogleLoginLeavesWindow` |
| T224 | O programa da janela não expõe nenhuma função do Go à página (doc 06 §39.2) | `TestT224WindowProgramHasNoBridge` |
| T225 | Abrir de novo traz a janela para a frente (uma janela por servidor de página) | manual (Windows, Linux, macOS) |
| T226 | A janela fecha com o servidor da página: a da aprovação, depois de aprovar ou negar; a do app, quando o app fecha pelo terminal | `TestT226ServerWatch`; manual |
| T227 | Sem a WebKitGTK no Linux, o terminal diz como instalar e a página abre como antes; o app acompanha a janela pelos arquivos dela; instalador, atualização e desinstalação cuidam do programa da janela | `TestOpenWindowProgramFirst`, `TestWindowsOpen`, `TestUpdateBringsWindowProgram`, `TestUninstallRemovesWindowProgram` |
| T228 | Pedido assinado do WSL abre a página do WSL numa janela do app do Windows (doc 06 §39.3) | `TestT228WSLWindowSigned`, `TestT230WSLAsksWindowsApp` |
| T229 | Pedido com outra chave, de quem não é do WSL ou de página de fora é recusado; a resposta só diz "abri" se abriu (doc 06 §39.3) | `TestT228WSLWindowSigned` |
| T230 | App do Windows aberto sem resposta: o terminal mostra o endereço e não diz que abriu; app do Windows fechado: como antes (doc 06 §39.3) | `TestT230WSLAsksWindowsApp`; manual com a ligação WSL→Windows caída |
| T231 | A página de aprovação mostra só o método padrão, com "Usar outro método"; o padrão vem de Configuração → Como aprovar (doc 06 §39.4) | `TestT231OnlyDefaultMethod`, `TestSetDefaultMethod`, `TestPasskeyApprove` |
| T232 | "Usar outro método" lista os métodos deste computador; escolher um vale só para o pedido (doc 06 §39.4) | `TestT232OtherMethodList`, `TestPasskeyButtonsAndCode`, `TestPasskeyLoginAlternative` |
| T233 | Padrão indisponível abre a página na lista, dizendo por quê (doc 06 §39.4) | `TestT233DefaultUnavailableOpensList`, `TestT233NoComputerPasskeyInBrowser` |
| T234 | Parear celular só depois da aprovação pelo método já configurado; a passkey precisa ser do site da página; a Configuração guia o retransmissor (doc 06 §39.5) | `TestT234Pairing`, `TestT234PairPhonePage`, `TestHomePhones`, `TestPhonePairAndApprove`; manual com iPhone e Android |
| T235 | Só a assinatura do pedido aberto aprova; outro pedido, outra origem ou resposta sem assinatura não aprovam; "Não fui eu" nega; sem resposta, expira e nada é liberado (doc 06 §39.5, R41) | `TestT235Ask`, `TestT235PhoneAsk`, `TestPhonePairAndApprove` |
| T236 | A página do computador mostra o celular como método, segue a decisão dele e só chama o celular quando ele é o método mostrado ou escolhido (doc 06 §39.5) | `TestT236PhoneOnApprovalPage`, `TestT236PhoneOnlyWhenChosen` |
| T237 | O pareamento confere que a página do celular publicada é a desta versão; o app do celular segue as regras das páginas locais (doc 06 §39.5, R40) | `TestT237PageIntegrity`, `TestPhoneAppRules` |
| T238 | O app do celular só aceita QR com o endereço da página e extrai retransmissor e código; o leitor de QR entra na conferência da página (doc 06 §40.2) | implementado (22/12/2026) |
| T239 | Setup com Celular pareia sem aprovação prévia, grava o método `celular` e segue para o passo 2 (doc 06 §40.3) | implementado (22/12/2026) |
| T240 | Com o método `celular`, `run` e mudanças de configuração são aprovados pelo celular; a página tem **Mandar de novo** (doc 06 §40.3) | implementado (22/12/2026) |
| T241 | A tela do QR troca o código antes de vencer; um código lido vale até o fim dos seus 5 minutos (doc 06 §40.3) | implementado (22/12/2026) |
| T242 | O pedido fica no tópico do celular, é apagado ao ser lido e aparece no app sem aviso (doc 06 §40.3, R43) | implementado (22/12/2026) |
| T243 | Nenhum texto chama o app autenticador de "app do celular" (doc 06 §40.3) | implementado (22/12/2026) |
| T244 | Criar e trazer chaves (OpenSSH e PEM, com e sem senha) grava só a versão cifrada; a privada e a senha não aparecem em tela, saída, log, auditoria ou arquivo temporário (doc 06 §41.2) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T245 | `envguard ssh` conecta a um servidor de teste; negado ou vencido, nenhuma assinatura acontece e o `ssh` não inicia (doc 06 §41.4) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T246 | O agente recusa servidor, sessão, usuário ou chave diferentes do aprovado, segunda assinatura, prazo vencido e pedido sem `session-bind` (doc 06 §41.4, R44) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T247 | O agente recusa outro processo do mesmo usuário e fecha depois do login, inclusive com Ctrl+C (doc 06 §41.4, R44) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T248 | Um `~/.ssh/config` hostil (`ProxyCommand`, `LocalCommand`, `Match exec`) não executa nada, nem na sugestão nem na conexão (doc 06 §41.3, §41.4) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T249 | Identificação diferente da salva para antes da aprovação; aceitar a nova pede aprovação (doc 06 §41.3, R45) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T250 | `ssh.json` alterado ou sem assinatura não conecta; servidor gravado por outro computador é destacado na primeira aprovação (doc 06 §41.3, R45) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T251 | A aprovação e o celular mostram servidor, usuário e comando exato ou sessão aberta; a janela sem reautenticação não vale (doc 06 §41.5, R46) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T252 | O arquivo original só é apagado a pedido, com aprovação; é recusado se o git do cofre usa a chave (doc 06 §41.2, §41.7, R47). Desde o §69, a condição é a cópia do cofre abrir e ser igual, e não um teste de conexão: ver T451 | implementado (22/12/2026), revisto em 30/12/2026 |
| T253 | As chaves SSH acompanham dar e tirar acesso, recuperação, exportação e sincronização (doc 06 §41.2) | implementado (22/12/2026), passa no Linux, no Windows e no macOS |
| T254 | **Instalar no servidor** acrescenta só a chave nova, sem repetir nem mudar outras linhas; nome de chave hostil não altera o comando remoto (doc 06 §41.2.1, R48) | implementado (22/12/2026), passa no Linux e no macOS; o servidor de teste não roda no Windows |
| T255 | Se o teste da chave nova falha, a antiga não é removida; tirar a antiga pede outra aprovação, entra com a nova e apaga só aquela linha (doc 06 §41.2.1, R48). Desde o §69, coberto por T442, T446 e T450 | implementado (22/12/2026), passa no Linux e no macOS; o servidor de teste não roda no Windows |
| T256 | O atalho `eg` só é criado com o nome livre; o `eg` de outro programa não é trocado nem apagado; atualizar e desinstalar seguem só o do EnvGuard (doc 06 §42) | implementado (22/12/2026), passa no Linux e no Windows |
| T257 | Com o celular como método, o caminho feliz não abre janela; sem envio ou sem resposta, abre uma vez (doc 06 §43, R49) | implementado (24/12/2026) |
| T258 | O aviso cifrado leva o comando e a pasta; a cópia no retransmissor não leva (doc 06 §43, R49) | implementado (24/12/2026) |
| T259 | Sem o comando, o app só libera **Aprovar** depois da conferência (doc 06 §43, R49) | implementado (24/12/2026) |
| T260 | A configuração enviada ao WSL não tem chave privada nem segredo do autenticador, e não vai por argumento (doc 06 §44, R50) | implementado (24/12/2026) |
| T261 | Uma aprovação configura o WSL e dá o acesso; negar não muda nada; falta de acesso ao repositório é dita antes (doc 06 §44) | implementado (24/12/2026) |
| T262 | Repetir depois de falhar não duplica o acesso; sem a chave do WSL, nenhum acesso é dado (doc 06 §44) | implementado (24/12/2026) |
| T263 | Remover um celular chega ao WSL ou fica pendente e visível (doc 06 §44, R51) | implementado (24/12/2026) |
| T264 | Distribuições do Docker ficam de fora; sem WSL, nada aparece (doc 06 §44) | implementado (24/12/2026) |
| T265 | A janela aberta na configuração acompanha o EnvGuard, que passa a responder em outra porta (issue #37) | implementado (24/12/2026) |
| T266 | O prazo da configuração conta da última ação (issue #37) | implementado (24/12/2026) |
| T267 | O erro do retransmissor diz o endereço tentado e a causa (issue #37) | implementado (24/12/2026) |
| T268 | O app do celular mostra logo o pedido guardado, busca de novo ao voltar e não repete um pedido respondido (issue #37) | implementado (24/12/2026) |
| T269 | Parear mostra o QR sem aprovação antes; a página diz quando falta confirmar; Cancelar encerra e nada é salvo (doc 06 §45) | implementado (24/12/2026) |
| T270 | O mesmo celular religa com a passkey que tem; desafio cru, outro endereço, outra passkey ou nenhum celular pareado são recusados; a oferta não leva IDs (R52) (doc 06 §45) | implementado (24/12/2026) |
| T271 | Com o celular como único método e o app reinstalado, ler o QR basta: sem aprovação, sem segundo celular; um celular removido não volta (doc 06 §45) | implementado (24/12/2026) |
| T272 | A chave de recuperação aparece só para parear; errada três vezes, nega; nunca volta na página (doc 06 §45) | implementado (24/12/2026) |
| T273 | Um celular novo só é salvo com aprovação; a chave de recuperação trocada sem aprovação não vale (R52) (doc 06 §45) | implementado (24/12/2026) |
| T274 | O app pergunta se é o mesmo celular, assina o mesmo resumo que o computador confere, mostra a recusa, e Cancelar da câmera volta à tela de antes (doc 06 §45) | implementado (24/12/2026) |
| T275 | Resposta que não confere é recusada no celular e na tela do QR, com o motivo, e o mesmo código ainda pareia depois (doc 06 §45.2) | implementado (24/12/2026) |
| T276 | Celular que leu o código no fim do prazo e respondeu depois ainda pareia (doc 06 §45.2) | implementado (24/12/2026) |
| T277 | Com a chave de recuperação, cofre, chaves SSH e arquivos de projeto abrem com a chave nova e não com a antiga; o celular novo aprova; projetos, nomes e repositório continuam; a chave não vaza (R53) (doc 06 §46) | implementado (24/12/2026) |
| T278 | Chave errada, chave de um computador ou chave que não abre todos os arquivos: nada muda e a página diz quais (R53) (doc 06 §46) | implementado (24/12/2026) |
| T279 | Interrupção em cada um dos sete pontos da troca: os arquivos sempre abrem, e o próximo início termina ou desfaz (doc 06 §46) | implementado (24/12/2026) |
| T280 | Perdi o celular só aparece quando os celulares são o único método, na Configuração e na página que espera o celular (R53) (doc 06 §46) | implementado (24/12/2026) |
| T281 | Cada pareamento tem o seu usuário na passkey; o celular pareado antes ainda aprova; o app reconhece só as chaves da oferta (doc 06 §46) | implementado (24/12/2026) |
| T282 | O nome da passkey no celular tem o computador e a data (doc 06 §46) | implementado (24/12/2026) |
| T283 | O WSL recebe o celular novo sem outra aprovação; sem resposta, fica pendente e recebe depois (doc 06 §46) | implementado (24/12/2026) |
| T284 | Aprovada pelo celular, a página passa sozinha pelos passos até o resultado, que fica até **Entendi** (doc 06 §47) | implementado (24/12/2026) |
| T285 | Falha em cada passo: a página diz qual e por quê, e **Tentar de novo** termina (doc 06 §47) | implementado (24/12/2026) |
| T286 | Depois de aprovada, não há **Cancelar**, nem pelo endereço, menos no editor e na exportação (doc 06 §47) | implementado (24/12/2026) |
| T287 | No fim da desinstalação a janela fecha sozinha; com algo não removido, fica aberta com a lista (doc 06 §48) | implementado (24/12/2026) |
| T288 | Sem configuração, **Desinstalar** tira o programa e mantém cofre e auditoria; com configuração, mesmo ilegível, é recusado (doc 06 §48) | implementado (24/12/2026) |
| T289 | No Windows, com o programa em uso, tudo sai depois que ele fecha; a outra instalação continua (doc 06 §48) | implementado (24/12/2026) |
| T290 | A limpeza só apaga os caminhos da lista; nomes com espaço, acento ou aspas não viram comando (doc 06 §48) | implementado (24/12/2026) |
| T291 | Escolher **Celular** leva direto ao QR com o retransmissor comum; **Usar o meu retransmissor** e **Trocar** aceitam outro, e o mesmo celular religa sem outra aprovação (doc 06 §49) | implementado (25/12/2026) |
| T292 | Nada legível passa pelo retransmissor no pareamento, no pedido e na resposta; o pedido buscado nele traz o comando (doc 06 §49) | implementado (25/12/2026) |
| T293 | Resposta de pareamento em claro, de outra chave, de outro tópico ou alterada: nenhum celular é salvo (doc 06 §49) | implementado (25/12/2026) |
| T294 | Celular pareado antes: continua no retransmissor da pessoa e passa a ter chave ao religar; no comum, nada legível é deixado e resposta em claro não vale (doc 06 §49) | implementado (25/12/2026) |
| T295 | O worker de verdade, no node: entrega uma vez, apaga em 5 minutos, recusa origem e tamanho, limita as chamadas, e o programa pareia por ele (doc 06 §49) | implementado (25/12/2026) |
| T296 | Retransmissor parado ou sem cota: a página diz o motivo e mantém os outros métodos; nada é liberado (doc 06 §49) | implementado (25/12/2026) |
| T297 | O teste antes do QR diz a causa: endereço, outro serviço, armazenamento, cota ou conexão (doc 06 §49) | implementado (25/12/2026) |
| T298 | `docs/retransmissor.md` numa conta vazia da Cloudflare, pelo botão e pelo terminal (doc 06 §49) | manual, pendente |
| T299 | Atualizar troca o programa sem pedir aprovação, com o pedido e o resultado na auditoria; sem poder gravar nela, nada é trocado (doc 06 §50, R26) | implementado (27/12/2026) |
| T300 | Durante a atualização, toda página diz "Em andamento: atualizar o EnvGuard", sem **Cancelar**, e cancelar por fora não a interrompe (doc 06 §50) | implementado (27/12/2026) |
| T301 | O `envguard-janela.exe` leva o escudo do EnvGuard (amd64 e arm64), igual aos desenhos do repositório; no Linux, a janela leva o ícone e o nome do atalho da instalação dela, `envguard` ou `envguard-rc` (doc 06 §39.2) | implementado (27/12/2026); conferido no Ubuntu pelo autor |
| T302 | No Linux, o atalho do menu de aplicativos abre o EnvGuard: o instalador grava `envguard app`, e o atalho antigo, com `home`, também abre; `envguard home` digitado no terminal continua recusado (doc 06 §39.1) | implementado (27/12/2026); conferido no Ubuntu pelo autor |
| T303 | No Linux, o instalador muda a data da pasta dos ícones depois de gravar o escudo, para a sessão já aberta encontrá-lo sem sair e entrar de novo (doc 06 §39.2) | implementado (27/12/2026); conferido no Ubuntu pelo autor |
| T304 | O aviso de versão nova aparece no topo das telas do EnvGuard, com a marca no menu; **Agora não** (com CSRF) esconde o aviso daquela versão e mantém a marca; uma versão mais nova avisa outra vez; em Configuração, só a marca; com a busca desligada, nada (doc 06 §51) | implementado (27/12/2026) |
| T305 | O aviso entra na página já aberta sem recarregá-la, com a versão escrita como texto; nada com erro, busca em andamento ou operação aberta; a consulta só responde no próprio endereço, por GET (doc 06 §51) | implementado (27/12/2026) |
| T306 | O EnvGuard procura versão nova ao abrir e a cada 6 horas, só com a opção ligada; um erro não apaga a versão já encontrada; a busca termina com o EnvGuard (doc 06 §51) | implementado (27/12/2026) |
| T307 | Parear aceita a página do celular idêntica à do programa ou uma assinada pelo projeto e não mais antiga; recusa página trocada, sem assinatura, de outra chave, com a assinatura de um release ou mais antiga; sem a chave no programa, só a idêntica (doc 06 §52, R40) | implementado (27/12/2026) |
| T308 | Toda mudança da página do celular aumenta o número dela; a publicação do site assina a pasta publicada, e só com o par da chave dos programas (doc 06 §52, R40) | implementado (27/12/2026) |
| T309 | A página do celular funciona com o que cada versão final publicada manda e responde o que ela lê (`testdata/contrato/`); o que o programa manda é o do contrato mais novo (doc 06 §52) | implementado (27/12/2026) |
| T310 | A busca por versão nova lê uma lista de versões bem maior que a de hoje (doc 06 §10) | implementado (27/12/2026) |
| T311 | A lista de Projetos mostra, em cada linha, o estado mais grave e só o botão que resolve; Com aviso conta e mostra os mesmos projetos (doc 06 §53) | implementado (28/12/2026) |
| T312 | Toda ação que Projetos tinha continua ao alcance, no lugar da tabela do §53, e o modal abre e fecha sobre a página do projeto | implementado (28/12/2026) |
| T313 | O comando da página do projeto: com e sem ambiente padrão, sem ambiente e sem pasta; concluir ou recusar uma ação volta para o projeto | implementado (28/12/2026) |
| T314 | "Tag", "A organizar", "Exportar", "Ligar a um projeto" e "Remover do cofre" não aparecem nas telas nem nas mensagens | implementado (28/12/2026) |
| T315 | Os menus fecham com Esc e devolvem o foco, têm nome para leitor de tela, e nem a lista nem a página do projeto mostram valor | implementado (28/12/2026) |
| T316 | A ligação de herança entra na assinatura do projeto; o registro só usa a versão 2 quando há herança, e uma versão desconhecida é recusada (doc 06 §54, R57) | implementado (28/12/2026) |
| T317 | O comando recebe as próprias e as herdadas, e a própria vence; a aprovação lista a origem e avisa só enquanto a mudança é nova; negar não conta como visto; nenhum valor na auditoria | implementado (28/12/2026) |
| T318 | Dentro do intervalo sem novo código, o primeiro uso depois de mudar a herança pede autenticação completa | implementado (28/12/2026) |
| T319 | Origem excluída, fora do cofre, ilegível, repetida ou sem acesso, ligação ou origem adulterada, e origem trocada depois da aprovação: nada roda, e a mensagem diz qual; origem alterada por fora aparece no pedido | implementado (28/12/2026) |
| T320 | A escolha: ambientes em comum, exceção, ambiente novo que entra com aviso, um nível só; quem herda aparece antes de excluir; juntar projetos mantém a herança | implementado (28/12/2026) |
| T321 | O editor nunca grava uma herdada, nem com o formulário forjado; Editar em… é outro pedido; origem quebrada não impede editar o próprio arquivo | implementado (28/12/2026) |
| T322 | Baixar uma cópia leva as herdadas, ou não, conforme a opção | implementado (28/12/2026) |
| T323 | A página de aprovação e o celular mostram de onde herda e o que mudou | implementado (28/12/2026) |
| T324 | Herdar variáveis de…: uma linha por projeto, o que foi marcado volta depois de um erro, sem o CSRF nada muda, nenhum valor na página | implementado (28/12/2026) |
| T325 | No editor, as herdadas vêm depois, só para leitura e fora do formulário, e contam no total; o ícone só abre uma linha que existe | implementado (28/12/2026) |
| T326 | Gerar valor: 32 letras e números, sorteio sem vício, e só a senha de um endereço muda (doc 06 §55) | implementado (28/12/2026) |
| T327 | Onde guardar a chave de recuperação: só os lugares que existem, pendrive recomendado, "Outra pasta…"; nada é criado antes de escolher (doc 06 §56) | implementado (28/12/2026) |
| T328 | O nome do arquivo diz versão, computador, lado, data e hora; nunca grava por cima; lê de volta; os nomes antigos valem | implementado (28/12/2026) |
| T329 | Conferir: a certa, a anterior, a de outra instalação e a inválida; a chave não aparece na página, na saída, na auditoria nem na configuração | implementado (28/12/2026) |
| T330 | Início: confira, ao alcance, pendrive ligado e guardada; sumir de Downloads não conta como guardada | implementado (28/12/2026) |
| T331 | Mudar de lugar copia, confere e só então apaga; só a chave desta instalação é apagada; pasta sincronizada avisa | implementado (28/12/2026) |
| T332 | WSL ligado pelo Windows: o item não aparece, e criar, conferir e mudar são recusados pelo código | implementado (28/12/2026) |
| T333 | WSL sozinho: oferece e procura nas pastas do Windows | implementado (28/12/2026) |
| T334 | Configuração e arquivo de uma versão anterior continuam valendo; só a conferência é pedida | implementado (28/12/2026) |
| T335 | Janela no Windows: com a caixa de escolher arquivo aberta, o foco não encerra o programa; ele volta quando a janela é liberada (doc 06 §56.1) | implementado (28/12/2026) |
| T336 | Roteiro de troca: todas as variáveis aparecem; mesmo nome e valor, uma linha; a herdada, só na origem (doc 06 §57) | implementado (28/12/2026) |
| T337 | Valor novo com o tamanho e os caracteres do antigo; curto vira 32; em endereço, só a senha; o que não dá para gerar é recusado | implementado (28/12/2026) |
| T338 | Nada muda nos projetos antes da caixa, que exige uma escolha; os lugares da linha mudam juntos ou nenhum; arquivo mudado fora é recusado | implementado (28/12/2026) |
| T339 | Parar no meio não perde a nova nem as decisões; a nova é guardada antes de aparecer; uma troca pela metade é desfeita | implementado (28/12/2026) |
| T340 | Só o clique não abre o roteiro; página, auditoria e arquivo sem valores à vista; roteiro alterado por outro programa é recusado | implementado (28/12/2026) |
| T341 | Concluir exige todas as caixas e a geral, também no servidor; Voltar à antiga; Encerrar lista o que falta; a janela oferece Continuar e Descartar | implementado (28/12/2026) |
| T342 | Nada do roteiro vai ao cofre nem ao repositório | implementado (28/12/2026) |
| T343 | Uma chave escrita na lista por fora não recebe nada em editar, juntar, dar e tirar acesso, criar outra chave, trocar as chaves, desinstalar e WSL; nada pede aprovação nem muda; usar os segredos continua (doc 06 §58, R60) | implementado (28/12/2026) |
| T344 | No código, só `doors.go` transforma uma lista de chaves em arquivo cifrado | implementado (28/12/2026) |
| T345 | Conferir: a aprovação mostra as chaves marcadas, nenhum arquivo muda, o resto espera; negar não aprova | implementado (28/12/2026) |
| T346 | Tirar uma chave não aprovada tira todas, diz o que trocar, e ela não volta sem aviso | implementado (28/12/2026) |
| T347 | Notas assinadas: recusa assinante não aprovado, assinatura errada, nota antiga, do futuro ou de quem saiu; aceita a troca de chave do outro computador | implementado (28/12/2026) |
| T348 | Perdi meu computador: ficam só os marcados, e a aprovação mostra as duas listas | implementado (28/12/2026) |
| T349 | O WSL ligado usa a lista do Windows e não decide sozinho | implementado (28/12/2026) |
| T350 | Criar a chave de recuperação pede aprovação; a criada antes, sem ela, espera a conferência | implementado (28/12/2026) |
| T351 | Perdi o celular deixa a chave não aprovada de fora e diz isso na página | implementado (28/12/2026) |
| T352 | As notas são texto no `computadores.json`, e nenhuma chave secreta vai junto | implementado (28/12/2026) |
| T353 | Páginas de conferir e de reconhecer: nada marcado, chave inteira só para comparar, colar exige a chave inteira | implementado (28/12/2026) |
| T354 | A aprovação e o celular mostram quem entra, sai e fica | implementado (28/12/2026) |
| T355 | Projeto, arquivo enviado e chave SSH novos abrem em todos os computadores aprovados; quem perdeu o acesso não volta (doc 06 §58.8) | implementado (28/12/2026) |
| T356 | Completar o acesso: a tela diz quem e quantos; uma aprovação; negar não muda nada | implementado (28/12/2026) |
| T357 | Criar outra chave mantém a anterior; fechar só depois de conferir a nova, que precisa abrir todos os arquivos | implementado (28/12/2026) |
| T358 | Uma falha no meio devolve os arquivos e a configuração; a chave nova é guardada antes de os arquivos mudarem | implementado (28/12/2026) |
| T359 | A última porta conferida não fecha: tirar o acesso, desinstalar e Remover tudo; perder de propósito exige marcar | implementado (28/12/2026) |
| T360 | Perdi meu computador mantém a chave usada até a nova ser conferida | implementado (28/12/2026) |
| T361 | As telas e as aprovações da segunda entrega; o botão de fechar só aparece depois da conferência | implementado (28/12/2026) |
| T362 | Perdi o celular com a chave anterior não a põe no lugar da nova | implementado (28/12/2026) |
| T363 | Novo projeto só com o nome; pasta opcional, pelo seletor sem perder o nome; cada recusa no seu campo | implementado (28/12/2026) |
| T364 | Enviar vários arquivos sem projeto e, no fim, pôr todos num projeto novo | implementado (28/12/2026) |
| T365 | Dois arquivos com o mesmo ambiente: recusa no campo do segundo, e nada é movido | implementado (28/12/2026) |
| T366 | A página do projeto anexa e tira arquivos e chaves; sem pasta, o comando usa o nome | implementado (28/12/2026) |
| T367 | A aba Arquivos lista todos, com e sem projeto, com busca | implementado (28/12/2026) |
| T368 | Enviar pela página do projeto, com ambiente padrão também sem pasta | implementado (28/12/2026) |
| T369 | Projeto novo no cofre: lugar livre, nome repetido e pasta de outro projeto recusados | implementado (28/12/2026) |
| T370 | `run` pelo nome, de qualquer pasta: padrão, sem padrão, ambiguidade, nome repetido, aviso da troca do padrão | implementado (28/12/2026) |
| T371 | Nome ou padrão mudado fora do EnvGuard não funciona até a pessoa conferir (R62) | implementado (28/12/2026) |
| T372 | Tirar um arquivo do projeto não o exclui nem muda; arquivo herdado não sai | implementado (28/12/2026) |
| T373 | Chaves SSH em vários projetos: assinadas, versão 3 só enquanto há chaves, juntar conserva | implementado (28/12/2026) |
| T374 | Editor de um arquivo novo (doc 06 §60): exige uma variável, aceita sem valor e diz qual, cancelar não cria | implementado (28/12/2026) |
| T375 | Criar arquivo pela janela: recusa embaixo do campo, pedido sem token ou com arquivo de fora recusado, aviso no fim, oferta de projeto | implementado (28/12/2026) |
| T376 | O arquivo nasce cifrado no projeto ou sem projeto; o valor não está em texto puro em nenhum lugar; a auditoria só tem nomes; nenhuma aprovação | implementado (28/12/2026) |
| T377 | Nada é gravado antes de Criar arquivo: abrir, cancelar, fechar e gravar vazio não mudam o disco | implementado (28/12/2026) |
| T378 | Ambiente repetido recusado ao abrir e ao gravar | implementado (28/12/2026) |
| T379 | Começar com os nomes de outro ambiente não traz valor | implementado (28/12/2026) |
| T380 | O arquivo novo abre em todas as chaves aprovadas e em nenhuma outra; espera a conferência; acesso tirado no meio não recebe nada (R60) | implementado (28/12/2026) |
| T381 | Pasta sem nada a proteger oferece começar do zero | implementado (28/12/2026) |
| T382 | Aplicação e pasta do arquivo (doc 06 §61): assinadas, versão 4 só enquanto existem, mudança por fora percebida, auditoria sem aprovação (R62) | implementado (28/12/2026) |
| T383 | Só o par aplicação e ambiente é recusado; cada recusa embaixo do seu campo | implementado (28/12/2026) |
| T384 | `run` na pasta do arquivo: um só dispensa o ambiente; com mais, o ambiente ou o padrão; sem escolha, lista e não pede nada | implementado (28/12/2026) |
| T385 | `loja/api:dev` de qualquer pasta; `loja:dev` só enquanto um arquivo é dev | implementado (28/12/2026) |
| T386 | O que já existia segue a pasta do projeto; dar uma a um arquivo não mexe nos outros | implementado (28/12/2026) |
| T387 | Criar arquivo com aplicação e pasta; o par repetido recusado ao abrir e ao gravar | implementado (28/12/2026) |
| T388 | Herdar por ambiente chega a cada aplicação; com aplicações na origem, a pessoa escolhe qual | implementado (28/12/2026) |
| T389 | A página agrupa por aplicação, com as pastas e os comandos certos | implementado (28/12/2026) |
| T390 | Modal Aplicação, ambiente e pasta: recusa no campo, ida e volta do seletor | implementado (28/12/2026) |
| T391 | Anexar e enviar com aplicação | implementado (28/12/2026) |
| T392 | Arquivo seguro (doc 06 §62): qualquer conteúdo volta igual; um não passa por outro, nem uma variável por arquivo (R64) | implementado (28/12/2026) |
| T393 | Cabeçalho lido sem o conteúdo; nomes e caminhos escritos por fora são limpos ou recusados | implementado (28/12/2026) |
| T394 | Enviar não pede aprovação, nada fica aberto no disco nem na auditoria, abre em todas as chaves aprovadas; baixar entrega os mesmos bytes, uma vez; registro na versão 4 (R63) | implementado (28/12/2026) |
| T395 | Baixar, substituir e excluir recusam só o clique, a negação e o arquivo trocado depois da aprovação (R63, R64) | implementado (28/12/2026) |
| T396 | Substituir mantém nome e projetos e usa as chaves de agora; renomear; excluir tira dos projetos | implementado (28/12/2026) |
| T397 | Não aparece como projeto nem variável; copiado para um arquivo de variáveis, `run`, `edit` e a cópia recusam (R64) | implementado (28/12/2026) |
| T398 | Dar e tirar acesso valem para eles; chave de fora é vista (R60) | implementado (28/12/2026) |
| T399 | 10 MB entram e voltam iguais; acima, recusado com o limite em palavras | implementado (28/12/2026) |
| T400 | A aba, com e sem arquivos, e a seção do projeto | implementado (28/12/2026) |
| T401 | Envio de vários: cada recusa com o motivo, projetos marcados, apagar o original; sem token, nenhum arquivo é lido | implementado (28/12/2026) |
| T402 | Aviso de baixado uma vez só; as outras ações mostram o resultado e a recusa reabre o formulário | implementado (28/12/2026) |
| T403 | Caminho e portas dentro da assinatura; sem opções, a assinatura não muda; com elas, o `ssh.json` vira versão 2, também ao juntar duas cópias | implementado (28/12/2026) |
| T404 | Até 3 servidores no caminho, sem volta e sem servidor removido; campos inválidos recusados | implementado (28/12/2026) |
| T405 | O `ssh` do sistema chega por 1 e por 3 servidores; cada um recebe um login, nenhum comando, e as chaves são apagadas | implementado (28/12/2026) |
| T406 | Intermediário ou destino com outra identificação não recebe login; o erro diz qual servidor falhou (R66) | implementado (28/12/2026) |
| T407 | Portas só em `127.0.0.1` e proteções do `ssh` mantidas (R65) | implementado (28/12/2026) |
| T408 | Túnel de verdade atrás de outro servidor; Ctrl+C fecha a porta; nada roda no servidor | implementado (28/12/2026) |
| T409 | Opções do `~/.ssh/config`; `ProxyCommand` e portas abertas para fora nunca são lidas | implementado (28/12/2026) |
| T410 | Identificação do `known_hosts`, também com nome embaralhado e outra porta | implementado (28/12/2026) |
| T411 | Celular, aprovação e auditoria mostram o caminho e todas as portas | implementado (28/12/2026) |
| T412 | Formulário, conferência depois da aprovação, volta ao servidor que precisa do caminho, erro sem perder o que foi digitado | implementado (28/12/2026) |
| T413 | Uma aprovação para o caminho inteiro; testar e conferir por ele; intermediário e chave dele não saem da lista | implementado (28/12/2026) |
| T414 | Caminho, porta ou intermediário adulterado para antes da aprovação; identificação trocada não recebe login | implementado (28/12/2026) |
| T415 | Porta ocupada: fica de fora na sessão e para antes da aprovação com `--tunel`; comando não abre portas | implementado (28/12/2026) |
| T416 | Sugestão diz qual servidor cadastrar antes e depois vem com o caminho escolhido | implementado (28/12/2026) |
| T417 | Uma falha ao abrir a configuração não esconde projetos e chaves até fechar, e a tela diz que não leu | implementado (29/12/2026) |
| T418 | Configuração em uso por um instante: ler e trocar tentam de novo; outra falha volta na hora | implementado (29/12/2026) |
| T419 | WSL e outro computador acham o projeto e o servidor criados depois, em `ssh`, `run` e `edit` | implementado (29/12/2026) |
| T420 | A página do projeto tem abas com a quantidade; as ações ficam na mesma aba, e uma aba desconhecida abre Variáveis | implementado (29/12/2026) |
| T421 | Com mais de 6 arquivos as aplicações começam recolhidas, com ambientes e avisos na linha; com menos, abertas | implementado (29/12/2026) |
| T422 | Buscar no projeto acha por nomes, abre só o que bate e não mostra valor | implementado (29/12/2026) |
| T423 | Depois de uma ação ou aprovação, a página volta na mesma aba e com a aplicação do arquivo aberta | implementado (29/12/2026) |
| T424 | Os botões de uma palavra (Novo, Nova, Anexar, Enviar) têm o nome inteiro na dica e para o leitor de tela | implementado (29/12/2026) |
| T425 | Projetos é um item do menu, acima de Segredos, que tem três abas com a quantidade; endereços antigos abrem a aba certa | implementado (29/12/2026) |
| T426 | Cada aba tem as mesmas ações, na linha e no topo, em Segredos e no projeto; só Anexar e Tirar deste projeto são do projeto | implementado (29/12/2026) |
| T427 | Chave criada ou trazida no projeto fica nele; se não der para anexar, a tela diz; cancelar, erro e aprovação voltam ao projeto | implementado (29/12/2026) |
| T428 | Arquivo seguro enviado no projeto fica nele, e Concluir volta para ele | implementado (29/12/2026) |
| T429 | Excluir diz os outros projetos e oferece só tirar deste | implementado (29/12/2026) |
| T430 | Buscar e Sem projeto valem nas abas, por nomes, sem perder o lugar | implementado (29/12/2026) |
| T431 | Projetos desta chave marca os da chave e grava a escolha | implementado (29/12/2026) |
| T432 | Organizar uma chave recusa projeto fora da lista e não muda a chave | implementado (29/12/2026) |
| T433 | Projeto sem arquivos sai da lista sem aprovação, e o cofre não muda | implementado (29/12/2026) |
| T434 | Projeto com arquivos nunca sai sem aprovação, mesmo pelo caminho do vazio | implementado (29/12/2026) |
| T435 | A janela de excluir um projeto vazio não fala em aprovação nem em cópia | implementado (29/12/2026) |
| T436 | Todas as ações de um projeto funcionam com ele vazio | implementado (29/12/2026) |
| T437 | Arquivo que sumiu antes do primeiro commit não impede o commit dos outros | implementado (29/12/2026) |
| T438 | Uma tela lê os projetos uma vez, e a tela depois de uma ação mostra o que mudou | implementado (29/12/2026) |
| T439 | A atualização em segundo plano não segura a tela e confere cada pasta uma vez | implementado (29/12/2026) |
| T440 | Cada pasta é resolvida uma vez por tela, e a seguinte confere de novo | implementado (29/12/2026) |
| T441 | A lista de projetos não mostra "Protegido"; mostra o último uso e os avisos (`TestT311*`, revistos) | implementado (29/12/2026) |
| T442 | O caso do autor: chave nova levada, num pedido só, a um servidor do EnvGuard e a um do `~/.ssh/config`, sem redigitar endereço nem escolher a chave de hoje (doc 06 §69; `TestT442CarryKey`) | implementado (30/12/2026), passa no Linux |
| T443 | O mesmo caminho em Segredos e no projeto, com a volta para o lugar de origem; o servidor trocado continua no projeto (doc 06 §69; `TestT443CarryPages`) | implementado (30/12/2026), passa no Linux |
| T444 | Um servidor falha e os outros terminam; tentar de novo só mexe no que falhou (doc 06 §69; `TestT442CarryKey`) | implementado (30/12/2026), passa no Linux |
| T445 | Dados, caminho, identificação ou arquivo de chave mudam depois da aprovação: aquele servidor não é tocado (doc 06 §69; `TestT445CarryChanged`) | implementado (30/12/2026), passa no Linux |
| T446 | A chave do servidor só muda com o teste certo; troca parada avisa no terminal; cancelar volta à de hoje (doc 06 §69; `TestT446StoppedChange`) | implementado (30/12/2026), passa no Linux |
| T447 | Duas trocas seguidas: as duas antigas continuam na lista até serem tiradas (doc 06 §69; `TestT447TwoChanges`) | implementado (30/12/2026), passa no Linux |
| T448 | Excluir uma chave não apaga servidor; servidor sem chave aceita outra (doc 06 §69; `TestT448DeleteKeepsServers`) | implementado (30/12/2026), passa no Linux |
| T449 | Chave incluída à mão: **Já incluí: testar** conclui a troca (doc 06 §69; `TestT446StoppedChange`) | implementado (30/12/2026), passa no Linux |
| T450 | Tirar uma chave é recusado sem outra já testada naquele servidor (doc 06 §69; `TestT447TwoChanges`) | implementado (30/12/2026), passa no Linux |
| T451 | O arquivo só é apagado se a cópia do cofre abre e é igual; a chave do git do cofre é recusada (doc 06 §69; `TestT451SSHDeleteFile`) | implementado (30/12/2026), passa no Linux |
| T452 | `Include` fora de `~/.ssh`, em círculo ou em excesso não é seguido; `ProxyCommand` e `Match exec` nunca executam; a tela avisa o que não leu (doc 06 §69; `TestT452Include`) | implementado (30/12/2026), passa no Linux |
| T453 | Servidor atrás de intermediário: conhecido não pede a leitura; desconhecido pede uma para todos (doc 06 §69; `TestT453CarryVia`, `TestT453CarryRead`) | implementado (30/12/2026), passa no Linux |
| T454 | Versões 1 e 2 lidas e convertidas, com a troca em andamento e as antigas da auditoria; a versão anterior recusa a 3 sem estragar o arquivo (doc 06 §69; `TestT454MigrateFromAudit`, `TestT454Version3`) | implementado (30/12/2026), passa no Linux |
| T455 | Servidor repetido leva ao que já existe (doc 06 §69; `TestT455CarrySame`, `TestT455DupServer`) | implementado (30/12/2026), passa no Linux |
| T456 | O outro computador aprende qual é a chave de recuperação e a anterior: nenhuma aparece como computador nem sai por Tirar acesso; a anterior só fecha com a nova conferida; a nova não conta como conferida aqui (doc 06 §70, R60; `TestT456RecoveryToldToTheOther`) | implementado (31/12/2026), passa no Linux |
| T457 | A nota da chave de recuperação só vale de computador aprovado, inteira, sem data futura e mais nova que a decisão daqui; não aprova chave nem esconde um computador; sem ela, a chave fica na lista com o aviso (doc 06 §70, R60; `TestT457RecoveryNoteRules`) | implementado (31/12/2026), passa no Linux |
| T458 | Sem acesso, `run`, `edit` e baixar uma cópia não pedem aprovação e dizem o motivo, só quando provado (doc 06 §70; `TestT458NoAccess`) | implementado (31/12/2026), passa no Linux |
| T459 | Arquivo que a lista diz abrir e não abre: mensagem em português no terminal e na auditoria, sem valores (doc 06 §70; `TestT459ChangedOutside`) | implementado (31/12/2026), passa no Linux |
| T460 | O computador que troca a própria chave assina de novo a nota (doc 06 §70; `TestT460NoteFollowsTheKey`) | implementado (31/12/2026), passa no Linux |
| T461 | Cofre, Início e Perdi meu computador: aviso da chave anterior, Chave sem nome, e acesso tirado diferente de ainda não dado (doc 06 §70; `TestT461AccessPages`, `TestLostComputer` do setup) | implementado (31/12/2026), passa no Linux |
| T462 | O Cofre mostra a chave inteira deste computador uma única vez, com Copiar chave, em todos os estados: sem cofre, cofre vazio, esperando, sem acesso, acesso parcial, com acesso e em conflito (doc 06 §71; `TestT462KeyInTheCofre`) | implementado (31/12/2026), passa no Linux |
| T463 | A Configuração não mostra a chave nem o repositório, leva ao Cofre, e os endereços antigos dela não respondem (doc 06 §71; `TestT463ConfigPointsToTheCofre`) | implementado (31/12/2026), passa no Linux |
| T234–T236 | Aprovar pelo celular (doc 06 §39.5) | Detalhados no doc 06 §39.7; viram linhas próprias ao implementar |

## 4. Spikes antes do código

| Spike | Passa se | Se falhar |
|---|---|---|
| S7 | Google pede reautenticação a cada pedido com `max_age=0` e devolve `auth_time` | Plano B: o gesto é o clique em "Autorizar" na página local e o login confirma a identidade. Avaliar outro provedor (Entra ID tem controles de reautenticação) |
| S8 | No WSL2, o navegador do Windows abre e o callback chega em `127.0.0.1` sem configuração | Plano B: a CLI no WSL aponta o redirect para o IP do host ou imprime a URL para copiar |

Duração estimada: até 1 hora. Os scripts dos spikes ficam em `spikes/`, só com Python padrão, e não fazem parte do produto.

### Resultados

| Spike | Data | Resultado |
|---|---|---|
| S8 | 2026-12-14 | **Passou (parcial).** Um servidor no WSL em `127.0.0.1:<porta aleatória>` recebeu requisição feita pelo `curl.exe` do Windows, com origem `127.0.0.1`. Ambiente: WSL2 com `networkingMode=mirrored`. **Não testado:** modo NAT (padrão do WSL) e a abertura do navegador via `wslview`, que será confirmada junto com o S7 |
| S7 | 2026-12-14 | **Concluído: o Google não força reautenticação (esperado com sessão ativa); o plano B passa a ser o modelo.** Duas execuções seguidas com `max_age=0` (projeto `envguard`, client "App para computador"): o Google concluiu as duas só com a escolha de conta e um clique, **sem pedir senha nem passkey**, e **não devolveu `auth_time`** nem `amr`. Nonce, `aud` e `email_verified` conferiram. O Google também devolveu `refresh_token` sem ser pedido; o script e o EnvGuard o descartam. Consequência: o **plano B** (doc 01 §10.3) é o modelo — a aprovação é o clique na página local, o login confirma a identidade e amarra o pedido pelo `nonce` — e o X5 entra como residual aceito, coerente com o princípio do doc 01 §0. S8 com `wslview`: o navegador do Windows abriu e o callback chegou ao WSL |

## 5. MVP × evoluções

### Fase 0 — Spikes (≈ 1 h)

S7 e S8. O resultado pode mudar o §10 do doc 01.

### Fase 1 — Protótipo (algumas horas)

**Objetivo:** validar a utilidade no dia a dia.

- `setup` (sem `--recovery` e sem Event Log), `init`, `import`, `run`
- Liberador OIDC Google com nonce, PKCE e `auth_time`
- Keystore: DPAPI (Windows) e arquivo `0600` (WSL)
- Auditoria JSONL com cadeia de hashes
- Página local só de aprovação
- Testes: F1, F3–F7, F12; T1–T3, T5–T13, T15–T18

### Fase 2 — MVP completo

> **Status (2026-12-15):** implementada. Coberto por testes automatizados: F2, F8, F10, F11, T12 (edit), T14, T16, T17, T19, T20. Pendente: T21 (comparação com o Event Log, hoje só manual via `Get-WinEvent -ProviderName EnvGuard`), T22–T24 (manuais com o agente) e o Event Log testado como administrador. Mudança de nomes: `setup --recovery` virou `recovery create`, `setup --eventlog` virou `eventlog install`, e `keys` saiu (doc 04).

**Objetivo:** usar com as credenciais de verdade.

- `edit` (página de edição), `keys`, `recipients add/sync` (inclusive `--all` e `--identity`), `setup --recovery`, `log --verify`
- Event Log no Windows (`setup --eventlog`)
- Cabeçalhos e anti-CSRF da página (T4, T14), T16–T17, T19–T21
- Testes de cenário com o agente (T22–T24) e de residual (X1–X4)
- README com o modelo de ameaças e a seção "O que não protege"

**Critério para começar a usar credenciais reais:**
1. Todos os testes T passam.
2. X1–X4 estão documentados.
3. Duas semanas de uso diário apenas com credenciais fictícias, sem encontrar texto puro em lugar nenhum.

> Decisão do autor (15/12/2026): o uso com credenciais reais foi liberado como **beta** antes deste critério, com a orientação de guardar a chave de recuperação e uma cópia dos segredos fora do computador. O critério continua valendo e passa a definir quando o EnvGuard sai do beta.

### Evoluções (só depois de validar o MVP)

Em ordem de valor/esforço:

| | Evolução | Ganho |
|---|---|---|
| E1 | **Opção 3: chave embrulhada por KMS/Key Vault** | Barreira real contra A4 e auditoria fora da máquina; X1/X2 passam a falhar |
| E2 | Liberador de hardware (YubiKey via plugin age; depois Touch ID/Hello), **removendo** o recipient de software | Barreira real contra A4 offline |
| E3 | Keychain no macOS | Proteção da chave em repouso no Mac |
| E4 | Provedor Entra ID configurado | Alternativa ao Google, com políticas de reautenticação |
| E5 | Wrapper no Unix para registrar `exited` | Auditoria do resultado completa |
| E6 | Entregar segredos por pipe em vez de variável de ambiente (opt-in por projeto) | Reduz X3 |
| E7 | Cifra por valor (diffs legíveis) | Revisão de mudanças no Git |
| E8 | Linux fora do WSL (máquinas separadas) | Cobertura de servidores |

### Continua fora do escopo

Multiusuário, compartilhamento, RBAC, mobile, sincronização própria, extensões de navegador, integrações específicas com provedores de IA, rotação automática, alta disponibilidade, gerenciador de senhas pessoais.
