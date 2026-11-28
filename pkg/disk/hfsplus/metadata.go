package hfsplus

import (
	"errors"
	"fmt"
	"io/fs"
	"time"
)

const (
	// kHFSCatExpandedTimesMask in hfs-715.120.4/core/hfs_format.h#L378-L379
	expandedCatalogTimesMask CatalogFlags = 0x1000
	// MAC_GMT_FACTOR in hfs-715.120.4/core/hfs.h#L719
	macToUnixEpochOffset = 2_082_844_800
	// 'fdrp', kHFSAliasType in hfs-715.120.4/core/hfs_catalog.h#L466
	directoryAliasType = OSType(0x66647270)
	// 'MACS', kHFSAliasCreator in hfs-715.120.4/core/hfs_catalog.h#L467
	directoryAliasCreator = OSType(0x4d414353)
)

// InodeMetadata describes POSIX metadata stored in an HFS+ catalog record.
type InodeMetadata struct {
	Mode               uint16
	UID, GID, BSDFlags uint32
	Created, Modified  time.Time
	Changed, Accessed  time.Time
	Xattrs             map[string]*File
}

// ReadMetadataID returns inode metadata and sized readers for stored xattrs.
// Keep the underlying volume open while consuming the readers.
func (fsys *HFSPlus) ReadMetadataID(id CatalogNodeID) (InodeMetadata, error) {
	record, err := fsys.metadataRecord(id)
	if err != nil {
		return InodeMetadata{}, err
	}
	var bsd BSDInfo
	var created, modified, changed, accessed hfsTime
	switch r := record.(type) {
	case *FileRecord:
		// Hard-link aliases repurpose uid/gid. Read metadata from the
		// resolved private inode instead.
		if isHardLinkAlias(r) {
			return InodeMetadata{}, fmt.Errorf(
				"HFS+ hard-link alias %d metadata is not resolved", id,
			)
		}
		bsd = r.FileInfo.BSDInfo
		created, modified = r.FileInfo.CreateDate, r.FileInfo.ContentModDate
		changed, accessed = r.FileInfo.AttributeModDate, r.FileInfo.AccessDate
	case *FolderRecord:
		bsd = r.FolderInfo.BSDInfo
		created, modified = r.FolderInfo.CreateDate, r.FolderInfo.ContentModDate
		changed, accessed = r.FolderInfo.AttributeModDate, r.FolderInfo.AccessDate
	default:
		return InodeMetadata{}, fmt.Errorf(
			"catalog node %d has unsupported record type %T", id, record,
		)
	}
	xattrs, err := fsys.readXattrs(id, record)
	if err != nil {
		return InodeMetadata{}, fmt.Errorf("catalog node %d attributes: %w", id, err)
	}
	expanded := hasExpandedTimes(record)
	return InodeMetadata{
		Xattrs: xattrs,
		Mode:   bsd.FileMode, UID: bsd.OwnerID, GID: bsd.GroupID,
		BSDFlags: uint32(bsd.OwnerFlags) | uint32(bsd.AdminFlags)<<16,
		Created:  hfsCatalogTime(created, expanded),
		Modified: hfsCatalogTime(modified, expanded),
		Changed:  hfsCatalogTime(changed, expanded),
		Accessed: hfsCatalogTime(accessed, expanded),
	}, nil
}

// hfsCatalogTime preserves expanded Unix seconds and converts legacy 1904-epoch
// seconds to Unix seconds, clamping dates before 1970 to zero.
// Refer to to_bsd_time() in hfs-715.120.4/core/MacOSStubs.c#L96-L116
func hfsCatalogTime(value hfsTime, expanded bool) time.Time {
	seconds := uint32(value)
	if !expanded {
		if seconds > macToUnixEpochOffset {
			seconds -= macToUnixEpochOffset
		} else {
			seconds = 0
		}
	}
	return time.Unix(int64(seconds), 0).UTC()
}

// isHardLinkAlias identifies file and directory catalog hard-link placeholders.
func isHardLinkAlias(record *FileRecord) bool {
	fileType, creator := record.FileInfo.UserInfo.FileType, record.FileInfo.UserInfo.FileCreator
	if fileType == OSType(HardLinkFileType) && creator == OSType(HFSPlusCreator) {
		return true
	}
	return record.FileInfo.Flags&HFSHasLinkChainMask != 0 &&
		fileType == directoryAliasType && creator == directoryAliasCreator
}

// hasExpandedTimes reports whether catalog timestamps already use Unix seconds.
func hasExpandedTimes(record BTRecord) bool {
	switch r := record.(type) {
	case *FileRecord:
		return r.FileInfo.Flags&expandedCatalogTimesMask != 0
	case *FolderRecord:
		return r.FolderInfo.Flags&expandedCatalogTimesMask != 0
	default:
		return false
	}
}

// metadataRecord finds a unique file or folder record by its catalog node ID.
func (fsys *HFSPlus) metadataRecord(id CatalogNodeID) (BTRecord, error) {
	if fsys.catalogBTree == nil || fsys.catalogBTree.Root == nil {
		return nil, errors.New("catalog B-tree not initialized")
	}
	var found BTRecord
	var visit func(*BTNode) error
	visit = func(node *BTNode) error {
		if node == nil {
			return nil
		}
		for _, record := range node.Records {
			var matches bool
			switch r := record.(type) {
			case *FileRecord:
				matches = r.FileInfo.FileID == id
			case *FolderRecord:
				matches = r.FolderInfo.FolderID == id
			case *CatalogRecord:
				if err := visit(&r.Child); err != nil {
					return err
				}
			}
			if matches {
				if found != nil {
					return fmt.Errorf("duplicate HFS+ catalog node ID %d", id)
				}
				found = record
			}
		}
		return nil
	}
	if err := visit(fsys.catalogBTree.Root); err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("HFS+ catalog node %d: %w", id, fs.ErrNotExist)
	}
	return found, nil
}
