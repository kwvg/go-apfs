package hfsplus

import (
	"bytes"
	"io"
	"testing"
)

// Attribute records below use the fixed disk layout, independently of the
// production parser. Only the leaf chain matters for these rejection cases.

// attrRecord builds a test attribute record with the supplied key and body.
func attrRecord(t testing.TB, name string, start uint32, body []byte) []byte {
	t.Helper()
	return append(fixtureAttrKeyBytes(t, name, start), body...)
}

// attrTestFS builds an HFS+ fixture with the given attribute records.
func attrTestFS(t testing.TB, records ...[]byte) *HFSPlus {
	// Two native-sized nodes contain a three-record header and a root leaf.
	// The fork starts after the reserved volume-header area.
	// Build fixture bytes from the source-cited disk declarations.
	volume := make([]byte, 64*512)
	tree := volume[4*512 : 20*512]
	header := fixtureHeaderNode(t, BTHeaderRec{
		TreeDepth: 1, RootNode: 1, LeafRecords: uint32(len(records)),
		FirstLeafNode: 1, LastLeafNode: 1, NodeSize: 4096,
		MaxKeyLength: 266, TotalNodes: 2, Attributes: 6,
	}, 0xc0)
	copy(tree, header)
	leaf := fixtureNodeBytes(t, 4096, BTNodeDescriptor{Kind: -1, Height: 1}, records...)
	copy(tree[4096:], leaf)
	for i := 0; i < 8; i++ {
		for j := 0; j < 512; j++ {
			volume[(20+2*i)*512+j] = byte('A' + i)
		}
	}
	for j := 0; j < 512; j++ {
		volume[40*512+j] = 'I'
	}
	return &HFSPlus{
		device: bytes.NewReader(volume),
		volumeHdr: VolumeHeader{BlockSize: 512, AttributesFile: ForkData{
			LogicalSize: 8192, TotalBlocks: 16,
			Extents: ExtentRecord{{StartBlock: 4, BlockCount: 16}},
		}},
	}
}

// TestAttributeForkBounds checks continuation extents and malformed chains.
func TestAttributeForkBounds(t *testing.T) {
	body := AttributeForkData{
		RecordType: 0x20, TheFork: ForkData{LogicalSize: 4097, TotalBlocks: 9},
	}
	for i := range body.TheFork.Extents {
		body.TheFork.Extents[i] = ExtentDescriptor{
			StartBlock: uint32(20 + 2*i), BlockCount: 1,
		}
	}
	overflow := AttributeExtents{
		RecordType: 0x30, Extents: ExtentRecord{{StartBlock: 40, BlockCount: 1}},
	}
	initial := attrRecord(t, "org.test.fork", 0, fixtureBytes(t, body))
	continuation := attrRecord(t, "org.test.fork", 8, fixtureBytes(t, overflow))
	attrs, err := attrTestFS(t, initial, continuation).storedXattrs(42)
	if err != nil {
		t.Fatal(err)
	}
	f := attrs["org.test.fork"]
	if f.Size != 4097 {
		t.Fatalf("attribute size = %d, want 4097", f.Size)
	}
	requireReadAt(t, f, 4094, 4, "HHI", io.EOF)
	for name, records := range map[string][][]byte{
		"missing": {initial},
		"gap": {
			initial, attrRecord(t, "org.test.fork", 9, fixtureBytes(t, overflow)),
		},
		"duplicate": {initial, continuation, continuation},
		"orphan":    {continuation},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := attrTestFS(t, records...).storedXattrs(42); err == nil {
				t.Fatal("invalid continuation accepted")
			}
		})
	}
}
