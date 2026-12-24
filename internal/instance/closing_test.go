package instance

import (
	"testing"
	"time"
)

// A home may start while another one waits to close (the CI of the rc.19,
// with -race): WaitClosed waits for the ones open when it was called, and
// never past its time.
func TestWaitClosedWhileOthersStart(t *testing.T) {
	for i := 0; i < 50; i++ {
		end := closingStart()
		done := make(chan struct{})
		go func() { WaitClosed(5 * time.Second); close(done) }()
		go closingStart()()
		end()
		<-done
	}
	end := closingStart()
	defer end()
	start := time.Now()
	WaitClosed(20 * time.Millisecond)
	if d := time.Since(start); d < 20*time.Millisecond || d > 3*time.Second {
		t.Fatalf("esperou %s", d)
	}
}
