package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSummaryOfCutPackage(t *testing.T) {
	t.Parallel()
	stream := strings.Join([]string{
		`{"Action":"pass","Package":"example/passed","Elapsed":9.5}`,
		`{"Action":"run","Package":"example/cut","Test":"TestQuick"}`,
		`{"Action":"run","Package":"example/cut","Test":"TestQuick"}`,
		`{"Action":"pass","Package":"example/cut","Test":"TestQuick","Elapsed":0.25}`,
		`{"Action":"run","Package":"example/cut","Test":"TestSlow"}`,
		`{"Action":"pass","Package":"example/cut","Test":"TestSlow/sub","Elapsed":30}`,
		`this line is not JSON`,
		`{"Action":"pass","Package":"example/cut","Test":"TestSlow","Elapsed":12.5}`,
		`{"Action":"output","Package":"example/cut","Output":"panic: test timed out after 20m0s\n"}`,
	}, "\n") + "\n"
	var out strings.Builder
	if err := summarize(strings.NewReader(stream), &out); err != nil {
		t.Fatal(err)
	}
	want := "example/cut (did not finish): 2 finished top-level tests, 12.750s total\n" +
		"    12.500s TestSlow\n" +
		"     0.250s TestQuick\n"
	if got := out.String(); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}

func TestSummaryKeepsFortySlowest(t *testing.T) {
	t.Parallel()
	var stream strings.Builder
	for i := 1; i <= 45; i++ {
		fmt.Fprintf(&stream, `{"Action":"pass","Package":"example/many","Test":"Test%d","Elapsed":%d}`+"\n", i, i)
	}
	stream.WriteString(`{"Action":"fail","Package":"example/many"}` + "\n")
	var out strings.Builder
	if err := summarize(strings.NewReader(stream.String()), &out); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(got) != 1+slowestCount {
		t.Fatalf("got %d lines, want header plus %d", len(got), slowestCount)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 45.0, "Test45"); got[1] != want {
		t.Errorf("first row = %q, want %q", got[1], want)
	}
	if want := fmt.Sprintf("  %8.3fs %s", 6.0, "Test6"); got[len(got)-1] != want {
		t.Errorf("last row = %q, want %q", got[len(got)-1], want)
	}
}

func TestSummaryReadErrorIsReturned(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	if err := summarize(iotest.ErrReader(errors.New("pipe broke")), &out); err == nil {
		t.Error("summarize returned nil error for a failing reader")
	}
}
