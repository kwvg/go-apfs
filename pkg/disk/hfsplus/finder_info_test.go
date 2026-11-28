package hfsplus

import (
	"testing"

	"github.com/blacktop/go-apfs/types"
)

// TestFinderInfoFields checks which FinderInfo fields appear in metadata.
func TestFinderInfoFields(t *testing.T) {
	// xattr projection hides document/date/generation while retaining extended
	// flags. Hidden data alone must not create a visible attribute.
	var hidden FinderOpaqueInfo
	for _, i := range []int{0, 1, 2, 3, 4, 5, 6, 7, 12, 13, 14, 15} {
		hidden.Opaque[i] = -1
	}
	folder := &FolderRecord{FolderInfo: HFSPlusCatalogFolder{
		FolderID: 2, FinderInfo: hidden, BSDInfo: BSDInfo{FileMode: 0o40755},
	}}
	fsys := metadataTestFS(folder)
	m, err := fsys.ReadMetadataID(2)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Xattrs[types.XATTR_FINDER_INFO_EA_NAME]; ok {
		t.Fatal("hidden fields alone exposed FinderInfo")
	}
	folder.FolderInfo.FinderInfo.Opaque[8] = 0x12
	folder.FolderInfo.FinderInfo.Opaque[9] = 0x34
	m, err = fsys.ReadMetadataID(2)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]byte, 32)
	want[24] = 0x12
	want[25] = 0x34
	requireReadAt(t, m.Xattrs[types.XATTR_FINDER_INFO_EA_NAME], 0, 32, string(want), nil)
	link := &FileRecord{FileInfo: HFSPlusCatalogFile{
		FileID:   3,
		UserInfo: FinderFileInfo{FileType: 0x736c6e6b, FileCreator: 0x72686170},
		BSDInfo:  BSDInfo{FileMode: 0o120777},
	}}
	fsys = metadataTestFS(link)
	m, err = fsys.ReadMetadataID(3)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Xattrs[types.XATTR_FINDER_INFO_EA_NAME]; ok {
		t.Fatal("symlink private type/creator exposed FinderInfo")
	}
	link.FileInfo.UserInfo.FinderFlags = 0x4000
	m, err = fsys.ReadMetadataID(3)
	if err != nil {
		t.Fatal(err)
	}
	clear(want)
	want[8] = 0x40
	requireReadAt(t, m.Xattrs[types.XATTR_FINDER_INFO_EA_NAME], 0, 32, string(want), nil)
}

// TestFinderInfoSpecialModes checks FinderInfo bytes for special file modes.
func TestFinderInfoSpecialModes(t *testing.T) {
	// hfs_zero_hidden_fields() returns an error for these modes. The
	// getter ignores it, leaving the copied FinderInfo bytes intact.
	for name, mode := range map[string]uint16{
		"fifo":             0010600,
		"character-device": 0020600,
		"block-device":     0060600,
		"socket":           0140600,
	} {
		t.Run(name, func(t *testing.T) {
			r := &FileRecord{FileInfo: HFSPlusCatalogFile{
				FileID: 42, BSDInfo: BSDInfo{FileMode: mode},
			}}
			r.FileInfo.FinderInfo.Opaque[0] = 0x11
			r.FileInfo.FinderInfo.Opaque[4] = 0x22
			r.FileInfo.FinderInfo.Opaque[12] = 0x33
			m, err := metadataTestFS(r).ReadMetadataID(42)
			if err != nil {
				t.Fatal(err)
			}
			f, ok := m.Xattrs[types.XATTR_FINDER_INFO_EA_NAME]
			if !ok {
				t.Fatal("FinderInfo omitted for special mode, bytes expected to be preserved")
			}
			want := []byte{
				0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
				0x11, 0, 0, 0, 0x22, 0, 0, 0, 0, 0, 0, 0, 0x33, 0, 0, 0,
			}
			requireReadAt(t, f, 0, 32, string(want), nil)
		})
	}
}

// TestXattrSources keeps stored values, FinderInfo and resource data together.
func TestXattrSources(t *testing.T) {
	inline := fixtureBytes(t, AttributeData{RecordType: 0x10, AttrSize: 3}, []byte("val"))
	fsys := attrTestFS(t, attrRecord(t, "user.test", 0, inline))
	record := &FileRecord{FileInfo: HFSPlusCatalogFile{
		FileID: 42, Flags: HFSHasAttributesMask,
		BSDInfo:  BSDInfo{FileMode: 0o100644},
		UserInfo: FinderFileInfo{FinderFlags: 0x4000},
		ResourceFork: ForkData{
			LogicalSize: 3, TotalBlocks: 1,
			Extents: ExtentRecord{{StartBlock: 20, BlockCount: 1}},
		},
	}}
	attrs, err := fsys.readXattrs(42, record)
	if err != nil {
		t.Fatal(err)
	}
	if len(attrs) != 3 {
		t.Fatalf("attribute count = %d, want 3", len(attrs))
	}
	finder := make([]byte, 32)
	finder[8] = 0x40
	for name, want := range map[string]string{
		"user.test":                      "val",
		types.XATTR_FINDER_INFO_EA_NAME:  string(finder),
		types.XATTR_RESOURCEFORK_EA_NAME: "AAA",
	} {
		value, ok := attrs[name]
		if !ok || value.Size != int64(len(want)) {
			t.Fatalf("attribute %q = %+v, want %d bytes", name, value, len(want))
		}
		requireReadAt(t, value, 0, len(want), want, nil)
	}
}
