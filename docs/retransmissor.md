# Usar o seu retransmissor

Para quem aprova pelo celular e prefere não depender de um serviço do EnvGuard. Esta página supõe que você já publicou algo na Cloudflare ou administra um servidor.

## O que ele é, e o que ele vê

- O retransmissor leva o pedido do computador ao celular e a resposta de volta. É uma caixa de correio: quem envia deixa, quem espera busca, e a mensagem some.
- **Ele vê:** a hora, o tamanho e o endereço de rede de cada mensagem.
- **Ele não vê:** projeto, comando, computador, celular ou segredo. A partir da v0.5.0-rc.24, tudo passa cifrado, com uma chave que só o computador e o celular têm. Um celular pareado antes disso ainda deixa o nome do projeto e o do computador legíveis, até ler o QR de novo.
- **Ele não aprova.** Quem aprova é a passkey do celular, e o computador confere a assinatura.
- Se ele parar, a aprovação pelo celular para. Nada é liberado sozinho, e os outros métodos continuam.

O código está em [`relay/`](../relay): um arquivo, sem dependências.

## Publicar na Cloudflare

A conta gratuita basta para uma pessoa. Escolha um dos dois caminhos.

### Pelo botão

[![Deploy to Cloudflare](https://deploy.workers.cloudflare.com/button)](https://deploy.workers.cloudflare.com/?url=https://github.com/americofreitasjr/envguard/tree/main/relay)

A Cloudflare copia a pasta `relay/` para um repositório seu e publica o worker com o armazenamento. Ela pede acesso à sua conta do GitHub ou do GitLab.

### Pelo terminal

Precisa do Node.js e do git.

```bash
git clone --depth 1 https://github.com/americofreitasjr/envguard
```

```bash
cd envguard/relay && npx wrangler deploy
```

Na primeira vez, o `wrangler` abre o navegador para você entrar na Cloudflare. No fim, ele mostra o endereço, como `https://envguard-retransmissor.seu-subdominio.workers.dev`.

## Conferir

Troque o endereço pelo seu. O primeiro comando deixa uma mensagem e responde `ok`:

```bash
curl -X POST -H "Origin: https://americofreitasjr.github.io" -d "teste" https://envguard-retransmissor.seu-subdominio.workers.dev/t/teste-0001
```

O segundo busca a mensagem e responde `teste`. Repetido, não responde nada, porque ela já foi entregue:

```bash
curl https://envguard-retransmissor.seu-subdominio.workers.dev/t/teste-0001
```

## Usar no EnvGuard

- **Na configuração inicial:** escolha **Celular** e informe o endereço. Se a sua versão já mostrar o QR direto, clique antes em **Usar o meu retransmissor**.
- **Em quem já aprova pelo celular:** **Configuração → Como aprovar → Retransmissor → Trocar**. O EnvGuard mostra um QR; leia com cada celular que aprova neste computador.

O EnvGuard testa o endereço antes de mostrar o QR. Se for um worker chamado `envguard-retransmissor`, basta o subdomínio.

## Em outro servidor

Qualquer serviço com `https` serve, se cumprir isto:

| Chamada | O que faz | Resposta |
|---|---|---|
| `POST /t/<tópico>` | Guarda o corpo, no lugar do que houver | `200` |
| `GET /t/<tópico>` | Entrega a mensagem e a apaga | `200` com o corpo, ou `204` se não houver |
| `OPTIONS /t/<tópico>` | Permissão do navegador | `204` |

- **Tópico:** de 8 a 80 caracteres, só `a-z`, `0-9` e `-`.
- **Corpo:** texto, até 4096 bytes. Não o altere nem o registre.
- **Validade:** 5 minutos.
- **Entrega única:** duas buscas ao mesmo tempo não podem receber a mesma mensagem.
- **Cabeçalhos de toda resposta:** `Access-Control-Allow-Origin: https://americofreitasjr.github.io`, `Access-Control-Allow-Methods: GET, POST, OPTIONS`, `Access-Control-Allow-Headers: content-type` e `Cache-Control: no-store`.
- **Recomendado:** aceitar `POST` só com `Origin: https://americofreitasjr.github.io` e limitar as chamadas por endereço de rede. Enquanto um pedido espera, o computador pergunta a cada 2 segundos.

O endereço pode ter um caminho, como `https://exemplo.com.br/envguard`; as chamadas vão para `https://exemplo.com.br/envguard/t/<tópico>`.

## Atualizar e apagar

- **Atualizar:** `git pull` e `npx wrangler deploy` de novo. O endereço não muda e ninguém precisa parear outra vez.
- **Apagar:** antes, troque o retransmissor no EnvGuard ou tenha outro método de aprovação. Depois, na pasta `relay/`:

```bash
npx wrangler delete
```

## Quem colou o código no painel da Cloudflare

O retransmissor feito até a v0.5.0-rc.23, com o KV `RELAY`, continua funcionando. Não precisa mudar. Para passar ao novo, publique pelo terminal com outro nome (`npx wrangler deploy --name envguard-retransmissor-2`) e use **Trocar**, com o endereço completo.

## Quando algo falha

| O EnvGuard diz | O que fazer |
|---|---|
| O endereço não existe | Confira se foi digitado certo. Um worker novo pode levar um minuto para responder |
| Respondeu, mas não é o retransmissor do EnvGuard | O endereço é de outro worker, ou o caminho está errado |
| Não guardou a mensagem de teste | Falta o armazenamento. Publique pelo botão ou pelo terminal, que criam os dois |
| Está no limite de uso | A cota diária da conta acabou, ou houve chamadas demais num minuto. A cota gratuita volta às 21h de Brasília (0h UTC) |
| Não respondeu | Confira a conexão, um proxy ou um firewall |
