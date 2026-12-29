package lockfile

import (
	"errors"
	"io/fs"
	"testing"
)

func TestRenameReplacing(t *testing.T) {
	calls := 0
	busyTwice := func(string, string) error {
		if calls++; calls < 3 {
			return fs.ErrPermission
		}
		return nil
	}
	if err := renameReplacing("a", "b", busyTwice); err != nil || calls != 3 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
	other := errors.New("other")
	calls = 0
	if err := renameReplacing("a", "b", func(string, string) error { calls++; return other }); !errors.Is(err, other) || calls != 1 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
}
