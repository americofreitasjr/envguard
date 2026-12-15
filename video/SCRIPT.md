# Narração (pt-BR)

A coluna "fala" é o texto enviado à voz; a legenda usa a coluna "escrito".

| Cena | Fala | Escrito (legenda) |
|---|---|---|
| 01 | Seu agente de IA lê os arquivos do projeto. Inclusive o ponto env, com as suas senhas. | Seu agente de IA lê os arquivos do projeto. Inclusive o .env, com as suas senhas. |
| 02 | O EnvGuard cifra esses valores e só libera quando você aprova. | O EnvGuard cifra esses valores e só libera quando você aprova. |
| 03 | Passo um: instale com uma linha. No Linux, macOS ou WSL, use o curl. No Windows, o PowerShell. | Passo 1: instale com uma linha. No Linux, macOS ou WSL, use o curl. No Windows, o PowerShell. |
| 04 | Passo dois: rode env guard setup, fora do agente. Abre uma página: escolha o login do Google ou um app autenticador. | Passo 2: rode envguard setup, fora do agente. Abre uma página: escolha o login do Google ou um app autenticador. |
| 05 | Com o app, escaneie o QR e digite o código. Depois, crie a chave de recuperação e guarde fora do computador. | Com o app, escaneie o QR e digite o código. Depois, crie a chave de recuperação e guarde fora do computador. |
| 06 | Passo três: na pasta do projeto, env guard init. Cada valor vai cifrado para o ponto env ponto enc, que entra no git. O ponto env some. | Passo 3: na pasta do projeto, envguard init. Cada valor vai cifrado para o .env.enc, que entra no git. O .env some. |
| 07 | Passo quatro: no package json, coloque env guard run antes do comando. Ao rodar npm run start dev, a aprovação abre no navegador, com o comando em destaque. | Passo 4: no package.json, coloque envguard run antes do comando. Ao rodar npm run start:dev, a aprovação abre no navegador, com o comando em destaque. |
| 08 | Aprove, e os segredos chegam só ao processo do Node. Se aparecer um pedido que você não fez, negue. | Aprove, e os segredos chegam só ao processo do Node. Se aparecer um pedido que você não fez, negue. |
| 09 | EnvGuard. Seus segredos longe do agente, e cada uso passa por você. | EnvGuard. Seus segredos longe do agente, e cada uso passa por você. |

~175 palavras, cerca de 85 a 95 s de fala; com as pausas entre as cenas, ~105 s.

## Efeitos sonoros

Os efeitos (`click`, `whoosh`, `whoosh-short`, `pop`, `impact-bass-1`) vêm do pacote do HyperFrames, originários do [Pixabay](https://pixabay.com/sound-effects/) sob a Pixabay Content License. Eles ficam fora do repositório; para renderizar de novo, copie-os de `~/.claude/skills/media-use/audio/assets/sfx/` para `video/assets/sfx/`.
