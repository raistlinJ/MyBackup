// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"mybackup/internal/mediainfo"
	"mybackup/internal/storage"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

type thumbnailKey struct {
	file string
	edge int
}

type cachedThumbnail struct {
	key  thumbnailKey
	info fs.FileInfo
	data []byte
}

type thumbnailCache struct {
	mu    sync.Mutex
	list  list.List
	index map[thumbnailKey]*list.Element
	size  int
}

func (c *thumbnailCache) get(key thumbnailKey, info fs.FileInfo) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	item := c.index[key]
	if item == nil {
		return nil
	}
	thumbnail := item.Value.(cachedThumbnail)
	if !sameVersion(info, thumbnail.info) {
		return nil
	}
	c.list.MoveToFront(item)
	return thumbnail.data
}

func (c *thumbnailCache) add(key thumbnailKey, info fs.FileInfo, data []byte) {
	const maxBytes = 16 << 20
	if len(data) > maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.index == nil {
		c.index = make(map[thumbnailKey]*list.Element)
	}
	remove := func(item *list.Element) {
		thumbnail := c.list.Remove(item).(cachedThumbnail)
		delete(c.index, thumbnail.key)
		c.size -= len(thumbnail.data)
	}
	if item := c.index[key]; item != nil {
		remove(item)
	}
	for c.size+len(data) > maxBytes || c.list.Len() >= 256 {
		remove(c.list.Back())
	}
	c.index[key] = c.list.PushFront(cachedThumbnail{key: key, info: info, data: data})
	c.size += len(data)
}

func (h *handler) thumbnail(w http.ResponseWriter, r *http.Request) {
	file, info, name, ok := h.mediaFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	media := mediaFor(name)
	if media.kind != "image" && (media.kind != "video" || h.ffmpeg == "") {
		errorJSON(w, http.StatusNotFound, "This file has no thumbnail.")
		return
	}
	h.serveJPEG(w, r, file, info, name, 480)
}

func (h *handler) serveJPEG(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, name string, edge int) {
	media := mediaFor(name)
	key := thumbnailKey{file: file.Name(), edge: edge}
	root := h.workspace(r).Root
	catalog, id := root.Catalog()
	generation := root.Generation()
	lookup := func() []byte {
		if catalog != nil {
			return catalog.Thumbnail(r.Context(), id, name, edge, info)
		}
		return h.cache.get(key, info)
	}
	data := lookup()
	if data == nil {
		select {
		case <-r.Context().Done():
			return
		case h.workers <- struct{}{}:
		}
		defer func() { <-h.workers }()
		data = lookup()
		if data == nil {
			data = h.renderJPEG(r.Context(), file, media, edge, catalog)
		}
		if data == nil {
			errorJSON(w, http.StatusNotFound, "This image preview is unavailable.")
			return
		}
		if current, err := file.Stat(); err == nil && sameVersion(current, info) {
			if catalog == nil {
				h.cache.add(key, info, data)
			} else {
				_ = root.CacheIfCurrent(generation, func() error { return catalog.SaveThumbnail(r.Context(), id, name, edge, info, data) })
			}
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	modified := info.ModTime()
	if media.isHEIF() {
		// Older clients may have a preview of a different item with the same file mtime.
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(data)))
		modified = time.Time{}
	}
	http.ServeContent(w, r, "preview.jpg", modified, bytes.NewReader(data))
}

func (media mediaFormat) isHEIF() bool {
	return media.mime == "image/heic" || media.mime == "image/heif"
}

