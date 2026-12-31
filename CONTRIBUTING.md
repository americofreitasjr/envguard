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
- Mudanças que afetem garantias (G1–G4) ou riscos (doc 01 §4) precisam atualizar `docs/spec/` e os testes correspondentes.

## Fluxo

1. Faça um fork (ou crie uma branch, se tiver acesso): `tipo/descricao-curta`, por exemplo `feat/oidc-liberador` ou `fix/hash-pedido`.
2. Commits no formato [Conventional Commits](https://www.conventionalcommits.org/pt-br/): `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:`, `security:`.
3. Abra o PR preenchendo o template, inclusive o checklist de segurança.
4. Todo PR precisa de revisão do mantenedor antes do merge.

## Ambiente de desenvolvimento

Requer Go 1.26 ou mais recente.

```bash
go build -o bin/envguard ./cmd/envguard
go test ./...
go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./...
```

Os testes usam um provedor OIDC falso local e valores canário; nenhum acessa a rede externa.

## Cobertura de testes

A CI (Linux) roda `sh scripts/coverage.sh` depois dos testes: ele mede a cobertura total e a de cada pacote e falha se alguma ficar abaixo do piso definido em [`scripts/coverage-floors.txt`](scripts/coverage-floors.txt) (uma linha `pacote piso`; `total` vale para o conjunto). Rode antes de abrir o PR:

```sh
sh scripts/coverage.sh               # roda os testes e confere os pisos
sh scripts/coverage.sh -p perfil.out # confere um perfil já gerado com go test -coverprofile
```

A CI também roda `sh scripts/coverage_test.sh`, que testa o próprio `coverage.sh` (piso atingido e furado, pacote sem dados, arquivo de pisos inválido, erros de uso). Se mexer no script, rode os dois.

**Invariantes.** Todo teste da CLI, do EnvGuard e da página de aprovação confere, ao terminar, que a auditoria está íntegra e que nenhum valor canário (`ENVGUARD_CANARY…`, `EGCAN-…`, `FICTICIO_canario_…`) apareceu na saída, nas respostas HTTP, na auditoria ou num arquivo deixado para trás. As funções ficam em `internal/testinv` e são ligadas pelo `TestMain` (`testinv.Main`) de cada pacote e, na CLI, pelos helpers de `invariants_test.go`; teste novo nesses pacotes usa os mesmos helpers (por exemplo `newTestApp`), sem montar o ambiente à mão. A jornada de ponta a ponta (`TestSmokeJourney`, em `internal/cli`) passa pelos mesmos invariantes.

- **Toda correção vem com um teste que falha sem ela.** Escreva o teste antes, veja-o falhar e só então corrija.
- Quando um PR subir a cobertura de um pacote, suba o piso dele no mesmo PR (a cobertura atual arredondada para baixo, menos 2 pontos de folga).
- Não baixe um piso sem motivo escrito na mensagem do commit (por exemplo, código de plataforma que a CI não executa). Código novo ou corrigido vem com teste; uma correção vem com o teste de regressão que falharia sem ela.
- Pacote novo com lógica de segurança (cifra, auditoria, aprovação) entra na lista com piso.

## Teste do macOS

O macOS não roda na CI de cada PR nem segura uma publicação: as máquinas dele no GitHub às vezes demoram na fila ou não são entregues. Ele tem um workflow próprio, [`macos.yml`](.github/workflows/macos.yml), com `go vet`, `go test ./...` e a compilação da janela:

- **Uma vez por dia**, testa a versão (tag) mais nova, só se ela ainda não foi testada.
- **À mão**, em Actions → macOS → Run workflow. Em `versao`, informe uma tag ou um ramo; em branco, vale a versão mais nova, mesmo que já testada.

O resultado aparece no commit da versão, com o nome `macOS`. Uma falha de teste abre uma issue, e as rodadas seguintes comentam na mesma. Falta de máquina não conta como falha. Feche a issue quando a correção passar. O agendamento e o botão usam o arquivo que está no `main`.

O apoio fica em `scripts/macos-ci.sh`; se mexer nele, rode `sh scripts/macos-ci_test.sh`. Se o seu PR muda algo próprio do macOS, diga isso nele: a CI não vai conferir.

## Versões

Toda versão tem notas no [`CHANGELOG.md`](CHANGELOG.md), no formato das notas de release do GitHub (`O que mudou`, com Novidades, Correções e o link do histórico completo). Escreva a seção `## vX.Y.Z` antes de criar a tag: o workflow de Release a copia para a página do release e não publica sem ela. Confira com `sh scripts/release-notes.sh vX.Y.Z`.

## Idioma

Documentação, issues e PRs em português. Código e identificadores em inglês.
