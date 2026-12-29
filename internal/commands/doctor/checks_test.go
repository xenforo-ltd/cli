package doctor

import (
	"context"
	"testing"
)

func TestCheckGitWarnsWhenMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	d := newDoctor()
	d.checkGit(context.Background())

	if len(d.results) != 1 {
		t.Fatalf("checkGit recorded %d results, want 1", len(d.results))
	}

	if got := d.results[0].status; got != statusWarning {
		t.Fatalf("checkGit status = %v, want statusWarning", got)
	}
}
