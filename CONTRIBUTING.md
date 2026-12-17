# Contribuindo com o EnvGuard

Obrigado pelo interesse. O EnvGuard é uma ferramenta de segurança pequena de propósito: cada linha de código e cada dependência a mais é superfície de ataque. Contribuições que **removem** complexidade são tão bem-vindas quanto as que adicionam funcionalidade.

## Antes de começar

1. Leia o [README](README.md) e a especificação em [`docs/spec/`](docs/spec/), principalmente o [modelo de ameaças](docs/spec/01-viabilidade-e-ameacas.md).
2. Para mudanças não triviais, abra uma issue antes de escrever código. Decisões de arquitetura e segurança são discutidas e registradas na especificação primeiro.

## Regras de segurança

- **Use apenas credenciais fictícias.** Nunca coloque segredos reais em código, testes, issues, PRs ou logs.
- **Não implemente criptografia própria.** Use age e as bibliotecas já escolhidas.
- **Não adicione dependências** sem justificar na issue ou no PR o motivo e a alternativa descartada.
- **Nenhum valor de segredo** pode aparecer na saída da CLI, em logs, na auditoria, em mensagens de erro ou em arquivos temporários.
- Mudanças que afetem garantias (G1–G4) ou riscos (R1–R18) precisam atualizar `docs/spec/` e os testes correspondentes.

## Fluxo

1. Faça um fork (ou crie uma branch, se tiver acesso): `tipo/descricao-curta`, por exemplo `feat/oidc-liberador` ou `fix/hash-pedido`.
2. Commits no formato [Conventional Commits](https://www.conventionalcommits.org/pt-br/): `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:`, `security:`.
3. Abra o PR preenchendo o template, inclusive o checklist de segurança.
4. Todo PR precisa de revisão do mantenedor antes do merge.

## Ambiente de desenvolvimento

Requer Go 1.24 ou mais recente.

```bash
go build -o bin/envguard ./cmd/envguard
go test ./...
go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./...
```

Os testes usam um provedor OIDC falso local e valores canário; nenhum acessa a rede externa.

## Versões

Toda versão tem notas no [`CHANGELOG.md`](CHANGELOG.md), no formato das notas de release do GitHub (`O que mudou`, com Novidades, Correções e o link do histórico completo). Escreva a seção `## vX.Y.Z` antes de criar a tag: o workflow de Release a copia para a página do release e não publica sem ela. Confira com `sh scripts/release-notes.sh vX.Y.Z`.

## Idioma

Documentação, issues e PRs em português. Código e identificadores em inglês.
