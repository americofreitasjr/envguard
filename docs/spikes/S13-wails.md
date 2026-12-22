# S13 — Onde aprovar: app desktop (Wails) e aprovação pelo celular

**Data:** 20/12/2026, ampliado em 21/12/2026 · **Situação:** em andamento (pesquisa feita; protótipos pendentes) · **Issues:** [#27](https://github.com/americofreitasjr/envguard/issues/27) e [#19](https://github.com/americofreitasjr/envguard/issues/19) · **Decisão:** nenhuma ainda; sai deste spike.

Um relatório só para as duas issues, por decisão do autor em 21/12/2026. As duas tratam de **onde a aprovação chega à pessoa** e de **como ela fica sabendo**. A resposta de uma muda o valor da outra: se o celular avisa e aprova, o app desktop perde boa parte do motivo de existir. Os protótipos são dois, cada um com o seu aparelho; a recomendação é uma só.

## Perguntas

**A. App desktop com Wails (#27).** Vale trocar a janela do Edge/Chrome em modo app (doc 06 §18) por um app feito com o Wails (Go, com o navegador do sistema: WebView2 no Windows, WebKit no macOS e no Linux)? Hoje a decisão é "um binário de CLI, sem app desktop" (doc 02). O Electron foi descartado em 20/12/2026 (≈100 MB, Node e Chromium próprios, nenhum ganho de segurança).

**B. Aprovar pelo celular (#19).** Dá para receber o pedido no celular, com o que vai ser liberado, e aprovar ali com Face ID ou digital, sem loja de aplicativos e sem servidor nosso?

## O que a pesquisa já responde (21/12/2026, a confirmar nos protótipos)

### A. Wails

| # | Pergunta | O que se sabe | Confiança |
|---|---|---|---|
| A1 | Mesmo código | O Wails carrega uma URL ou serve arquivos do binário. Apontar a janela para a home de hoje (`127.0.0.1` com token) parece possível sem reescrever as páginas. O CSP pelo hash e o CSRF não mudam, porque a página continua vindo do nosso servidor | média: confirmar no protótipo |
| A2 | Segurança | A ponte Go↔JS do Wails é um caminho novo: uma função Go exposta ao JS da página. Se a home não usar a ponte (só a URL de hoje), não há caminho novo. Um agente local continua podendo clicar na tela (doc 01 §0, A2+A3); o Wails não muda isso, assim como o Electron não mudava | alta para "não melhora"; o risco novo depende de usar ou não a ponte |
| A3 | WSL | O app seria do lado do Windows; o `envguard` do WSL já abre páginas no Windows pelo interop (S12). O app do Windows abriria a URL vinda do WSL. Nenhum segredo cruza os lados, como hoje | média |
| A4 | Tamanho e dependências | No Windows, o Wails v2 não exige CGO (usa o WebView2, presente no Windows 10/11). No macOS e no Linux exige CGO e o WebKit (no Linux, `webkit2gtk`), o que acaba com a compilação das três plataformas numa máquina só. O Wails v3 ainda aparece como beta na documentação oficial | média |
| A5 | Ganho real | Bandeja e avisos nativos já foram resolvidos sem app (S11, doc 06 §19). O que sobra: não depender do Edge/Chrome e controlar a janela (fechar = encerrar), que o modo app de hoje já faz no Windows (§27.6) | alta: o ganho é pequeno |
| A6 | Distribuição | Instalador e atualização assinada (R26) precisam aceitar um segundo binário; o Homebrew e o Scoop também. O macOS exigiria notarização do app | alta |
| A7 | Custo | Alto: build por plataforma com CGO, workflow de Release novo, testes da ponte, manutenção de uma dependência grande. Ver "Complexidade" abaixo | alta |

### B. Celular

| # | Ponto | O que se sabe | Confiança |
|---|---|---|---|
| B1 | Página instalada recebe aviso | Sim no iPhone desde o iOS 16.4, **só** com a página adicionada à Tela de Início (modo standalone) e com a permissão pedida depois de um toque. No iOS 26, todo site na Tela de Início abre como app web | alta (documentação da Apple/WebKit) |
| B2 | Passkey assina na página instalada | **Incerto.** Não há confirmação oficial de passkey em app web da Tela de Início; há relatos de falha no iOS 18 num fórum da Apple, sem solução. É o ponto que mais pode derrubar a proposta | baixa: só o protótipo responde |
| B3 | Cifra do Web Push | Existem bibliotecas Go que implementam a cifra do Web Push (RFC 8291) e o VAPID (RFC 8292), como a `SherClockHolmes/webpush-go` e forks. Usar uma delas evita "criptografia própria", mas é dependência nova e precisa de justificativa | média |
| B4 | Resposta por canal não confiável | A assinatura da passkey sobre o hash do pedido volta por um canal simples (ntfy.sh ou equivalente); o EnvGuard confere com o `go-webauthn`, que já usamos. Quem controla o canal só atrasa ou descarta | alta (é o modelo de hoje, com outro transporte) |
| B5 | Segunda origem da passkey | A página do celular é outra origem (por exemplo, GitHub Pages), fora de `127.0.0.1`. Precisa de uma passkey própria, cadastrada pelo computador com o método já configurado (como o §21) | alta |
| B6 | Página adulterada | Se a hospedagem da página for comprometida, ela pode mostrar outro texto. A assinatura continua valendo só para o pedido pendente, mas a pessoa aprovaria às cegas | alta: risco residual a registrar |

## Protótipos

Os dois são descartáveis, fora do ramo da release, só com valores canário.

**P1, Wails (Windows 11 e WSL2).** Um programa à parte que abre a home de hoje numa janela do Wails e aprova um pedido fictício com o app autenticador. Mede: tamanho do `.exe`, tempo de abertura, se a página carrega sem mudar nada, se a ponte Go↔JS pode ficar desligada, e o caminho WSL → Windows. Compila daqui (`GOOS=windows`, sem CGO); você roda no Windows.

**P2, celular (iPhone do autor).** Uma página estática instalada na Tela de Início que:
1. recebe um aviso de teste por Web Push enviado do computador;
2. mostra o pedido fictício e assina o hash com uma passkey do iPhone;
3. devolve a assinatura por um canal (ntfy.sh, num tópico aleatório);
4. o EnvGuard confere a assinatura com o `go-webauthn`.

Se o passo 2 falhar no iPhone, a proposta do celular cai como está, e o relatório diz o que sobra (só aviso, aprovação no computador).

## Protótipos prontos (21/12/2026)

- **Código:** ramo local `spike/s13`, em `cmd/s13wails` e `cmd/s13phone` (fora do ramo da release).
- **P1:** `s13-wails.exe` compilado daqui com `GOOS=windows CGO_ENABLED=0` (Wails v2.17.4): **15 MB**, contra 16 MB do `envguard.exe` sozinho, porque o protótipo leva só parte do EnvGuard. A compilação para Linux falhou sem `pkg-config` e `webkit2gtk`, o que confirma o A4: no Linux e no macOS o Wails exige CGO e o WebKit instalado na máquina que compila. A janela abre a página de aprovação real (`internal/release`), servida em `127.0.0.1`, e mostra no rodapé o código de teste e os objetos que o Wails põe na página.
- **P2:** página em `https://americofreitasjr.github.io/envguard-s13/` (repositório público de teste `envguard-s13`, a apagar no fim) e o programa `s13phone` (`parear` e `pedir`). O Web Push usa a `SherClockHolmes/webpush-go` v1.4.0; a passkey é conferida com o `go-webauthn` que já usamos. No pareamento, o desafio da passkey é o hash do código de 6 caracteres e o tópico do ntfy vem do código: aceitável só no protótipo (num produto, o desafio viria do computador por QR).

## Resultado do P1 (21/12/2026, Windows 11 do autor)

| Pergunta | Resultado |
|---|---|
| A página de aprovação abre na janela do Wails? | **Sim.** A página real (`internal/release`), servida em `127.0.0.1`, abre com o visual de sempre, sem barra de navegador. |
| Aprovar funciona? | **Sim.** Código do app autenticador fictício digitado, Autorizar, e o programa recebeu "aprovado (totp)". |
| O programa fala com a página? | **Sim, num sentido.** `WindowExecJS` e `WindowSetTitle` funcionam em `127.0.0.1` (a faixa de teste e o alerta apareceram). |
| A página vê objetos do Wails? | **Não:** nada de `go`, `runtime` ou `wails` na página de `127.0.0.1`. Só `chrome.webview`, do WebView2, existe. Bom para a segurança: a página não ganha poderes. Falta confirmar que o Wails ignora mensagens de `chrome.webview.postMessage` vindas de outra origem. |
| Fechar a janela encerra o programa? | **Sim.** O processo some. |
| A página fecha sozinha depois de aprovar? | **Não.** Ela diz "Esta janela fecha em instantes", mas o `window.close()` não fecha a janela do Wails. No produto, o programa fecha ou troca de tela pelo lado do Go. |
| Tamanho | 15 MB, sem CGO, compilado no WSL. |

Falha encontrada no caminho, que pesa a favor do Wails: com a ligação do WSL com o Windows caída (21/12/2026), o `envguard` do WSL não abre nada no Windows e diz que abriu. Um app do Windows que se liga à home do WSL pela rede local (`127.0.0.1`, com a rede espelhada) não depende dessa ligação. Esse é o próximo teste do P1.

**P1b (21/12/2026): app do Windows abre a home do WSL. Funciona.** Uma home fictícia no WSL (`cmd/s13wslhome`, ramo `spike/s13`) escuta em `127.0.0.1:23699` e grava o endereço com o token num arquivo `0600`. O `s13-wails.exe --wsl <arquivo>` lê esse arquivo pelo `\\wsl.localhost\…` e abre o endereço na janela. A página carregou, servida pelo WSL. Nenhum passo pede ao WSL que abra algo no Windows: o caminho é o inverso do de hoje.

- Com a rede espelhada, o Windows alcança servidores do WSL em `127.0.0.1`, tanto dentro quanto fora da faixa que o Windows reserva para o WSL (testado em 23699 e 45999).
- Falta confirmar com a ligação WSL→Windows caída de verdade. O compartilhamento `\\wsl.localhost` é outro serviço, mas não deu para reproduzir a queda. Se ele também cair, o endereço pode vir pela rede: uma porta fixa de controle, com o mesmo esquema de chave e assinatura do `home --fechar`.
- **Desenho que sai daqui:** um único app no Windows (Wails), que abre a home do Windows e a do WSL, cada uma na sua janela. O `envguard` do WSL deixa de abrir janela: ele avisa o app do Windows, ou mostra o endereço se o app não estiver aberto.

## Resultado parcial do P2 (21/12/2026, iPhone do autor)

| Pergunta | Resultado |
|---|---|
| B2: passkey num app da Tela de Início (PWA)? | **Sim.** No modo "app da Tela de Início", com Face ID: "passkey criada". Era a maior dúvida da pesquisa. |
| Permissão de aviso e inscrição do Web Push no PWA? | **Sim:** permissão concedida, inscrição feita, service worker ativo. |
| Resposta do celular pelo ntfy.sh? | **Não.** O ntfy.sh recusa qualquer publicação vinda de página web (`403 blocked`, com qualquer `Origin`, testado daqui). A resposta do pareamento (983 bytes) não chegou ao computador. |

Tentativa seguinte (21/12/2026): publicar por GET `no-cors` (`/publish?message=`). O iPhone envia, mas o ntfy.sh recusa também esse pedido: ele bloqueia qualquer pedido de navegador, pelos cabeçalhos `Sec-Fetch-*`, não só pela origem. O patchbay.pub, outro serviço público testado, estava fora do ar. Uma iPhone com a inscrição de aviso de chaves antigas precisa apagá-la antes de se inscrever (`getSubscription().unsubscribe()`), senão dá `InvalidStateError`.

O caminho de volta, do celular para o computador, precisa de outro retransmissor que aceite páginas web, ou de um retransmissor próprio (um worker gratuito, por exemplo). Sem isso, não dá para testar o aviso nem a aprovação de ponta a ponta.

## Resultado do P2 (21/12/2026, iPhone do autor): funciona de ponta a ponta

Com um retransmissor próprio (worker gratuito da Cloudflare com KV, `cmd/s13phone/relay` no ramo `spike/s13`; aceita envio só da página de teste, apaga a mensagem ao ler, 5 minutos, 4 KB), o caminho completo funcionou:

1. Pareamento: passkey criada no app da Tela de Início e inscrição de aviso, enviadas pelo retransmissor e conferidas no computador com o `go-webauthn`.
2. Pedido fictício: Web Push pelo serviço da Apple (201), aviso no iPhone com o app fechado.
3. Toque no aviso, Face ID, assinatura do hash do pedido de volta pelo retransmissor: **"APROVADO: a passkey do celular assinou exatamente este pedido"**, 16 s depois do envio.

O que o caminho ensinou:

- **O ntfy.sh não serve:** recusa qualquer pedido vindo de navegador (403 "blocked"), por qualquer método. O caminho de volta precisa de um retransmissor próprio. Um worker gratuito basta e é pequeno, mas é um servidor, o que mexe na decisão "sem servidor" (doc `02`).
- **O iPhone abre o app pela tela inicial e ignora o endereço do aviso.** O pedido precisa ficar guardado pelo service worker (Cache Storage) e ser lido quando o app abre ou volta para a frente.
- **Inscrição de aviso presa às chaves antigas:** trocar as chaves do aviso exige apagar a inscrição (`unsubscribe`) antes, senão `InvalidStateError`.
- **Detalhes do `go-webauthn`:** a sessão de cadastro precisa declarar os algoritmos aceitos (`CredParams`), senão "Credential public key algorithm not supported". O remetente do Web Push não pode repetir "mailto:", porque a biblioteca já acrescenta; com ele duplicado, a Apple responde 403.
- **Atrito:** o autor aprovou **sem conferir o código de conferência**. A assinatura amarra a aprovação ao pedido (o desafio é o hash), mas um pedido falso disparado na mesma hora seria aprovado do mesmo jeito. No produto, o celular precisa mostrar o que importa (operação, projeto, computador) em vez de um código para comparar, ou pedir que se toque no código certo entre três.

## O que o protótipo precisa do autor

- **P1:** baixar o módulo Go do Wails (proxy do Go) para o protótipo; rodar o `.exe` no Windows.
- **P2:** publicar a página de teste num endereço público (GitHub Pages num repositório de teste); usar o ntfy.sh com um tópico aleatório; instalar a página no iPhone e cadastrar uma passkey de teste.

## Complexidade, se adotado

- **Wails no produto:** alta, várias RCs (v0.6 ou depois). Reabre a decisão do doc 02, muda build e distribuição em todas as plataformas e pede revisão de segurança da ponte.
- **Celular no produto:** alta. Muda as decisões "sem servidor" e "aprovação na página local" (doc 01 §10, doc 02), cria uma origem nova e um risco novo (página adulterada), e pede especificação, Figma e testes (doc 03).

## Hipótese a confirmar

O Wails resolve pouco que o modo app de hoje não resolva, a um custo alto. O celular tem o ganho que nada mais tem (um agente no computador não alcança o celular), mas depende do B2. Se o B2 passar, a recomendação provável é investir no celular e deixar o Wails; se não passar, nenhum dos dois agora.

## Recomendação (21/12/2026)

A hipótese de partida errou na metade. A dúvida B2 passou: a passkey funciona no app da Tela de Início. E o Wails resolve uma falha real que o modo app de hoje não resolve: com a ligação WSL→Windows caída, o `envguard` do WSL não abre nada e diz que abriu. Recomendo os dois, em ordem, e **as duas decisões são do autor**, porque reabrem decisões do doc `02`.

### 1. App desktop no Windows com Wails (#27): sim, primeiro

- **O que é:** um app no Windows (o `envguardw.exe` passa a ser Wails, sem console). Ele abre a home do Windows e a do WSL, cada uma na sua janela, e as páginas de aprovação.
- **WSL:** o `envguard` do WSL para de abrir janela no Windows. Ele avisa o app do Windows pela rede local (porta fixa de controle, com chave e assinatura como no `home --fechar`) ou, se o app não está aberto, mostra o endereço no terminal. É o caminho que o P1b provou e não depende da ligação WSL→Windows.
- **Linux e macOS:** também com Wails (decisão do autor, 21/12/2026: "nos 3"). O build passa a ser um por sistema, com CGO, nas máquinas da CI (Windows pode seguir sem CGO). No Linux, a pessoa precisa da `webkit2gtk` instalada (o instalador confere e avisa); no WSL, a janela própria do WSL depende do WSLg, mas o caminho principal continua o app do Windows.
- **Segurança:** as páginas continuam servidas em `127.0.0.1` com token, e a página não enxerga nada do Wails (P1). O programa nunca expõe funções do Go à página. Falta confirmar que o Wails ignora mensagens de `chrome.webview.postMessage` vindas de outra origem.
- **Decisão que muda:** "sem app desktop" (doc `02`). A dependência nova é `github.com/wailsapp/wails/v2`, só no build do Windows.
- **Custo:** 3 a 4 RCs, com os três sistemas. Precisa de spec (doc 06), Figma, testes, a mudança no release (build por sistema) e o teste do autor com a ligação WSL→Windows caída.

### 2. Aprovar pelo celular (#19): sim, como opção, na mesma leva do Wails (decisão do autor, 21/12/2026)

- **O que é:** um quarto método de aprovação, opcional. O aviso chega no celular, e a pessoa aprova com Face ID numa passkey do celular, que assina o hash do pedido.
- **Retransmissor:** é obrigatório, porque nenhum serviço público aceitou pedidos do navegador. Para não haver servidor do EnvGuard, cada pessoa publica o seu (um worker gratuito na conta dela, criado pela home com um passo a passo). O retransmissor vê só a inscrição de aviso e assinaturas. Ele não consegue aprovar nada, mas pode atrasar ou perder uma aprovação: nesse caso, o pedido expira e nada é liberado.
- **Página do celular:** servida pelo GitHub Pages do projeto. Ela vira código que aprova, então uma página adulterada é um risco novo e precisa de R novo e mitigação (versão fixada e conferida, ou a página gerada pela instalação).
- **Pareamento:** por QR mostrado na home (desafio aleatório), não por código de 6 caracteres.
- **Tela do pedido:** mostra operação, projeto e computador. O autor aprovou sem conferir o código, então comparar um código não protege. A alternativa é tocar no código certo entre três.
- **Decisões que mudam:** "sem servidor" e "aprovação na página local" (doc 01 §10, doc 02). A dependência nova é `github.com/SherClockHolmes/webpush-go`.
- **Custo:** alto, 3 RCs ou mais. Entra na mesma leva do Wails, implementado depois dele dentro da leva.

### O que fica para fechar o spike

- Decisão do autor nos dois itens acima.
- Depois da decisão, apagar o repositório público `envguard-s13` e o worker `envguard-s13-relay`, que só existem para o teste.

## Fontes

- WebKit, [Web Push for Web Apps on iOS and iPadOS](https://webkit.org/?p=13878).
- Apple Developer Forums, [Passkey authentication issues on iPhone when launching login pages via Home Screen shortcuts](https://developer.apple.com/forums/thread/815784).
- [iOS PWA Compatibility](https://firt.dev/notes/pwa-ios/) (Maximiliano Firtman).
- Wails, [status do v3](https://docs-preview.wails.io/status/) e [Wails v2 released](https://wails.io/blog/wails-v2-released).
- Bibliotecas de Web Push em Go: [SherClockHolmes/webpush-go](https://pkg.go.dev/github.com/SherClockHolmes/webpush-go@v1.0.0), [marknefedov/go-webpush](https://pkg.go.dev/github.com/marknefedov/go-webpush).
