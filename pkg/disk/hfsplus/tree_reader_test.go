package hfsplus

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// TestAttributeKeys checks attribute key parsing and malformed name rejection.
func TestAttributeKeys(t *testing.T) {
	key := AttributeKey{KeyLength: 14, FileID: 42, AttrNameLen: 1, AttrName: [127]uint16{'x'}}
	encoded := func() []byte { return fixtureBytes(t, key)[:int(key.KeyLength)+2] }
	b := encoded()
	k, n, err := parseAttrKey(b)
	if err != nil {
		t.Fatal(err)
	}
	if k.id != 42 || k.name != "x" || n != len(b) {
		t.Fatalf("parsed key %#v, consumed %d", k, n)
	}
	key.AttrName[0] = 0xd800
	if _, _, err := parseAttrKey(encoded()); err == nil {
		t.Fatal("expected invalid surrogate error")
	}
	key.AttrName[0] = 'x'
	key.AttrNameLen = 2
	if _, _, err := parseAttrKey(encoded()); err == nil {
		t.Fatal("expected name length overrun error")
	}
}

// twoLeafAttributeTree builds an attribute tree with two linked leaf nodes.
func twoLeafAttributeTree(t testing.TB) []byte {
	t.Helper()
	header := BTHeaderRec{
		TreeDepth: 2, RootNode: 1, LeafRecords: 2, FirstLeafNode: 2, LastLeafNode: 3,
		NodeSize: 4096, MaxKeyLength: 266, TotalNodes: 4, Attributes: 6,
	}
	index := fixtureNodeBytes(t, 4096, BTNodeDescriptor{Kind: 0, Height: 2},
		fixtureBytes(t, fixtureAttrKeyBytes(t, "x", 0), uint32(2)),
		fixtureBytes(t, fixtureAttrKeyBytes(t, "y", 0), uint32(3)))
	leaf := func(name byte, descriptor BTNodeDescriptor) []byte {
		record := fixtureBytes(t, fixtureAttrKeyBytes(t, string(name), 0),
			AttributeData{RecordType: 0x10, AttrSize: 1}, []byte{name})
		return fixtureNodeBytes(t, 4096, descriptor, record)
	}
	return fixtureBytes(t, fixtureHeaderNode(t, header, 0xf0), index,
		leaf('x', BTNodeDescriptor{FLink: 3, Kind: -1, Height: 1}),
		leaf('y', BTNodeDescriptor{BLink: 2, Kind: -1, Height: 1}))
}

// Mutations use the test-only declarations, never production decoders.

// rewriteFixtureHeader applies a mutation to a fixture tree's header record.
func rewriteFixtureHeader(t testing.TB, tree []byte, change func(*BTHeaderRec)) {
	t.Helper()
	var header BTHeaderRec
	offset := binary.Size(BTNodeDescriptor{})
	if err := binary.Read(
		bytes.NewReader(tree[offset:]), binary.BigEndian, &header,
	); err != nil {
		t.Fatal(err)
	}
	change(&header)
	copy(tree[offset:], fixtureBytes(t, header))
}

// rewriteFixtureNode applies a mutation to a fixture tree's node descriptor.
func rewriteFixtureNode(t testing.TB, tree []byte, node int, change func(*BTNodeDescriptor)) {
	t.Helper()
	var descriptor BTNodeDescriptor
	offset := node * 4096
	if err := binary.Read(
		bytes.NewReader(tree[offset:]), binary.BigEndian, &descriptor,
	); err != nil {
		t.Fatal(err)
	}
	change(&descriptor)
	copy(tree[offset:], fixtureBytes(t, descriptor))
}

// TestAttributeTreeErrors checks malformed attribute tree headers and chains.
func TestAttributeTreeErrors(t *testing.T) {
	control := twoLeafAttributeTree(t)
	entries, err := readAttrEntries(bytes.NewReader(control), int64(len(control)))
	if err != nil || len(entries) != 2 ||
		entries[0].key.name != "x" || entries[1].key.name != "y" {
		t.Fatalf("control tree: entries=%v err=%v", entries, err)
	}
	for name, tc := range map[string]struct {
		header  func(*BTHeaderRec)
		leaf    func(*BTNodeDescriptor)
		offsets bool
	}{
		// The header and index still attest to the unlinked leaf.
		"premature end":   {leaf: func(n *BTNodeDescriptor) { n.FLink = 0 }},
		"cycle":           {leaf: func(n *BTNodeDescriptor) { n.FLink = 2 }},
		"leaf height":     {leaf: func(n *BTNodeDescriptor) { n.Height = 2 }},
		"root range":      {header: func(h *BTHeaderRec) { h.RootNode = 4 }},
		"last leaf":       {header: func(h *BTHeaderRec) { h.LastLeafNode = 2 }},
		"missing records": {header: func(h *BTHeaderRec) { h.LeafRecords = 3 }},
		"extra records":   {header: func(h *BTHeaderRec) { h.LeafRecords = 1 }},
		"missing first":   {header: func(h *BTHeaderRec) { h.FirstLeafNode = 0 }},
		"last range":      {header: func(h *BTHeaderRec) { h.LastLeafNode = 4 }},
		"free nodes":      {header: func(h *BTHeaderRec) { h.FreeNodes = 4 }},
		"node size":       {header: func(h *BTHeaderRec) { h.NodeSize = 1536 }},
		"header offsets":  {offsets: true},
	} {
		t.Run(name, func(t *testing.T) {
			b := bytes.Clone(control)
			if tc.header != nil {
				rewriteFixtureHeader(t, b, tc.header)
			}
			if tc.leaf != nil {
				rewriteFixtureNode(t, b, 2, tc.leaf)
			}
			if tc.offsets {
				// Corrupt reverse offsets only.
				binary.BigEndian.PutUint16(b[4094:], 16)
			}
			_, err := readAttrEntries(bytes.NewReader(b), int64(len(b)))
			if err == nil {
				t.Fatal("corrupt tree accepted")
			}
		})
	}
}

// TestEmptyAttributeTree checks that an empty attribute tree is accepted.
func TestEmptyAttributeTree(t *testing.T) {
	b := fixtureHeaderNode(t, BTHeaderRec{
		NodeSize: 4096, MaxKeyLength: 266, TotalNodes: 1, Attributes: 6,
	}, 0x80)
	entries, err := readAttrEntries(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(entries) != 0 {
		t.Fatalf("empty tree: %v, %v", entries, err)
	}
}