func (h *handler) renderJPEG(ctx context.Context, file storage.File, media mediaFormat, edge int, catalog *storage.Catalog) []byte {
	stream := "0:v:0"
	if media.isHEIF() {
		if info, err := file.Stat(); err == nil {
			if id := mediainfo.HEIFPrimaryItem(file, info.Size()); id != 0 {
				stream = "0:i:" + strconv.FormatUint(uint64(id), 10)
			}
		}
	}
	if localHandle(file) == nil {
		if media.kind == "image" {
			if data := nativeJPEG(file, edge); data != nil {
				return data
			}
		}
		if h.ffmpeg == "" {
			return nil
		}
		// FFmpeg needs seekable input for formats with an index at the end.
		// The catalog directory stays writable in the read-only Docker container.
		var tmp *os.File
		var err error
		if catalog != nil {
			tmp, err = catalog.CreatePreviewFile()
		} else {
			tmp, err = os.CreateTemp("", "mybackup-preview-*")
		}
		if err != nil {
			return nil
		}
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}()
		_ = os.Remove(tmp.Name()) // Unix can unlink the scratch file while it is open.
		if _, err = file.Seek(0, io.SeekStart); err != nil {
			return nil
		}
		if _, err = io.Copy(tmp, contextReader{ctx: ctx, input: file}); err != nil {
			return nil
		}
		file = tmp
	}
	if h.ffmpeg != "" {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		for _, source := range []string{"fd:", "pipe:0"} {
			if _, err := file.Seek(0, io.SeekStart); err != nil || ctx.Err() != nil {
				return nil
			}
			if data := ffmpegJPEG(ctx, h.ffmpeg, file, source, stream, edge); data != nil {
				return data
			}
		}
	}
	if media.kind == "image" && ctx.Err() == nil {
		return nativeJPEG(file, edge)
	}
	return nil
}

func ffmpegJPEG(ctx context.Context, ffmpeg string, file storage.File, source, stream string, edge int) []byte {
	// A seekable descriptor supports ordinary MP4 files without exposing the disk path to FFmpeg.
	// Exclude demuxers that accept manifests or reference other input sources.
	demuxers := "asf,avi,bmp_pipe,flv,gif,gif_pipe,jpeg_pipe,matroska,webm,mjpeg,mpeg,mpegts,mov,mp4,m4a,3gp,3g2,mj2,ogg,png_pipe,tiff_pipe,webp_pipe"
	size := strconv.Itoa(edge)
	scale := "scale='min(" + size + ",iw)':'min(" + size + ",ih)':force_original_aspect_ratio=decrease"
	command := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-nostdin", "-max_alloc", "100663296",
		"-protocol_whitelist", "fd,pipe", "-format_whitelist", demuxers,
		"-threads", "1", "-max_pixels", "60000000", "-i", source, "-map", stream, "-frames:v", "1",
		"-filter_threads", "1", "-vf", scale, "-threads", "1", "-q:v", "4",
		"-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
	command.Stdin = file
	output := boundedBuffer{limit: 8 << 20}
	command.Stdout = &output
	if err := command.Run(); err != nil || output.data.Len() == 0 {
		return nil
	}
	return output.data.Bytes()
}

type boundedBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(data []byte) (int, error) {
	if len(data) > b.limit-b.data.Len() {
		return 0, errors.New("preview exceeds the size limit")
	}
	return b.data.Write(data)
}

func nativeJPEG(file storage.File, edge int) []byte {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	config, _, err := image.DecodeConfig(file)
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 40_000_000/config.Height {
		return nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	photo, _, err := image.Decode(file)
	if err != nil {
		return nil
	}
	bounds := photo.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	largest := max(width, height, edge)
	width, height = max(1, width*edge/largest), max(1, height*edge/largest)
	thumbnail := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			sample := photo.At(bounds.Min.X+x*bounds.Dx()/width, bounds.Min.Y+y*bounds.Dy()/height)
			r, g, b, a := sample.RGBA()
			thumbnail.SetRGBA(x, y, color.RGBA{uint8((r + 65535 - a) >> 8), uint8((g + 65535 - a) >> 8), uint8((b + 65535 - a) >> 8), 255})
		}
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, thumbnail, &jpeg.Options{Quality: 82}); err != nil {
		return nil
	}
	return output.Bytes()
}

func sameVersion(left, right fs.FileInfo) bool {
	return storage.SameFile(left, right) && left.Size() == right.Size() && left.ModTime().Equal(right.ModTime()) && changeTime(left) == changeTime(right)
}
