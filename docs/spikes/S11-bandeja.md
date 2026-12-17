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
3. **O aviso mostra um código curto** que a página de aprovação de verdade também mostra (como o "number matching" dos autenticadores). Uma página falsa não sabe o código do pedido real.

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

## Conclusões

1. **Canal:** pipe nomeado chamado pelo interop. Funciona em qualquer rede do WSL, rápido o bastante (~80 ms) e protegido pelo Windows.
2. **O processo residente cabe no modelo de ameaças** com as defesas do spike (ACL explícita, primeira instância, conferência do dono do pipe, endereços só locais, texto limpo), **menos o aviso falso**, que precisa de uma das três saídas acima. A recomendada é a 3 (código curto no aviso e na página), porque mantém o clique útil e não depende de onde o `envguard` roda.
3. **O aviso não aprova nada**, e continua assim: a aprovação segue exigindo o gesto forte na página.
4. **Custos da implementação:** ícone e nome embutidos no `.exe` (ferramenta de build), o ícone escondido no Windows 11 por padrão, e o aviso passageiro.

## Limpeza

O executável do spike ficou em `%LOCALAPPDATA%\Temp\envguard-spike` (pode ser apagado). Nada foi versionado além deste relatório.
