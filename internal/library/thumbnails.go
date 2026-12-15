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
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"mybackup/internal/mediainfo"
	"mybackup/internal/storage"
)

const (
	thumbnailEdge     = 480
	previewEdge       = 1920
	fullSizeEdge      = 0
	fullSizeMaxPixels = 60_000_000
	fullSizeJPEGMax   = 32 << 20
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
	mu       sync.Mutex
	list     list.List
	index    map[thumbnailKey]*list.Element
	size     int
	maxBytes int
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
	maxBytes := c.maxBytes
	if maxBytes == 0 {
		maxBytes = 16 << 20
	}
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
	h.serveJPEG(w, r, file, info, name, thumbnailEdge, h.workspace(r).Root, false, "")
}

func (h *handler) downloadHEIFAsJPEG(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, name string, root *storage.Root, guest bool) {
	media := mediaFor(name)
	if !media.isHEIF() || !h.canRenderImage(media) {
		errorJSON(w, http.StatusUnsupportedMediaType, "JPG download is unavailable for this file.")
		return
	}
	filename := info.Name()
	filename = strings.TrimSuffix(filename, filepath.Ext(filename)) + ".jpg"
	h.serveJPEG(w, r, file, info, name, fullSizeEdge, root, guest, filename)
}

func (h *handler) serveJPEG(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, name string, edge int, root *storage.Root, guest bool, attachment string) {
	ctx := r.Context()
	cachedOnly := edge == thumbnailEdge && r.URL.Query().Get("cached") == "1"
	data := h.jpegPreview(ctx, file, info, name, edge, root, cachedOnly)
	if data == nil {
		if ctx.Err() != nil {
			return
		}
		switch {
		case cachedOnly:
			w.Header().Set("Cache-Control", "private, no-store")
			w.WriteHeader(http.StatusNotFound)
		case attachment != "":
			errorJSON(w, http.StatusUnprocessableEntity, "This image could not be converted to JPG.")
		default:
			errorJSON(w, http.StatusNotFound, "This image preview is unavailable.")
		}
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if attachment != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": attachment}))
	}
	modified := info.ModTime()
	if mediaFor(name).isHEIF() {
		// Older clients may have a preview of a different item with the same file mtime.
		if !guest && attachment == "" {
			w.Header().Set("Cache-Control", "private, no-cache")
		}
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(data)))
		modified = time.Time{}
	}
	http.ServeContent(w, r, "preview.jpg", modified, bytes.NewReader(data))
}

func (h *handler) jpegPreview(ctx context.Context, file storage.File, info fs.FileInfo, name string, edge int, root *storage.Root, cachedOnly bool) []byte {
	media := mediaFor(name)
	key := thumbnailKey{file: file.Name(), edge: edge}
	cache := &h.cache
	if edge == fullSizeEdge {
		cache = &h.fullSizeCache
	}
	catalog, id := root.Catalog()
	generation := root.Generation()
	lookup := func() []byte {
		if catalog != nil {
			return catalog.Thumbnail(ctx, id, name, edge, info)
		}
		return cache.get(key, info)
	}
	data := lookup()
	if data != nil || cachedOnly {
		return data
	}
	select {
	case <-ctx.Done():
		return nil
	case h.workers <- struct{}{}:
	}
	defer func() { <-h.workers }()
	if data = lookup(); data != nil {
		return data
	}
	data = h.renderJPEG(ctx, file, media, edge, catalog)
	if data != nil {
		if current, err := file.Stat(); err == nil && sameVersion(current, info) {
			if catalog == nil {
				cache.add(key, info, data)
			} else {
				_ = root.CacheIfCurrent(generation, func() error { return catalog.SaveThumbnail(ctx, id, name, edge, info, data) })
			}
		}
	}
	return data
}

func (media mediaFormat) isHEIF() bool {
	return media.mime == "image/heic" || media.mime == "image/heif"
}

func (h *handler) canRenderImage(media mediaFormat) bool {
	return media.kind == "image" && (h.ffmpeg != "" || (media.isHEIF() && h.heifConverter != ""))
}

