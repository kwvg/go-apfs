package hfsplus

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// catalogFinderInfo projects public FinderInfo fields from a catalog record.
func catalogFinderInfo(record BTRecord) (*File, error) {
	var userInfo any
	var finderInfo FinderOpaqueInfo
	var mode uint16
	switch r := record.(type) {
	case *FileRecord:
		userInfo, finderInfo = r.FileInfo.UserInfo, r.FileInfo.FinderInfo
		mode = r.FileInfo.BSDInfo.FileMode
	case *FolderRecord:
		userInfo, finderInfo = r.FolderInfo.UserInfo, r.FolderInfo.FinderInfo
		mode = r.FolderInfo.BSDInfo.FileMode
	default:
		return nil, fmt.Errorf("unsupported catalog record type %T", record)
	}
	var b bytes.Buffer
	if err := binary.Write(&b, binary.BigEndian, userInfo); err != nil {
		return nil, err
	}
	if err := binary.Write(&b, binary.BigEndian, finderInfo); err != nil {
		return nil, err
	}
	// Hide extended fields for regular files, symlinks and directories.
	// Preserve them for other special modes.
	// Refer to hfs_zero_hidden_fields() in hfs-715.120.4/core/hfs_xattr.c#L309-L332
	switch mode & 0170000 {
	case 0100000, 0120000, 0040000:
		clear(b.Bytes()[16:24])
		clear(b.Bytes()[28:32])
	}
	if mode&0170000 == 0120000 {
		clear(b.Bytes()[:8])
	}
	if allZero(b.Bytes()) {
		return nil, nil
	}
	return &File{ReaderAt: bytes.NewReader(b.Bytes()), Size: 32}, nil
}

// allZero reports whether a FinderInfo projection has no visible fields.
func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}
