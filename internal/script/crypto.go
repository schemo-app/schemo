package script

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// hashes are the algorithms login and signing scripts use, by the names CryptoJS gives them.
var hashes = map[string]func() hash.Hash{
	"MD5": md5.New, "SHA1": sha1.New, "SHA256": sha256.New, "SHA512": sha512.New,
}

// digest hashes bytes written as hex, with a key when one is given.
func (s *runState) digest(call goja.FunctionCall) goja.Value {
	algorithm := hashes[text(call.Argument(0))]
	message := s.bytes(call.Argument(1))
	sum := algorithm()
	if key := call.Argument(2); !goja.IsUndefined(key) {
		sum = hmac.New(algorithm, s.bytes(key))
	}
	sum.Write(message)
	return s.vm.ToValue(hex.EncodeToString(sum.Sum(nil)))
}

func (s *runState) bytes(value goja.Value) []byte {
	out, err := hex.DecodeString(text(value))
	if err != nil {
		panic(s.vm.NewTypeError("malformed hex data"))
	}
	return out
}

// decode reads a text of one encoding into hex; encode writes it back.
func (s *runState) decode(call goja.FunctionCall) goja.Value {
	written := text(call.Argument(1))
	var out []byte
	var err error
	switch text(call.Argument(0)) {
	case "utf8":
		out = []byte(written)
	case "latin1":
		for _, char := range written {
			if char > 0xff {
				panic(s.vm.NewTypeError("the text holds a character outside Latin-1"))
			}
			out = append(out, byte(char))
		}
	case "base64":
		written = strings.Map(func(char rune) rune {
			switch char {
			case '-':
				return '+'
			case '_':
				return '/'
			case ' ', '\t', '\r', '\n', '\f', '=':
				return -1
			}
			return char
		}, written)
		out, err = base64.RawStdEncoding.DecodeString(written)
	}
	if err != nil {
		panic(s.vm.NewTypeError("the text is not Base64"))
	}
	return s.vm.ToValue(hex.EncodeToString(out))
}

func (s *runState) encode(call goja.FunctionCall) goja.Value {
	data := s.bytes(call.Argument(1))
	switch text(call.Argument(0)) {
	case "base64":
		return s.vm.ToValue(base64.StdEncoding.EncodeToString(data))
	case "latin1":
		runes := make([]rune, len(data))
		for i, char := range data {
			runes[i] = rune(char)
		}
		return s.vm.ToValue(string(runes))
	}
	if !utf8.Valid(data) {
		panic(s.vm.NewTypeError("Malformed UTF-8 data"))
	}
	return s.vm.ToValue(string(data))
}
