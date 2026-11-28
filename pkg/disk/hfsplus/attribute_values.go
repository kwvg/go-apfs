package hfsplus

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/blacktop/go-apfs/types"
)

// Attribute record types in hfs-715.120.4/core/hfs_format.h#L489-L493
const (
	attrInline  = 0x10 // kHFSPlusAttrInlineData
	attrFork    = 0x20 // kHFSPlusAttrForkData
	attrExtents = 0x30 // kHFSPlusAttrExtents
)

// storedXattrs reads a node's stored attributes without mount-time filtering.
func (fs *HFSPlus) storedXattrs(id CatalogNodeID) (map[string]*File, error) {
	// Attributes-file forks require complete catalog extent coverage.
	attrs, err := newForkReader(
		fs.device, fs.volumeHdr.BlockSize, fs.volumeHdr.AttributesFile, nil,
	)
	if err != nil {
		return nil, fmt.Errorf("attributes B-tree fork: %w", err)
	}
	entries, err := readAttrEntries(attrs, attrs.size)
	if err != nil {
		return nil, fmt.Errorf("read attributes B-tree: %w", err)
	}
	return fs.attributeValues(id, entries)
}

// attributeValues assembles records and rejects duplicate or orphan data.
func (fs *HFSPlus) attributeValues(
	id CatalogNodeID, entries []attrEntry,
) (map[string]*File, error) {
	groups := make(map[string][]attrEntry)
	for _, e := range entries {
		if e.key.id != id {
			continue
		}
		if e.key.name == "" {
			return nil, fmt.Errorf("empty attribute name for node %d", id)
		}
		if e.key.name == types.XATTR_FINDER_INFO_EA_NAME ||
			e.key.name == types.XATTR_RESOURCEFORK_EA_NAME {
			return nil, fmt.Errorf(
				"on-disk attribute %q conflicts with catalog special attribute", e.key.name,
			)
		}
		groups[e.key.name] = append(groups[e.key.name], e)
	}
	out := make(map[string]*File, len(groups))
	for name, records := range groups {
		var initial *attrEntry
		var overflow []attrEntry
		for i := range records {
			if records[i].key.start != 0 {
				overflow = append(overflow, records[i])
			} else if initial != nil {
				return nil, fmt.Errorf(
					"duplicate attribute %q for node %d", name, id,
				)
			} else {
				initial = &records[i]
			}
		}
		if initial == nil {
			return nil, fmt.Errorf("orphan overflow attribute record %q", name)
		}
		value, err := fs.attributeValue(*initial, overflow)
		if err != nil {
			return nil, err
		}
		out[name] = value
	}
	return out, nil
}

// attributeValue opens inline data or a fork with its continuation records.
func (fs *HFSPlus) attributeValue(e attrEntry, overflow []attrEntry) (*File, error) {
	if len(e.body) < 4 {
		return nil, fmt.Errorf("short attribute record %q", e.key.name)
	}
	typ := binary.BigEndian.Uint32(e.body)
	switch typ {
	case attrInline:
		if len(overflow) != 0 {
			return nil, fmt.Errorf("orphan overflow attribute record %q", e.key.name)
		}
		return inlineAttribute(e)
	case attrFork:
		return fs.forkAttribute(e, overflow)
	default:
		return nil, fmt.Errorf(
			"unsupported attribute record type %#x for %q", typ, e.key.name,
		)
	}
}

// inlineAttribute copies the declared payload without record alignment bytes.
func inlineAttribute(e attrEntry) (*File, error) {
	if len(e.body) < 16 {
		return nil, fmt.Errorf("short inline attribute %q", e.key.name)
	}
	size := binary.BigEndian.Uint32(e.body[12:])
	if uint64(size) > uint64(len(e.body)-16) {
		return nil, fmt.Errorf("truncated inline attribute %q", e.key.name)
	}
	data := append([]byte(nil), e.body[16:16+int(size)]...)
	return &File{ReaderAt: bytes.NewReader(data), Size: int64(size)}, nil
}

// forkAttribute validates the initial fork and opens its complete extent list.
func (fs *HFSPlus) forkAttribute(e attrEntry, overflow []attrEntry) (*File, error) {
	if len(e.body) < 88 {
		return nil, fmt.Errorf("short fork attribute %q", e.key.name)
	}
	var fd ForkData
	if err := binary.Read(bytes.NewReader(e.body[8:88]), binary.BigEndian, &fd); err != nil {
		return nil, err
	}
	extra, err := attributeExtents(e.key.name, fd, overflow)
	if err != nil {
		return nil, err
	}
	r, err := newForkReader(fs.device, fs.volumeHdr.BlockSize, fd, extra)
	if err != nil {
		return nil, fmt.Errorf("attribute %q: %w", e.key.name, err)
	}
	return &File{ReaderAt: r, Size: r.size}, nil
}

// attributeExtents checks cumulative block keys and allocation coverage.
func attributeExtents(name string, fd ForkData, overflow []attrEntry) ([]ExtentDescriptor, error) {
	for _, e := range overflow {
		if len(e.body) < 72 || binary.BigEndian.Uint32(e.body) != attrExtents {
			return nil, fmt.Errorf("invalid overflow extent record for %q", name)
		}
	}
	sort.Slice(overflow, func(i, j int) bool {
		return overflow[i].key.start < overflow[j].key.start
	})
	var extra []ExtentDescriptor
	var blocks uint64
	for _, d := range fd.Extents {
		if d.BlockCount == 0 {
			break
		}
		blocks += uint64(d.BlockCount)
	}
	if blocks > uint64(fd.TotalBlocks) {
		return nil, fmt.Errorf("attribute %q has more extents than declared", name)
	}
	for _, e := range overflow {
		if blocks == uint64(fd.TotalBlocks) {
			return nil, fmt.Errorf("attribute %q has excess overflow records", name)
		}
		if uint64(e.key.start) != blocks {
			return nil, fmt.Errorf("non-contiguous overflow extents for %q", name)
		}
		for j := 0; j < HFSPlusExtentDensity; j++ {
			d := ExtentDescriptor{
				binary.BigEndian.Uint32(e.body[8+8*j:]),
				binary.BigEndian.Uint32(e.body[12+8*j:]),
			}
			if d.BlockCount == 0 {
				break
			}
			extra = append(extra, d)
			blocks += uint64(d.BlockCount)
			if blocks > uint64(fd.TotalBlocks) {
				return nil, fmt.Errorf(
					"attribute %q overflow exceeds declared block count", name,
				)
			}
		}
	}
	if blocks != uint64(fd.TotalBlocks) {
		return nil, fmt.Errorf(
			"attribute %q extents cover %d of %d blocks", name, blocks, fd.TotalBlocks,
		)
	}
	return extra, nil
}
