GOAL:    Quem assiste sabe instalar, configurar e usar o EnvGuard num projeto Node, e entende por que o agente de IA deixa de ver os segredos.
OUTPUT:  HyperFrames, 1920 x 1080, 30 fps. Narração pt-BR (HeyGen Voice Turbo) + legenda em português.
TIME:    ~105 s (a voz é o relógio; trilha sem marcação de beat).
LOOK:    fundo #F2F4F7 liso, a mesma cor da página do EnvGuard, com 1,5% de grão; tinta #101828; texto secundário #475467.
         Acento teal #0F766E só no que está protegido (escudo, cadeado, botão Autorizar, .env.enc); vermelho #B42318 só no valor exposto.
         Display: Inter 900, 96 px, tracking -2%. Corpo: Inter 400/700, 34 px. Código: JetBrains Mono 30 px.
         Meio: a UI real do produto. O terminal é um objeto escuro (#0D1117, raio 18 px, sombra 0 24 60 rgba(16,24,40,.18)).
         O navegador é uma janela clara com barra de endereço 127.0.0.1. O celular é um aparelho com moldura #101828 e raio 44 px.
OBJECTS: a linha `API_KEY=EGCAN-7f3a91c2d4e5b6a8` (valor canário, fictício), o fio condutor que atravessa todos os mundos;
         o cursor do agente (seta com etiqueta "agente de IA"); o terminal; a página de setup; o celular com o app autenticador;
         o arquivo .env.enc; a página de aprovação; o escudo da marca (assets/logo.svg).
MOTION:  entrada power3.out 0.5 s; movimento de câmera power2.inOut 0.9 s; saída power2.in 0.3 s; digitação a 28 caracteres/s.
         Um movimento principal por plano; os secundários atrasam 0.15 s e viajam 60% da distância.
SHOTS:
  01  0–8 s     editor com .env; o cursor do agente chega na linha e o valor acende em vermelho. Lê: "API_KEY=EGCAN-…". Passa a vez: zoom no valor.
  02  8–14 s    o valor se cifra letra a letra, e o escudo se fecha sobre ele. Lê: "EnvGuard". Passa a vez: o escudo encolhe e vira o ícone do terminal.
  03  14–27 s   terminal: o one-liner curl é digitado, a barra de download enche e aparece "EnvGuard versão 0.1.3"; ao lado, a linha do PowerShell. Lê: "1 Instalar".
  04  27–42 s   `envguard setup` digitado; o terminal vira a janela do navegador com a página real "Configurar este computador"; o cursor (agora o seu, não o do agente) escolhe o App autenticador. Lê: "2 Configurar".
  05  42–55 s   o QR se solta da página e entra no celular, o código de 6 dígitos sobe e é digitado na página; depois, "Chave de recuperação" e o arquivo indo para um pendrive.
  06  55–68 s   terminal na pasta do projeto: `envguard init`; a linha do .env viaja para o .env.enc e se cifra; o .env some e o .env.enc entra num commit. Lê: "3 Cifrar".
  07  68–86 s   package.json com "start:dev": "envguard run -- nest start --watch"; `npm run start:dev` é digitado; o navegador abre a aprovação com o comando em destaque. Lê: "4 Rodar".
  08  86–98 s   código do celular digitado, clique em Autorizar; a linha decifrada entra só na caixa "processo Node", e o servidor sobe ("Nest application successfully started"). Um pedido do cursor do agente aparece e é negado.
  09  98–106 s  o escudo entra carregado pelo fio; "EnvGuard" e "github.com/americofreitasjr/envguard" ficam 3 s.
CAPTIONS: faixa inferior, Inter 700 52 px, tinta #101828 sobre uma tarja branca 92% do tamanho do texto; 4 a 6 palavras por grupo; 100 px da base.
          O texto da legenda é o roteiro escrito (".env", "envguard setup"), e o tempo vem das palavras da voz.
BANNED:  fundo escuro vazio; brilho/neon/partículas; gradientes roxo/azul e cards de vidro; papel creme com serifa; tudo centralizado;
         tudo entrando com fade + subida; três cards em linha; logo no canto; números "01/02" decorativos; a narração repetida palavra por palavra nos títulos.
QA:      4 s (valor vermelho legível), 11 s (cifragem), 22 s (one-liner inteiro legível), 36 s (página de setup), 50 s (QR no celular),
         62 s (.env.enc no commit), 80 s (aprovação com o comando), 92 s (servidor subiu), 103 s (fecho).
