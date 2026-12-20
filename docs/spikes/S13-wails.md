# S13 — App desktop com Wails no lugar da janela do navegador

**Data:** 20/12/2026 · **Situação:** aberto · **Issue:** [#27](https://github.com/americofreitasjr/envguard/issues/27) · **Decisão:** nenhuma ainda; sai deste spike.

## Pergunta

Vale trocar a janela do Edge/Chrome em modo app (doc 06 §18) por um app desktop feito com o **Wails** (Go, com o navegador embutido do sistema: WebView2 no Windows, WebKit no macOS e no Linux)?

Hoje a decisão é "um único binário de CLI, sem app desktop" (doc 02). O Electron foi descartado pelo autor em 20/12/2026: pesa cerca de 100 MB, traz o Node e um Chromium próprio para manter, e não melhora a segurança, porque um agente no mesmo computador continua vendo a tela e clicando.

## O que responder

1. **Mesmo código:** o Wails mostra as páginas locais de hoje (home, aprovação, setup, editor) sem reescrevê-las, ou exige mudar o modelo de páginas em `127.0.0.1` (token na URL, CSRF, CSP pelo hash, `internal/webui`)?
2. **Segurança (doc 01 §0, A2+A3):** a ponte Go↔JS do Wails abre um caminho novo para um agente local aprovar ou ler valores? A aprovação continua sendo um clique na página do processo que pede, com o nonce amarrado ao pedido (G1, G2)?
3. **WSL:** o app roda do lado do Windows e o `envguard` do WSL. Como os dois se falam sem porta nova e sem segredo cruzando os lados (como no S12)? Ou o WSL continua com a janela de hoje?
4. **Tamanho e dependências:** o tamanho do binário, as dependências novas (com justificativa, pelo CLAUDE.md), o WebView2 já presente no Windows 10/11 e o CGO no macOS e no Linux.
5. **Ganho real:** ícone na bandeja, avisos nativos, controle da janela (fechar = encerrar), não depender de Edge/Chrome. O que disso o modo app de hoje não resolve?
6. **Distribuição:** instalador e atualização assinada (R26), Homebrew e Scoop (§28), assinatura no Windows e notarização no macOS.
7. **Custo:** estimativa de esforço e de manutenção.

## Como fazer

- Um protótipo descartável, fora do `main`, que abre a home de hoje numa janela do Wails e aprova um pedido fictício (só credenciais canário).
- Windows 11 e WSL2, e o macOS se der.
- Os resultados entram neste arquivo, no formato dos S10–S12, com a recomendação.
