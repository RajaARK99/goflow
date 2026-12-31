package goflow

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"iter"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
)

const (
	inForm = "form"

	formMultipart  = "multipart/form-data"
	formURLEncoded = "application/x-www-form-urlencoded"

	defaultMaxUpload    = 32 << 20
	defaultUploadMemory = 1 << 20
	maxParts            = 100
	maxFormText         = 1 << 20
)

var (
	errFormType     = NewError(http.StatusUnsupportedMediaType, "unsupported_media_type", "The request body must be a form.")
	errMalformed    = NewError(http.StatusBadRequest, "malformed_form", "The form is not valid.")
	errFormTooLarge = NewError(http.StatusRequestEntityTooLarge, "form_too_large", "The form has too many fields or too much text.")
)

// Multipart takes the fields that do not come from the path or a header from
// a form that can contain files:
//
//	type UploadAvatar struct {
//		Title  string      `json:"title"`
//		Avatar goflow.File `json:"avatar"`
//	}
//
//	Input(z.For(func(in *UploadAvatar, r *z.Rules) {
//		r.Field(&in.Avatar, z.File().Max(5<<20).Types("image/png", "image/jpeg"))
//	}), goflow.Multipart())
//
// A request may have 32 MiB, unless [MaxBodyBytes] or a higher
// [WithMaxBodyBytes] says otherwise, 100 fields and files, and 1 MiB of text.
// Files beyond the memory set with [WithUploadMemory] are kept on disk until
// the handler returns.
//
// Browsers send forms of other websites without asking, so requests are
// checked with [Context.CheckCrossOrigin].
func Multipart() InputOption { return func(b *ProcedureBuilder) { b.form = formMultipart } }

// Form takes the fields that do not come from the path or a header from an
// ordinary HTML form, with the content type application/x-www-form-urlencoded.
// Like [Multipart], it refuses forms of other websites.
func Form() InputOption { return func(b *ProcedureBuilder) { b.form = formURLEncoded } }

// readForm reads the form of a request. known reports whether the schema has
// a field; files without one are skipped.
func (c *Context) readForm(kind string, known func(string) bool) (*formData, error) {
	if err := c.CheckCrossOrigin(); err != nil {
		return nil, err
	}
	mt, params, err := mime.ParseMediaType(c.Header("Content-Type"))
	if err != nil || mt != kind {
		return nil, errFormType
	}
	if kind == formURLEncoded {
		b, err := c.Body()
		if err != nil {
			return nil, err
		}
		values, err := url.ParseQuery(string(b))
		if err != nil {
			return nil, errMalformed.WithCause(err)
		}
		return &formData{values: values}, nil
	}

	f := &formData{values: url.Values{}, files: map[string][]File{}}
	c.more().form = f // so that the files are removed whatever happens
	body, done := c.limitedBody()
	defer done()
	parts := multipart.NewReader(body, params["boundary"])
	memory, text := c.router.cfg.uploadMemory, int64(maxFormText)
	for count := 0; ; count++ {
		p, err := parts.NextPart()
		if err == io.EOF {
			return f, nil
		}
		if err != nil {
			return nil, bodyError(err, errMalformed)
		}
		if count >= maxParts {
			return nil, errFormTooLarge
		}
		name := p.FormName()
		filename, isFile := partFile(p)
		switch {
		case !isFile:
			var b bytes.Buffer
			n, err := io.Copy(&b, io.LimitReader(p, text+1))
			if err != nil {
				return nil, bodyError(err, errMalformed)
			}
			if text -= n; text < 0 {
				return nil, errFormTooLarge
			}
			f.values[name] = append(f.values[name], b.String())
		case !known(name):
			f.extra = append(f.extra, name) // NextPart skips the contents
		default:
			file, err := f.store(p, filename, &memory)
			if err != nil {
				if _, onDisk := errors.AsType[*fs.PathError](err); onDisk {
					return nil, err
				}
				return nil, bodyError(err, errMalformed)
			}
			if filename != "" || file.Size > 0 { // an empty file input sends neither
				f.files[name] = append(f.files[name], file)
			}
		}
	}
}

// Parts returns the parts of a multipart/form-data body one after another,
// for uploads that are too large to be kept. Nothing is checked or stored, but
// the limit for bodies applies; raise it with [MaxBodyBytes]. A part must be
// read before the next one.
func (c *Context) Parts() iter.Seq2[*multipart.Part, error] {
	return func(yield func(*multipart.Part, error) bool) {
		if err := c.CheckCrossOrigin(); err != nil {
			yield(nil, err)
			return
		}
		mt, params, err := mime.ParseMediaType(c.Header("Content-Type"))
		if err != nil || mt != formMultipart {
			yield(nil, errFormType)
			return
		}
		body, done := c.limitedBody()
		defer done()
		parts := multipart.NewReader(body, params["boundary"])
		for {
			p, err := parts.NextPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				yield(nil, bodyError(err, errMalformed))
				return
			}
			if !yield(p, nil) {
				return
			}
		}
	}
}
