// Package lexers holds chroma's compressed lexers.
package lexers

import (
	"bufio"
	"compress/gzip"
	"io/fs"
	"strings"
	"sync"
)

var embedded fs.FS = gzipFS{embeddedGzip}

type gzipFS struct{ fsys fs.FS }

type gzipReader struct {
	br *bufio.Reader
	zr *gzip.Reader
}

var gzipReaders sync.Pool

func (g gzipFS) Open(name string) (fs.File, error) {
	f, err := g.fsys.Open(name + ".gz")
	if err != nil {
		return nil, err
	}
	r, _ := gzipReaders.Get().(*gzipReader)
	if r == nil {
		r = &gzipReader{br: bufio.NewReader(f)}
		r.zr, err = gzip.NewReader(r.br)
	} else {
		r.br.Reset(f)
		err = r.zr.Reset(r.br)
	}
	if err != nil {
		_ = f.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &gzipFile{File: f, r: r}, nil
}

func (g gzipFS) Glob(pattern string) ([]string, error) {
	matches, err := fs.Glob(g.fsys, pattern+".gz")
	for i, m := range matches {
		matches[i] = strings.TrimSuffix(m, ".gz")
	}
	return matches, err
}

type gzipFile struct {
	fs.File
	r *gzipReader
}

func (f *gzipFile) Read(p []byte) (int, error) { return f.r.zr.Read(p) }

func (f *gzipFile) Close() error {
	if f.r != nil {
		gzipReaders.Put(f.r)
		f.r = nil
	}
	return f.File.Close()
}
