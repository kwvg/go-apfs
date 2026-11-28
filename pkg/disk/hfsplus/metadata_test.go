package hfsplus

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

// metadataTestFS builds a catalog fixture containing the supplied records.
func metadataTestFS(records ...BTRecord) *HFSPlus {
	return &HFSPlus{catalogBTree: &BTree{Root: &BTNode{
		Descriptor: BTNodeDescriptor{Kind: BTLeafNodeKind}, Records: records,
	}}}
}

// TestMetadataRecords checks file and folder fields projected into metadata.
func TestMetadataRecords(t *testing.T) {
	const ts hfsTime = 3_900_000_000
	const routedTime = int64(1_817_155_200)
	file := &FileRecord{FileInfo: HFSPlusCatalogFile{
		FileID: 42, CreateDate: ts, ContentModDate: ts + 1,
		AttributeModDate: ts + 2, AccessDate: ts + 3,
		BSDInfo: BSDInfo{
			OwnerID: 501, GroupID: 20, OwnerFlags: 0x12, AdminFlags: 0x34,
			FileMode: 0o100640,
		},
	}}
	folder := &FolderRecord{FolderInfo: HFSPlusCatalogFolder{
		FolderID: HFSRootFolderID, CreateDate: ts,
		BSDInfo: BSDInfo{OwnerID: 0, GroupID: 80, FileMode: 0o40755},
	}}
	fsys := metadataTestFS(file, folder)

	got, err := fsys.ReadMetadataID(42)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != 0o100640 || got.UID != 501 || got.GID != 20 || got.BSDFlags != 0x00340012 {
		t.Fatalf("unexpected file metadata: %+v", got)
	}
	if !got.Created.Equal(time.Unix(routedTime, 0).UTC()) ||
		!got.Modified.Equal(time.Unix(routedTime+1, 0).UTC()) ||
		!got.Changed.Equal(time.Unix(routedTime+2, 0).UTC()) ||
		!got.Accessed.Equal(time.Unix(routedTime+3, 0).UTC()) {
		t.Fatalf("unexpected file timestamps: %+v", got)
	}

	got, err = fsys.ReadMetadataID(HFSRootFolderID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != 0o40755 || got.GID != 80 ||
		!got.Created.Equal(time.Unix(routedTime, 0).UTC()) {
		t.Fatalf("unexpected root folder metadata: %+v", got)
	}
}

// TestMetadataErrors checks missing, duplicate, and expanded-time records.
func TestMetadataErrors(t *testing.T) {
	f := &FileRecord{FileInfo: HFSPlusCatalogFile{FileID: 9}}
	fsys := metadataTestFS(f)
	if _, err := fsys.ReadMetadataID(10); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing record error = %v, want fs.ErrNotExist", err)
	}
	fsys = metadataTestFS(f, &FolderRecord{FolderInfo: HFSPlusCatalogFolder{FolderID: 9}})
	if _, err := fsys.ReadMetadataID(9); err == nil {
		t.Fatal("duplicate file/folder catalog ID unexpectedly succeeded")
	}
	f.FileInfo.Flags = expandedCatalogTimesMask
	f.FileInfo.CreateDate = 1
	got, err := metadataTestFS(f).ReadMetadataID(9)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Unix(1, 0).UTC(); !got.Created.Equal(want) {
		t.Fatalf("expanded timestamp = %s, want %s", got.Created, want)
	}

	f.FileInfo.UserInfo = FinderFileInfo{
		FileType: directoryAliasType, FileCreator: directoryAliasCreator,
	}
	f.FileInfo.Flags = HFSHasLinkChainMask
	if _, err := metadataTestFS(f).ReadMetadataID(9); err == nil {
		t.Fatal("directory hard-link alias unexpectedly returned link metadata")
	}
}

// TestCatalogTime checks HFS catalog time conversion and boundary values.
func TestCatalogTime(t *testing.T) {
	for name, tc := range map[string]struct {
		disk     uint32
		unix     int64
		expanded bool
	}{
		"legacy/before epoch": {disk: 2_082_844_799, unix: 0},
		"legacy/epoch":        {disk: 2_082_844_800, unix: 0},
		"legacy/after epoch":  {disk: 2_082_844_801, unix: 1},
		"legacy/zero":         {disk: 0, unix: 0},
		"legacy/recent":       {disk: 3_900_000_000, unix: 1_817_155_200},
		"legacy/maximum":      {disk: 4_294_967_295, unix: 2_212_122_495},
		"expanded/zero":       {disk: 0, unix: 0, expanded: true},
		"expanded/one":        {disk: 1, unix: 1, expanded: true},
		"expanded/maximum":    {disk: 4_294_967_295, unix: 4_294_967_295, expanded: true},
	} {
		t.Run(name, func(t *testing.T) {
			got := hfsCatalogTime(hfsTime(tc.disk), tc.expanded)
			want := time.Unix(tc.unix, 0).UTC()
			if !got.Equal(want) {
				t.Errorf("disk time %d = %s, want Unix second %d (%s)",
					tc.disk, got, tc.unix, want)
			}
		})
	}
}
