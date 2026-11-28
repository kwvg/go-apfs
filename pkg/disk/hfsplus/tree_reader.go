package hfsplus

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"unicode/utf16"
)

// validUTF16 rejects unpaired UTF-16 surrogates.
func validUTF16(u []uint16) bool {
	for i := 0; i < len(u); i++ {
		v := u[i]
		if v >= 0xD800 && v <= 0xDBFF {
			if i+1 >= len(u) || u[i+1] < 0xDC00 || u[i+1] > 0xDFFF {
				return false
			}
			i++
		} else if v >= 0xDC00 && v <= 0xDFFF {
			return false
		}
	}
	return true
}

type attrKey struct {
	id    CatalogNodeID
	start uint32
	name  string
}
type attrEntry struct {
	key  attrKey
	body []byte
}

// readAttrEntries reads a complete attribute leaf chain with header checks.
func readAttrEntries(r io.ReaderAt, size int64) ([]attrEntry, error) {
	header, err := readAttrHeader(r, size)
	if err != nil {
		return nil, err
	}
	var entries []attrEntry
	seen := map[uint32]bool{}
	var last uint32
	for node := header.FirstLeafNode; node != 0; {
		if node >= header.TotalNodes || seen[node] {
			return nil, fmt.Errorf("attributes B-tree leaf link cycle or out-of-range link")
		}
		seen[node] = true
		n, err := readRawBTNode(r, header.NodeSize, header.TotalNodes, node)
		if err != nil {
			return nil, err
		}
		if n.desc.Kind != BTLeafNodeKind || n.desc.Height != 1 {
			return nil, fmt.Errorf("attributes B-tree leaf chain contains non-leaf node")
		}
		if uint64(len(entries))+uint64(n.desc.NumRecords) > uint64(header.LeafRecords) {
			return nil, fmt.Errorf("attributes leaf chain exceeds declared record count")
		}
		leaf, err := n.attributeEntries()
		if err != nil {
			return nil, err
		}
		entries = append(entries, leaf...)
		last, node = node, n.desc.FLink
	}
	if last != header.LastLeafNode || uint64(len(entries)) != uint64(header.LeafRecords) {
		return nil, fmt.Errorf("incomplete attributes B-tree leaf chain")
	}
	return entries, nil
}

// readAttrHeader validates header geometry and the three header-node records.
func readAttrHeader(r io.ReaderAt, size int64) (BTHeaderRec, error) {
	var header BTHeaderRec
	if size < 512 {
		return header, fmt.Errorf("attributes B-tree is too short")
	}
	var data [512]byte
	if _, err := r.ReadAt(data[:], 0); err != nil {
		return header, err
	}
	if BTreeNodeKind(int8(data[8])) != BTHeaderNodeKind {
		return header, fmt.Errorf("invalid attributes B-tree header node")
	}
	if err := binary.Read(bytes.NewReader(data[14:]), binary.BigEndian, &header); err != nil {
		return header, err
	}
	// Refer to VerifyHeader() from hfs-715.120.4/core/BTreeMiscOps.c#L160-L196
	if !validNodeSize(header.NodeSize) || header.TotalNodes == 0 ||
		uint64(header.TotalNodes)*uint64(header.NodeSize) > uint64(size) ||
		header.RootNode >= header.TotalNodes || header.FirstLeafNode >= header.TotalNodes ||
		header.LastLeafNode >= header.TotalNodes || header.FreeNodes >= header.TotalNodes {
		return header, fmt.Errorf("invalid attributes B-tree geometry")
	}
	empty := header.RootNode == 0 && header.FirstLeafNode == 0 &&
		header.LastLeafNode == 0 && header.LeafRecords == 0
	populated := header.RootNode != 0 && header.FirstLeafNode != 0 &&
		header.LastLeafNode != 0 && header.LeafRecords != 0
	if (header.TreeDepth == 0 && !empty) || (header.TreeDepth != 0 && !populated) {
		return header, fmt.Errorf("inconsistent attributes B-tree header")
	}
	n, err := readRawBTNode(r, header.NodeSize, header.TotalNodes, 0)
	if err != nil {
		return header, err
	}
	// Header nodes contain the 106-byte header, user data and node map.
	nodeSize := int(header.NodeSize)
	if n.desc.NumRecords != 3 || n.desc.Height != 0 ||
		binary.BigEndian.Uint16(n.data[nodeSize-2:]) != 14 ||
		binary.BigEndian.Uint16(n.data[nodeSize-4:]) != 120 {
		return header, fmt.Errorf("invalid attributes B-tree header records")
	}
	return header, nil
}

// attributeEntries decodes the attribute records in a validated leaf node.
func (n rawBTNode) attributeEntries() ([]attrEntry, error) {
	entries := make([]attrEntry, 0, n.desc.NumRecords)
	for i := 0; i < int(n.desc.NumRecords); i++ {
		start := int(binary.BigEndian.Uint16(n.data[len(n.data)-2*(i+1):]))
		end := int(binary.BigEndian.Uint16(n.data[len(n.data)-2*(i+2):]))
		key, used, err := parseAttrKey(n.data[start:end])
		if err != nil {
			return nil, fmt.Errorf("attribute key: %w", err)
		}
		entries = append(entries, attrEntry{key, bytes.Clone(n.data[start+used : end])})
	}
	return entries, nil
}

// parseAttrKey validates an attribute key and returns its encoded byte length.
func parseAttrKey(b []byte) (attrKey, int, error) {
	var k attrKey
	if len(b) < 14 {
		return k, 0, fmt.Errorf("short attribute key")
	}
	n := int(binary.BigEndian.Uint16(b))
	if n < 12 || n+2 > len(b) {
		return k, 0, fmt.Errorf("invalid attribute key length %d", n)
	}
	chars := int(binary.BigEndian.Uint16(b[12:]))
	if chars > 127 || 14+2*chars > n+2 {
		return k, 0, fmt.Errorf("invalid attribute name length")
	}
	units := make([]uint16, chars)
	for i := range units {
		units[i] = binary.BigEndian.Uint16(b[14+2*i:])
	}
	if !validUTF16(units) {
		return k, 0, fmt.Errorf("invalid UTF-16 attribute name")
	}
	k = attrKey{
		id:    CatalogNodeID(binary.BigEndian.Uint32(b[4:])),
		start: binary.BigEndian.Uint32(b[8:]),
		name:  string(utf16.Decode(units)),
	}
	return k, n + 2, nil
}
