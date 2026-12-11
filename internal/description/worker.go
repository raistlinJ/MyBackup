// Copyright © 2026 Jaime C. Acosta

package description

import (
	"bufio"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed worker/package.json worker/package-lock.json worker/worker.mjs
var workerFiles embed.FS

// Model identifies the weights and preprocessing used by the stored vectors.
const Model = "clip-vit-b32-int8-v1"
const Dimensions = 512

const modelURL = "https://huggingface.co/Xenova/clip-vit-base-patch32/resolve/6ef1ebc8b0766a7a8d11b146462c99cdf74dd22d/"

var modelFiles = []struct {
	path, digest string
	size         int64
}{
	{"tokenizer.json", "f7f3b7af117d467b58374797691a6438d3e6b9e9cef800dfd5dced7f697a90cd", 2224119},
	{"tokenizer_config.json", "60ba2912bc6344c94bc16bbdec27fa1209409167b6f2fdf3cfe9e65462ea3967", 775},
	{"onnx/text_model_quantized.onnx", "73baab855d406190da9faa498cfedf65f15cf309f4cc7385b7b032e6d08e5c3a", 64504507},
	{"onnx/vision_model_quantized.onnx", "583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299", 89117001},
}

// Worker holds one CPU-only model process shared by indexing and search.
// It never passes file paths, account data or credentials to the model.
type Worker struct {
	ctx      context.Context
	dir      string
	busy     chan struct{}
	process  *exec.Cmd
	input    io.WriteCloser
	output   *bufio.Scanner
	prepared bool
}

func NewWorker(ctx context.Context, dir string) *Worker {
	return &Worker{ctx: ctx, dir: filepath.Join(dir, Model), busy: make(chan struct{}, 1)}
}

func (w *Worker) Ready(ctx context.Context) error {
	if err := w.acquire(ctx); err != nil {
		return err
	}
	defer w.release()
	return w.start(ctx)
}

func (w *Worker) Image(ctx context.Context, jpeg []byte) ([]float32, error) {
	return w.embed(ctx, map[string][]byte{"image": jpeg})
}

func (w *Worker) Text(ctx context.Context, text string) ([]float32, error) {
	return w.embed(ctx, map[string]string{"text": text})
}

func (w *Worker) acquire(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.ctx.Done():
		return w.ctx.Err()
	case w.busy <- struct{}{}:
		return nil
	}
}

func (w *Worker) release() { <-w.busy }

func (w *Worker) embed(ctx context.Context, request any) ([]float32, error) {
	if err := w.acquire(ctx); err != nil {
		return nil, err
	}
	defer w.release()
	if err := w.start(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stop := w.killOnCancel(ctx)
	err := json.NewEncoder(w.input).Encode(request)
	var response struct {
		Vector []float32 `json:"vector"`
	}
	if err == nil {
		err = w.read(&response)
	}
	if !stop() || err != nil {
		w.stop()
		return nil, errors.New("The description search model stopped responding.")
	}
	if len(response.Vector) != Dimensions {
		return nil, errors.New("The description search model could not process the input.")
	}
	return response.Vector, nil
}

func (w *Worker) start(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if w.process != nil {
		return nil
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return errors.New("Install Node.js to use description search on this server.")
	}
	if !w.prepared {
		if err := w.prepare(ctx); err != nil {
			return err
		}
		w.prepared = true
	}
	command := exec.CommandContext(w.ctx, node, "worker.mjs")
	command.Dir = w.dir
	command.Env = []string{"PATH=" + os.Getenv("PATH")}
	input, err := command.StdinPipe()
	if err != nil {
		return err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	if err := command.Start(); err != nil {
		input.Close()
		output.Close()
		return errors.New("Could not start the description search model.")
	}
	w.process, w.input, w.output = command, input, bufio.NewScanner(output)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stop := w.killOnCancel(ctx)
	var greeting struct {
		Ready bool `json:"ready"`
	}
	err = w.read(&greeting)
	if !stop() || err != nil || !greeting.Ready {
		w.stop()
		return errors.New("Could not load the description search model. Check that the server has a current Node.js release.")
	}
	return nil
}

func (w *Worker) read(response any) error {
	if !w.output.Scan() {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(w.output.Bytes(), response)
}

func (w *Worker) killOnCancel(ctx context.Context) func() bool {
	process := w.process.Process
	return context.AfterFunc(ctx, func() { _ = process.Kill() })
}

// Close is called after the indexer and requests have stopped.
func (w *Worker) Close() { w.stop() }

func (w *Worker) stop() {
	if w.process != nil {
		_ = w.process.Process.Kill()
		_ = w.process.Wait()
		w.process = nil
	}
}

func (w *Worker) prepare(ctx context.Context) error {
	if err := os.MkdirAll(w.dir, 0700); err != nil {
		return err
	}
	for _, name := range []string{"package.json", "package-lock.json", "worker.mjs"} {
		data, err := workerFiles.ReadFile("worker/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(w.dir, name), data, 0600); err != nil {
			return err
		}
	}
	stamp := filepath.Join(w.dir, ".packages-installed")
	lock, err := workerFiles.ReadFile("worker/package-lock.json")
	if err != nil {
		return err
	}
	packageVersion := fmt.Sprintf("%x", sha256.Sum256(lock))
	installed, _ := os.ReadFile(stamp)
	if string(installed) != packageVersion {
		npm, err := exec.LookPath("npm")
		if err != nil {
			return errors.New("Install npm with Node.js to set up description search.")
		}
		command := exec.CommandContext(ctx, npm, "ci", "--ignore-scripts", "--no-audit", "--no-fund", "--omit=dev", "--cache", filepath.Join(w.dir, "npm-cache"))
		command.Dir = w.dir
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + w.dir}
		if err := command.Run(); err != nil {
			return errors.New("Could not install the description search runtime. Check access to the npm registry.")
		}
		if err := os.WriteFile(stamp, []byte(packageVersion), 0600); err != nil {
			return err
		}
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	for _, file := range modelFiles {
		destination := filepath.Join(w.dir, filepath.Base(file.path))
		if err := fetchModelFile(ctx, client, destination, file.path, file.size, file.digest); err != nil {
			return fmt.Errorf("Could not download or verify the description search model: %w", err)
		}
	}
	return nil
}

func fetchModelFile(ctx context.Context, client *http.Client, destination, path string, size int64, digest string) error {
	if existing, err := os.Open(destination); err == nil {
		hash := sha256.New()
		n, readErr := io.Copy(hash, io.LimitReader(existing, size+1))
		existing.Close()
		if readErr == nil && n == size && hex.EncodeToString(hash.Sum(nil)) == digest {
			return nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelURL+path+"?download=true", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("check the network connection to Hugging Face")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("model download returned HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(filepath.Dir(destination), "model-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, size+1))
	if closeErr := file.Close(); err != nil || closeErr != nil || n != size || hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("model file was incomplete or did not match its checksum")
	}
	return os.Rename(file.Name(), destination)
}
