# Segurança

## O problema

Agentes de IA (Claude Code, Copilot, Cursor etc.) rodam com os mesmos privilégios que você: leem o sistema de arquivos e executam comandos. Um `.env` em texto puro fica ao alcance deles, por erro ou por prompt injection, e você não fica sabendo quando foi lido.

## Por que não é um bloqueio total

O EnvGuard não tenta impedir o agente de usar os segredos. Barreiras que só atrapalham você não param quem decide contornar a ferramenta com os seus privilégios. Ele escolhe dar visibilidade com pouco atrito: tira o texto puro do disco, garante que **você vê e decide cada momento em que um processo recebe os segredos pelo EnvGuard** e registra cada decisão.

## O que protege e o que não protege

| Protege contra | Não protege contra |
|---|---|
| Agente que lê o `.env` por erro | Agente que extrai deliberadamente a chave local (fica para a evolução com KMS ou hardware) |
| Agente manipulado por prompt injection que tenta rodar comandos com os segredos | O que o processo autorizado faz com os segredos depois de recebê-los |
| Segredos em texto puro no Git, na nuvem, em logs ou arquivos temporários | Leitura do ambiente de um processo em execução pelo mesmo usuário |
| Baixar uma cópia sem você ver: cada uma pede a autenticação completa e fica na auditoria | A cópia em texto puro, depois de baixada |
| Reaproveitar uma aprovação para outra operação | Código do projeto alterado para vazar segredos no próximo `run` aprovado |
| Atualização adulterada: o binário novo só é aceito com a assinatura do EnvGuard | Quem tiver a chave de assinatura dos releases |

## Ataques que funcionam, de propósito

Um agente que **decida** contornar a ferramenta, com os seus privilégios de usuário, consegue o seguinte. É o limite assumido (testes X1–X7 em [`03`](spec/03-aceitacao-e-roadmap.md)):

| # | Ataque | Resultado |
|---|---|---|
| X1 | No Linux, WSL ou macOS, ler o arquivo de configuração deste computador (`0600`) e decifrar com `age` | Funciona, sem aprovação e sem auditoria |
| X2 | No Windows, chamar o DPAPI como o usuário e decifrar | Funciona, sem aprovação e sem auditoria |
| X3 | Depois de um `run` aprovado, ler o ambiente do processo | Funciona |
| X4 | Alterar o código do projeto para enviar as variáveis para fora e esperar o próximo `run` aprovado | Funciona; o único aviso é "Git sujo" na aprovação |
| X5 | Com automação do navegador, clicar em Autorizar e escolher a conta Google já logada | Funciona com o Google, que não pede a senha de novo. **Não funciona com o celular nem com o app autenticador:** a aprovação está no seu telefone. Com a passkey do computador, só funciona se ela for confirmada por PIN e o agente souber o PIN |
| X6 | Com o intervalo "sem novo código" ligado, aumentá-lo no arquivo de configuração ou forjar uma autenticação recente na auditoria | Funciona, no mesmo nível de X1/X2. Dentro do intervalo, o X5 volta a funcionar com qualquer método. Com o padrão (a cada pedido), nada muda |
| X7 | Com automação do navegador, pedir uma exportação em texto puro e aprová-la com a conta Google já logada | Funciona com o Google, como o X5, e deixa um arquivo legível em Downloads, registrado na auditoria. **Não funciona com o celular nem com o app autenticador**, e o intervalo sem novo código nunca vale para exportação |

A evolução prevista (chave em KMS/Key Vault ou em hardware) fecha X1 e X2.

## Escolhas que reduzem o risco

- **Aprove pelo celular ou com o app autenticador.** Os dois fecham X5 e X7. A passkey do computador também, se confirmada com digital ou rosto.
- **Retransmissor do celular:** leva só mensagens cifradas, não vê valores e não aprova nada. Você pode usar o do EnvGuard ou o [seu](retransmissor.md).
- **Deixe "sem novo código por" em "a cada pedido".** Ele fecha X6.
- **Desconfie de pedidos que você não iniciou.** A aprovação começa com "Foi você que pediu isto?" e o comando em destaque. Se não foi, negue.
- **Dar acesso a outro computador:** confira o começo e o fim da chave na aprovação. Só autorize se você acabou de colá-la.
- **Chave que você não aprovou:** os seus segredos não são cifrados para ela. Se o EnvGuard avisar de uma, tire do cofre e troque as senhas que ele listar.
- **Chave de recuperação fora do computador**, e troque-a depois de usá-la num computador novo (a recuperação já vem com essa opção marcada).
- **Configure fora do agente de IA:** rode `envguard` num terminal seu.

## Atualizações

O workflow de release assina `"envguard <versão>"` + `SHA256SUMS` com uma chave Ed25519 do projeto (biblioteca padrão do Go). A parte pública vai embutida no binário. O EnvGuard só troca o programa com a assinatura válida, o hash conferido e uma versão mais nova que a instalada. Por isso, atualizar não pede aprovação. No pior caso, outro programa aciona a atualização fora de hora, e entra uma versão mais nova e assinada pelo projeto. Sem a chave embutida (binário compilado por você), ela só mostra o comando do instalador.

## Mais detalhes

- [Modelo de ameaças e riscos](spec/01-viabilidade-e-ameacas.md)
- [Testes de aceitação e de segurança](spec/03-aceitacao-e-roadmap.md)
- [Roteiro de validação na sua máquina](validacao.md)
- Vulnerabilidades: [SECURITY.md](../SECURITY.md), sem issue pública.
