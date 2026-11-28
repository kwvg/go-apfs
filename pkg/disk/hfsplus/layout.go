package hfsplus

import (
	"encoding/binary"
	"io"
)

// WriteBinary writes the 14-byte B-tree node descriptor.
// BTNodeDescriptor from hfs-715.120.4/core/hfs_format.h#L730-L737
func (n BTNodeDescriptor) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w,
		n.FLink, n.BLink, n.Kind, n.Height, n.NumRecords, n.Reserved,
	)
}

// WriteBinary writes the 106-byte B-tree header record.
// BTHeaderRec from hfs-715.120.4/core/hfs_format.h#L749-L765
func (h BTHeaderRec) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w,
		h.TreeDepth, h.RootNode, h.LeafRecords, h.FirstLeafNode, h.LastLeafNode,
		h.NodeSize, h.MaxKeyLength, h.TotalNodes, h.FreeNodes, h.Reserved1,
		h.ClumpSize, h.BtreeType, h.KeyCompareType, h.Attributes, h.Reserved3,
	)
}

// AttributeKey holds the fixed-capacity attribute key and its encoded lengths.
// HFSPlusAttrKey from hfs-715.120.4/core/hfs_format.h#L558-L565
type AttributeKey struct {
	KeyLength, Pad     uint16
	FileID, StartBlock uint32
	AttrNameLen        uint16
	AttrName           [127]uint16
}

// WriteBinary writes the full key buffer without trimming or validation.
// The record ends at KeyLength+2 bytes within this buffer.
func (k AttributeKey) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w,
		k.KeyLength, k.Pad, k.FileID, k.StartBlock, k.AttrNameLen, k.AttrName,
	)
}

// AttributeData holds the fixed prefix followed by variable attribute bytes.
// HFSPlusAttrData from hfs-715.120.4/core/hfs_format.h#L527-L532
type AttributeData struct {
	RecordType uint32
	Reserved   [2]uint32
	AttrSize   uint32
}

// WriteBinary writes the inline prefix without its variable payload.
func (d AttributeData) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w, d.RecordType, d.Reserved, d.AttrSize)
}

// WriteBinary writes an extent start block and block count.
// HFSPlusExtentDescriptor from hfs-715.120.4/core/hfs_format.h#L177-L180
func (e ExtentDescriptor) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w, e.StartBlock, e.BlockCount)
}

// WriteBinary writes a fork and its eight initial extent descriptors.
// HFSPlusForkData from hfs-715.120.4/core/hfs_format.h#L241-L246
func (f ForkData) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w, f.LogicalSize, f.ClumpSize, f.TotalBlocks, f.Extents)
}

// WriteBinary writes all eight extent descriptors, including unused slots.
// HFSPlusExtentRecord from hfs-715.120.4/core/hfs_format.h#L187
func (extents ExtentRecord) WriteBinary(w io.Writer) error {
	for _, extent := range extents {
		if err := extent.WriteBinary(w); err != nil {
			return err
		}
	}
	return nil
}

// AttributeForkData holds an attribute fork and its initial extents.
// HFSPlusAttrForkData from hfs-715.120.4/core/hfs_format.h#L502-L506
type AttributeForkData struct {
	RecordType, Reserved uint32
	TheFork              ForkData
}

// WriteBinary writes the attribute fork record.
func (a AttributeForkData) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w, a.RecordType, a.Reserved, a.TheFork)
}

// AttributeExtents holds an attribute fork continuation.
// HFSPlusAttrExtents from hfs-715.120.4/core/hfs_format.h#L514-L518
type AttributeExtents struct {
	RecordType, Reserved uint32
	Extents              ExtentRecord
}

// WriteBinary writes the attribute continuation record.
func (a AttributeExtents) WriteBinary(w io.Writer) error {
	return writeLayoutFields(w, a.RecordType, a.Reserved, a.Extents)
}

// writeLayoutFields writes disk records and fields in big-endian order.
func writeLayoutFields(w io.Writer, values ...any) error {
	for _, value := range values {
		var err error
		if layout, ok := value.(interface{ WriteBinary(io.Writer) error }); ok {
			err = layout.WriteBinary(w)
		} else {
			err = binary.Write(w, binary.BigEndian, value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
