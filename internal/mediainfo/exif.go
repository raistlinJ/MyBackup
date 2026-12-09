// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	maxExifBytes = 1 << 20
	maxChunks    = 4096
)

func jpegDate(file io.ReaderAt) time.Time {
	var signature [2]byte
	if _, err := file.ReadAt(signature[:], 0); err != nil || signature != [2]byte{0xff, 0xd8} {
		return time.Time{}
	}
	var marker [4]byte
	offset := int64(len(signature))
	for range maxChunks {
		if _, err := file.ReadAt(marker[:], offset); err != nil || marker[0] != 0xff {
			break
		}
		if marker[1] == 0xff {
			offset++
			continue
		}
		if marker[1] == 0xda || marker[1] == 0xd9 {
			break
		}
		size := int64(binary.BigEndian.Uint16(marker[2:4]))
		if size < 2 {
			break
		}
		if marker[1] == 0xe1 {
			if date := exifChunk(file, offset+4, size-2); !date.IsZero() {
				return date
			}
		}
		offset += 2 + size
	}
	return time.Time{}
}

func pngDate(file io.ReaderAt) time.Time {
	var signature [8]byte
	if _, err := file.ReadAt(signature[:], 0); err != nil || string(signature[:]) != "\x89PNG\r\n\x1a\n" {
		return time.Time{}
	}
	var chunk [8]byte
	offset := int64(len(signature))
	for range maxChunks {
		if _, err := file.ReadAt(chunk[:], offset); err != nil {
			break
		}
		size := int64(binary.BigEndian.Uint32(chunk[:4]))
		switch string(chunk[4:]) {
		case "eXIf":
			return exifChunk(file, offset+8, size)
		case "IEND":
			return time.Time{}
		}
		offset += size + 12
	}
	return time.Time{}
}

func webpDate(file io.ReaderAt) time.Time {
	var signature [12]byte
	if _, err := file.ReadAt(signature[:], 0); err != nil || string(signature[:4]) != "RIFF" || string(signature[8:]) != "WEBP" {
		return time.Time{}
	}
	end := int64(binary.LittleEndian.Uint32(signature[4:8])) + 8
	var chunk [8]byte
	offset := int64(len(signature))
	for range maxChunks {
		if offset+8 > end {
			break
		}
		if _, err := file.ReadAt(chunk[:], offset); err != nil {
			break
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		if size > end-offset-8 {
			break
		}
		if string(chunk[:4]) == "EXIF" {
			return exifChunk(file, offset+8, size)
		}
		offset += 8 + size + size%2
	}
	return time.Time{}
}

func exifChunk(file io.ReaderAt, offset, size int64) time.Time {
	if size < 8 || size > maxExifBytes {
		return time.Time{}
	}
	var prefix [6]byte
	if _, err := file.ReadAt(prefix[:], offset); err != nil {
		return time.Time{}
	}
	if string(prefix[:]) == "Exif\x00\x00" {
		offset += int64(len(prefix))
		size -= int64(len(prefix))
	}
	return exifDate(io.NewSectionReader(file, offset, size))
}

func exifDate(file io.ReaderAt) time.Time {
	var header [8]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return time.Time{}
	}
	var order binary.ByteOrder
	switch string(header[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return time.Time{}
	}
	offset := order.Uint32(header[4:8])
	first := readExifDirectory(file, order, offset)
	exif := readExifDirectory(file, order, first.exifOffset)
	for _, dates := range []exifDirectory{exif, first} {
		if date := dates.original.date(); !date.IsZero() {
			return date
		}
	}
	for _, dates := range []exifDirectory{exif, first} {
		if date := dates.digitized.date(); !date.IsZero() {
			return date
		}
	}
	return time.Time{}
}

type exifTimestamp struct {
	value, timezone, subsecond string
}

func (stamp exifTimestamp) date() time.Time {
	date := metadataDate(stamp.value + stamp.timezone)
	if date.IsZero() && stamp.timezone != "" {
		date = metadataDate(stamp.value)
	}
	if !date.IsZero() && len(stamp.subsecond) > 0 && date.Nanosecond() == 0 {
		precision := stamp.subsecond[:min(len(stamp.subsecond), 9)]
		if nanos, err := strconv.ParseUint(precision+strings.Repeat("0", 9-len(precision)), 10, 32); err == nil {
			date = date.Add(time.Duration(nanos))
		}
	}
	return date
}

type exifDirectory struct {
	exifOffset uint32
	original   exifTimestamp
	digitized  exifTimestamp
}

func readExifDirectory(file io.ReaderAt, order binary.ByteOrder, offset uint32) exifDirectory {
	var directory exifDirectory
	if offset < 8 {
		return directory
	}
	var size [2]byte
	if _, err := file.ReadAt(size[:], int64(offset)); err != nil {
		return directory
	}
	count := int(order.Uint16(size[:]))
	if count > maxChunks {
		return directory
	}
	table := make([]byte, count*12)
	if _, err := file.ReadAt(table, int64(offset)+2); err != nil {
		return directory
	}
	for entry := range count {
		raw := table[entry*12 : (entry+1)*12]
		switch order.Uint16(raw[:2]) {
		case 0x8769:
			if order.Uint16(raw[2:4]) == 4 && order.Uint32(raw[4:8]) == 1 {
				directory.exifOffset = order.Uint32(raw[8:])
			}
		case 0x9003:
			directory.original.value = readExifText(file, order, raw)
		case 0x9004:
			directory.digitized.value = readExifText(file, order, raw)
		case 0x9011:
			directory.original.timezone = readExifText(file, order, raw)
		case 0x9012:
			directory.digitized.timezone = readExifText(file, order, raw)
		case 0x9291:
			directory.original.subsecond = readExifText(file, order, raw)
		case 0x9292:
			directory.digitized.subsecond = readExifText(file, order, raw)
		}
	}
	return directory
}

func readExifText(file io.ReaderAt, order binary.ByteOrder, entry []byte) string {
	const ascii = 2
	size := order.Uint32(entry[4:8])
	var buffer [64]byte
	if order.Uint16(entry[2:4]) != ascii || size == 0 || size > uint32(len(buffer)) {
		return ""
	}
	data := entry[8:]
	if size > 4 {
		data = buffer[:size]
		if _, err := file.ReadAt(data, int64(order.Uint32(entry[8:]))); err != nil {
			return ""
		}
	}
	return strings.TrimSpace(strings.TrimRight(string(data[:size]), "\x00"))
}
