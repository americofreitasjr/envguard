# S10 — Passkey (WebAuthn) como método de aprovação

**Data:** 17/12/2026 · **Situação:** concluído · **Decisão:** nenhuma ainda; a proposta segue na [issue #6](https://github.com/americofreitasjr/envguard/issues/6).

## Pergunta

Dá para aprovar uma operação com menos atrito que o app autenticador (abrir o app e digitar 6 dígitos), sem perder o que ele garante: **um agente que controla o navegador não consegue aprovar sozinho** (o residual X5 fica fechado, doc 01 §10.3)?

O pedido do autor era um "pop-up no celular". Notificação por push, como o Microsoft Authenticator ou o Duo fazem, exige um servidor do fornecedor, e a arquitetura não tem servidor (doc 02). A alternativa sem servidor é a **passkey (WebAuthn)**: o navegador pede a confirmação ao sistema operacional (Windows Hello, Touch ID) ou ao celular, e o EnvGuard só confere a assinatura que volta.

Perguntas do spike:

1. O Windows Hello funciona numa página `localhost` servida pelo binário dentro do WSL?
2. O celular recebe o pedido como notificação, ou só pelo QR?
3. Um agente que controla o navegador consegue aprovar?

## Como foi feito

- Um servidor Go descartável, fora do repositório, com `github.com/go-webauthn/webauthn` v0.18.2, rodando no WSL e escutando em `127.0.0.1:8765`. A página abria em `http://localhost:8765` no navegador do Windows.
- **Cadastro:** "neste computador" (`authenticatorAttachment=platform`) ou "no celular" (`cross-platform`, dica `hybrid`), sempre com `userVerification=required` e sem atestação.
- **Aprovação:** o desafio WebAuthn era o **SHA-256 de um pedido fictício**, como o `nonce` do OIDC hoje (`WithChallenge`). A aprovação "no celular" restringia a lista de credenciais à passkey do celular.
- Cada tentativa gravava só metadados: tipo de autenticador, verificação do usuário (UV), transporte e tempo. Nenhum segredo, nenhum valor real.
- O teste do agente usou o Chrome sem interface e o **autenticador virtual do DevTools** (`WebAuthn.addVirtualAuthenticator`), que é o que uma automação de navegador consegue usar.

## Resultados

### 1. Windows Hello pelo WSL: funciona

`localhost` é aceito como origem segura e como RP ID; o servidor no WSL e o navegador no Windows não precisaram de configuração. Só `127.0.0.1` não serve: a WebAuthn não aceita endereço IP como RP ID, então a página de aprovação precisaria abrir em `localhost`.

| Etapa | Tempo (do clique até a resposta, incluindo a pessoa) |
|---|---|
| Cadastro no computador | 18,7 s (uma vez) |
| Aprovação no computador | 6,3 s · 6,2 s · 7,8 s |

**Todas as aprovações foram com o PIN do Windows**: o leitor de digital do computador de teste não estava disponível. A digital ficou sem teste.

### 2. Celular: funciona, mas sempre pelo QR (iPhone)

| Etapa | Tempo |
|---|---|
| Cadastro no celular (QR + Face ID) | 25,4 s · 17,1 s · 13,9 s |
| Aprovação no celular (QR + Face ID) | 20,6 s · 16,6 s |

- A passkey do celular é sincronizável (`backup_eligible=true`) e usa o transporte `hybrid` (Bluetooth para provar proximidade).
- **Com iPhone e Windows, o pedido sempre passa pelo QR**: não existe pareamento permanente que faça a notificação chegar direto. Com Android, o pareamento ("lembrar deste computador") permitiria a notificação; não foi testado.
- **Armadilha encontrada:** quando a lista de credenciais tem a passkey do computador e a do celular, o Windows responde com a local e nunca consulta o celular. Para usar o celular, a página precisa pedir só a credencial dele.
- Em 17 a 21 s, o celular pelo QR é **mais lento que o app autenticador** (cerca de 10 a 15 s).

### 3. Agente com controle do navegador: não aprova, exceto cadastrando a própria passkey

| Tentativa | Resultado |
|---|---|
| Aprovação legítima (desafio = hash do pedido) | Aceita; o servidor confere que o desafio é o hash do pedido |
| Reenviar a assinatura de uma aprovação antiga num pedido novo | **Recusada** ("Error validating challenge") |
| Usar o autenticador cadastrado sem verificação do usuário | **Recusada** pelo navegador (`NotAllowedError`), porque o EnvGuard exige UV |
| Trocar o autenticador por um virtual do agente | **Recusada** pelo navegador: a credencial cadastrada não está nele |
| Forjar a resposta trocando o desafio no `clientDataJSON` | **Recusada**: a assinatura não confere |
| **Cadastrar o autenticador virtual do agente e aprovar com ele** | **Aceita** |

O único caminho do agente é o **cadastro**. No spike ele era aberto; no EnvGuard, cadastrar ou trocar uma passkey teria de exigir o método já confiável (código do app autenticador ou login), como o cadastro do app autenticador hoje.

## Conclusões

1. **A passkey no computador é viável e tem o menor atrito medido** (6 a 8 s com PIN; com digital deve cair para 2 a 3 s, a confirmar).
2. **A segurança depende de como o Windows Hello verifica a pessoa:**
   - **digital ou rosto:** o agente não consegue aprovar; equivale ao app autenticador e fecha o X5;
   - **só PIN:** o PIN é digitado no mesmo computador onde o agente roda. Para aprovar, o agente precisaria descobrir o PIN (capturar o teclado no Windows) e digitá-lo na janela do Windows Hello. É mais forte que o clique com o Google (X5), mais fraco que o app autenticador. O site não escolhe nem sabe se a pessoa usou digital ou PIN.
3. **Chave física (YubiKey ou similar)** funciona com a mesma biblioteca e o mesmo código (`cross-platform`, toque na chave), e um agente não alcança o toque. Não foi testada.
4. **Aprovar pelo celular não compensa com iPhone**: sempre pelo QR, e mais lento que o app autenticador.
5. **Custos para o produto:**
   - dependência nova, `github.com/go-webauthn/webauthn` (CBOR, COSE e verificação de assinatura; fazer à mão seria criptografia própria);
   - a página local passa de `127.0.0.1` para `localhost`;
   - cadastro protegido pelo método atual, recuperação ao perder o aparelho, e registro na auditoria (`method=passkey`).

## Limpeza

As passkeys de teste aparecem como "localhost": no iPhone, no app Senhas; no Windows, em Configurações → Contas → Chaves de acesso. O servidor do spike não foi versionado.
