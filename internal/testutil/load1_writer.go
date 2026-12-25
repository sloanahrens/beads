package testutil

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Load1Writer appends " load1=<first field>" to each line written to w, the
// field taken from read. A read error or no finite number appends " load1 error=<reason>".
type Load1Writer struct {
	w    io.Writer
	read func() ([]byte, error)
}

func NewLoad1Writer(w io.Writer, read func() ([]byte, error)) *Load1Writer {
	return &Load1Writer{w: w, read: read}
}

// Write returns 0 on a write error: the bytes written to w are not counted against p.
func (l *Load1Writer) Write(p []byte) (int, error) {
	for line := range bytes.Lines(p) {
		body := bytes.TrimSuffix(line, []byte("\n"))
		if _, err := fmt.Fprintf(l.w, "%s%s%s", body, l.suffix(), line[len(body):]); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// suffix never echoes the content into the error: it is captured output.
func (l *Load1Writer) suffix() string {
	b, err := l.read()
	if err != nil {
		return " load1 error=" + err.Error()
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	if v, err := strconv.ParseFloat(first, 64); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return " load1 error=not a number"
	}
	return " load1=" + first
}
