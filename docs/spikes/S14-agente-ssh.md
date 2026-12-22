# S14 — Agente SSH de uso único

**Data:** 22/12/2026 · **Situação:** concluído no Linux, no Windows e no macOS · **Issue:** [#33](https://github.com/americofreitasjr/envguard/issues/33) · **Especificação:** doc 06 §41

## Pergunta

O EnvGuard consegue assinar uma conexão do `ssh` sem entregar a chave privada, sabendo a qual servidor a assinatura se destina e limitando a aprovação a uma conexão?

## Como foi feito

Programa descartável em Go com `golang.org/x/crypto/ssh/agent` v0.57.0, `ssh` e `sshd` OpenSSH 8.9p1 (Ubuntu no WSL), servidor em `127.0.0.1` numa porta livre e chaves Ed25519 geradas na hora. O `ssh` rodou com `-F none`, `IdentityAgent` no soquete do teste, `IdentityFile=none`, `StrictHostKeyChecking=yes`, um `known_hosts` só com o servidor esperado e `ForwardAgent=no`.

O OpenSSH manda ao agente a extensão `session-bind@openssh.com`: a chave do servidor, o identificador da sessão e a assinatura do servidor sobre ele. O agente do teste confere essa assinatura, compara a chave com a esperada e só assina um pedido de login da mesma sessão, com o usuário esperado, uma vez.

## Resultados

| Caso | Resultado |
|---|---|
| Servidor e usuário esperados | Conectou; assinatura pelo método `publickey-hostbound-v00@openssh.com` |
| Segunda conexão com a mesma aprovação | Recusada pelo agente |
| Servidor diferente do esperado pelo agente | Recusada pelo agente |
| Usuário diferente do esperado | Recusada pelo agente |
| Repasse do agente | O servidor não recebeu agente (`SSH_AUTH_SOCK` vazio) |
| Quem se ligou ao soquete | `SO_PEERCRED` devolveu o mesmo PID do `ssh` iniciado |

## Conclusão

Funciona no Linux e no WSL com o `ssh` do sistema. A aprovação pode mostrar um destino confiável, e o agente impõe esse destino, sem depender do `ssh`.

## Windows e macOS

Conferidos com o código do produto (`internal/sshkeys`), não com o programa descartável:

- **Windows:** o `ssh.exe` do sistema aceita `IdentityAgent` num named pipe próprio (`//./pipe/…`) e manda o `session-bind`. `GetNamedPipeClientProcessId` devolve o processo do `ssh`.
- **macOS:** o `ssh` do sistema funciona com o soquete, e `LOCAL_PEERPID` devolve o processo.

## Pendente

- Servidores reais, inclusive anteriores ao OpenSSH 8.9: todos os testes usam um servidor de teste local.
