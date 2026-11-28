package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

// oneEnvelopeDoc fails unless stdout holds exactly one JSON document.
func oneEnvelopeDoc(t *testing.T, stdout string) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout holds more than one JSON document (err=%v)\n%s", err, stdout)
	}
}

// TestEnvelope_StoreUnavailableStderr pins what the bd gateway can see: every
// gastown call runs in machine mode, the message lives only in the stdout envelope,
// and the gateway records just bd's first stderr line. A store outage must name
// its cause there as one line; any other kind writes nothing new.
func TestEnvelope_StoreUnavailableStderr(t *testing.T) {
	unreachable := "Dolt server unreachable at 127.0.0.1:3307: dial tcp: i/o timeout\n\nCheck logs: /var/log/dolt.log"
	cases := []struct {
		name, printed, format string
		args                  []any
		kind                  errorKind
		wantKind, wantMsg     string
		wantCode              int
		wantStderr            string
	}{
		{"store outage names its cause on stderr", "", "failed to open database: dial tcp 127.0.0.1:3307: i/o timeout",
			nil, kindStoreUnavailable, "store_unavailable", "failed to open database: dial tcp 127.0.0.1:3307: i/o timeout", 25,
			"Error: failed to open database: dial tcp 127.0.0.1:3307: i/o timeout\n"},
		{"another kind writes nothing new to stderr", "", "issue %s not found",
			[]any{"bd-9"}, kindNotFound, "not_found", "issue bd-9 not found", 20, ""},
		{"a multi-line message is one Error line, envelope unchanged", "", "%s",
			[]any{unreachable}, kindStoreUnavailable, "store_unavailable", unreachable, 25,
			"Error: Dolt server unreachable at 127.0.0.1:3307: dial tcp: i/o timeout Check logs: /var/log/dolt.log\n"},
		{"prose without a trailing newline gets one", "retrying connection", "database unavailable",
			nil, kindStoreUnavailable, "store_unavailable", "database unavailable", 25,
			"retrying connection\nError: database unavailable\n"},
		{"prose with a trailing newline gets no extra blank line", "retrying connection\n", "database unavailable",
			nil, kindStoreUnavailable, "store_unavailable", "database unavailable", 25,
			"retrying connection\nError: database unavailable\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, stdout, stderr, code := runMachine(t, func() error {
				fmt.Print(tc.printed)
				return failKind(tc.kind, tc.format, tc.args...)
			})
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d", code, tc.wantCode)
			}
			oneEnvelopeDoc(t, stdout)
			if env.Error == nil || env.Error.Kind != tc.wantKind || env.Error.Message != tc.wantMsg {
				t.Fatalf("envelope error = %+v", env.Error)
			}
			if stderr != tc.wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr, tc.wantStderr)
			}
		})
	}
}
