package hfsplus

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

// fixtureBytes serializes disk records and scalar fields for test images.
func fixtureBytes(t testing.TB, values ...any) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := writeLayoutFields(&b, values...); err != nil {
		t.Fatalf("serialize fixture: %v", err)
	}
	return b.Bytes()
}

// fixtureNodeBytes packs records and their reverse offset table into a node.
func fixtureNodeBytes(
	t testing.TB, nodeSize int, descriptor BTNodeDescriptor, records ...[]byte,
) []byte {
	t.Helper()
	descriptorSize := binary.Size(descriptor)
	if nodeSize < descriptorSize+2*(len(records)+1) {
		t.Fatalf("fixture node size %d too small", nodeSize)
	}
	descriptor.NumRecords = uint16(len(records))
	buf := make([]byte, nodeSize)
	copy(buf, fixtureBytes(t, descriptor))
	off := descriptorSize
	for i, record := range records {
		if off+len(record) > nodeSize-2*(len(records)+1) {
			t.Fatalf("fixture records exceed node size %d", nodeSize)
		}
		binary.BigEndian.PutUint16(buf[nodeSize-2*(i+1):], uint16(off))
		copy(buf[off:], record)
		off = (off + len(record) + 1) &^ 1
	}
	binary.BigEndian.PutUint16(buf[nodeSize-2*(len(records)+1):], uint16(off))
	return buf
}

// fixtureHeaderNode builds the header, user-data and allocation-map records.
func fixtureHeaderNode(t testing.TB, header BTHeaderRec, allocation byte) []byte {
	t.Helper()
	n := int(header.NodeSize)
	userData := make([]byte, 128)
	mapSize := n - binary.Size(BTNodeDescriptor{}) - binary.Size(header) - len(userData) - 2*4
	if mapSize < 1 {
		t.Fatalf("fixture header node size %d too small", n)
	}
	allocationMap := make([]byte, mapSize)
	allocationMap[0] = allocation
	return fixtureNodeBytes(
		t, n, BTNodeDescriptor{Kind: 1}, fixtureBytes(t, header), userData, allocationMap,
	)
}

// fixtureAttrKeyBytes builds a named key for test file 42.
func fixtureAttrKeyBytes(t testing.TB, name string, start uint32) []byte {
	t.Helper()
	units := utf16.Encode([]rune(name))
	if len(units) > 127 {
		t.Fatalf("attribute name too long: %d UTF-16 units", len(units))
	}
	k := AttributeKey{
		KeyLength: uint16(12 + 2*len(units)), FileID: 42,
		StartBlock: start, AttrNameLen: uint16(len(units)),
	}
	copy(k.AttrName[:], units)
	return fixtureBytes(t, k)[:int(k.KeyLength)+2]
}
