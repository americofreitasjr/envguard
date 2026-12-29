# Vídeo do EnvGuard — três roteiros

> Roteiros da primeira versão (dezembro de 2026). O vídeo atual, da v0.7.0, segue a ideia B com o texto do [SCRIPT.md](SCRIPT.md).

Vídeo de referência para a página do GitHub: download, instalação, configuração e uso. 1920×1080, narração em pt-BR, até 2 min.

## B (recomendado) — Uma linha atravessa tudo
- **Dispositivo e forma:** exemplo trabalhado, num plano contínuo. Uma linha real de teste, `API_KEY=EGCAN-…`, é o fio condutor, e a câmera segue essa linha do começo ao fim.
- **Primeiros 2 s:** um `.env` aberto no editor, com o valor legível. Um cursor de agente de IA desliza até ele e o valor acende em vermelho.
- **Batidas:** gancho (o agente lê o `.env`) → capítulo 1, instalar (o one-liner digitado; o binário cai no PATH) → capítulo 2, `envguard setup` (a página se monta; escolha Google ou app; o QR vira o celular; a chave de recuperação vai para um pendrive) → capítulo 3, `envguard init` (a linha se cifra letra a letra e vira `.env.enc`, que entra no git) → capítulo 4, `npm run start:dev` (a página de aprovação abre com o comando em destaque; aprovar; a linha se decifra só dentro do processo Node, e o servidor sobe) → fecho: "Seus segredos não ficam à vista do agente. Cada uso passa por você" → escudo e link.
- **Visual:** fundo claro e quente nos capítulos, terminal escuro como objeto físico, teal #0F766E só no que é protegido. Telas reais do EnvGuard (página de setup e de aprovação).
- **Som:** narração calma, base eletrônica leve, um "clique" seco a cada aprovação.

## A — Uma terça com o agente
- **Dispositivo e forma:** um momento no dia de alguém, numa cadeia de objetos: cada plano termina no objeto que abre o próximo.
- **Primeiros 2 s:** um chat com o agente: "sobe o servidor pra mim". A resposta começa citando a senha do banco.
- **Batidas:** gancho → a pessoa instala (o terminal vira o navegador) → setup (o QR vira o celular) → init (o arquivo vira cadeado) → o agente roda `npm run start:dev` e o pedido aparece; ela confere e aprova → payoff: o app no ar, e o agente nunca viu o valor → escudo.
- **Visual:** mesa de trabalho em vista superior, com notebook e celular; mais narrativo, menos diagrama.
- **Som:** ambiente de escritório leve, notificações reais, narração.

## C — Quatro comandos (o ousado)
- **Dispositivo e forma:** a tipografia carrega o argumento, num único quadro que se reconstrói.
- **Primeiros 2 s:** `curl … | sh` em tipografia gigante, que se dobra e vira o terminal.
- **Batidas:** quatro comandos gigantes, um por capítulo, e cada um rearranja o mesmo quadro (terminal ↔ navegador ↔ celular) → fecho em tipografia.
- **Visual:** blocos de cor teal e branco, corte no tempo da música, ritmo rápido.
- **Som:** música marcada guiando os cortes, narração curta.
