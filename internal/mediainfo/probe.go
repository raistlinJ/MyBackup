// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	ffprobePath = sync.OnceValue(func() string {
		path, _ := exec.LookPath("ffprobe")
		return path
	})
	probeSlots = make(chan struct{}, 2)
)

func probeDate(ctx context.Context, file *os.File) time.Time {
	ffprobe := ffprobePath()
	if ffprobe == "" {
		return time.Time{}
	}
	select {
	case <-ctx.Done():
		return time.Time{}
	case probeSlots <- struct{}{}:
	}
	defer func() { <-probeSlots }()

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	position, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return time.Time{}
	}
	defer file.Seek(position, io.SeekStart)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return time.Time{}
	}
	data, stderr := runProbe(ctx, ffprobe, file, "fd:")
	if data == nil && strings.Contains(stderr, "Protocol not found") && ctx.Err() == nil {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return time.Time{}
		}
		data, _ = runProbe(ctx, ffprobe, file, "pipe:0")
	}
	if data == nil {
		return time.Time{}
	}
	return probeMetadataDate(data)
}

func runProbe(ctx context.Context, executable string, file *os.File, source string) ([]byte, string) {
	// Restrict demuxers so user files cannot refer to playlists or other inputs.
	const demuxers = "asf,avi,flv,matroska,webm,mpeg,mpegts,mov,mp4,m4a,3gp,3g2,mj2,ogg"
	const tags = "com.apple.quicktime.creationdate,creation_time,date,DATE,DATE_RECORDED,date_recorded"
	command := exec.CommandContext(ctx, executable,
		"-v", "error", "-max_alloc", "33554432", "-nofind_stream_info",
		"-probesize", "1048576", "-protocol_whitelist", "fd,pipe", "-format_whitelist", demuxers,
		"-show_entries", "format_tags="+tags+":stream_tags="+tags,
		"-of", "json", "-i", source)
	var output, stderr probeBuffer
	command.Stdin = file
	command.Stdout = &output
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil, stderr.data.String()
	}
	return output.data.Bytes(), ""
}

type probeBuffer struct {
	data bytes.Buffer
}

func (b *probeBuffer) Write(p []byte) (int, error) {
	const maxOutput = 32 << 10
	if len(p) > maxOutput-b.data.Len() {
		return 0, io.ErrShortWrite
	}
	return b.data.Write(p)
}

func probeMetadataDate(data []byte) time.Time {
	type section struct {
		Tags map[string]string
	}
	var result struct {
		Format  section
		Streams []section
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return time.Time{}
	}
	for _, key := range []string{"com.apple.quicktime.creationdate", "date_recorded", "creation_time", "date"} {
		if date := probeTagDate(result.Format.Tags, key); !date.IsZero() {
			return date
		}
		for _, stream := range result.Streams {
			if date := probeTagDate(stream.Tags, key); !date.IsZero() {
				return date
			}
		}
	}
	return time.Time{}
}

func probeTagDate(tags map[string]string, key string) time.Time {
	for name, value := range tags {
		if strings.EqualFold(name, key) {
			if date := metadataDate(value); !date.IsZero() {
				return date
			}
		}
	}
	return time.Time{}
}
