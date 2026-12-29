package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
)

// Ajuda da CLI: printUsage é o resumo (envguard sem argumentos, envguard help)
// e commandHelp o detalhe de cada comando (envguard help <comando>,
// envguard <comando> --help).

const usageText = `EnvGuard — segredos do .env cifrados num cofre local e liberados só com a sua aprovação.

Uso:
  envguard                     abre o EnvGuard (ou a configuração, na primeira vez)
  envguard app [--fechar]      o mesmo; --fechar fecha o EnvGuard aberto
  envguard run [ambiente] -- <cmd>
                              pede aprovação e roda o comando com os segredos
  envguard run <projeto>[/aplicação][:ambiente] -- <cmd>
                              o mesmo, de qualquer pasta, pelo nome do projeto
  envguard init                abre "Proteger uma pasta" no EnvGuard, para a pasta atual
  envguard edit [ambiente]     abre o editor visual dos valores, após aprovação
  envguard ssh [servidor]      conecta num servidor com uma chave do cofre

Repositório e CI:
  check         confere se nenhum segredo em texto puro vai para o git
  hook          instala o hook de pre-commit que roda o check

Outros:
  eventlog      registra o EnvGuard no Event Log (Windows, como administrador)
  version       mostra a versão
  help          mostra esta ajuda, ou a de um comando

Configuração, cofre, outros computadores, recuperação, auditoria, atualização
e desinstalação ficam no EnvGuard (envguard).

Exemplos:
  envguard run dev -- nest start --watch
  envguard run -- npm run start:dev
  envguard run loja:prd -- npm start

eg é um atalho de envguard, quando o instalador achou o nome livre.
Detalhes de um comando: envguard help <comando>
Documentação: https://github.com/americofreitasjr/envguard#readme
`

