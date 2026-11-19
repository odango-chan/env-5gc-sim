package n2transfer

import (
	"errors"
	"fmt"
)

var (
	// ErrMalformed reports an APER decoding failure.
	ErrMalformed = errors.New("n2transfer: malformed transfer")
	// ErrUnsupported reports a transfer variant outside the implemented slice.
	ErrUnsupported = errors.New("n2transfer: unsupported transfer variant")
	// ErrInvalid reports an invalid encoder input.
	ErrInvalid = errors.New("n2transfer: invalid input")
)

// bitWriter appends bits most-significant-bit first, as aligned PER requires.
type bitWriter struct {
	buf []byte
	n   int // number of bits written
}

func (w *bitWriter) putBit(bit uint8) {
	if w.n%8 == 0 {
		w.buf = append(w.buf, 0)
	}
	if bit&1 != 0 {
		w.buf[len(w.buf)-1] |= 1 << (7 - uint(w.n%8))
	}
	w.n++
}

func (w *bitWriter) putBits(value uint64, bits int) {
	for i := bits - 1; i >= 0; i-- {
		w.putBit(uint8(value >> uint(i)))
	}
}

func (w *bitWriter) align() {
	for w.n%8 != 0 {
		w.putBit(0)
	}
}

func (w *bitWriter) putOctets(b []byte) {
	w.align()
	w.buf = append(w.buf, b...)
	w.n += len(b) * 8
}

// bitReader consumes bits most-significant-bit first.
type bitReader struct {
	buf []byte
	pos int // bit position
}

func (r *bitReader) remaining() int { return len(r.buf)*8 - r.pos }

func (r *bitReader) readBit() (uint8, error) {
	if r.pos >= len(r.buf)*8 {
		return 0, fmt.Errorf("%w: unexpected end of data at bit %d", ErrMalformed, r.pos)
	}
	b := (r.buf[r.pos/8] >> (7 - uint(r.pos%8))) & 1
	r.pos++
	return b, nil
}

func (r *bitReader) readBits(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("%w: invalid read width %d", ErrMalformed, n)
	}
	if r.remaining() < n {
		return 0, fmt.Errorf("%w: need %d bits at bit %d, have %d", ErrMalformed, n, r.pos, r.remaining())
	}
	var v uint64
	for i := 0; i < n; i++ {
		b, _ := r.readBit()
		v = v<<1 | uint64(b)
	}
	return v, nil
}

func (r *bitReader) align() {
	if r.pos%8 != 0 {
		r.pos += 8 - r.pos%8
	}
}

func (r *bitReader) readOctets(n int) ([]byte, error) {
	r.align()
	if n < 0 || r.remaining() < n*8 {
		return nil, fmt.Errorf("%w: need %d octets at bit %d, have %d bits", ErrMalformed, n, r.pos, r.remaining())
	}
	start := r.pos / 8
	r.pos += n * 8
	out := make([]byte, n)
	copy(out, r.buf[start:start+n])
	return out, nil
}
