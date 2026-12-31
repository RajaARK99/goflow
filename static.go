package goflow

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// StaticOptions configures [RouteGroup.Static].
type StaticOptions struct {
	// Fallback is a file that is sent for paths that do not exist and do not
	// look like a file, such as "index.html" for an application that does its
	// routing in the browser.
	Fallback string
	// MaxAge is how long browsers may use a file without asking again. Set it
	// only if changed files get new names. It does not apply to HTML.
	MaxAge time.Duration
}

// Static serves the files of fsys below prefix, for example an embed.FS or
// the result of os.DirFS:
//
//	api.Static("/assets", os.DirFS("public"), goflow.StaticOptions{})
//
// A directory is answered with its index.html, at an address that ends with
// a slash, and never with a list of its
// files. Files and directories whose name starts with a dot do not exist for
// clients, except ".well-known". The routes are not part of the OpenAPI
// document.
//
// os.DirFS follows symbolic links to other places. If others can write to the
// directory, use the FS method of an os.Root instead.
func (g *RouteGroup) Static(prefix string, fsys fs.FS, opt StaticOptions) {
	var bad RouteOption = func(*routeConfig) {}
	switch {
	case fsys == nil:
		bad = func(c *routeConfig) { c.errs = append(c.errs, errors.New("Static: the file system is nil")) }
	case opt.Fallback != "":
		if _, err := fs.Stat(fsys, opt.Fallback); err != nil {
			bad = func(c *routeConfig) { c.errs = append(c.errs, fmt.Errorf("Static: the fallback: %w", err)) }
		}
	}
	s := &static{fsys: fsys, opt: opt}
	prefix = strings.TrimSuffix(prefix, "/")
	g.GET(prefix+"/*path", s.serve, Hidden(), bad)
	g.GET(prefix+"/", s.serve, Hidden())
	if prefix != "" {
		g.GET(prefix, s.serve, Hidden())
	}
}

type static struct {
	fsys fs.FS
	opt  StaticOptions
	tags sync.Map // ETags of files without a time, which are embedded and never change
}

func (s *static) serve(c *Context) error {
	name := strings.TrimSuffix(c.Param("path"), "/")
	if name == "" {
		name = "."
	}
	err := s.send(c, name)
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if s.opt.Fallback != "" && !hiddenPath(name) && path.Ext(name) == "" {
		return s.send(c, s.opt.Fallback)
	}
	return errNotFound
}

func hiddenPath(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") && part != ".well-known" && name != "." {
			return true
		}
	}
	return false
}

func (s *static) send(c *Context, name string) error {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") || hiddenPath(name) {
		return fs.ErrNotExist
	}
	f, info, err := s.open(name)
	if err == nil && info.IsDir() {
		f.Close()
		if p := c.req.URL.EscapedPath(); !strings.HasSuffix(p, "/") {
			if _, err := fs.Stat(s.fsys, path.Join(name, "index.html")); err != nil {
				return fs.ErrNotExist
			}
			// Links of the page are relative to the directory.
			c.SetHeader("Location", "./"+p[strings.LastIndexByte(p, '/')+1:]+"/")
			c.res.WriteHeader(http.StatusPermanentRedirect)
			return nil
		}
		name = path.Join(name, "index.html")
		f, info, err = s.open(name)
	}
	if err != nil {
		if errors.Is(err, fs.ErrInvalid) || errors.Is(err, fs.ErrPermission) {
			return fs.ErrNotExist
		}
		return err
	}
	defer f.Close()
	if !info.Mode().IsRegular() {
		return fs.ErrNotExist
	}
	content, ok := f.(io.ReadSeeker)
	if !ok {
		b, err := io.ReadAll(f)
		if err != nil {
			return fmt.Errorf("static file %s: %w", name, err)
		}
		content = bytes.NewReader(b)
	}

	h := c.res.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if s.opt.MaxAge > 0 && !strings.HasSuffix(name, ".html") {
		h.Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(s.opt.MaxAge/time.Second)))
	} else {
		h.Set("Cache-Control", "no-cache") // reuse only after asking
	}
	if info.ModTime().IsZero() {
		tag, err := s.etag(name, content)
		if err != nil {
			return fmt.Errorf("static file %s: %w", name, err)
		}
		h.Set("ETag", tag)
	}
	http.ServeContent(c.res, c.req, name, info.ModTime(), content)
	return nil
}

func (s *static) open(name string) (fs.File, fs.FileInfo, error) {
	f, err := s.fsys.Open(name)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

func (s *static) etag(name string, content io.ReadSeeker) (string, error) {
	if tag, ok := s.tags.Load(name); ok {
		return tag.(string), nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, content); err != nil {
		return "", err
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tag := etagOf(h.Sum(nil))
	s.tags.Store(name, tag)
	return tag, nil
}

// etagOf makes an ETag from a hash of the contents.
func etagOf(hash []byte) string { return fmt.Sprintf(`"%x"`, hash[:etagBytes]) }