var commandHelp = map[string]string{
	"setup": `Uso:
  envguard setup

Configura este computador numa página local: escolha como você vai aprovar cada
uso (login Google ou app autenticador do celular). Rode fora do agente de IA,
uma vez por computador. O envguard sozinho faz o mesmo na primeira vez.

As opções antigas do terminal (--email, --client-file, --client-id,
--client-secret, --issuer, --max-auth-age, --allow-missing-auth-time) ainda
funcionam, com aviso, e saem numa próxima versão: configure pela página.
`,
	"init": `Uso:
  envguard init

Abre "Proteger uma pasta" no EnvGuard, para a pasta atual: lá você confere o que
vai mudar e confirma. O ambiente (dev, prd...) se dá depois, em Segredos → Projetos →
Abrir, ou ao enviar arquivos pelo EnvGuard. Os valores vão cifrados para o
cofre local (um repositório git seu) e o .env em texto puro sai da pasta. Nada
do EnvGuard vai para o repositório do projeto. Com o EnvGuard já aberto, ele
abre nessa tela.

Sem .env na pasta, o EnvGuard oferece criar a partir de um modelo (.env.example,
.env.sample, .env.template ou .env.dist); o modelo não é apagado.

As opções antigas do terminal (--yes, --no-cofre, --nome, --recipient, --tag e
o nome do arquivo) ainda funcionam, com aviso, e saem numa próxima versão.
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
  envguard run [ambiente] -- <comando> [argumentos...]
  envguard run <projeto>[/aplicação][:ambiente] -- <comando> [argumentos...]
  envguard run [-f <arquivo.enc>] -- <comando> [argumentos...]

Abre a aprovação na janela do EnvGuard (ou no navegador, se você escolheu
assim em Configuração) com o pedido: comando, arquivo e ambiente, pasta, projeto e
Git. Se você aprovar, decifra os valores só na memória e roda o comando com
eles no ambiente. Cada execução pede aprovação de novo.

O ambiente (dev, prd...) escolhe o arquivo do projeto que tem esse ambiente, seja
qual for o nome dele. Sem ele, usa o ambiente padrão do projeto (EnvGuard: Segredos → Projetos →
Abrir → ⋯ → Usar como ambiente padrão) ou, sem um marcado, o .env.enc. O ambiente
e o -f sempre vencem o padrão. Numa subpasta do projeto, vale o mesmo que na
pasta do projeto. O ambiente
de cada arquivo aparece e se troca no EnvGuard (Projetos).

O nome do projeto funciona em qualquer pasta, também sem pasta cadastrada:
"loja" usa o ambiente padrão da Loja, e "loja:prd", o prd dela. O nome vai em
minúsculas, sem acento, com hífen no lugar do espaço ("Painel Web" é painel-web);
a página do projeto mostra o comando pronto. Se a palavra também é um ambiente
da pasta atual, vale o ambiente; para o projeto, escreva projeto:ambiente.
Num projeto com aplicações, diga também qual: "loja/api:prd".

Opções (antes do --):
  -f <arquivo>     arquivo cifrado pelo nome

Exemplos:
  envguard run dev -- nest start --watch
  envguard run -- npm run start:dev
  envguard run loja:prd -- npm start
  envguard run -f .env.test.enc -- npm test
  envguard run -- npm start -- --port 3001    (o segundo -- passa argumentos ao script)
`,
	"edit": `Uso:
  envguard edit [ambiente | projeto[/aplicação][:ambiente] | arquivo.enc]

Após aprovação, abre um editor visual local para ver e alterar os valores. Ao
salvar, grava o .env.enc cifrado; nada fica em texto puro no disco. Sem ambiente nem
arquivo, abre o mesmo arquivo que envguard run usaria: o padrão do projeto ou
o .env.enc.

Opções:
  -f <arquivo>     arquivo cifrado pelo nome
`,
	"ssh": `Uso:
  envguard ssh
  envguard ssh <servidor>
  envguard ssh <servidor> [--] <comando> [argumentos...]
  envguard ssh --tunel <servidor>

Conecta num servidor cadastrado em EnvGuard → Segredos → Chaves SSH. Cada
conexão pede a sua aprovação, que mostra o servidor, a chave e o comando. A
chave fica no cofre: não vira arquivo nem passa pelo programa que pediu. Sem
servidor, mostra os nomes cadastrados. A saída é a do ssh, com o mesmo código.

O servidor pode ter um caminho (passar por outro servidor) e portas para trazer
a este computador: escolha em Mais opções, no cadastro dele. A conexão sem
comando abre também as portas; com --tunel, abre só as portas, até Ctrl+C.

Precisa do OpenSSH 8.9 ou mais novo. Ainda não serve para git, scp e rsync.

Exemplos:
  envguard ssh servidor-prod
  envguard ssh servidor-prod docker ps
  envguard ssh --tunel banco
`,
	"recipients": `Uso:
  envguard recipients list [-f <arquivo.env.enc>]
  envguard recipients add <age1...> [-f <arquivo> | --cofre | --all <diretório>] [--identity <arquivo>]
  envguard recipients remove <age1...> [-f <arquivo> | --cofre | --all <diretório>] [--identity <arquivo>]

Gerencia as chaves que podem abrir o arquivo (outro computador seu, a chave de
recuperação). add e remove pedem aprovação e cifram de novo os valores.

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
alteração feita pelo EnvGuard vira um commit e, se o cofre estiver conectado a
um repositório privado, é enviada para lá. No projeto, um .env.enc antigo
continua valendo e tem precedência.

  status   estado do cofre: repositório, último commit, alterações não enviadas
           ou feitas fora do EnvGuard
  sync     traz e envia alterações; a mesma variável alterada aqui e no
           repositório para tudo e mostra o conflito, sem escolher por você.
           Depois, --manter aqui ou --manter remote escolhe o lado só dessas
           variáveis
  remote   conecta o cofre a um repositório privado (pede {metodo})
  clone    computador novo: traz o cofre do repositório e mostra como dar acesso
  move     leva o .env.enc do projeto para o cofre e pergunta se pode tirá-lo do projeto
  link     liga um projeto do cofre sem repositório próprio a uma pasta deste computador

O endereço do repositório fica na configuração deste computador e é passado ao
git a cada vez. As credenciais são as do seu git (chave SSH, gerenciador de
credenciais).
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
                    (fica aberta por 30 minutos; Ctrl+C encerra antes)
`,
	"app": `Uso:
  envguard app [--scan <pasta>]...
  envguard app --fechar     (ou envguard --fechar)

Abre o EnvGuard: projetos, cofre, auditoria e configuração. Ele mostra só
nomes e estados, nunca valores; Editar e Baixar uma cópia pedem uma aprovação
própria, que aparece na mesma janela. É o mesmo que envguard sem argumentos.

O EnvGuard abre na janela dele (ou no navegador padrão, se você escolheu
assim em Configuração). Com a janela, no Linux, no WSL e no macOS, o terminal
volta na hora e o EnvGuard fecha quando você fecha a janela; o que ele
escreveria no terminal vai para o arquivo home.log, ao lado da auditoria. No
navegador padrão, ele fica aberto por 30 minutos.

No Windows, o atalho "EnvGuard" do Menu Iniciar abre o EnvGuard sem terminal
(envguardw.exe), e ele também fecha com a janela. O atalho usa o EnvGuard do
Windows: vê os projetos do lado Windows, não os do WSL.

Opções:
  --scan <pasta>    procura arquivos .env.enc nessa pasta (pode repetir); a
                    página também tem um campo para procurar em outra pasta
  --fechar          fecha o EnvGuard aberto, depois de terminar de enviar o cofre
`,
	"config": `Uso:
  envguard config
  envguard config reauth <duração>

Sem argumentos, mostra a configuração deste computador.

reauth define por quanto tempo, depois de aprovar com {metodo}, run e edit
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
	if page, ok := retired[cmd]; ok {
		fmt.Fprintf(w, "Este comando sai do terminal numa próxima versão; use o EnvGuard (envguard) → %s.\n\n", page)
	}
	fmt.Fprint(w, strings.ReplaceAll(text, "{metodo}", a.helpMethod()))
	return true
}

// helpMethod names, in the help, what this computer asks to approve ("o
// código do app", "o login ou a passkey"); before the setup, "a autenticação
// completa". It reads the configuration only: nothing is changed.
func (a *App) helpMethod() string {
	if p := a.devicePath(); p != "" {
		if dev, err := keystore.Load(p); err == nil {
			return release.MethodAsk(dev.Config)
		}
	}
	return "a autenticação completa"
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
