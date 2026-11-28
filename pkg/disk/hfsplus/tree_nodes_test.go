package hfsplus

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestNodeOffsets checks rejection of invalid B-tree record offsets.
func TestNodeOffsets(t *testing.T) {
	node := fixtureNodeBytes(t, 512, BTNodeDescriptor{Kind: -1, Height: 1}, []byte{1})
	if _, err := readRawBTNode(bytes.NewReader(node), 512, 1, 0); err != nil {
		t.Fatalf("control node: %v", err)
	}
	// Corrupt the first record's end offset so it precedes its start.
	binary.BigEndian.PutUint16(node[508:], 13)
	if _, err := readRawBTNode(bytes.NewReader(node), 512, 1, 0); err == nil {
		t.Fatal("expected overlapping/out-of-range record offset error")
	}
}
