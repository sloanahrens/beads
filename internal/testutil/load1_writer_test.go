package testutil

import (
	"bytes"
	"errors"
	"testing"
)

func TestLoad1WriterLines(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
		read           func() ([]byte, error)
	}{
		{"value", "dbcount n=3\n", "dbcount n=3 load1=0.52\n", func() ([]byte, error) { return []byte("0.52 0.40 0.31 1/312 4567\n"), nil }},
		{"each line", "a\nb\n", "a load1=1.5\nb load1=1.5\n", func() ([]byte, error) { return []byte("1.5 2 3\n"), nil }},
		{"unreadable", "x\n", "x load1 error=no such file\n", func() ([]byte, error) { return nil, errors.New("no such file") }},
		{"empty", "x\n", "x load1 error=not a number\n", func() ([]byte, error) { return []byte(""), nil }},
		{"no number", "x\n", "x load1 error=not a number\n", func() ([]byte, error) { return []byte("garbage\n"), nil }},
		{"not finite", "x\n", "x load1 error=not a number\n", func() ([]byte, error) { return []byte("NaN 0\n"), nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			n, err := NewLoad1Writer(&buf, tc.read).Write([]byte(tc.in))
			if err != nil || n != len(tc.in) || buf.String() != tc.want {
				t.Fatalf("Write = %d, %v, wrote %q; want %d, nil, %q", n, err, buf.String(), len(tc.in), tc.want)
			}
		})
	}
}

func TestLoad1WriterReturnsWrappedError(t *testing.T) {
	t.Parallel()
	read := func() ([]byte, error) { return []byte("1\n"), nil }
	n, err := NewLoad1Writer(errWriter{}, read).Write([]byte("x\n"))
	if err == nil || err.Error() != "write failed" || n != 0 {
		t.Fatalf("Write = %d, %v; want 0 and the wrapped write error", n, err)
	}
}
