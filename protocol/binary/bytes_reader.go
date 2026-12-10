// Copyright (c) 2026 Uber Technologies, Inc.
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
// THE SOFTWARE.

package binary

import (
	"bytes"
	"io"
	"math"
	"sync"

	"go.uber.org/thriftrw/protocol/stream"
	"go.uber.org/thriftrw/wire"
)

// bytesReader is a stream.Reader that reads a byte slice directly. It decodes
// like a StreamReader over bytes.NewReader(b).
type bytesReader struct {
	b   []byte
	off int

	// br backs the StreamReader that Skip and ReadEnvelopeBegin hand off to.
	br bytes.Reader
}

var _ stream.Reader = (*bytesReader)(nil)

var bytesReaderPool = sync.Pool{
	New: func() interface{} { return new(bytesReader) },
}

// NewStreamReaderFromBytes fetches a stream.Reader from the system that reads
// the given byte slice. It behaves like NewStreamReader(bytes.NewReader(b))
// but is faster because it reads b directly instead of through an io.Reader.
// Strings and byte slices read from it are copies, so they do not refer to b.
//
// This reader must be closed using `Close()`
func NewStreamReaderFromBytes(b []byte) stream.Reader {
	r := bytesReaderPool.Get().(*bytesReader)
	r.b = b
	r.off = 0
	return r
}

func (r *bytesReader) Close() error {
	r.b = nil
	r.br.Reset(nil)
	bytesReaderPool.Put(r)
	return nil
}

// next returns the next n bytes of b and moves past them. If fewer are left,
// it moves to the end and returns io.ErrUnexpectedEOF, as a StreamReader does.
func (r *bytesReader) next(n int) ([]byte, error) {
	if len(r.b)-r.off < n {
		r.off = len(r.b)
		return nil, io.ErrUnexpectedEOF
	}
	r.off += n
	return r.b[r.off-n : r.off], nil
}

// streamed runs f on a StreamReader over the rest of b and moves past what f
// read.
func (r *bytesReader) streamed(f func(*StreamReader) error) error {
	r.br.Reset(r.b[r.off:])
	sr := NewStreamReader(&r.br)
	err := f(sr)
	_ = sr.Close()
	r.off = len(r.b) - r.br.Len()
	return err
}

func (r *bytesReader) ReadBool() (bool, error) {
	bs, err := r.next(1)
	if err != nil {
		return false, err
	}

	switch bs[0] {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, decodeErrorf("invalid bool value: %v", bs[0])
	}
}

func (r *bytesReader) ReadInt8() (int8, error) {
	bs, err := r.next(1)
	if err != nil {
		return 0, err
	}
	return int8(bs[0]), nil
}

func (r *bytesReader) ReadInt16() (int16, error) {
	bs, err := r.next(2)
	if err != nil {
		return 0, err
	}
	return int16(bigEndian.Uint16(bs)), nil
}

func (r *bytesReader) ReadInt32() (int32, error) {
	bs, err := r.next(4)
	if err != nil {
		return 0, err
	}
	return int32(bigEndian.Uint32(bs)), nil
}

func (r *bytesReader) ReadInt64() (int64, error) {
	bs, err := r.next(8)
	if err != nil {
		return 0, err
	}
	return int64(bigEndian.Uint64(bs)), nil
}

func (r *bytesReader) ReadDouble() (float64, error) {
	v, err := r.ReadInt64()
	return math.Float64frombits(uint64(v)), err
}

// binary returns the next length-prefixed value as a part of b.
func (r *bytesReader) binary() ([]byte, error) {
	n, err := r.ReadInt32()
	if err != nil {
		return nil, err
	}
	if n < 0 {
		return nil, decodeErrorf("negative length %v specified for binary field", n)
	}
	return r.next(int(n))
}

func (r *bytesReader) ReadBinary() ([]byte, error) {
	bs, err := r.binary()
	if err != nil {
		return nil, err
	}
	b := make([]byte, len(bs))
	copy(b, bs)
	return b, nil
}

func (r *bytesReader) ReadString() (string, error) {
	bs, err := r.binary()
	return string(bs), err
}

func (r *bytesReader) ReadStructBegin() error { return nil }

func (r *bytesReader) ReadStructEnd() error { return nil }

func (r *bytesReader) ReadFieldBegin() (fh stream.FieldHeader, ok bool, err error) {
	t, err := r.ReadInt8()
	if err != nil || t == 0 {
		return fh, false, err
	}
	id, err := r.ReadInt16()
	if err != nil {
		return fh, false, err
	}
	fh.ID = id
	fh.Type = wire.Type(t)
	return fh, true, nil
}

func (r *bytesReader) ReadFieldEnd() error { return nil }

func (r *bytesReader) ReadListBegin() (stream.ListHeader, error) {
	t, n, err := r.typeSizeHeader()
	return stream.ListHeader{Type: t, Length: n}, err
}

func (r *bytesReader) ReadListEnd() error { return nil }

func (r *bytesReader) ReadSetBegin() (stream.SetHeader, error) {
	t, n, err := r.typeSizeHeader()
	return stream.SetHeader{Type: t, Length: n}, err
}

func (r *bytesReader) ReadSetEnd() error { return nil }

func (r *bytesReader) typeSizeHeader() (wire.Type, int, error) {
	bs, err := r.next(5)
	if err != nil {
		return 0, 0, err
	}
	n := int32(bigEndian.Uint32(bs[1:]))
	if n < 0 {
		return 0, 0, decodeErrorf("got negative length: %v", n)
	}
	return wire.Type(bs[0]), int(n), nil
}

func (r *bytesReader) ReadMapBegin() (stream.MapHeader, error) {
	bs, err := r.next(6)
	if err != nil {
		return stream.MapHeader{}, err
	}
	n := int32(bigEndian.Uint32(bs[2:]))
	if n < 0 {
		return stream.MapHeader{}, decodeErrorf("got negative length: %v", n)
	}
	return stream.MapHeader{KeyType: wire.Type(bs[0]), ValueType: wire.Type(bs[1]), Length: int(n)}, nil
}

func (r *bytesReader) ReadMapEnd() error { return nil }

func (r *bytesReader) ReadEnvelopeBegin() (eh stream.EnvelopeHeader, err error) {
	err = r.streamed(func(sr *StreamReader) error {
		eh, err = sr.ReadEnvelopeBegin()
		return err
	})
	return eh, err
}

func (r *bytesReader) ReadEnvelopeEnd() error { return nil }

func (r *bytesReader) Skip(t wire.Type) error {
	return r.streamed(func(sr *StreamReader) error { return sr.Skip(t) })
}
