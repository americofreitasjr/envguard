# S12 — O setup do WSL usa o EnvGuard do Windows do mesmo computador

**Data:** 17/12/2026 · **Situação:** concluído · **Issue:** [#9](https://github.com/americofreitasjr/envguard/issues/9) · **Decisão:** a opção "Usar o mesmo cofre do Windows deste computador" (doc 06 §20.3) fica visível.

## Pergunta

O `envguard` do WSL consegue chamar o `envguard.exe` do Windows pelo interop para:

1. obter **só dados públicos** do lado Windows (endereço do repositório do cofre e nome do computador); e
2. pedir à home do Windows que abra **Cofre → Dar acesso a outro computador** já preenchido com a chave pública e o nome do WSL?

## Como foi feito

- **Binários deste ramo**, nunca a instalação real: o `envguard.exe` (GOOS=windows) foi copiado para uma pasta temporária do Windows (`C:\Windows\Temp\eg-s12-…`, apagada no fim). O lado Windows rodou com `ENVGUARD_DEVICE`, `ENVGUARD_AUDIT`, `ENVGUARD_VAULT` e `ENVGUARD_HOME_PORT` apontando para essa pasta e para uma porta livre (47691), passados pelo `WSLENV`. A configuração do Windows foi criada por um programa descartável com um app autenticador fictício e o remote fictício `git@github.com:ana/envguard-cofre.git`.
- **Comandos internos novos** (fora da ajuda):
  - `envguard __info-publica`: imprime JSON com `instalacao`, `nome`, `configurado` e `remote`. Usuário e senha de um remote `https://` são retirados.
  - `envguard __dar-acesso <chave pública> <nome>`: aceita só uma chave pública `age1…`; pede à home desta instalação, pela porta fixa, que abra `/cofre?chave=…&nome=…#dar-acesso`; se nenhuma home desta instalação responde, abre uma home nova numa janela de console própria (`CREATE_NEW_CONSOLE`), já nessa página.
  - `envguard __home-em <caminho>`: a home, aberta numa página interna.
- **Ambiente:** Windows 11 (build 26300), WSL 2 (Ubuntu 24.04) com rede **espelhada** e interop ligado.
- A home "já aberta" foi simulada por um servidor local no WSL na porta isolada, que registrava o pedido e respondia como a home do Windows ou como a do WSL. A rede espelhada faz o `127.0.0.1` do Windows chegar a ele.

## Resultados

| Passo | Resultado | Tempo |
|---|---|---|
| `envguard.exe __info-publica`, Windows sem configuração | `{"instalacao":"windows","nome":"DEV-2024 · Windows","configurado":false}` | 0,3 s |
| O mesmo, Windows configurado | acrescenta `"remote":"git@github.com:ana/envguard-cofre.git"`; nada de chave privada, segredo do app ou token | 0,1 s |
| `envguard.exe __dar-acesso` com a home do Windows aberta | a home recebeu `i=windows` e `p=/cofre?chave=age1…&nome=DEV-2024+·+WSL+(Ubuntu)#dar-acesso`, com o cabeçalho próprio | 0,15 s |
| O mesmo, com a porta ocupada pela home **do WSL** | a home do WSL recusou (outra instalação, §20.5); o `envguard.exe` abriu a sua própria home numa janela nova, já em Cofre → Dar acesso. O processo continuou vivo depois que o interop terminou | 0,2 s |
| O setup do WSL (código Go, `exec` do `.exe` por `/mnt/c`) | `sameVault()` leu o remote e o nome, e `RequestAccess` chegou à home com a chave e o nome | 0,5 s |

**Resposta: sim às duas perguntas.** O interop basta; não precisa de porta TCP entre os lados nem de rede espelhada, porque o `envguard.exe` fala com a home do Windows pelo `127.0.0.1` do próprio Windows.

## Achados

- **O interop pode travar numa sessão longa do WSL.** Durante o teste, o socket de interop da sessão (`WSL_INTEROP`) parou de responder: qualquer `.exe`, até o `cmd.exe`, falhava depois de 10 s com `UtilAcceptVsock: accept4 failed 110`. Outros sockets em `/run/WSL/` funcionavam. É um defeito do WSL, não do EnvGuard, mas define o comportamento: o setup espera no máximo 15 s; se o `envguard.exe` falha, a opção **some** e vale o caminho de hoje ("Já uso o EnvGuard em outro computador"), como o §20.3 manda.
- **Abrir a home pela interop não exige a home aberta.** Com a home fechada, o `envguard.exe` abre uma janela de console com a home, como o atalho do menu Iniciar.
- **O preenchimento não aprova nada.** A home só mostra uma chave pública bem formada (`age1` + 58 caracteres); qualquer outra coisa é ignorada. Dar o acesso continua exigindo o clique em **Dar acesso** e a aprovação com código ou login, com o final da chave destacado. Um agente no WSL poderia pedir a abertura do modal com a própria chave, mas não aprovar: é o mesmo risco de hoje, em que ele mostraria uma chave para a pessoa colar.
- **Nenhum segredo cruza os lados.** O `__info-publica` lê a configuração do Windows dentro do próprio processo do Windows e imprime só o remote (sem usuário ou senha) e o nome. O `__dar-acesso` recebe só a chave pública e o nome.

## O que ficou de fora

- **O caminho inverso** (o setup do Windows usar o cofre do WSL): achar a instalação do WSL a partir do Windows acordaria o WSL. Não implementado; no Windows vale o caminho de hoje.
- **Sincronizar sozinho depois da aprovação:** o setup do WSL termina com a instrução "aprove na home do Windows; depois, aqui, home → Cofre → Sincronizar". Esperar a aprovação e sincronizar automaticamente fica para depois.
- **Rede NAT:** não testada. O desenho não depende dela (o pedido sai do próprio Windows).
- **Segundo atalho "EnvGuard (WSL Ubuntu)"** (decisão 31): não feito nesta entrega.
