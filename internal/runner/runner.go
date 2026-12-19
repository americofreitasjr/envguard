// Package runner starts the approved command with the decrypted variables.
package runner

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// MergeEnv returns base with vars added; vars override existing keys
// (case-insensitively on Windows).
func MergeEnv(base []string, vars []envfile.KV) []string {
	canonical := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	type entry struct{ key, value string }
	entries := make([]entry, 0, len(base)+len(vars))
	index := map[string]int{}
	put := func(k, v string) {
		ck := canonical(k)
		if i, ok := index[ck]; ok {
			entries[i].value = v
			return
		}
		index[ck] = len(entries)
		entries = append(entries, entry{k, v})
	}
	for _, s := range base {
		k, v, _ := strings.Cut(s, "=")
		put(k, v)
	}
	for _, kv := range vars {
		put(kv.Key, kv.Value)
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.key + "=" + e.value
	}
	return out
}

// Find checks, before any approval, that the command exists: a name that is
// not on the PATH (or a path that does not run) would only fail after the
// approval. The error is for people, in Portuguese.
func Find(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("comando não encontrado: %s", name)
	}
	return nil
}
