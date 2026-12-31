package z

import (
	"bytes"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
)

// Upload is a file that a client sent. A field of this type is a file, a
// *Upload is one that may be missing, and a []Upload is several.
type Upload struct {
	// Name is what the client calls the file, without directories. It is not
	// trustworthy: two files can have the same name, and its ending says
	// nothing about the contents.
	Name string
	// ContentType is found from the first bytes of the file, such as
	// "image/png". What cannot be told apart is "text/plain" or
	// "application/octet-stream", and Office documents are "application/zip".
	ContentType string
	Size        int64

	open func() (io.ReadSeekCloser, error)
}

// NewUpload describes a file whose contents open returns.
func NewUpload(name, contentType string, size int64, open func() (io.ReadSeekCloser, error)) Upload {
	return Upload{name, contentType, size, open}
}

// UploadOf returns a file with the given contents, for tests.
func UploadOf(name, contentType string, data []byte) Upload {
	return NewUpload(name, contentType, int64(len(data)), func() (io.ReadSeekCloser, error) {
		return nopCloser{bytes.NewReader(data)}, nil
	})
}

type nopCloser struct{ io.ReadSeeker }

func (nopCloser) Close() error { return nil }

// Open returns the contents. Close them before the handler returns; the file
// is removed then.
func (u Upload) Open() (io.ReadSeekCloser, error) {
	if u.open == nil {
		return nil, errors.New("z: there is no file")
	}
	return u.open()
}

// SaveTo copies the contents to a new file. It fails if the file exists. Do
// not build the path from Name, because the client chose that.
func (u Upload) SaveTo(path string) (err error) {
	src, err := u.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, savedMode)
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, dst.Close()); err != nil {
			_ = os.Remove(path)
		}
	}()
	_, err = io.Copy(dst, src)
	return err
}

// FileSchema accepts a file.
type FileSchema struct{ common[FileSchema] }

func wrapFile(n *node) *FileSchema { return &FileSchema{common[FileSchema]{n, wrapFile}} }

// File accepts a file. It can only be a field of a form, whose Go type is
// [Upload].
func File(msg ...string) *FileSchema { return wrapFile(&node{kind: kindFile, msg: text(msg)}) }

// Min sets the smallest size in bytes.
func (s *FileSchema) Min(n int64, msg ...string) *FileSchema {
	return s.check(check{op: opMin, i: n, num: float64(n)}, msg)
}

// Max sets the largest size in bytes.
func (s *FileSchema) Max(n int64, msg ...string) *FileSchema {
	return s.check(check{op: opMax, i: n, num: float64(n)}, msg)
}

// Types sets the accepted content types, such as "image/png" or "image/*".
// They are compared with [Upload.ContentType].
func (s *FileSchema) Types(types ...string) *FileSchema {
	return s.with(func(n *node) {
		if len(types) == 0 {
			n.problem("Types needs a content type")
		}
		c := check{op: opTypes}
		for _, t := range types {
			if major, minor, ok := strings.Cut(t, "/"); !ok || major == "" || minor == "" || strings.ContainsAny(t, "; ") || t != strings.ToLower(t) {
				n.problem("%q is not a content type such as image/png", t)
			}
			c.values = append(c.values, t)
		}
		n.checks = append(n.checks, c)
	})
}

// Refine adds a custom rule, which may read the file.
func (s *FileSchema) Refine(fn func(Upload) bool, msg ...string) *FileSchema {
	return s.check(refineScalar(fn), msg)
}

var uploadType = reflect.TypeFor[Upload]()

// file checks a file and stores it as a choice. The canonical form gets a
// placeholder, which must not be null, because that would not be decoded.
func (w *walker) file(n *compiled, u Upload) {
	for i := range n.checks {
		c := &n.checks[i]
		switch {
		case c.op == opRefine:
			w.runRefinement(n, c, u)
		case c.op == opMin && u.Size < c.i:
			w.add(n, c.msg, Issue{Code: TooSmall, Origin: "file", Minimum: c.i, Inclusive: true}, false)
		case c.op == opMax && u.Size > c.i:
			w.add(n, c.msg, Issue{Code: TooBig, Origin: "file", Maximum: c.i, Inclusive: true}, false)
		case c.op == opTypes && !c.hasType(u.ContentType):
			w.add(n, c.msg, Issue{Code: InvalidValue, Values: c.values, Input: u.ContentType}, false)
		}
	}
	w.choose(choice{typ: uploadType, value: u})
	w.write(zero)
}

func (c *check) hasType(got string) bool {
	for _, v := range c.values {
		want := v.(string)
		if want == got {
			return true
		}
		if major, ok := strings.CutSuffix(want, "*"); ok && strings.HasPrefix(got, major) {
			return true
		}
	}
	return false
}

// fileValue checks the files of a field.
func (w *walker) fileValue(n *compiled, files []Upload) error {
	n = n.target()
	if n.kind == kindFile {
		if len(files) != 1 {
			w.mismatch(n, "array", nil, false)
			return nil
		}
		w.file(n, files[0])
		return nil
	}
	if n.kind != kindArray || n.item.target().kind != kindFile {
		w.mismatch(n, "file", nil, false)
		return nil
	}
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('[')
	for i, u := range files[:min(len(files), n.maxItems)] {
		if i > 0 {
			w.writeByte(',')
		}
		w.path = append(w.path, step{index: i})
		w.file(n.item.target(), u)
		w.pop()
	}
	w.closeArray(n, len(files), start, aborted, issues)
	return nil
}

// files checks that every file is a field for which a source can give one.
func (c *compiler) files(root *compiled, s *sources) {
	allowed := map[*compiled]bool{}
	if s != nil {
		for i, at := range s.index {
			if at < 0 || !s.fields[at].Form {
				continue
			}
			n := root.fields[i].node.target()
			if n.kind == kindArray {
				n = n.item.target()
			}
			allowed[n] = true
		}
	}
	for _, n := range c.memo {
		if n.kind == kindFile && !allowed[n] {
			c.fail("", errors.New("a File can only be a field of a form; with goflow, use the option Multipart of Input"))
		}
	}
}

// fileRules describes a file for OpenAPI. JSON Schema has no files.
func fileRules(n *node) (types []string, minSize, maxSize int64) {
	maxSize = -1
	for _, ch := range n.checks {
		switch ch.op {
		case opMin:
			minSize = max(minSize, ch.i)
		case opMax:
			if maxSize < 0 || ch.i < maxSize {
				maxSize = ch.i
			}
		case opTypes:
			types = nil
			for _, v := range ch.values {
				types = append(types, v.(string))
			}
		}
	}
	return types, minSize, maxSize
}

// FileTypes returns, by field name, the content types that [FileSchema.Types]
// lists for the files of an object, separated by commas.
func FileTypes(o *ObjectSchema) map[string]string {
	out := map[string]string{}
	for _, f := range o.n.fields {
		n := f.node
		for n.kind == kindArray || n.kind == kindLazy {
			if n.kind == kindArray {
				n = n.item
			} else {
				n = nodeOf(n.lazy())
			}
		}
		if n.kind != kindFile {
			continue
		}
		types, _, _ := fileRules(n)
		out[f.name] = strings.Join(types, ", ")
	}
	return out
}
