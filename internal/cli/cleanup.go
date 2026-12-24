package cli

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"unicode/utf16"

	"github.com/americofreitasjr/envguard/internal/winmode"
)

// Cleanup after Desinstalar on Windows (doc 06 §48.3). A program and the
// folder of a window that are in use cannot be deleted: one hidden process
// waits for EnvGuard to close and then deletes a ready list, item by item,
// trying for up to 5 minutes. It never looks for files by itself.

// cleanup is that list.
type cleanup struct {
	Files []string `json:"files"`
	Dirs  []string `json:"dirs"`  // with what is inside
	Empty []string `json:"empty"` // only if nothing is left in them
}

func (c *cleanup) pending() bool { return len(c.Files)+len(c.Dirs) > 0 }

// startCleanup is replaced in tests.
var startCleanup = runCleanup

func runCleanup(c cleanup) error {
	script, err := cleanupScript(c, os.Getpid(), 300)
	if err != nil {
		return err
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePowerShell(script))
	cmd.Dir = os.TempDir() // never inside a folder it deletes
	winmode.HideConsole(cmd)
	return cmd.Start()
}

// cleanupScript waits for pid (at most an hour) and deletes the list, trying
// for up to limit seconds. The paths go as base64 of JSON, so that no quote,
// space or accent of a name is ever read as a command. Each item leaves the
// list once gone: a new installation in the same folder is not touched.
// [IO.Directory]::Delete does not follow links.
func cleanupScript(c cleanup, pid, limit int) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`$ErrorActionPreference='SilentlyContinue'
$l=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))|ConvertFrom-Json
Wait-Process -Id %d -Timeout 3600
$fim=(Get-Date).AddSeconds(%d)
$arquivos=@($l.files|Where-Object{$_});$pastas=@($l.dirs|Where-Object{$_})
while($true){
$arquivos=@($arquivos|Where-Object{try{[IO.File]::Delete($_)}catch{};[IO.File]::Exists($_)})
$pastas=@($pastas|Where-Object{if([IO.Directory]::Exists($_)){try{[IO.Directory]::Delete($_,$true)}catch{}};[IO.Directory]::Exists($_)})
if(($arquivos.Count+$pastas.Count) -eq 0 -or (Get-Date) -ge $fim){break}
Start-Sleep -Milliseconds 500
}
foreach($p in @($l.empty|Where-Object{$_})){try{[IO.Directory]::Delete($p)}catch{}}
`, base64.StdEncoding.EncodeToString(data), pid, limit), nil
}

func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}
