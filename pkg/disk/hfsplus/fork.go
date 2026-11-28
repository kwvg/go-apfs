package hfsplus

import (
	"fmt"
	"io"
	"math"
)

// File is a bounded raw on-disk view of a volume fork or inline attribute.
// Reads never expose allocation-block padding beyond Size. It does not apply
// mount-time compression filtering, decompression, or private-attribute policy.
type File struct {
	io.ReaderAt
	Size int64
}

// ReadAt reads within Size and returns io.EOF at the logical boundary.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative file offset")
	}
	if off >= f.Size {
		if len(p) == 0 && off == f.Size {
			return 0, nil
		}
		return 0, io.EOF
	}
	requested := len(p)
	if int64(len(p)) > f.Size-off {
		p = p[:f.Size-off]
	}
	n, err := f.ReaderAt.ReadAt(p, off)
	if err == nil && n < len(p) {
		err = io.ErrUnexpectedEOF
	}
	if err == nil && n < requested {
		err = io.EOF
	}
	return n, err
}

type forkExtent struct{ start, count uint64 }

// forkReader maps logical fork offsets over allocation blocks. Extents must
// cover the declared logical size. Zero-length descriptors terminate a list.
type forkReader struct {
	device    io.ReaderAt
	blockSize uint64
	extents   []forkExtent
	size      int64
}

// newForkReader validates complete fork extent coverage before mapping reads.
func newForkReader(
	device io.ReaderAt, blockSize uint32, data ForkData, extra []ExtentDescriptor,
) (*forkReader, error) {
	if blockSize == 0 || data.LogicalSize > math.MaxInt64 {
		return nil, fmt.Errorf("invalid fork size or volume block size")
	}
	fr := &forkReader{
		device: device, blockSize: uint64(blockSize), size: int64(data.LogicalSize),
	}
	var total uint64
	appendExtents := func(ds []ExtentDescriptor) error {
		ended := false
		for _, d := range ds {
			if d.BlockCount == 0 {
				ended = true
				continue
			}
			if ended {
				return fmt.Errorf("nonzero extent follows terminator")
			}
			start, count := uint64(d.StartBlock), uint64(d.BlockCount)
			maxBlock := uint64(math.MaxInt64) / fr.blockSize
			if start > maxBlock || count > maxBlock-start || count > maxBlock-total {
				return fmt.Errorf("fork extent overflows address space")
			}
			total += count
			fr.extents = append(fr.extents, forkExtent{start, count})
		}
		return nil
	}
	if err := appendExtents(data.Extents[:]); err != nil {
		return nil, err
	}
	if err := appendExtents(extra); err != nil {
		return nil, err
	}
	if total != uint64(data.TotalBlocks) {
		return nil, fmt.Errorf(
			"fork descriptors cover %d of %d declared allocation blocks",
			total, data.TotalBlocks,
		)
	}
	if uint64(data.LogicalSize) > total*fr.blockSize {
		return nil, fmt.Errorf(
			"fork extents cover %d bytes, need %d",
			total*fr.blockSize, data.LogicalSize,
		)
	}
	return fr, nil
}

// ReadAt maps a logical range across extents without exposing padding.
func (f *forkReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("negative fork offset")
	}
	if off >= f.size {
		if len(p) == 0 && off == f.size {
			return 0, nil
		}
		return 0, io.EOF
	}
	requested := len(p)
	if int64(len(p)) > f.size-off {
		p = p[:f.size-off]
	}
	done := 0
	logical := uint64(off)
	for _, e := range f.extents {
		extentBytes := e.count * f.blockSize
		if logical >= extentBytes {
			logical -= extentBytes
			continue
		}
		physical := (e.start * f.blockSize) + logical
		take := int(min(uint64(len(p)-done), extentBytes-logical))
		n, err := f.device.ReadAt(p[done:done+take], int64(physical))
		done += n
		logical = 0
		if err != nil && !(err == io.EOF && n == take) {
			return done, err
		}
		if n != take {
			return done, io.ErrUnexpectedEOF
		}
		if done == len(p) {
			break
		}
	}
	if done != len(p) {
		return done, io.ErrUnexpectedEOF
	}
	if done < requested {
		return done, io.EOF
	}
	return done, nil
}
