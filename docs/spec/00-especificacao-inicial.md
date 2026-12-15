# 00 — Especificação inicial (texto original do autor)

## Contexto

Sou desenvolvedor e administrador de sistemas, responsável por diversos projetos e credenciais de clientes. Utilizo frequentemente agentes de IA para desenvolvimento, principalmente Claude Code integrado ao VS Code.

Uma das minhas preocupações é a exposição acidental ou não autorizada de credenciais armazenadas em arquivos `.env`, considerando que agentes de IA possuem acesso ao sistema de arquivos e capacidade de executar comandos no terminal.

Também desejo manter esses arquivos versionados e armazenados na nuvem com segurança, sem expor seu conteúdo original.

Avaliei algumas ferramentas existentes:

- **Cryptomator**: resolve o armazenamento criptografado, mas não protege os arquivos dos agentes enquanto o cofre estiver desbloqueado.
- **Dotenvx**: resolve a criptografia e a injeção de variáveis, mas não atende integralmente à necessidade de autorização humana por operação.
- **1Password CLI**: foi a solução mais interessante encontrada. Permite armazenar segredos separadamente e injetá-los durante a execução. Entretanto, mantém sessões temporariamente autorizadas, não garantindo uma confirmação humana a cada acesso.
- **OpenBao**: oferece recursos robustos de segurança e auditoria, mas considero sua infraestrutura e curva de aprendizado excessivas para o escopo pretendido.

A conclusão foi avaliar o desenvolvimento de uma ferramenta própria, extremamente simples e focada nessa necessidade.

## Projeto

- **Nome:** EnvGuard
- **Proposta:** proteger arquivos de variáveis de ambiente, permitindo sua utilização mediante autorização humana explícita.

O objetivo não é desenvolver um gerenciador de senhas completo ou uma alternativa corporativa ao HashiCorp Vault. Quero resolver um problema específico com a menor complexidade possível.

## Fluxo esperado

1. Os arquivos de variáveis de ambiente permanecem criptografados dentro da pasta do projeto.
2. Esses arquivos podem ser versionados no Git e sincronizados na nuvem.
3. Uma aplicação desktop permite visualizar e editar seu conteúdo de maneira controlada.
4. Uma CLI permite executar aplicações injetando as variáveis de ambiente descriptografadas.
5. Cada solicitação de descriptografia ou injeção exige autorização humana explícita, por meio de uma interface independente do terminal.
6. A autorização é válida exclusivamente para aquela operação, sem criar uma sessão reutilizável.
7. A aplicação registra as solicitações de acesso, autorizações, recusas e resultados das operações.

Exemplo conceitual:

```
envguard run -- npm run dev
```

Ao executar esse comando, seja manualmente ou por meio de um agente de IA, o EnvGuard deve solicitar minha autorização.

Após a aprovação, as variáveis devem ser injetadas diretamente no processo da aplicação, sem criar arquivos temporários em texto puro.

## Requisitos mínimos do MVP

### Armazenamento

- Criptografar e descriptografar arquivos de variáveis de ambiente.
- Utilizar bibliotecas e formatos criptográficos consolidados.
- Manter a chave de descriptografia separada dos arquivos criptografados.
- Permitir backup e recuperação segura das chaves.
- Permitir versionamento dos arquivos criptografados pelo Git.

### Aplicação desktop

- Interface extremamente simples.
- Visualização e edição dos arquivos protegidos.
- Recebimento de solicitações de autorização originadas pela CLI.
- Identificação do projeto, arquivo, comando e operação solicitada.
- Possibilidade de autorizar ou negar individualmente cada solicitação.

### CLI

- Executar uma aplicação injetando as variáveis de ambiente autorizadas.
- Não imprimir os valores das credenciais.
- Não persistir os valores descriptografados no sistema de arquivos.
- Não manter tokens ou sessões reutilizáveis de autorização.

### Auditoria

Registrar, no mínimo:

- Data e horário.
- Projeto ou arquivo solicitado.
- Operação solicitada.
- Comando e origem da solicitação, quando identificáveis de maneira confiável.
- Autorização ou recusa.
- Resultado da operação.

Os logs nunca devem conter os valores das credenciais.

## Modelo de segurança

O principal objetivo é reduzir a exposição de credenciais a agentes de IA que possuem acesso ao código-fonte, sistema de arquivos e terminal.

Não quero impedir que o Claude Code utilize a ferramenta. Quero permitir sua utilização desde que eu tenha conhecimento e controle sobre cada acesso.

