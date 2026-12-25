package fixtures

import (
	"errors"
	"testing"
	"time"
)

func TestChunkErrorNamesTheChunk(t *testing.T) {
	t.Parallel()
	cause := errors.New("invalid connection")
	err := chunkCreateError(3, 500, 1500, 2*time.Second, cause)
	if !errors.Is(err, cause) {
		t.Errorf("error %v does not wrap %v", err, cause)
	}
	want := "failed to create issues: chunk 3 (size 500, 1500 issues already written) after 2s: invalid connection"
	if got := err.Error(); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}
