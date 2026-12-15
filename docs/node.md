# EnvGuard com Node.js (npm scripts)

Guia rápido para um projeto Node que hoje lê o `.env`, com NestJS, Express, Next ou o `--env-file` do próprio Node. O objetivo é que `npm run start:dev` peça aprovação e rode com os segredos, sem `.env` em texto puro no disco.

## 1. Uma vez por máquina

```bash
envguard setup        # fora do agente de IA; escolha Google ou app autenticador
```

## 2. Uma vez por projeto

Na raiz do projeto, onde está o `.env`:

```bash
envguard init         # cria .env.enc, apaga o .env, ajusta o .gitignore e instala o hook
git add .env.enc .gitignore
git commit -m "chore: segredos cifrados com EnvGuard"
```

## 3. Ajuste os scripts do `package.json`

Coloque `envguard run --` na frente **dos scripts de desenvolvimento**, chamando a ferramenta direto:

```json
{
  "scripts": {
    "start": "node dist/main.js",
    "start:dev": "envguard run -- nest start --watch",
    "start:debug": "envguard run -- nest start --debug --watch",
    "test:e2e": "envguard run -- jest --config ./test/jest-e2e.json"
  }
}
```

Outros frameworks seguem o mesmo padrão:

| Framework | Script |
|---|---|
| Express / Node puro | `"dev": "envguard run -- node --watch src/server.js"` |
| Next.js | `"dev": "envguard run -- next dev"` |
| Vite | `"dev": "envguard run -- vite"` |
| ts-node-dev / tsx | `"dev": "envguard run -- tsx watch src/index.ts"` |

Agora:

```bash
npm run start:dev                 # abre a aprovação no navegador; aprove e o app sobe
npm run start:dev -- --port 3001  # argumentos extras continuam funcionando
```

**Aprovação:** cada `npm run start:dev` pede uma aprovação. Com `--watch`, os reinícios usam o mesmo processo e não pedem de novo.

## Cuidados

- **Não embrulhe outro `npm run`.** Em `"start:dev": "envguard run -- npm start"`, o npm de dentro consome argumentos como `--port 3001`. Se precisar disso, termine com `--`: `"envguard run -- npm start --"`.
- **Leitura do `.env` no código:** pode continuar como está. `dotenv` e `@nestjs/config` não sobrescrevem variáveis que já estão no ambiente, e sem o arquivo apenas seguem em frente. Já o `node --env-file=.env` falha sem o arquivo; troque por `--env-file-if-exists=.env` (Node 22+) ou remova a opção.
- **Produção e CI:** deixe `start` sem `envguard`. Lá os segredos vêm do ambiente do servidor ou do CI, não do `.env.enc`.
- **Arquivos por ambiente** (`.env.test`, por exemplo): `envguard init .env.test` cria `.env.test.enc`, e o script usa `envguard run -f .env.test.enc -- jest`.
- **Pedidos que você não iniciou:** o agente de IA também usa estes scripts, e cada execução dele abre uma aprovação com o comando em destaque. Se aparecer um pedido que você não esperava, negue.

## Trocar ou adicionar uma variável

```bash
envguard edit                     # editor visual, após aprovação
# ou: cole as variáveis novas num .env e rode
envguard encrypt                  # junta ao .env.enc e apaga o .env
```
