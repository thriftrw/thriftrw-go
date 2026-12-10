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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/thriftrw/protocol/stream"
	"go.uber.org/thriftrw/wire"
)

// read adapts a stream.Reader method to the table in TestStreamReaderFromBytes.
func read[T any](f func(stream.Reader) (T, error)) func(stream.Reader) (interface{}, error) {
	return func(sr stream.Reader) (interface{}, error) { return f(sr) }
}

func TestStreamReaderFromBytes(t *testing.T) {
	tests := []struct {
		msg  string
		give []byte
		read func(stream.Reader) (interface{}, error)
	}{
		{"bool cut short", nil, read(stream.Reader.ReadBool)},
		{"invalid bool", []byte{2}, read(stream.Reader.ReadBool)},
		{"double cut short", make([]byte, 7), read(stream.Reader.ReadDouble)},
		{"binary length cut short", []byte{0, 0, 0}, read(stream.Reader.ReadBinary)},
		{"binary cut short", []byte{0, 0, 0, 2, 'a'}, read(stream.Reader.ReadBinary)},
		{"negative string length", []byte{0xff, 0xff, 0xff, 0xff}, read(stream.Reader.ReadString)},
		{"field header cut short", []byte{11, 0}, func(sr stream.Reader) (interface{}, error) {
			_, _, err := sr.ReadFieldBegin()
			return nil, err
		}},
		{"list header cut short", []byte{11, 0, 0, 0}, read(stream.Reader.ReadListBegin)},
		{"negative set length", []byte{11, 0xff, 0xff, 0xff, 0xff}, read(stream.Reader.ReadSetBegin)},
		{"map header cut short", []byte{11, 11, 0, 0, 0}, read(stream.Reader.ReadMapBegin)},
		{"negative map length", []byte{11, 11, 0xff, 0xff, 0xff, 0xff}, read(stream.Reader.ReadMapBegin)},
		{"skip a field", []byte{10, 0, 1, 1, 2, 3, 4, 5, 6, 7, 8, 0}, func(sr stream.Reader) (interface{}, error) {
			fh, _, err := sr.ReadFieldBegin()
			if err != nil {
				return nil, err
			}
			return fh, sr.Skip(fh.Type)
		}},
		{"skip past the end", []byte{1}, func(sr stream.Reader) (interface{}, error) {
			return nil, sr.Skip(wire.TI64)
		}},
		{"envelope", []byte{0x80, 0x01, 0x00, 0x01, 0, 0, 0, 3, 'a', 'b', 'c', 0, 0, 0x15, 0x3c, 9},
			read(stream.Reader.ReadEnvelopeBegin)},
	}

	for _, tt := range tests {
		t.Run(tt.msg, func(t *testing.T) {
			want := NewStreamReader(bytes.NewReader(tt.give))
			defer want.Close()
			got := NewStreamReaderFromBytes(tt.give)
			defer got.Close()

			wantValue, wantErr := tt.read(want)
			gotValue, gotErr := tt.read(got)
			require.Equal(t, wantErr, gotErr)
			if wantErr == nil {
				assert.Equal(t, wantValue, gotValue)
			}

			wantNext, wantErr := want.ReadInt8()
			gotNext, gotErr := got.ReadInt8()
			assert.Equal(t, wantErr, gotErr, "next read")
			if wantErr == nil {
				assert.Equal(t, wantNext, gotNext, "next read")
			}
		})
	}
}
