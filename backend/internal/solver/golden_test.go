package solver_test

import (
	"path/filepath"
	"testing"

	"lumbercalc/backend/internal/cutlist"
)

func TestOptimizeFixtures(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "optimize")
	if err := cutlist.Check(dir); err != nil {
		t.Fatal(err)
	}
}
