# Política de privacidade do EnvGuard

<!-- Mantenha em sincronia com site/ (versão publicada em https://americofreitasjr.github.io/envguard/). -->

O EnvGuard é uma ferramenta de linha de comando de código aberto que roda só no seu computador. Esta política vale para o login Google usado pelos binários oficiais.

## O que o EnvGuard acessa

Na aprovação de cada pedido, o EnvGuard abre o login do Google com os escopos `openid` e `email`. O Google devolve ao seu próprio computador, no endereço `127.0.0.1`, um token com o seu e-mail e um identificador da conta. o EnvGuard usa esses dados uma única vez, para conferir que quem aprovou é uma das contas que você autorizou no `envguard setup`. Se você escolher o app autenticador no `envguard setup`, o login Google não é usado: a chave do app é gerada e fica só no seu computador.

## O que o EnvGuard não faz

- Não envia dados para servidores do projeto ou de terceiros. Não existe servidor do EnvGuard.
- Não guarda tokens, sessões nem cookies do Google. Os tokens são descartados após cada aprovação.
- Não lê sua caixa de e-mail, contatos, arquivos ou qualquer outro dado da conta Google.
- Não coleta telemetria nem estatísticas de uso.

## O que fica no seu computador

A auditoria local (`audit.jsonl` e, no Windows, o Event Log) registra o e-mail que aprovou cada pedido. Esses arquivos são seus, ficam só na sua máquina e você pode apagá-los quando quiser.

## Revogar o acesso

Você pode remover o acesso do EnvGuard à sua conta a qualquer momento em <https://myaccount.google.com/connections>.

## Contato

Dúvidas: abra uma issue em <https://github.com/americofreitasjr/envguard/issues>. Questões de segurança: siga o [SECURITY.md](SECURITY.md).
