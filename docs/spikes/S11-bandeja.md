# S11 — Bandeja do Windows com avisos de aprovação

**Data:** 17/12/2026 · **Situação:** concluído · **Issue:** [#8](https://github.com/americofreitasjr/envguard/issues/8) · **Decisão:** nenhuma ainda.

## Perguntas

A issue #8 propõe um ícone na bandeja do Windows, como lançador da home e com avisos quando um pedido precisa de aprovação. Isso exige um processo que fica rodando e recebe pedidos, o que reabre a decisão "sem app desktop, daemon ou servidor" (doc 02). O autor aceitou reabrir desde que o spike respondesse:

1. **Como o `envguard` do WSL fala com a bandeja do Windows?**
2. **O processo residente cabe no modelo de ameaças?**

## Como foi feito

- Um executável Go descartável para Windows, fora do repositório, só com a biblioteca padrão e `golang.org/x/sys/windows` (já na stack). Ícone e menu pela API do Windows (`Shell_NotifyIconW`), aviso como balão da bandeja, que o Windows 11 mostra como notificação.
- **Ambiente:** Windows 11 (build 26300), WSL 2 com rede **espelhada** e interop ligado.
- **Dois canais medidos:**
  - **pipe nomeado** `\\.\pipe\envguard-<SID do usuário>`, com ACL só do usuário, primeira instância exclusiva e conexões remotas recusadas; o lado do WSL chama o `.exe` do Windows pelo interop;
  - **porta TCP** em `127.0.0.1`, sem autenticação, só para comparar.
- O aviso levava projeto, arquivo, operação e o endereço da página de aprovação. Nenhum segredo.

## Resultados

### 1. Canal entre o WSL e a bandeja

| Canal | Funciona? | Tempo | Observação |
|---|---|---|---|
| **Pipe nomeado pelo interop** | Sim | ~80 ms no total, ~1 ms dentro da bandeja | Não depende do modo de rede do WSL. Depende do interop (se ele estiver desligado, não há aviso) |
| Porta TCP em `127.0.0.1` | Sim, na rede espelhada | ~2 ms | No modo NAT, a porta do Windows não é alcançável assim (não medido aqui). **Qualquer processo** consegue mandar aviso, sem credencial |

**O pipe é o canal recomendado**: funciona em qualquer configuração de rede e o próprio Windows restringe quem pode usá-lo. A porta TCP precisaria de um segredo compartilhado entre o WSL e o Windows e de defesa contra DNS rebinding, sem ganho que compense.

### 2. Ataques ao processo residente

| Ataque | Resultado | Defesa usada |
|---|---|---|
| Outro programa cria o pipe antes da bandeja | **Barrado** nos dois lados: a bandeja não inicia ("All pipe instances are busy") e o `envguard` recusa avisar | Primeira instância exclusiva; o cliente confere que o dono do pipe (`GetNamedPipeServerProcessId`) é o executável da bandeja |
| Outro usuário da máquina ou acesso remoto | **Barrado** | ACL `D:P(A;;GA;;;<SID>)` e `PIPE_REJECT_REMOTE_CLIENTS`. **Sem a ACL explícita, o Windows dá leitura a Todos e a Anônimo** (visto no teste do atacante) |
| Aviso que leva a site externo, `file:`, `javascript:`, sem porta ou com usuário no endereço | **Barrado** | A bandeja só abre `http://127.0.0.1` ou `http://localhost` com porta |
| Texto com quebras de linha, inversão de direção ou muito longo, para esconder o projeto | **Neutralizado** | Caracteres de controle removidos, textos cortados |
| **Aviso falso que leva a uma página local do atacante** | **Passou** | Nenhuma no spike |

**O achado principal é o último.** Qualquer programa do usuário, incluindo um agente, consegue mostrar um aviso "EnvGuard: pedido de aprovação" que abre uma página falsa em `127.0.0.1`, e essa página poderia pedir o código do app autenticador e repassá-lo a um pedido real. O golpe já é possível hoje (abrindo o navegador direto numa página falsa), mas o aviso com o nome e o logo do EnvGuard o torna mais convincente. Saídas possíveis:

1. **O clique só abre a página se o processo dono da porta for o `envguard`** (no Windows, `GetExtendedTcpTable` dá o processo da porta). Para quem roda no WSL, o dono da porta não é um processo do Windows, então isso não resolve sozinho.
2. **O aviso só avisa e não abre nada:** a página de aprovação continua sendo aberta pelo próprio `envguard`, como hoje; o aviso só chama a atenção.
3. ~~**O aviso mostra um código curto** que a página de aprovação também mostra.~~ **Não protege** (corrigido no mesmo dia): quem forja o aviso também controla a página falsa e mostra o mesmo código nos dois. O "number matching" dos autenticadores funciona porque o código é conferido num aparelho que o atacante não controla.

**O que de fato protege é o método de aprovação** (ver o caminho 2, abaixo):

- **App autenticador:** o código de 6 dígitos pode ser digitado numa página falsa e repassado pelo atacante a um pedido real. O golpe já existe hoje sem aviso (basta abrir o navegador numa página falsa); o aviso só o torna mais convincente.
- **Passkey (#6, S10):** resiste. A assinatura cobre a origem da página (`http://localhost:<porta>`), e o EnvGuard só aceita a origem exata da própria página de aprovação. Uma página falsa em outra porta recebe uma assinatura que o EnvGuard recusa.

### 3. Experiência na tela

| Item | Resultado |
|---|---|
| Ícone na bandeja | Funciona. **No Windows 11, vai para a área oculta (setinha "^")**; a pessoa precisa fixá-lo uma vez em Configurações → Personalização → Barra de tarefas |
| Menu do botão direito ("Abrir o EnvGuard", "Sair") e clique no ícone | Funcionam |
| Aviso | Aparece no canto da tela com o logo do EnvGuard (balão com ícone próprio) |
| Clique no aviso | Abre a página de aprovação |
| **Aviso some em ~6 s e não fica na central de notificações** | Quem não está olhando perde o aviso |
| **Topo do aviso mostra o nome do `.exe`** (`spike-bandeja.exe`) e o ícone genérico | O Windows tira o nome e o ícone do executável |

Duas correções para a implementação:

- **Nome e ícone no executável:** embutir a descrição "EnvGuard" e o ícone no `envguard.exe` na compilação do release (recurso de versão e ícone). Precisa de uma ferramenta de build nova, por exemplo `go-winres`, que só roda na compilação. Também dá ao `envguard.exe` ícone próprio no Explorer e no atalho.
- **Aviso que fica na central:** registrar o EnvGuard como aplicativo no Windows (um AppUserModelID no atalho do menu Iniciar) e usar as notificações modernas. Mais trabalhoso em Go sem biblioteca nova.

### 4. Caminho 2: EnvGuard registrado como aplicativo (sem bandeja)

Pedido do autor depois de comparar com a notificação do Claude, que mostra o nome e o ícone do aplicativo no topo.

- **Registro:** um atalho no menu Iniciar ("EnvGuard Spike") com o logo e um AppUserModelID (`EnvGuard.Spike`), gravado pela interface `IPropertyStore` do atalho (o `install.ps1` já cria um atalho; bastaria acrescentar o ID).
- **Aviso:** notificação moderna do Windows (`ToastNotificationManager`) com esse ID, o logo no corpo (`appLogoOverride`) e `activationType="protocol"` com o endereço da página de aprovação. No spike, enviada por um `.ps1` (~1 s).

| Item | Resultado |
|---|---|
| Topo da notificação | **"EnvGuard Spike" com o logo**, como o do Claude |
| Corpo | Logo do EnvGuard e o texto do pedido |
| Central de notificações | **O aviso fica guardado** e pode ser clicado depois |
| Clique (na hora ou pela central) | Abre a página de aprovação |
| **Bandeja rodando?** | **Não.** Quem abre a página no clique é o próprio Windows |

**Consequência para a arquitetura:** para avisar, **não é preciso processo residente nem canal entre o WSL e o Windows**. O `envguard` que faz o pedido mostra a notificação direto (pelo interop, no WSL) e segue abrindo a página como hoje. A bandeja volta a ser só o lançador da home (o "Abrir" e o "Sair"), que não precisa ficar rodando entre usos.

**O aviso falso continua possível:** qualquer programa do usuário pode mostrar uma notificação com o ID do EnvGuard, inclusive com um endereço de fora. A defesa é a do item anterior: o método de aprovação.

**Como mostrar a notificação no produto**, a decidir:

- chamar o PowerShell, como no spike: sem código novo de Windows, ~1 s, mas pode ser bloqueado por políticas de empresa;
- chamar as APIs do Windows (WinRT) direto em Go, por `golang.org/x/sys/windows`: sem dependência nova e sem PowerShell, mais código.

## Conclusões

1. **Aviso:** pelo **caminho 2** (EnvGuard registrado como aplicativo). Tem o visual que o autor pediu, fica na central de notificações e **dispensa o processo residente** e o canal entre o WSL e o Windows. A decisão "sem daemon" do doc 02 não precisa ser revista para isso.
2. **Bandeja:** se for mantida, é só lançador da home. O pipe e as defesas testadas (ACL explícita, primeira instância, conferência do dono do pipe, endereços só locais, texto limpo) ficam registrados para o caso de um processo residente voltar a ser necessário.
3. **O aviso não aprova nada.** Aviso falso é possível em qualquer caminho; o golpe que ele facilita (pedir o código do app numa página falsa) só é barrado pela **passkey** (#6), que confere a origem exata da página.
4. **Custos da implementação:** gravar o AppUserModelID no atalho do instalador (e removê-lo ao desinstalar), escolher entre PowerShell e WinRT direto, e embutir nome e ícone no `.exe` só se a bandeja for mantida.

## Limpeza

O executável e os scripts do spike ficaram em `%LOCALAPPDATA%\Temp\envguard-spike` (pode ser apagado). O atalho "EnvGuard Spike" foi removido do menu Iniciar. Nada foi versionado além deste relatório.
