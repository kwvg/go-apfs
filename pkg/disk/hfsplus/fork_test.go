package hfsplus

import (
	"bytes"
	"io"
	"testing"
)

// TestForkExtents checks reads that cross separate fork extents.
func TestForkExtents(t *testing.T) {
	volume := []byte("0000abc_12345678def____")
	data := ForkData{LogicalSize: 6, TotalBlocks: 2, Extents: ExtentRecord{
		{StartBlock: 1, BlockCount: 1}, {StartBlock: 4, BlockCount: 1},
	}}
	r, err := newForkReader(bytes.NewReader(volume), 4, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireReadAt(t, r, 1, 5, "bc_de", nil)
}

// TestForkBounds checks extent coverage and reads bounded by logical EOF.
func TestForkBounds(t *testing.T) {
	_, err := newForkReader(bytes.NewReader(make([]byte, 32)), 4, ForkData{
		LogicalSize: 9, TotalBlocks: 2,
		Extents: ExtentRecord{{StartBlock: 1, BlockCount: 2}},
	}, nil)
	if err == nil {
		t.Fatal("expected incomplete fork extent coverage error")
	}
	r, err := newForkReader(bytes.NewReader([]byte("__data__")), 1, ForkData{
		LogicalSize: 4, TotalBlocks: 6,
		Extents: ExtentRecord{{StartBlock: 2, BlockCount: 6}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireReadAt(t, r, 2, 4, "ta", io.EOF)
}

// requireReadAt checks the bytes and error returned by a ReaderAt call.
func requireReadAt(
	t testing.TB, r io.ReaderAt, offset int64, size int, want string, wantErr error,
) {
	t.Helper()
	buf := make([]byte, size)
	n, err := r.ReadAt(buf, offset)
	if n != len(want) || err != wantErr || string(buf[:n]) != want {
		t.Fatalf("ReadAt(%d, %d) = %d, %q, %v; want %d, %q, %v",
			offset, size, n, buf, err, len(want), want, wantErr)
	}
}
