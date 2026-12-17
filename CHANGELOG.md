# Notas de versão

Cada versão publicada tem aqui a sua seção, no formato das notas de release do GitHub. O workflow de Release copia a seção da tag para a página do release e **não publica** se ela faltar. Como escrever: `.claude/skills/release/SKILL.md`.

## v0.4.1 — 17/12/2026

### O que mudou

#### Correções
* **Dar acesso a outro computador.** O acesso não chegava ao repositório quando o computador novo tinha sido configurado com a home do outro aberta; agora as mudanças são juntadas e enviadas, e o computador novo só precisa sincronizar.
* **Chave de recuperação no segundo computador.** A configuração com "Já uso o EnvGuard em outro computador" criava uma chave de recuperação que não abria nada. Agora a chave de recuperação é uma só para o cofre, a do primeiro computador, e o computador novo passa a usá-la ao receber o acesso.
* **"Sem nome" na lista de computadores.** A chave de recuperação aparecia no computador novo como um computador sem nome, com o botão "Tirar acesso". Ela não aparece mais na lista.
* **Aprovação da nova chave de recuperação.** "Criar outra" mostrava a aprovação de "Dar acesso ao cofre para outro computador". Agora a aprovação diz "Trocar a chave de recuperação".

#### Atenção ao atualizar
* Se você já configurou um segundo computador, atualize os dois e, no primeiro, abra a home (`envguard`): o cofre passa a registrar a chave de recuperação, e o segundo computador a adota ao sincronizar. A chave de recuperação criada no segundo computador pode ser apagada.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.4.0...v0.4.1

## v0.4.0 — 16/12/2026

### O que mudou

#### Novidades
* **Excluir arquivos protegidos pela home.** "Excluir…" na linha de um arquivo, num botão do topo para vários (nada vem marcado; para mais de um, digite "excluir N") e em "A organizar". Uma aprovação no navegador vale para o lote. Do cofre, os arquivos saem com um commit e as versões anteriores ficam no histórico; da pasta do projeto, o aviso diz quando o arquivo não está no git e não volta. Para reimportar, use *Enviar arquivos* (doc 06 §16).

#### Correções
* Depois de atualizar pela home, ela reabre na versão nova, e não mais no `envguard.old`.
* "Remover do cofre" não abre mais "Escolher a pasta" para uma entrada que tem remote.
* No macOS e no Windows, arquivos excluídos e arquivos que saem de "A organizar" agora entram no commit do cofre.

#### Atenção ao atualizar
* Vindo da 0.3.0, a home pode reabrir no `envguard.old` uma última vez (a correção vale a partir desta versão). Feche a home e abra `envguard` de novo.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.3.0...v0.4.0

## v0.3.0 — 16/12/2026

### O que mudou

#### Novidades
* **Tags de ambiente.** Cada arquivo protegido tem uma tag (`dev`, `prd`…), sugerida pelo nome e editável. `envguard run dev -- <comando>` e `envguard edit dev` escolhem o arquivo pela tag.
* **"A organizar".** Os arquivos enviados pela home são cifrados na hora e ficam em "A organizar" até você ligá-los a um projeto; dá para trocar a tag pela home (doc 06 §15).

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.2.1...v0.3.0

## v0.2.1 — 16/12/2026

### O que mudou

#### Correções
* O envio pela home não repete destinos, o índice não mostra órfãos por padrão e modelos `.env.example` são aceitos.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.2.0...v0.2.1

## v0.2.0 — 16/12/2026

### O que mudou

#### Novidades
* **Cofre local** (doc 05): os arquivos cifrados ficam num repositório git do usuário, com commit automático e acesso para outros computadores pela home.
* **Home como lugar único de configuração** (doc 06): `envguard` abre a home ou o setup; Projetos, Cofre, Auditoria e Configuração.
* **Enviar arquivos `.env` pelo navegador**, um ou vários.
* **Atualização assinada e desinstalação pela home.**
* Exportação pela home e pelo editor, janela opcional sem reautenticação e chave de recuperação no setup.

#### Correções
* Caminhos do cofre no macOS e no Windows, e a auditoria abre dentro da home.

**Histórico completo**: https://github.com/americofreitasjr/envguard/compare/v0.1.3...v0.2.0
