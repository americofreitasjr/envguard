package cli

import (
	"bytes"
	"strings"
	"testing"
)

func helpApp() (*App, *bytes.Buffer, *bytes.Buffer) {
	var out, errb bytes.Buffer
	return &App{Stdout: &out, Stderr: &errb}, &out, &errb
}

// The help lists only the commands that stay in the console (doc 06,
// decision 5); the retired ones keep their own help for two versions.
func TestHelpListaSoOsComandosQueFicam(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		a, out, _ := helpApp()
		if code := a.Main(args); code != 0 {
			t.Fatalf("%v: código %d", args, code)
		}
		for cmd := range commandHelp {
			_, gone := retired[cmd]
			listed := strings.Contains(out.String(), "  "+cmd+" ") || strings.Contains(out.String(), "envguard "+cmd+" ")
			if gone == listed && cmd != "setup" && cmd != "home" {
				t.Errorf("%v: %q listado=%v", args, cmd, listed)
			}
		}
	}
}

func TestHelpDeCadaComando(t *testing.T) {
	for cmd := range commandHelp {
		for _, args := range [][]string{{"help", cmd}, {cmd, "--help"}, {cmd, "-h"}} {
			a, out, _ := helpApp()
			if code := a.Main(args); code != 0 {
				t.Fatalf("%v: código %d", args, code)
			}
			if !strings.Contains(out.String(), "envguard "+cmd) {
				t.Errorf("%v: ajuda sem o uso de %q:\n%s", args, cmd, out.String())
			}
		}
	}
}

func TestHelpComandoDesconhecido(t *testing.T) {
	a, _, errb := helpApp()
	if code := a.Main([]string{"help", "nao-existe"}); code != 2 {
		t.Fatalf("código %d, esperado 2", code)
	}
	if !strings.Contains(errb.String(), "comando desconhecido") {
		t.Errorf("stderr: %s", errb.String())
	}
}

func TestWantsHelpRespeitaSeparador(t *testing.T) {
	casos := map[string]bool{
		"--help":                true,
		"-h":                    true,
		"-f x.enc --help":       true,
		"-- npm test --help":    false,
		"-- node -h":            false,
		"help":                  false, // nome posicional, não opção
		"-f .env.enc -- npm -h": false,
	}
	for in, want := range casos {
		if got := wantsHelp(strings.Fields(in)); got != want {
			t.Errorf("wantsHelp(%q) = %v, esperado %v", in, got, want)
		}
	}
}
