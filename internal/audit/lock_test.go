package audit

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

const helperEnv = "ENVGUARD_AUDIT_TEST_HELPER"

// TestHelperAppendProcess is not a test by itself: TestAppendManyProcesses
// runs the test binary again with helperEnv set, as if it were another
// EnvGuard process (the home and `envguard run` at the same time).
func TestHelperAppendProcess(t *testing.T) {
	path := os.Getenv(helperEnv)
	if path == "" {
		t.Skip("só roda chamado por TestAppendManyProcesses")
	}
	n, err := strconv.Atoi(os.Getenv(helperEnv + "_N"))
	if err != nil {
		t.Fatal(err)
	}
	// Wait for the start signal, so the processes write together.
	for {
		if _, err := os.Stat(path + ".go"); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	id := os.Getenv(helperEnv + "_ID")
	for i := 0; i < n; i++ {
		if err := Open(path).Append("requested", fmt.Sprintf("p%s-%d", id, i), map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppendManyProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("processos de verdade")
	}
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	const procs, each = 4, 40
	cmds := make([]*exec.Cmd, procs)
	outs := make([][]byte, procs)
	var wg sync.WaitGroup
	for p := 0; p < procs; p++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperAppendProcess$", "-test.count=1")
		cmd.Env = append(os.Environ(),
			helperEnv+"="+path,
			helperEnv+"_N="+strconv.Itoa(each),
			helperEnv+"_ID="+strconv.Itoa(p))
		cmds[p] = cmd
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			outs[p], _ = cmds[p].CombinedOutput()
		}(p)
	}
	time.Sleep(200 * time.Millisecond)
	if err := os.WriteFile(path+".go", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	for p, cmd := range cmds {
		if !cmd.ProcessState.Success() {
			t.Fatalf("processo %d falhou: %s", p, outs[p])
		}
	}
	verifyOK(t, path, procs*each)
}

// Another process (here another handle) holding the lock longer than lockWait: Append gives up
// with ErrBusy and writes nothing.
func TestAppendWaitsForLockThenGivesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	if err := Open(path).Append("requested", "r0", nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if busy, err := tryLock(f); err != nil || busy {
		t.Fatalf("tryLock = %v, %v", busy, err)
	}
	old := lockWait
	lockWait = 50 * time.Millisecond
	defer func() { lockWait = old }()
	start := time.Now()
	err = Open(path).Append("requested", "r1", nil)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("Append com a trava presa = %v, quero ErrBusy", err)
	}
	if time.Since(start) < lockWait {
		t.Fatal("Append não esperou a trava")
	}
	verifyOK(t, path, 1)

	// Released by the other one: the next Append writes after a short wait.
	lockWait = 5 * time.Second
	done := make(chan error, 1)
	go func() { done <- Open(path).Append("requested", "r2", nil) }()
	time.Sleep(30 * time.Millisecond)
	if err := unlock(f); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	verifyOK(t, path, 2)
}

// The lock lives in the audit file itself: the folder keeps only audit.jsonl,
// so the uninstall can remove the folder.
func TestAppendLeavesOnlyTheAuditFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	for i := 0; i < 3; i++ {
		if err := Open(path).Append("requested", "r", nil); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "audit.jsonl" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("arquivos na pasta: %v", names)
	}
}
