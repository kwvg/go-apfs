package hfsplus

import (
	"encoding/binary"
	"fmt"
	"io"
)

// validNodeSize accepts power-of-two B-tree nodes from 512 to 32768 bytes.
func validNodeSize(size uint16) bool {
	return size >= 512 && size <= 32768 && size&(size-1) == 0
}

type rawBTNode struct {
	desc BTNodeDescriptor
	data []byte
}

// readRawBTNode uses a bounded fork view and validates every record boundary.
func readRawBTNode(
	r io.ReaderAt, nodeSize uint16, totalNodes uint32, node uint32,
) (rawBTNode, error) {
	var out rawBTNode
	if !validNodeSize(nodeSize) || node >= totalNodes {
		return out, fmt.Errorf("invalid B-tree node geometry")
	}
	out.data = make([]byte, int(nodeSize))
	if _, err := r.ReadAt(out.data, int64(node)*int64(nodeSize)); err != nil {
		return out, fmt.Errorf("read B-tree node %d: %w", node, err)
	}
	out.desc = BTNodeDescriptor{
		FLink:      binary.BigEndian.Uint32(out.data),
		BLink:      binary.BigEndian.Uint32(out.data[4:]),
		Kind:       BTreeNodeKind(int8(out.data[8])),
		Height:     out.data[9],
		NumRecords: binary.BigEndian.Uint16(out.data[10:]),
	}
	count := int(out.desc.NumRecords)
	if count > (len(out.data)-14)/2 {
		return out, fmt.Errorf("node %d record count exceeds node", node)
	}
	base := len(out.data) - 2*(count+1)
	for i := 0; i < count; i++ {
		start := int(binary.BigEndian.Uint16(out.data[len(out.data)-2*(i+1):]))
		end := int(binary.BigEndian.Uint16(out.data[len(out.data)-2*(i+2):]))
		if start < 14 || start >= end || end > base {
			return out, fmt.Errorf("node %d has invalid record offsets", node)
		}
	}
	return out, nil
}
