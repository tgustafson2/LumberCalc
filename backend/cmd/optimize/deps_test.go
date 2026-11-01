package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCommandDoesNotImportStore(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "internal/store") || strings.Contains(line, "jackc/pgx") {
			t.Fatalf("dependency %s", line)
		}
	}
}
