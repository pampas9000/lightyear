package handlers

import (
	"os/exec"
	"strings"
	"testing"
)

// The console handlers share error mapping with /v1 through package apierr,
// not by importing /v1: that would let /v1's representations leak into /api.
func TestHandlersDoNotDependOnV1(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not in PATH")
	}
	out, err := exec.Command(gobin, "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasSuffix(dep, "/internal/api/v1") {
			t.Fatalf("handlers depends on %s", dep)
		}
	}
}
