package main

import (
	"strings"
	"testing"
)

func TestInitReadmeNamesNoInstallScript(t *testing.T) {
	t.Parallel()
	if strings.Contains(BeadsReadmeTemplate, "raw.githubusercontent.com") {
		t.Fatalf("BeadsReadmeTemplate must not point at an upstream install script")
	}
}
