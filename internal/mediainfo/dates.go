// Copyright © 2026 Jaime C. Acosta

// Package mediainfo reads capture dates without decoding photo or video pixels.
package mediainfo

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
)

type MediaFile interface {
	io.ReaderAt
	io.ReadSeeker
	Stat() (fs.FileInfo, error)
}

// Taken returns the capture time from embedded media metadata, or the zero time.
// Camera metadata without a timezone is interpreted as UTC.
func Taken(ctx context.Context, file MediaFile, filename string) time.Time {
	if ctx.Err() != nil {
		return time.Time{}
	}
	switch strings.ToLower(path.Ext(filename)) {
	case ".jpeg", ".jpg":
		return jpegDate(file)
	case ".png":
		return pngDate(file)
	case ".tif", ".tiff":
		return exifDate(file)
	case ".webp":
		return webpDate(file)
	case ".avif", ".heic", ".heif":
		if info, err := file.Stat(); err == nil {
			return heifDate(file, info.Size())
		}
	case ".3gp", ".m4v", ".mov", ".mp4":
		if info, err := file.Stat(); err == nil {
			if date := quickTimeDate(file, info.Size()); !date.IsZero() {
				return date
			}
		}
		return probeDate(ctx, file)
	case ".avi", ".flv", ".mkv", ".mpeg", ".mpg", ".mts", ".ogv", ".webm", ".wmv":
		return probeDate(ctx, file)
	}
	return time.Time{}
}

// Uploaded uses the file's creation time when the filesystem records it.
// On filesystems that do not, inode change time approximates the upload time
// even when the transfer preserved the original modification time.
func Uploaded(file MediaFile, info fs.FileInfo) time.Time {
	local, _ := file.(*os.File)
	if date := storedAt(local, info); !date.IsZero() {
		return date.UTC()
	}
	return info.ModTime().UTC()
}

func metadataDate(value string) time.Time {
	value = strings.TrimSpace(strings.TrimRight(value, "\x00"))
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05-0700",
		"2006-01-02 15:04:05",
		"2006:01:02 15:04:05Z07:00",
		"2006:01:02 15:04:05",
		time.DateOnly,
	} {
		if date, err := time.Parse(layout, value); err == nil && date.Year() > 0 {
			return date
		}
	}
	return time.Time{}
}
