// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"encoding/binary"
	"io"
	"time"
)

type mediaBox struct {
	name        string
	offset, end int64
}

func readBox(file io.ReaderAt, offset, end int64) (mediaBox, bool) {
	var header [16]byte
	if offset < 0 || end-offset < 8 {
		return mediaBox{}, false
	}
	if _, err := file.ReadAt(header[:8], offset); err != nil {
		return mediaBox{}, false
	}
	headerSize := uint64(8)
	size := uint64(binary.BigEndian.Uint32(header[:4]))
	switch size {
	case 0:
		size = uint64(end - offset)
	case 1:
		if end-offset < 16 {
			return mediaBox{}, false
		}
		if _, err := file.ReadAt(header[8:], offset+8); err != nil {
			return mediaBox{}, false
		}
		size = binary.BigEndian.Uint64(header[8:])
		headerSize = 16
	}
	if size < headerSize || size > uint64(end-offset) {
		return mediaBox{}, false
	}
	return mediaBox{string(header[4:8]), offset + int64(headerSize), offset + int64(size)}, true
}

func findBox(file io.ReaderAt, parent mediaBox, skip int64, name string) (mediaBox, bool) {
	offset := parent.offset + skip
	for range maxChunks {
		box, ok := readBox(file, offset, parent.end)
		if !ok {
			break
		}
		if box.name == name {
			return box, true
		}
		offset = box.end
	}
	return mediaBox{}, false
}

func quickTimeDate(file io.ReaderAt, size int64) time.Time {
	movie, ok := findBox(file, mediaBox{end: size}, 0, "moov")
	if !ok {
		return time.Time{}
	}
	if date := quickTimeMetadata(file, movie); !date.IsZero() {
		return date
	}
	if user, ok := findBox(file, movie, 0, "udta"); ok {
		if date := quickTimeMetadata(file, user); !date.IsZero() {
			return date
		}
		if day, ok := findBox(file, user, 0, "\xa9day"); ok {
			if date := boxDate(file, day, 4); !date.IsZero() {
				return date
			}
		}
	}
	if header, ok := findBox(file, movie, 0, "mvhd"); ok {
		return movieHeaderDate(file, header)
	}
	return time.Time{}
}

func quickTimeMetadata(file io.ReaderAt, parent mediaBox) time.Time {
	meta, ok := findBox(file, parent, 0, "meta")
	if !ok {
		return time.Time{}
	}
	keys, ok := findBox(file, meta, 4, "keys")
	skip := int64(4)
	if !ok {
		// QuickTime also writes a meta box without the ISO full-box header.
		keys, ok = findBox(file, meta, 0, "keys")
		skip = 0
	}
	if !ok {
		return time.Time{}
	}
	items, ok := findBox(file, meta, skip, "ilst")
	if !ok {
		return time.Time{}
	}
	const dateKey = "com.apple.quicktime.creationdate"
	offset := keys.offset + 8
	for index := uint32(1); index <= maxChunks; index++ {
		key, ok := readBox(file, offset, keys.end)
		if !ok {
			break
		}
		if key.name == "mdta" && key.end-key.offset == int64(len(dateKey)) {
			var data [len(dateKey)]byte
			if _, err := file.ReadAt(data[:], key.offset); err == nil && string(data[:]) == dateKey {
				var name [4]byte
				binary.BigEndian.PutUint32(name[:], index)
				if item, ok := findBox(file, items, 0, string(name[:])); ok {
					if value, ok := findBox(file, item, 0, "data"); ok {
						return boxDate(file, value, 8)
					}
				}
			}
		}
		offset = key.end
	}
	return time.Time{}
}

func boxDate(file io.ReaderAt, box mediaBox, skip int64) time.Time {
	var date [128]byte
	size := box.end - box.offset - skip
	if size <= 0 || size > int64(len(date)) {
		return time.Time{}
	}
	if _, err := file.ReadAt(date[:size], box.offset+skip); err != nil {
		return time.Time{}
	}
	return metadataDate(string(date[:size]))
}

func movieHeaderDate(file io.ReaderAt, header mediaBox) time.Time {
	var data [12]byte
	size := min(header.end-header.offset, int64(len(data)))
	if size < 8 {
		return time.Time{}
	}
	if _, err := file.ReadAt(data[:size], header.offset); err != nil {
		return time.Time{}
	}
	var seconds uint64
	switch data[0] {
	case 0:
		seconds = uint64(binary.BigEndian.Uint32(data[4:8]))
	case 1:
		if size == 12 {
			seconds = binary.BigEndian.Uint64(data[4:])
		}
	}
	epoch := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	latest := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC).Unix()
	if seconds == 0 || seconds > uint64(latest-epoch) {
		return time.Time{}
	}
	return time.Unix(epoch+int64(seconds), 0).UTC()
}