func (h *handler) renderJPEG(ctx context.Context, file storage.File, media mediaFormat, edge int, catalog *storage.Catalog) []byte {
	if media.isHEIF() {
		return h.renderHEIFPreview(ctx, file, edge, catalog)
	}
	if media.kind == "image" && localHandle(file) == nil {
		if data := nativeJPEG(file, edge); data != nil {
			return data
		}
	}
	if h.ffmpeg != "" {
		if data := h.renderFFmpegJPEG(ctx, file, "0:v:0", edge, catalog); data != nil {
			return data
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if media.kind == "image" && localHandle(file) != nil {
		return nativeJPEG(file, edge)
	}
	return nil
}

func (h *handler) renderHEIFPreview(ctx context.Context, file storage.File, edge int, catalog *storage.Catalog) []byte {
	if h.ffmpeg == "" {
		return h.renderHEIFJPEG(ctx, file, edge, catalog)
	}
	stream := "0:v:0"
	if info, err := file.Stat(); err == nil {
		id, kind := mediainfo.HEIFPrimaryItem(file, info.Size())
		if id != 0 {
			stream = "0:i:" + strconv.FormatUint(uint64(id), 10)
		}
		if kind == "grid" && h.heifConverter != "" {
			// FFmpeg may expose individual tiles without exposing the assembled primary image.
			if data := h.renderHEIFJPEG(ctx, file, edge, catalog); data != nil || ctx.Err() != nil {
				return data
			}
			return h.renderFFmpegJPEG(ctx, file, stream, edge, catalog)
		}
	}
	if data := h.renderFFmpegJPEG(ctx, file, stream, edge, catalog); data != nil || ctx.Err() != nil {
		return data
	}
	return h.renderHEIFJPEG(ctx, file, edge, catalog)
}

func (h *handler) renderFFmpegJPEG(ctx context.Context, file storage.File, stream string, edge int, catalog *storage.Catalog) []byte {
	if localHandle(file) == nil {
		// FFmpeg needs seekable input for formats with an index at the end.
		tmp, err := createPreviewFile(catalog)
		if err != nil {
			return nil
		}
		defer func() {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}()
		_ = os.Remove(tmp.Name()) // Unix can unlink the scratch file while it is open.
		if err = copyPreviewInput(ctx, file, tmp); err != nil {
			return nil
		}
		file = tmp
	}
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
	return nil
}

func (h *handler) renderHEIFJPEG(ctx context.Context, file storage.File, edge int, catalog *storage.Catalog) []byte {
	if h.heifConverter == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	input, err := createPreviewFile(catalog)
	if err != nil {
		return nil
	}
	defer os.Remove(input.Name())
	err = copyPreviewInput(ctx, file, input)
	if closeErr := input.Close(); err != nil || closeErr != nil {
		return nil
	}
	output, err := createPreviewFile(catalog)
	if err != nil {
		return nil
	}
	defer os.Remove(output.Name())
	if err := output.Close(); err != nil {
		return nil
	}
	edgeArg := strconv.Itoa(edge)
	if edge == fullSizeEdge {
		// Retain the size of any image within our full-size pixel limit.
		edgeArg = strconv.Itoa(fullSizeMaxPixels)
	}
	args := []string{"-p", "-s", edgeArg, input.Name(), output.Name()}
	if filepath.Base(h.heifConverter) == "sips" {
		args = []string{"-s", "format", "png"}
		if edge != fullSizeEdge {
			args = append(args, "-Z", edgeArg)
		}
		args = append(args, input.Name(), "--out", output.Name())
	}
	if err := exec.CommandContext(ctx, h.heifConverter, args...).Run(); err != nil {
		return nil
	}
	png, err := os.Open(output.Name())
	if err != nil {
		return nil
	}
	defer png.Close()
	return nativeJPEG(png, edge)
}

func createPreviewFile(catalog *storage.Catalog) (*os.File, error) {
	if catalog != nil {
		return catalog.CreatePreviewFile()
	}
	return os.CreateTemp("", "mybackup-preview-*")
}

func copyPreviewInput(ctx context.Context, source storage.File, output *os.File) error {
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err := io.Copy(output, contextReader{ctx: ctx, input: source})
	return err
}

func ffmpegJPEG(ctx context.Context, ffmpeg string, file storage.File, source, stream string, edge int) []byte {
	// A seekable descriptor supports ordinary MP4 files without exposing the disk path to FFmpeg.
	// Exclude demuxers that accept manifests or reference other input sources.
	demuxers := "asf,avi,bmp_pipe,flv,gif,gif_pipe,jpeg_pipe,matroska,webm,mjpeg,mpeg,mpegts,mov,mp4,m4a,3gp,3g2,mj2,ogg,png_pipe,tiff_pipe,webp_pipe"
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-max_alloc", "100663296",
		"-protocol_whitelist", "fd,pipe", "-format_whitelist", demuxers,
		"-threads", "1", "-max_pixels", "60000000", "-i", source, "-map", stream, "-frames:v", "1",
		"-filter_threads", "1",
	}
	limit := 8 << 20
	if edge == fullSizeEdge {
		limit = fullSizeJPEGMax
	} else {
		size := strconv.Itoa(edge)
		scale := "scale='min(" + size + ",iw)':'min(" + size + ",ih)':force_original_aspect_ratio=decrease"
		args = append(args, "-vf", scale)
	}
	args = append(args, "-threads", "1", "-q:v", "4", "-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
	command := exec.CommandContext(ctx, ffmpeg, args...)
	command.Stdin = file
	output := boundedBuffer{limit: limit}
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
	maxPixels := 40_000_000
	if edge == fullSizeEdge {
		maxPixels = fullSizeMaxPixels
	}
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > maxPixels/config.Height {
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
	if edge == fullSizeEdge {
		if transparency, ok := photo.(interface{ Opaque() bool }); ok && !transparency.Opaque() {
			opaque := image.NewRGBA(bounds)
			draw.Draw(opaque, bounds, image.White, image.Point{}, draw.Src)
			draw.Draw(opaque, bounds, photo, bounds.Min, draw.Over)
			photo = opaque
		}
		output := boundedBuffer{limit: fullSizeJPEGMax}
		if err := jpeg.Encode(&output, photo, &jpeg.Options{Quality: 82}); err != nil {
			return nil
		}
		return output.data.Bytes()
	}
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
