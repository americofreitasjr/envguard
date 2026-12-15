package cli

import (
	"fmt"
	"io"
	"strings"
)

// Ajuda da CLI: printUsage é o resumo (envguard sem argumentos, envguard help)
// e commandHelp o detalhe de cada comando (envguard help <comando>,
// envguard <comando> --help).

const usageText = `EnvGuard — segredos do .env cifrados num cofre local e liberados só com a sua aprovação.

Uso: envguard <comando> [opções]

Primeiros passos:
  setup         configura este computador pelo navegador (uma vez por máquina, fora do agente de IA)
  init          cifra o .env no cofre e remove o .env em texto puro
  run           pede aprovação no navegador e roda um comando com os segredos

Dia a dia:
  edit          abre o editor visual dos valores, após aprovação
  encrypt       junta ao .env.enc as variáveis novas ou alteradas de um .env
  home          página no navegador com os projetos, a auditoria e a configuração
  log           mostra as operações registradas na auditoria (--web abre no navegador)
  config        mostra a configuração; muda o intervalo sem reautenticação
  vault         cofre: estado, sincronização, remote, clone, migração

Dispositivos e recuperação:
  recipients    lista, adiciona ou remove as chaves que decifram (seus computadores)
  recovery      cria a chave de recuperação offline

Repositório:
  check         confere se nenhum segredo em texto puro vai para o git
  hook          instala o hook de pre-commit que roda o check

Outros:
  eventlog      registra o EnvGuard no Event Log (Windows, como administrador)
  version       mostra a versão e se o login Google oficial está incluído
  help          mostra esta ajuda, ou a de um comando

Exemplos:
  envguard setup
  envguard init
  envguard run -- npm run start:dev
  envguard run -f .env.test.enc -- npm test

Detalhes de um comando: envguard help <comando>  ou  envguard <comando> --help
Documentação: https://github.com/americofreitasjr/envguard#readme
`

