package sse

import (
	"bufio"
	"bytes"
	"io"
)

// The default limit of bufio.Scanner is 64 KB, too small for a big tool call.
const maxLineBytes = 10 << 20

type Reader struct {
	scanner *bufio.Scanner
}

func NewReader(r io.Reader) *Reader {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxLineBytes)
	return &Reader{scanner: scanner}
}

// Next returns the content of the next "data:" line, valid until the next call.
// A stream has its own way to say it's finished, so reaching the end of the body
// here means that it was cut: the error is io.ErrUnexpectedEOF.
func (r *Reader) Next() ([]byte, error) {
	for r.scanner.Scan() {
		if data, ok := bytes.CutPrefix(r.scanner.Bytes(), []byte("data:")); ok {
			return bytes.TrimSpace(data), nil
		}
	}
	if err := r.scanner.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}
