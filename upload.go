package goflow

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/RajaARK99/goflow/z"
)

// File is a file that a client sent. See [Multipart].
type File = z.Upload

// WithUploadMemory sets how much memory the files of one request may use
// before they are kept on disk. The default is 1 MiB.
func WithUploadMemory(n int64) Option {
	return func(c *config) {
		if n < 0 {
			c.registerErrs = append(c.registerErrs, errors.New("WithUploadMemory: the size is negative"))
		}
		c.uploadMemory = n
	}
}

// partFile returns the name of the file in a part, without what could be
// taken for a directory.
func partFile(p *multipart.Part) (name string, isFile bool) {
	_, params, err := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
	name, isFile = params["filename"]
	if err != nil || !isFile {
		return "", false
	}
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, name))
	if name == "." || name == ".." {
		name = ""
	}
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name, true
}

// formData is a form that was read.
type formData struct {
	values url.Values
	files  map[string][]File
	extra  []string // names of files that the schema does not know
	temp   []string // files on disk
}

// remove deletes the files on disk.
func (f *formData) remove(c *Context) {
	for _, path := range f.temp {
		if err := os.Remove(path); err != nil {
			c.router.cfg.logger.WarnContext(c.Context(), "goflow: an uploaded file could not be removed; close it before the handler returns", "error", err)
		}
	}
}

// store keeps a file in memory as long as there is some left, and on disk
// otherwise.
func (f *formData) store(r io.Reader, name string, memory *int64) (File, error) {
	var buf bytes.Buffer
	const enoughToDetect = 512
	n, err := io.Copy(&buf, io.LimitReader(r, max(*memory, enoughToDetect)+1))
	if err != nil {
		return File{}, err
	}
	kind, _, _ := strings.Cut(http.DetectContentType(buf.Bytes()), ";")
	if n <= *memory {
		*memory -= n
		data := buf.Bytes()
		return z.NewUpload(name, kind, n, func() (io.ReadSeekCloser, error) { return inMemory{bytes.NewReader(data)}, nil }), nil
	}

	tmp, err := os.CreateTemp("", "goflow-upload-*")
	if err != nil {
		return File{}, fmt.Errorf("keep an uploaded file: %w", err)
	}
	f.temp = append(f.temp, tmp.Name())
	defer tmp.Close()
	size, err := io.Copy(tmp, io.MultiReader(&buf, r))
	if err == nil {
		err = tmp.Close()
	}
	if err != nil {
		return File{}, fmt.Errorf("keep an uploaded file: %w", err)
	}
	path := tmp.Name()
	return z.NewUpload(name, kind, size, func() (io.ReadSeekCloser, error) { return os.Open(path) }), nil
}

type inMemory struct{ *bytes.Reader }

func (inMemory) Close() error { return nil }
