package hfsplus

import (
	"io"
	"testing"
)

// failingLayoutWriter fails after a prefix to exercise nested writer errors.
type failingLayoutWriter struct{ remaining int }

// Write emits the remaining prefix, then returns io.ErrClosedPipe.
func (w *failingLayoutWriter) Write(p []byte) (int, error) {
	n := min(len(p), w.remaining)
	w.remaining -= n
	if n < len(p) {
		return n, io.ErrClosedPipe
	}
	return n, nil
}

// TestWriterErrors checks that layout writers propagate underlying errors.
func TestWriterErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		value  interface{ WriteBinary(io.Writer) error }
		prefix int
	}{
		"node":           {BTNodeDescriptor{}, 8},
		"header":         {BTHeaderRec{}, 42},
		"key":            {AttributeKey{}, 14},
		"inline":         {AttributeData{}, 12},
		"extent":         {ExtentDescriptor{}, 4},
		"extent record":  {ExtentRecord{}, 4},
		"fork":           {ForkData{}, 20},
		"attribute fork": {AttributeForkData{}, 28},
		"continuation":   {AttributeExtents{}, 12},
	} {
		t.Run(name, func(t *testing.T) {
			for _, prefix := range []int{1, tc.prefix, tc.prefix + 1} {
				w := &failingLayoutWriter{remaining: prefix}
				if err := tc.value.WriteBinary(w); err != io.ErrClosedPipe {
					t.Fatalf("prefix %d error = %v, want io.ErrClosedPipe", prefix, err)
				}
			}
		})
	}
}
