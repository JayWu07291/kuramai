package sqlitecheck

import (
	"context"
	"testing"
)

func TestRun(t *testing.T) {
	out, err := Run(context.Background(), t.TempDir())
	t.Log("\n" + out)
	if err != nil {
		t.Fatal(err)
	}
}
