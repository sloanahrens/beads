package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestEnvelope_StoreUnavailableStderr pins what the bd gateway can see. Every
// gastown call runs in machine mode, where a failure's message otherwise lives
// only inside the stdout envelope, and the gateway records just bd's stderr.
// A store outage must name its cause there; any other kind must not.
func TestEnvelope_StoreUnavailableStderr(t *testing.T) {
	t.Run("names the cause on stderr and keeps the envelope on stdout", func(t *testing.T) {
		env, stdout, stderr, code := runMachine(t, func() error {
			return failKind(kindStoreUnavailable, "failed to open database: %v", errors.New("dial tcp 127.0.0.1:3307: i/o timeout"))
		})
		if code != 25 {
			t.Fatalf("exit = %d, want 25", code)
		}
		if env.Error == nil || env.Error.Kind != "store_unavailable" || !strings.Contains(env.Error.Message, "i/o timeout") {
			t.Fatalf("envelope error = %+v", env.Error)
		}
		if strings.Count(stdout, "schema_version") != 1 {
			t.Fatalf("stdout is not one envelope:\n%s", stdout)
		}
		if want := "Error: failed to open database: dial tcp 127.0.0.1:3307: i/o timeout\n"; stderr != want {
			t.Fatalf("stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("another kind writes nothing new to stderr", func(t *testing.T) {
		_, _, stderr, code := runMachine(t, func() error {
			return failKind(kindNotFound, "issue %s not found", "bd-9")
		})
		if code != 20 {
			t.Fatalf("exit = %d, want 20", code)
		}
		if stderr != "" {
			t.Fatalf("stderr = %q, want empty", stderr)
		}
	})

	t.Run("the Error line follows captured prose", func(t *testing.T) {
		_, _, stderr, _ := runMachine(t, func() error {
			fmt.Println("retrying connection")
			return failKind(kindStoreUnavailable, "database unavailable")
		})
		if want := "retrying connection\nError: database unavailable\n"; stderr != want {
			t.Fatalf("stderr = %q, want %q", stderr, want)
		}
	})
}
