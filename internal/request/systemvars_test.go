package request

import (
	"reflect"
	"runtime"
	"testing"
)

// T213 (doc 06 §37): the names that replace a variable of the system.
func TestT213SystemVarNames(t *testing.T) {
	got := SystemVarNames([]string{"DB_URL", "PATH", "NODE_OPTIONS", "LD_PRELOAD", "DYLD_LIBRARY_PATH", "API_PATH", "HOMEPAGE", "Path"})
	want := []string{"PATH", "NODE_OPTIONS", "LD_PRELOAD", "DYLD_LIBRARY_PATH"}
	if runtime.GOOS == "windows" {
		want = append(want, "Path")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SystemVarNames = %v, quero %v", got, want)
	}
	if SystemVarNames([]string{"DB_URL", "API_KEY"}) != nil {
		t.Fatal("arquivo comum com variável do sistema")
	}
}
