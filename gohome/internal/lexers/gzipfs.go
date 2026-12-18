package lexers

// This file is gohome's own. The other Go files are copied from chroma's
// lexers package (see README.md).

import (
	"bufio"
	"compress/gzip"
	"io/fs"
	"strings"
	"sync"
)

// embedded serves the compressed lexer files under their plain names, so
// the copied code can open "embedded/go.xml" as before.
var embedded fs.FS = gzipFS{embeddedGzip}

// gzipFS serves each file "<name>.gz" of fsys as "<name>", decompressed
// while it is read.
type gzipFS struct{ fsys fs.FS }

// gzipReader is reused through gzipReaders: registration opens every lexer
// file in turn. Without br, gzip.Reader.Reset would allocate a new buffer
// for each file.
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

// Glob matches pattern against the plain names.
func (g gzipFS) Glob(pattern string) ([]string, error) {
	matches, err := fs.Glob(g.fsys, pattern+".gz")
	for i, m := range matches {
		matches[i] = strings.TrimSuffix(m, ".gz")
	}
	return matches, err
}

// gzipFile reads the decompressed bytes. Stat still describes the
// compressed file.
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
