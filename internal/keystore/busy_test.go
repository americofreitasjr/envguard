package keystore

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// T418: the file in use for a moment, by another EnvGuard, is tried again;
// any other error is returned at once.
func TestT418BusyFileTriedAgain(t *testing.T) {
	inUseNow := errors.New("em uso")
	origBusy, origRead, origRename := busy, readFile, rename
	t.Cleanup(func() { busy, readFile, rename = origBusy, origRead, origRename })
	busy = func(err error) bool { return errors.Is(err, inUseNow) }
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{})
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	reads, swaps := 0, 0
	readFile = func(p string) ([]byte, error) {
		if reads++; reads < 3 {
			return nil, inUseNow
		}
		return os.ReadFile(p)
	}
	rename = func(from, to string) error {
		if swaps++; swaps < 3 {
			return inUseNow
		}
		return os.Rename(from, to)
	}
	if _, err := Load(path); err != nil || reads != 3 {
		t.Fatalf("Load: %v, %d leituras", err, reads)
	}
	if err := Update(path, d); err != nil || swaps != 3 {
		t.Fatalf("Update: %v, %d trocas", err, swaps)
	}
	// A busy computer: 7 tries were not enough on the Windows of the CI.
	swaps = -17
	if err := Update(path, d); err != nil || swaps != 3 {
		t.Fatalf("Update com 20 trocas em uso: %v, %d trocas", err, swaps)
	}
	other := errors.New("outra falha")
	reads = 0
	readFile = func(string) ([]byte, error) { reads++; return nil, other }
	if _, err := Load(path); !errors.Is(err, other) || reads != 1 {
		t.Fatalf("outra falha: %v, %d leituras", err, reads)
	}
}

// T418: with the real file system, reading while another writes never fails.
// On Windows it did.
func TestT418ReadDuringSwap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{})
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := Load(path); err != nil {
					t.Errorf("ler durante a troca: %v", err)
					return
				}
				time.Sleep(time.Millisecond) // no real reader opens it nonstop
			}
		}()
	}
	for range 60 {
		if err := Update(path, d); err != nil {
			t.Errorf("trocar durante a leitura: %v", err)
			break
		}
	}
	close(stop)
	wg.Wait()
}
