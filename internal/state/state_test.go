package state_test

import (
	"testing"

	"github.com/j0keri-sec/ICP_Query/internal/state"
)

func TestProgressPct(t *testing.T) {
	empty := &state.BatchTask{Total: 0}
	if got := empty.ProgressPct(); got != 0 {
		t.Fatalf("empty ProgressPct() = %d, want 0", got)
	}
	half := &state.BatchTask{Total: 2}
	half.Current.Store(1)
	if got := half.ProgressPct(); got != 50 {
		t.Fatalf("half ProgressPct() = %d, want 50", got)
	}
}
