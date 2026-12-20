package cli

import (
	"testing"
	"time"
)

// T202 (doc 06 §35.2): while this computer does not read the vault, the git
// queue syncs every 5 seconds, for up to 10 minutes.
func TestT202AccessTimes(t *testing.T) {
	if accessPoll != 5*time.Second || accessLimit != 10*time.Minute {
		t.Fatalf("espera a cada %v por até %v; a spec diz 5 s por até 10 min", accessPoll, accessLimit)
	}
}
