package request

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// maxZstdWindow bounds the memory a zstd answer can ask for before a byte of it is read.
const maxZstdWindow = 128 << 20

// decoded is the body of an answer with its Content-Encoding taken off. net/http does this only for the
// gzip it asked for itself, so an answer to a written Accept-Encoding arrives as it was packed. An
// encoding nobody here reads leaves the body as it came.
func decoded(answer *http.Response) io.ReadCloser {
	var codings []string
	for _, value := range answer.Header.Values("Content-Encoding") {
		for coding := range strings.SplitSeq(value, ",") {
			coding = strings.ToLower(strings.TrimSpace(coding))
			if coding == "" || coding == "identity" {
				continue
			}
			if unpackers[coding] == nil {
				return answer.Body
			}
			codings = append(codings, coding)
		}
	}
	if len(codings) == 0 {
		return answer.Body
	}
	var body io.Reader = answer.Body
	for _, coding := range slices.Backward(codings) {
		body = &unpacking{coding: coding, packed: bufio.NewReader(body)}
	}
	return struct {
		io.Reader
		io.Closer
	}{body, answer.Body}
}

var unpackers = map[string]func(*bufio.Reader) (io.Reader, error){
	"gzip":    gunzip,
	"x-gzip":  gunzip,
	"deflate": inflate,
	"br":      func(packed *bufio.Reader) (io.Reader, error) { return brotli.NewReader(packed), nil },
	"zstd": func(packed *bufio.Reader) (io.Reader, error) {
		return zstd.NewReader(packed, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxZstdWindow))
	},
}

func gunzip(packed *bufio.Reader) (io.Reader, error) { return gzip.NewReader(packed) }

// inflate reads what servers call deflate: zlib as the standard says, or the bare stream some send.
func inflate(packed *bufio.Reader) (io.Reader, error) {
	head, err := packed.Peek(2)
	if err == nil && head[0]&0x0f == 8 && (int(head[0])<<8|int(head[1]))%31 == 0 {
		return zlib.NewReader(packed)
	}
	return flate.NewReader(packed), nil
}

// unpacking opens its decoder on the first read: an answer without a body, as to HEAD, names an encoding
// too and has nothing to open.
type unpacking struct {
	coding string
	packed *bufio.Reader
	plain  io.Reader
}

func (u *unpacking) Read(into []byte) (int, error) {
	if u.plain == nil {
		if _, err := u.packed.Peek(1); err != nil {
			return 0, err
		}
		plain, err := unpackers[u.coding](u.packed)
		if err != nil {
			return 0, fmt.Errorf("reading a %s answer: %w", u.coding, err)
		}
		u.plain = plain
	}
	read, err := u.plain.Read(into)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("reading a %s answer: %w", u.coding, err)
	}
	return read, err
}
