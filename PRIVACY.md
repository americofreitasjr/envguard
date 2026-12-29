# Política de privacidade do EnvGuard

<!-- Mantenha em sincronia com site/ (versão publicada em https://americofreitasjr.github.io/envguard/). -->

O EnvGuard é um programa de código aberto que roda no seu computador. Esta política vale para o login Google usado pelos binários oficiais.

## O que o EnvGuard acessa

Na aprovação de cada pedido, o EnvGuard abre o login do Google com os escopos `openid` e `email`. O Google devolve ao seu próprio computador, no endereço `127.0.0.1`, um token com o seu e-mail e um identificador da conta. O EnvGuard usa esses dados uma única vez, para conferir que quem aprovou é uma das contas que você autorizou na configuração. Se você aprova pelo celular ou com o app autenticador, o login Google não é usado.

## O que o EnvGuard não faz

- Não envia segredos legíveis a nenhum servidor. O que usa a rede está abaixo.
- Não guarda tokens, sessões nem cookies do Google. Os tokens são descartados após cada aprovação.
- Não lê sua caixa de e-mail, contatos, arquivos ou qualquer outro dado da conta Google.
- Não coleta telemetria nem estatísticas de uso.

## Se você aprova pelo celular

O pedido vai ao celular como aviso, pelo serviço de avisos do navegador ou do sistema (Apple, Google ou outro), cifrado para o seu aparelho. O pedido e a resposta também passam por um retransmissor: o seu ou, nas versões que o oferecem, o do EnvGuard. As mensagens passam cifradas e são apagadas ao entregar ou em 5 minutos. Quem mantém o retransmissor vê a hora, o tamanho e o endereço de rede de cada uma, e não o conteúdo; o do EnvGuard não registra as chamadas. Um celular pareado antes da v0.5.0-rc.24 só usa o retransmissor da própria pessoa e, até ler o QR de novo, deixa nele os nomes do projeto e do computador legíveis. Detalhes em [retransmissor](docs/retransmissor.md).

## Outros usos da rede

- **Versão nova:** o EnvGuard consulta o GitHub ao abrir e a cada 6 horas, o que revela o seu endereço de rede. Dá para desligar em **Configuração → Versão**.
- **Cofre:** se você conectar um repositório, os arquivos cifrados vão para ele. Os nomes dos arquivos e das variáveis ficam legíveis lá.

## O que fica no seu computador

A auditoria local (`audit.jsonl` e, no Windows, o Event Log) registra o e-mail que aprovou cada pedido. Esses arquivos são seus, ficam só na sua máquina e você pode apagá-los quando quiser.

## Revogar o acesso

Você pode remover o acesso do EnvGuard à sua conta a qualquer momento em <https://myaccount.google.com/connections>.

## Contato

Dúvidas: abra uma issue em <https://github.com/americofreitasjr/envguard/issues>. Questões de segurança: siga o [SECURITY.md](SECURITY.md).
