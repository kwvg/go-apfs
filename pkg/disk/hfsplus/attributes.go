package hfsplus

import (
	"fmt"

	"github.com/blacktop/go-apfs/types"
)

// readXattrs combines stored attributes and catalog-backed special attributes.
func (fs *HFSPlus) readXattrs(id CatalogNodeID, record BTRecord) (map[string]*File, error) {
	out := make(map[string]*File)
	if finder, err := catalogFinderInfo(record); err != nil {
		return nil, err
	} else if finder != nil {
		out[types.XATTR_FINDER_INFO_EA_NAME] = finder
	}
	if resource, err := fs.resourceFork(record); err != nil {
		return nil, fmt.Errorf("resource fork for node %d: %w", id, err)
	} else if resource != nil {
		out[types.XATTR_RESOURCEFORK_EA_NAME] = resource
	}
	if !recordHasAttributes(record) {
		return out, nil
	}
	stored, err := fs.storedXattrs(id)
	if err != nil {
		return nil, err
	}
	for name, value := range stored {
		out[name] = value
	}
	return out, nil
}

// resourceFork opens a catalog resource fork with complete extent coverage.
func (fs *HFSPlus) resourceFork(record BTRecord) (*File, error) {
	file, ok := record.(*FileRecord)
	if !ok || file.FileInfo.ResourceFork.LogicalSize == 0 {
		return nil, nil
	}
	// Catalog forks needing the extents-overflow tree fail coverage checks.
	r, err := newForkReader(fs.device, fs.volumeHdr.BlockSize, file.FileInfo.ResourceFork, nil)
	if err != nil {
		return nil, err
	}
	return &File{ReaderAt: r, Size: r.size}, nil
}

// recordHasAttributes checks the catalog flag for stored attribute records.
func recordHasAttributes(record BTRecord) bool {
	switch r := record.(type) {
	case *FileRecord:
		return r.FileInfo.Flags.HasAttributes()
	case *FolderRecord:
		return r.FolderInfo.Flags.HasAttributes()
	}
	return false
}
