---
name: release
description: Publicar uma versão do EnvGuard (tag vX.Y.Z ou vX.Y.Z-rc.N) com notas de versão no CHANGELOG.md. Use antes de criar ou recriar qualquer tag de release.
---

# Publicar uma versão do EnvGuard

Toda versão publicada traz notas de versão. Elas ficam no `CHANGELOG.md`, na raiz, para o histórico ficar no git, e o workflow de Release copia a seção da tag para a página do release no GitHub. **Sem a seção, o workflow para no job `notas` e nada é publicado.**

## Antes da tag

1. Só crie ou mova uma tag quando o autor pedir, a cada vez.
2. `main` com o `go vet`, os testes e a CI verdes no commit que vai na tag.
3. Escreva a seção da versão no topo do `CHANGELOG.md`, no formato abaixo, e faça o commit (`docs: notas da versão vX.Y.Z`) e o push **antes** da tag.
4. Confira: `sh scripts/release-notes.sh vX.Y.Z` imprime as notas, sem erro.
5. Versão final em que mudou o que o computador manda ao celular: crie antes `internal/phone/testdata/contrato/vX.Y.Z.json`. Os arquivos das finais já publicadas nunca mudam (doc 06 §52).
6. A página do celular (`internal/phone/web`) só é publicada pelo `main` (`pages.yml`; tag não publica). Se ela mudou, inclusive numa versão de teste, leve-a ao `main`, com o ok do autor, antes da tag: sem isso, o computador não pareia celulares com a página antiga (doc 06 §52).
7. Versão final: confira se a última rc passou no macOS (o status `macOS` no commit dela, ou a issue "macOS: o teste da versão falhou"). O job `macos` do Release repete essa conferência e só avisa, não trava. Sem teste ou com falha, diga ao autor antes da tag; para testar na hora, Actions → macOS → Run workflow (CONTRIBUTING.md, "Teste do macOS").

## Formato (padrão das notas de release do GitHub, em português)

```markdown
## vX.Y.Z — DD/MM/AAAA

### O que mudou

#### Novidades
* **Nome da funcionalidade.** O que a pessoa passa a conseguir fazer, em uma ou duas frases (doc NN §N).

#### Correções
* O que estava errado, dito pelo efeito para quem usa.

#### Atenção ao atualizar
* Só quando houver algo a fazer ou estranhar na atualização.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/vANTERIOR...vX.Y.Z
```

- No arquivo, a versão é `##` e o conteúdo começa em `###`; o script sobe um nível ao publicar, e a página fica com `## O que mudou`, como a do GitHub.
- `vANTERIOR` é a última versão **estável** (sem hífen).
- Omita as subseções vazias. Um item por mudança visível para quem usa; não liste commits de docs, testes ou CI.
- Texto para usuário: português, sem jargão interno (X5, S7, dispositivo, recifrar) e nenhum valor de segredo.
- Pré-lançamento (`vX.Y.Z-rc.N`): use a seção `## vX.Y.Z-rc.N` ou, se ela não existir, a da versão final `## vX.Y.Z`.

## Publicar

```bash
git tag -a vX.Y.Z -m "vX.Y.Z: resumo em uma linha"
git push origin vX.Y.Z
```

Acompanhe o workflow Release até `release success` e confira que o release tem os 20 arquivos (6 `envguard`, 2 `envguardw` do Windows, 6 `envguard-janela` da janela do EnvGuard, `SHA256SUMS`, a assinatura `SHA256SUMS.sig` e os instaladores `install` e `install-rc`, em `.sh` e `.ps1`) e as notas. Sem alguma `envguard-janela` (máquina do job `janela` faltou), o release sai assim mesmo e aquele sistema abre no navegador; rode de novo o job que falhou se der. Se o job `janela` do macOS for cancelado por falta de máquina ("not acquired by Runner"), não é erro do código: rode de novo os jobs que falharam ou, com o OK do autor, recrie a tag no mesmo commit.
