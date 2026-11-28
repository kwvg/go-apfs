package hfsplus

import (
	"bytes"
	"testing"

	"github.com/blacktop/go-apfs/types"
)

// TestInlineXattrs checks inline values and duplicate record rejection.
func TestInlineXattrs(t *testing.T) {
	inline := fixtureBytes(t, AttributeData{RecordType: 0x10, AttrSize: 3}, []byte("val"))
	record := attrRecord(t, "user.test", 0, inline)
	file := &FileRecord{FileInfo: HFSPlusCatalogFile{
		FileID: 42, Flags: CatalogFlags(HFSHasAttributesMask),
	}}
	attrs, err := attrTestFS(t, record).readXattrs(42, file)
	if err != nil {
		t.Fatal(err)
	}
	requireReadAt(t, attrs["user.test"], 0, 3, "val", nil)
	if _, err := attrTestFS(t, record, record).readXattrs(42, file); err == nil {
		t.Fatal("expected duplicate attribute error")
	}
}

// TestResourceFork checks that xattrs include the catalog resource fork.
func TestResourceFork(t *testing.T) {
	volume := []byte("0000resource-padding")
	fsys := &HFSPlus{device: bytes.NewReader(volume), volumeHdr: VolumeHeader{BlockSize: 4}}
	file := &FileRecord{FileInfo: HFSPlusCatalogFile{FileID: 42, ResourceFork: ForkData{
		LogicalSize: 8, TotalBlocks: 2,
		Extents: ExtentRecord{
			{StartBlock: 1, BlockCount: 1}, {StartBlock: 4, BlockCount: 1},
		},
	}}}
	xattrs, err := fsys.readXattrs(42, file)
	if err != nil {
		t.Fatal(err)
	}
	requireReadAt(t, xattrs[types.XATTR_RESOURCEFORK_EA_NAME], 0, 8, "resoding", nil)
	file.FileInfo.ResourceFork.TotalBlocks++
	if _, err := fsys.readXattrs(42, file); err == nil {
		t.Fatal("invalid catalog resource fork accepted")
	}
}
