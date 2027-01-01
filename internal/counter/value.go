// Package counter implements the rebuildable Redis article projection.
package counter

import (
	"encoding/binary"
	"errors"
)

var ErrOverflow = errors.New("counter out of range")

type Value struct {
	Likes     uint32 `json:"likes"`
	Favorites uint32 `json:"favorites"`
	Comments  uint32 `json:"comments"`
	Views     uint64 `json:"views"`
}

func (v Value) Encode() []byte {
	b := make([]byte, 20)
	binary.BigEndian.PutUint32(b, v.Likes)
	binary.BigEndian.PutUint32(b[4:], v.Favorites)
	binary.BigEndian.PutUint32(b[8:], v.Comments)
	binary.BigEndian.PutUint64(b[12:], v.Views)
	return b
}
func Decode(b []byte) (Value, error) {
	if len(b) != 20 {
		return Value{}, errors.New("malformed counter")
	}
	return Value{binary.BigEndian.Uint32(b), binary.BigEndian.Uint32(b[4:]), binary.BigEndian.Uint32(b[8:]), binary.BigEndian.Uint64(b[12:])}, nil
}

const shardSize = 8192

func position(ordinal uint64) (uint64, int64) { return ordinal / shardSize, int64(ordinal % shardSize) }
