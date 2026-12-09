// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPhotoCaptureDate(t *testing.T) {
	// TIFF IFD0 points to the camera's Exif directory with original time and offset.
	exif := []byte{
		'I', 'I', 42, 0, 8, 0, 0, 0,
		1, 0, 0x69, 0x87, 4, 0, 1, 0, 0, 0, 26, 0, 0, 0, 0, 0, 0, 0,
		2, 0,
		3, 0x90, 2, 0, 20, 0, 0, 0, 56, 0, 0, 0,
		0x11, 0x90, 2, 0, 7, 0, 0, 0, 76, 0, 0, 0,
		0, 0, 0, 0,
	}
	exif = append(exif, "2024:06:30 23:30:00\x00-07:00\x00"...)
	jpeg := binary.BigEndian.AppendUint16([]byte{0xff, 0xd8, 0xff, 0xe1}, uint16(len(exif)+8))
	jpeg = append(append(jpeg, "Exif\x00\x00"...), exif...)
	png := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), uint32(len(exif)))
	png = append(append(png, "eXIf"...), exif...)
	webp := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(exif)+len(exif)%2+12))
	webp = binary.LittleEndian.AppendUint32(append(webp, "WEBPEXIF"...), uint32(len(exif)))
	webp = append(webp, exif...)
	if len(exif)%2 == 1 {
		webp = append(webp, 0)
	}

	item := testBox("infe", append([]byte{2, 0, 0, 0, 0, 7, 0, 0}, "Exif"...))
	items := testBox("iinf", append([]byte{0, 0, 0, 0, 0, 1}, item...))
	locations := []byte{1, 0, 0, 0, 0x44, 0, 0, 1, 0, 7, 0, 1, 0, 0, 0, 1}
	locations = binary.BigEndian.AppendUint32(locations, 0)
	locations = binary.BigEndian.AppendUint32(locations, uint32(len(exif)+4))
	container := append(items, testBox("iloc", locations)...)
	container = append(container, testBox("idat", append(make([]byte, 4), exif...))...)
	heic := testBox("meta", append(make([]byte, 4), container...))

	for _, test := range []struct {
		name string
		data []byte
		want string
	}{
		{"photo.jpg", jpeg, "2024-06-30T23:30:00-07:00"},
		{"photo.png", png, "2024-06-30T23:30:00-07:00"},
		{"photo.tiff", exif, "2024-06-30T23:30:00-07:00"},
		{"photo.webp", webp, "2024-06-30T23:30:00-07:00"},
		{"photo.heic", heic, "2024-06-30T23:30:00-07:00"},
		{"truncated.jpg", jpeg[:len(jpeg)-28], time.Time{}.Format(time.RFC3339)},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := testFile(t, test.name, test.data)
			if _, err := file.Seek(3, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			date := Taken(t.Context(), file, test.name)
			if got := date.Format(time.RFC3339); got != test.want {
				t.Fatalf("capture date is %s, want %s", got, test.want)
			}
			if pos, err := file.Seek(0, io.SeekCurrent); err != nil || pos != 3 {
				t.Fatalf("file position is %d, want 3 (%v)", pos, err)
			}
		})
	}
}

func TestQuickTimeCaptureDate(t *testing.T) {
	epoch := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	created := time.Date(2018, 4, 15, 10, 11, 12, 0, time.UTC)
	header := testBox("mvhd", binary.BigEndian.AppendUint64([]byte{1, 0, 0, 0}, uint64(created.Unix()-epoch)))
	key := testBox("mdta", []byte("com.apple.quicktime.creationdate"))
	keys := testBox("keys", append([]byte{0, 0, 0, 0, 0, 0, 0, 1}, key...))
	const localDate = "2022-07-04T23:30:00-07:00"
	value := testBox("data", append(make([]byte, 8), localDate...))
	items := testBox("ilst", testBox("\x00\x00\x00\x01", value))
	meta := testBox("meta", append(make([]byte, 4), append(keys, items...)...))
	for _, test := range []struct {
		data []byte
		date string
	}{
		{header, created.Format(time.RFC3339)},
		{append(header, testBox("udta", meta)...), localDate},
	} {
		file := testFile(t, "clip.mov", testBox("moov", test.data))
		if actual := Taken(t.Context(), file, "clip.mov").Format(time.RFC3339); actual != test.date {
			t.Fatalf("capture date is %s, want %s", actual, test.date)
		}
	}
}

func TestUploadWithPreservedModificationTime(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("this platform uses modification time")
	}
	start := time.Now()
	file := testFile(t, "photo.png", nil)
	old := time.Date(2001, 1, 19, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(file.Name(), old, old); err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	uploaded := Uploaded(file, info)
	if uploaded.Before(start.Add(-time.Second)) || uploaded.After(time.Now()) {
		t.Fatalf("upload date is %s, want file creation around %s", uploaded, start)
	}
}

func testBox(name string, data []byte) []byte {
	box := binary.BigEndian.AppendUint32(nil, uint32(len(data)+8))
	return append(append(box, name...), data...)
}

func testFile(t *testing.T, name string, data []byte) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}
