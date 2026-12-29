GOAL:    Quem assiste sabe instalar, configurar e usar o EnvGuard num projeto Node, e entende por que o agente de IA deixa de ver os segredos.
OUTPUT:  HyperFrames, 1920 x 1080, 30 fps. Narração pt-BR (Kokoro, voz Dora, `pf_dora`) + legenda em português.
TIME:    73,6 s (a voz é o relógio; trilha sem marcação de beat).
LOOK:    fundo #F2F4F7 liso, a mesma cor da página do EnvGuard, com 1,5% de grão; tinta #101828; texto secundário #475467.
         Acento teal #0F766E só no que está protegido (escudo, cadeado, botão Aprovar, cofre); vermelho #B42318 só no valor exposto.
         Display: Inter 900, 96 px, tracking -2%. Corpo: Inter 400/700, 34 px. Código: JetBrains Mono 30 px.
         Meio: a UI real do produto. O terminal é um objeto escuro (#0D1117, raio 18 px, sombra 0 24 60 rgba(16,24,40,.18)).
         O navegador é uma janela clara com barra de endereço 127.0.0.1. O celular é um aparelho com moldura #101828 e raio 44 px.
OBJECTS: a linha `API_KEY=EGCAN-7f3a91c2d4e5b6a8` (valor canário, fictício), o fio condutor que atravessa todos os mundos;
         o cursor do agente (seta com etiqueta "agente de IA"); o terminal; a página de configuração; o celular que lê o QR e aprova;
         o cofre; o pedido no celular; o escudo da marca (assets/logo.svg).
MOTION:  entrada power3.out 0.5 s; movimento de câmera power2.inOut 0.9 s; saída power2.in 0.3 s; digitação a 28 caracteres/s.
         Um movimento principal por plano; os secundários atrasam 0.15 s e viajam 60% da distância.
SHOTS:   (tempos em build.py; as falas estão no SCRIPT.md)
  01  0–6,2 s      editor com .env; o cursor do agente passa pelos valores, que acendem em vermelho.
  02  6,2–12,6 s   o valor se cifra, o escudo aparece e entram "cifrados", "num cofre seu", "só com a sua aprovação".
  03  12,6–20,6 s  "Passo 1 · Instalar": PowerShell primeiro, depois o terminal com o curl.
  04  20,6–28,4 s  "Passo 2 · Configurar": `envguard` abre a página real com o QR; o celular lê e mostra "Celular pareado".
  05  28,4–34,8 s  a página real "Onde guardar a chave de recuperação?"; o arquivo vai para o pendrive.
  06  34,8–43,6 s  "Passo 3 · Proteger o projeto": `envguard init`, o plano real, clique em Proteger; os valores entram no cofre e o .env some.
  07  43,6–52 s    "Passo 4 · Rodar": `envguard run --` entra no package.json; `npm run dev`; o aviso chega ao celular.
  08  52–60,6 s    o celular mostra o comando; aprovar com o rosto; o programa sobe. Depois, um pedido de `printenv` do agente é negado.
  09  60,6–67,8 s  a janela real: Chaves SSH, Arquivos seguros, Projetos.
  10  67,8–73,6 s  escudo, nome e o link do repositório.
TELAS:   tiradas da v0.7.0 num ambiente isolado, com dados fictícios (Ana, NOTE-ANA, /home/ana/src/loja-api); a do celular vem de internal/phone/web.
RENDER:  sempre com `--no-browser-gpu`: com a placa de vídeo, os traços do SVG (o ✓ do escudo) saem deformados no arquivo, embora a prévia mostre certo.
         Depois, o volume vai a -16 LUFS com o `loudnorm` do ffmpeg.
CAPTIONS: faixa inferior, Inter 700 52 px, tinta #101828 sobre uma tarja branca 92% do tamanho do texto; 4 a 6 palavras por grupo; 56 px da base.
          O texto da legenda é o roteiro escrito (".env", "envguard run"), e o tempo vem das palavras da voz.
BANNED:  fundo escuro vazio; brilho/neon/partículas; gradientes roxo/azul e cards de vidro; papel creme com serifa; tudo centralizado;
         tudo entrando com fade + subida; três cards em linha; logo no canto; números "01/02" decorativos; a narração repetida palavra por palavra nos títulos.
QA:      5 s (valor vermelho legível), 11 s (cifrado, com o ✓ do escudo inteiro), 19 s (os dois comandos), 25 s (QR no celular), 38,8 s (plano),
         50 s (aviso no celular), 57 s (programa subiu), 60 s (negado), 71 s (fecho).