var commandHelp = map[string]string{
	"setup": `Uso:
  envguard setup
  envguard setup --email <e-mail> [--client-file <arquivo> | --client-id <id> --client-secret <segredo>] [opções]

Configura este computador. Sem opções, abre uma página local no navegador para
escolher como você vai aprovar cada uso: login Google ou app autenticador do
celular. Rode fora do agente de IA, uma vez por máquina.

Opções (configuração pelo terminal, com um cliente OAuth próprio):
  --email <e-mail>              e-mail autorizado a aprovar (pode repetir)
  --client-file <arquivo>       JSON do cliente OAuth baixado do Google Cloud
  --client-id <id>              client_id OAuth (alternativa ao --client-file)
  --client-secret <segredo>     client_secret OAuth (junto com --client-id)
  --issuer <url>                emissor OIDC (padrão: https://accounts.google.com)
  --max-auth-age <segundos>     idade máxima do login aceito (padrão: 300)
  --allow-missing-auth-time     aceita token sem auth_time (não recomendado)
`,
	"init": `Uso:
  envguard init [--yes] [--no-cofre] [--nome <nome>] [--recipient <age1...>] [arquivo]

Cifra cada valor do .env (ou do arquivo indicado) num .env.enc no cofre local
(um repositório git seu, com commit automático) e pergunta se pode remover o
arquivo em texto puro. Nada do EnvGuard vai para o repositório do projeto. O
lugar no cofre vem do remote git do projeto (host/dono/repo); sem remote, de
local/<nome>, ligado a esta pasta. Também põe o .env no .gitignore e, num
repositório git, instala o hook de pre-commit (envguard check) se ainda não houver um.

Opções (antes do nome do arquivo):
  --yes                    remove o texto puro sem perguntar
  --no-cofre               grava o .env.enc no projeto (modelo antigo)
  --nome <nome>            nome no cofre de um projeto sem remote (padrão: nome da pasta)
  --recipient <age1...>    outra chave age que também poderá decifrar (pode repetir)

Exemplos:
  envguard init
  envguard init --yes .env.test

Sem .env na pasta, o init procura um modelo (.env.example, .env.sample,
.env.template ou .env.dist), pergunta e cria o .env.enc a partir dele; o modelo
não é apagado (--yes confirma sem perguntar). Depois, troque os valores de exemplo
com envguard edit.
`,
	"encrypt": `Uso:
  envguard encrypt [--yes] [-f <destino>] [arquivo]

Junta ao .env.enc existente as variáveis de um .env em texto puro (padrão: .env):
as novas são adicionadas e as que já existem têm o valor trocado, cifradas para
os mesmos destinatários do arquivo. Depois pergunta se pode remover o texto puro.
Para criar o
.env.enc pela primeira vez, use envguard init.

Opções (antes do nome do arquivo):
  --yes            remove o texto puro sem perguntar
  -f <destino>     arquivo .env.enc de destino (padrão: nome do arquivo + .enc)
`,
	"run": `Uso:
  envguard run [-f <arquivo.env.enc>] -- <comando> [argumentos...]

Abre a aprovação no navegador com o pedido (comando, pasta, projeto, Git). Se
você aprovar, decifra os valores só na memória e roda o comando com eles no
ambiente. Cada execução pede aprovação de novo.

Opções (antes do --):
  -f <arquivo>     arquivo cifrado (padrão: .env.enc)

Exemplos:
  envguard run -- npm run start:dev
  envguard run -f .env.test.enc -- npm test
  envguard run -- npm start -- --port 3001    (o segundo -- passa argumentos ao script)
`,
	"edit": `Uso:
  envguard edit [-f <arquivo.env.enc>] [arquivo.env.enc]

Após aprovação, abre um editor visual local para ver e alterar os valores. Ao
salvar, grava o .env.enc cifrado; nada fica em texto puro no disco.

Opções:
  -f <arquivo>     arquivo cifrado (padrão: .env.enc)
`,
	"recipients": `Uso:
  envguard recipients list [-f <arquivo.env.enc>]
  envguard recipients add <age1...> [-f <arquivo> | --cofre | --all <diretório>] [--identity <arquivo>]
  envguard recipients remove <age1...> [-f <arquivo> | --cofre | --all <diretório>] [--identity <arquivo>]

Gerencia as chaves age que podem decifrar o arquivo (outro computador seu, a
chave de recuperação). add e remove pedem aprovação e cifram de novo os valores.

Opções:
  -f <arquivo>           arquivo cifrado (padrão: .env.enc)
  --cofre                aplica a todos os arquivos do cofre (um commit só)
  --all <diretório>      aplica a todos os .env.enc e .env.*.enc sob o diretório
  --identity <arquivo>   identidade age para decifrar (por exemplo, a chave de recuperação)
`,
	"vault": `Uso:
  envguard vault [status]
  envguard vault sync [--manter aqui|remote]
  envguard vault remote <url>
  envguard vault clone <url>
  envguard vault move [--yes] [arquivo.env.enc]
  envguard vault link local/<nome> [pasta]

O cofre é um repositório git deste computador com os seus .env.enc. Cada
alteração feita pelo EnvGuard vira um commit e, se houver remote, um push. No
projeto, um .env.enc antigo continua valendo e tem precedência.

  status   local, remote, último commit, alterações não enviadas ou feitas fora do EnvGuard
  sync     traz e envia alterações; a mesma variável alterada aqui e no remote
           para tudo e mostra o conflito, sem escolher por você. Depois,
           --manter aqui ou --manter remote escolhe o lado só dessas variáveis
  remote   grava o endereço do repositório privado (pede login ou código)
  clone    computador novo: clona o cofre do remote e mostra como dar acesso
  move     leva o .env.enc do projeto para o cofre e pergunta se pode tirá-lo do projeto
  link     liga uma entrada local/<nome> (projeto sem remote) a uma pasta desta máquina

O endereço do remote fica na configuração deste computador e é passado ao git a cada
vez; trocar o remote no .git/config do cofre não desvia o envio. As credenciais
são as do seu git (chave SSH, credential helper).
`,
	"recovery": `Uso:
  envguard recovery create --out <arquivo> [--force]

Cria uma chave de recuperação offline. Os próximos envguard init já a incluem;
para projetos existentes, use envguard recipients add com a chave pública
mostrada. Guarde o arquivo fora do computador (pendrive, gerenciador de senhas)
e apague-o daqui.

Opções:
  --out <arquivo>   onde gravar a chave
  --force           substitui a chave de recuperação já configurada
`,
	"check": `Uso:
  envguard check [arquivos...]

Confere os .env.enc (padrão: .env.enc e .env.*.enc da pasta atual): todos os
valores cifrados, arquivo não ignorado pelo git e nenhum .env em texto puro
versionado. Avisa se houver .env em texto puro na pasta. Retorna erro se achar
problema.
`,
	"hook": `Uso:
  envguard hook install [--force]

Instala um hook de pre-commit no repositório atual que roda envguard check.

Opções:
  --force   substitui um hook de pre-commit já existente
`,
	"log": `Uso:
  envguard log [--verify] [-n <quantidade>]
  envguard log --web

Mostra as últimas operações da auditoria (pedidos, aprovações, negações).

Opções:
  --verify          confere a integridade da cadeia de auditoria
  -n <quantidade>   quantos eventos mostrar (padrão: 20)
  --web             abre uma página local, só de leitura, com busca e filtros
                    (fica no ar por 30 minutos; Ctrl+C encerra antes)
`,
	"home": `Uso:
  envguard home [--scan <pasta>]...

Abre a home do EnvGuard numa página local: estado deste computador, índice dos
projetos com .env.enc, auditoria, recuperação, recipients e configuração. O índice
vem da auditoria e das pastas varridas; é montado a cada abertura e mostra só nomes
e estados, nunca valores. Nada é decifrado pela home: "Abrir no editor" e "Baixar
zip…" abrem uma aprovação própria. A exportação sempre pede login ou código e deixa
escolher o formato: cifrado com senha (padrão) ou texto puro.

No Windows, o instalador cria o atalho "EnvGuard" no Menu Iniciar, que roda este
comando numa janela do terminal (fechar a janela encerra a home). O atalho usa o
EnvGuard do Windows: vê a auditoria e os projetos do lado Windows, não os do WSL.

Opções:
  --scan <pasta>    procura arquivos .env.enc nessa pasta (pode repetir); a página
                    também tem um campo para varrer outra pasta
                    (fica no ar por 30 minutos; Ctrl+C encerra antes)
`,
	"config": `Uso:
  envguard config
  envguard config reauth <duração>

Sem argumentos, mostra a configuração deste computador.

reauth define por quanto tempo, depois de um login ou código do app, run e edit
pedem só o clique em Autorizar, sem nova autenticação. O padrão é 0: a
autenticação é pedida a cada solicitação. Mudar o valor pede autenticação
completa. Máximo: 12h.

Duração: 0, minutos (15) ou com unidade (30m, 1h, 8h).

Exemplos:
  envguard config reauth 15m
  envguard config reauth 0
`,
	"eventlog": `Uso:
  envguard eventlog install

Registra o EnvGuard como fonte no Event Log do Windows, para que as operações
apareçam também lá. Rode em um terminal como administrador.
`,
	"version": `Uso:
  envguard version

Mostra a versão e se o login Google oficial está incluído neste binário.
`,
	"help": `Uso:
  envguard help [comando]

Mostra a ajuda geral, ou a de um comando.
`,
}

func (a *App) printUsage(w io.Writer) {
	fmt.Fprint(w, usageText)
}

// printCommandHelp escreve a ajuda de um comando e diz se ele existe.
func (a *App) printCommandHelp(w io.Writer, cmd string) bool {
	text, ok := commandHelp[cmd]
	if !ok {
		return false
	}
	fmt.Fprint(w, text)
	return true
}

// wantsHelp diz se os argumentos de um comando pedem ajuda. Só olha antes de
// um "--", para que "envguard run -- comando --help" chegue ao comando.
func wantsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		switch strings.TrimLeft(arg, "-") {
		case "h", "help":
			if strings.HasPrefix(arg, "-") {
				return true
			}
		}
	}
	return false
}
