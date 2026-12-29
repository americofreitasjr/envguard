# Narração (pt-BR)

A coluna "fala" é o texto enviado à voz; a legenda usa a coluna "escrito".

| Cena | Fala | Escrito (legenda) |
|---|---|---|
| 01 | Seu agente de IA lê os arquivos do projeto. Inclusive o ponto env, com as suas senhas. | Seu agente de IA lê os arquivos do projeto. Inclusive o .env, com as suas senhas. |
| 02 | O env guard guarda esses valores cifrados num cofre seu, e só libera quando você aprova. | O EnvGuard guarda esses valores cifrados num cofre seu, e só libera quando você aprova. |
| 03 | Passo um: instale com uma linha. No Windows, use o PowerShell. No Linux ou no Mac, o côrl. | Passo 1: instale com uma linha. No Windows, use o PowerShell. No Linux ou no Mac, o curl. |
| 04 | Passo dois: rode env guard, fora do agente. Leia o quê érre com o celular: é com ele que você vai aprovar. | Passo 2: rode envguard, fora do agente. Leia o QR com o celular: é com ele que você vai aprovar. |
| 05 | Guarde a chave de recuperação fora do computador. Ela abre o cofre se você perder a máquina. | Guarde a chave de recuperação fora do computador. Ela abre o cofre se você perder a máquina. |
| 06 | Passo três: na pasta do projeto, env guard ínit. Confira e confirme. Os valores vão cifrados para o cofre, e o ponto env some. | Passo 3: na pasta do projeto, envguard init. Confira e confirme. Os valores vão cifrados para o cofre, e o .env some. |
| 07 | Passo quatro: no péquidj djêison, coloque env guard run antes do comando. Ao rodar, o pedido chega no seu celular. | Passo 4: no package.json, coloque envguard run antes do comando. Ao rodar, o pedido chega no seu celular. |
| 08 | Confira o comando e aprove com o rosto ou a digital. Os segredos vão só para o seu programa. Não foi você? Negue. | Confira o comando e aprove com o rosto ou a digital. Os segredos vão só para o seu programa. Não foi você? Negue. |
| 09 | O mesmo cofre guarda chaves ésse ésse agá e arquivos, como certificados, organizados por projeto. | O mesmo cofre guarda chaves SSH e arquivos, como certificados, organizados por projeto. |
| 10 | Env guard. Seus segredos longe do agente, e cada uso passa por você. | EnvGuard. Seus segredos longe do agente, e cada uso passa por você. |

## Voz

Dora (`pf_dora`, Kokoro, gerada no próprio computador): `npx hyperframes tts "<fala>" --voice pf_dora -o assets/voice/<cena>.wav`. A coluna "fala" traz a grafia que a voz pronuncia melhor. Depois de regravar, `python3 build.py` refaz a linha do tempo e as legendas.

## Efeitos sonoros

Os efeitos (`click`, `whoosh`, `whoosh-short`, `pop`, `impact-bass-1`) vêm do pacote do HyperFrames, originários do [Pixabay](https://pixabay.com/sound-effects/) sob a Pixabay Content License. Eles ficam fora do repositório; para renderizar de novo, copie-os de `~/.claude/skills/media-use/audio/assets/sfx/` para `video/assets/sfx/`.
