// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"bytes"
	"encoding/binary"
	"io"
	"time"
)

// HEIFPrimaryItem returns the image item ID and type declared by the container.
func HEIFPrimaryItem(file io.ReaderAt, size int64) (uint32, string) {
	meta, ok := findBox(file, mediaBox{end: size}, 0, "meta")
	if !ok {
		return 0, ""
	}
	id := heifPrimaryID(file, meta)
	if id == 0 {
		return 0, ""
	}
	items, ok := findBox(file, meta, 4, "iinf")
	const maxItemInfoBytes = 256 << 10
	length := items.end - items.offset
	if !ok || length > maxItemInfoBytes {
		return id, ""
	}
	// Read the small table at once to avoid per-item reads from remote storage.
	data := make([]byte, length)
	if _, err := file.ReadAt(data, items.offset); err != nil {
		return id, ""
	}
	_, kind := findHEIFItem(bytes.NewReader(data), mediaBox{end: length}, func(candidate uint32, _ string) bool {
		return candidate == id
	})
	return id, kind
}

func heifPrimaryID(file io.ReaderAt, meta mediaBox) uint32 {
	primary, ok := findBox(file, meta, 4, "pitm")
	if !ok || primary.end-primary.offset < 6 {
		return 0
	}
	var data [8]byte
	length := min(int64(len(data)), primary.end-primary.offset)
	if _, err := file.ReadAt(data[:length], primary.offset); err != nil {
		return 0
	}
	switch {
	case data[0] == 0:
		return uint32(binary.BigEndian.Uint16(data[4:6]))
	case data[0] == 1 && length == 8:
		return binary.BigEndian.Uint32(data[4:8])
	}
	return 0
}

func heifDate(file io.ReaderAt, size int64) time.Time {
	meta, ok := findBox(file, mediaBox{end: size}, 0, "meta")
	if !ok {
		return time.Time{}
	}
	items, ok := findBox(file, meta, 4, "iinf")
	if !ok {
		return time.Time{}
	}
	exifID := heifExifID(file, items)
	if exifID == 0 {
		return time.Time{}
	}
	locations, ok := findBox(file, meta, 4, "iloc")
	if !ok {
		return time.Time{}
	}
	data := heifExifData(file, size, meta, locations, exifID)
	if len(data) < 4 {
		return time.Time{}
	}
	// The Exif item begins with the offset to its TIFF header.
	offset := int64(binary.BigEndian.Uint32(data[:4])) + 4
	if offset >= int64(len(data)) {
		return time.Time{}
	}
	return exifChunk(bytes.NewReader(data), offset, int64(len(data))-offset)
}

func heifExifID(file io.ReaderAt, items mediaBox) uint64 {
	id, _ := findHEIFItem(file, items, func(_ uint32, kind string) bool { return kind == "Exif" })
	return uint64(id)
}

func findHEIFItem(file io.ReaderAt, items mediaBox, match func(uint32, string) bool) (uint32, string) {
	var header [4]byte
	if items.end-items.offset < 6 {
		return 0, ""
	}
	if _, err := file.ReadAt(header[:], items.offset); err != nil {
		return 0, ""
	}
	offset := items.offset + 8
	if header[0] == 0 {
		offset = items.offset + 6
	}
	for range maxChunks {
		item, ok := readBox(file, offset, items.end)
		if !ok {
			break
		}
		offset = item.end
		if item.name != "infe" || item.end-item.offset < 12 {
			continue
		}
		var data [14]byte
		size := min(item.end-item.offset, int64(len(data)))
		if _, err := file.ReadAt(data[:size], item.offset); err != nil {
			continue
		}
		var id uint32
		var kind string
		switch data[0] {
		case 2:
			id, kind = uint32(binary.BigEndian.Uint16(data[4:6])), string(data[8:12])
		case 3:
			if size != 14 {
				continue
			}
			id, kind = binary.BigEndian.Uint32(data[4:8]), string(data[10:14])
		default:
			continue
		}
		if match(id, kind) {
			return id, kind
		}
	}
	return 0, ""
}

type heifItemTable struct {
	data  []byte
	valid bool
}

func (t *heifItemTable) uint(width int) uint64 {
	if width > 8 || width > len(t.data) {
		t.valid = false
		return 0
	}
	var value uint64
	for _, digit := range t.data[:width] {
		value = value<<8 | uint64(digit)
	}
	t.data = t.data[width:]
	return value
}

func heifExifData(file io.ReaderAt, size int64, meta, locations mediaBox, exifID uint64) []byte {
	const maxLocationBytes = 256 << 10
	if length := locations.end - locations.offset; length < 8 || length > maxLocationBytes {
		return nil
	}
	data := make([]byte, locations.end-locations.offset)
	if _, err := file.ReadAt(data, locations.offset); err != nil {
		return nil
	}
	version := data[0]
	if version > 2 {
		return nil
	}
	offsetWidth, lengthWidth := int(data[4]>>4), int(data[4]&15)
	baseWidth, indexWidth := int(data[5]>>4), 0
	if version > 0 {
		indexWidth = int(data[5] & 15)
	}
	idWidth := 2
	if version == 2 {
		idWidth = 4
	}
	table := heifItemTable{data: data[6:], valid: true}
	count := table.uint(idWidth)
	if count > maxChunks {
		return nil
	}
	for range count {
		id := table.uint(idWidth)
		var method uint64
		if version > 0 {
			method = table.uint(2) & 15
		}
		reference := table.uint(2)
		base := table.uint(baseWidth)
		extents := table.uint(2)
		if !table.valid || extents > maxChunks {
			return nil
		}
		if id != exifID {
			skip := int(extents) * (indexWidth + offsetWidth + lengthWidth)
			if skip > len(table.data) {
				return nil
			}
			table.data = table.data[skip:]
			continue
		}
		if reference != 0 || method > 1 {
			return nil
		}
		region := mediaBox{end: size}
		if method == 1 {
			var ok bool
			region, ok = findBox(file, meta, 4, "idat")
			if !ok {
				return nil
			}
		}
		return readHeifExtents(file, region, &table, base, extents, indexWidth, offsetWidth, lengthWidth)
	}
	return nil
}

func readHeifExtents(file io.ReaderAt, region mediaBox, table *heifItemTable, base, extents uint64, indexWidth, offsetWidth, lengthWidth int) []byte {
	available := uint64(region.end - region.offset)
	if base > available {
		return nil
	}
	var result []byte
	for range extents {
		table.uint(indexWidth)
		offset := table.uint(offsetWidth)
		length := table.uint(lengthWidth)
		if !table.valid || offset > available-base || length > available-base-offset || length > uint64(maxExifBytes-len(result)) {
			return nil
		}
		start := len(result)
		result = append(result, make([]byte, int(length))...)
		if _, err := file.ReadAt(result[start:], region.offset+int64(base+offset)); err != nil {
			return nil
		}
	}
	return result
}