A autorização deve ser imposta pela ferramenta, e não depender exclusivamente de instruções fornecidas ao LLM, como CLAUDE.md, AGENTS.md ou regras de comportamento.

Devemos considerar os seguintes riscos:

- Acesso direto aos arquivos criptografados.
- Acesso indevido à chave de descriptografia.
- Tentativas de contornar a interface de autorização.
- Reutilização de autorizações anteriores.
- Manipulação dos parâmetros de uma operação após sua aprovação.
- Acesso direto ao processo responsável pela descriptografia.
- Exposição de credenciais por logs ou arquivos temporários.
- Inspeção das variáveis de ambiente de processos em execução.
- Alteração do código da aplicação pelo agente para capturar credenciais após uma execução autorizada.
- Manipulação ou exclusão dos registros de auditoria.

É importante distinguir proteção contra exposição acidental de proteção contra um agente deliberadamente tentando contornar os controles.

Reconheço que uma aplicação executada com acesso legítimo às credenciais poderá, em determinadas circunstâncias, expô-las. Não espero que a criptografia resolva sozinha esse problema.

Também não quero assumir que uma janela de confirmação constitui uma barreira de segurança quando o agente possui as mesmas permissões do usuário.

## Premissas de desenvolvimento

- Priorizar simplicidade.
- Plataformas: Windows e WSL2 (Linux) no dia a dia, macOS em alguns casos, com múltiplos projetos. MVP: Windows + WSL2, com formato e modelo de chaves já compatíveis com macOS (ver `01-viabilidade-e-ameacas.md`, §7 e §8).
- Evitar infraestrutura dedicada.
- Evitar servidores web, APIs REST e bancos de dados, salvo necessidade técnica devidamente justificada.
- Não implementar algoritmos criptográficos próprios.
- Reaproveitar mecanismos seguros do sistema operacional sempre que possível.
- Evitar dependências desnecessárias.
- Considerar portabilidade futura, sem comprometer a simplicidade inicial.
- Utilizar exclusivamente credenciais fictícias durante o desenvolvimento e os testes iniciais.

## Possibilidades tecnológicas

Foram consideradas preliminarmente:

- Tauri para aplicação desktop.
- React para interface gráfica.
- Rust ou Go para CLI e componentes nativos.
- age ou libsodium para criptografia.
- Mecanismos seguros do sistema operacional para proteção das chaves.
- IPC local para comunicação entre a CLI e a aplicação desktop.
- Arquivos estruturados para auditoria.

Essas tecnologias são apenas sugestões, não decisões definitivas. Estou aberto a alternativas mais simples, especialmente se reduzirem a superfície de ataque e o esforço de manutenção.

## Fora do escopo inicial

- Gerenciamento multiusuário.
- Compartilhamento de credenciais.
- Infraestrutura corporativa.
- Controle de acesso baseado em papéis.
- Aplicativo mobile.
- Serviço próprio de sincronização na nuvem.
- Extensões de navegador.
- Integrações específicas com provedores de IA.
- Rotação automática de credenciais.
- Alta disponibilidade.
- Gerenciamento de senhas pessoais.

## Sua tarefa neste momento

Atue como arquiteto de software com experiência em segurança de aplicações e sistemas operacionais.

**Ainda não comece a implementar.**

Quero que você me ajude a especificar o projeto, questionando as premissas e propondo a menor arquitetura capaz de atender aos requisitos.

Inicialmente:

1. Avalie a viabilidade técnica da proposta.
2. Identifique os riscos e limitações reais de segurança.
3. Defina um modelo de ameaças compatível com o escopo.
4. Avalie quais requisitos podem ser atendidos com mecanismos nativos do Windows.
5. Proponha a arquitetura mais simples possível.
6. Sugira uma stack tecnológica justificando cada componente.
7. Identifique decisões que precisam ser tomadas antes da implementação.
8. Defina critérios objetivos de aceitação e testes de segurança.
9. Separe claramente o MVP de possíveis evoluções futuras.

Questione qualquer requisito que gere complexidade desnecessária. Não proponha soluções corporativas para problemas que possam ser resolvidos localmente.

Caso algum requisito de segurança não possa ser garantido pela arquitetura proposta, deixe isso explícito e apresente alternativas proporcionais ao risco.

A expectativa é construir um primeiro protótipo funcional em poucas horas, utilizando desenvolvimento assistido por IA, e evoluí-lo somente após validar sua utilidade e segurança.

Vamos conduzir a especificação de forma interativa, tomando as decisões em conjunto antes de escrever código.
