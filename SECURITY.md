# Política de segurança

## Reportando vulnerabilidades

**Não abra issue pública** para vulnerabilidades.

Use o [reporte privado de vulnerabilidades do GitHub](https://docs.github.com/pt/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability) (aba *Security* → *Report a vulnerability*) deste repositório.

Inclua:
- versão ou commit afetado e plataforma (Windows, WSL2, macOS);
- passos para reproduzir, **sempre com credenciais fictícias**;
- qual garantia (G1–G4) ou risco (R1–R18) do [modelo de ameaças](docs/spec/01-viabilidade-e-ameacas.md) é afetado.

## Escopo

**É vulnerabilidade:** qualquer forma de violar as garantias documentadas. Por exemplo:
- decifrar ou executar sem uma liberação válida pela própria ferramenta;
- reaproveitar uma liberação em outra operação;
- valor de segredo em disco, log, auditoria ou saída da CLI;
- alterar a auditoria sem que `log --verify` detecte.

**Não é vulnerabilidade:** os riscos residuais aceitos e documentados (testes X1–X4 em [`03-aceitacao-e-roadmap.md`](docs/spec/03-aceitacao-e-roadmap.md)). Exemplos: extrair deliberadamente a chave local com os privilégios do usuário, ou ler o ambiente de um processo em execução. Sugestões para mitigá-los são bem-vindas como issue comum.

## Versões suportadas

O projeto ainda não tem versão publicada.
