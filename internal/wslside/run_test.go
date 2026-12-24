package wslside

import (
	"context"
	"runtime"
	"slices"
	"testing"
	"time"
)

// The real wsl.exe, where there is a distribution: the script goes by the
// standard input and only the marked lines count.
func TestRunRealWSL(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	list, err := List(ctx, Run)
	if runtime.GOOS != "windows" {
		if err == nil {
			t.Fatal("wsl.exe fora do Windows")
		}
		return
	}
	if err != nil || len(list) == 0 {
		t.Skip("sem WSL: ", err)
	}
	out, err := Script(ctx, Run, list[0], CheckScript("envguard-que-nao-existe", "/nao/existe"))
	if err != nil {
		t.Skip("o WSL não respondeu: ", err)
	}
	if got := Answers(out); !slices.Contains(got, "versao=") || !slices.Contains(got, "git=erro") && !slices.Contains(got, "git=falta") {
		t.Fatalf("resposta: %q", got)
	}
}
