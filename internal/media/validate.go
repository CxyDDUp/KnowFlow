package media

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
)

var (
	Invalid     = errors.New("invalid media")
	Unavailable = errors.New("media unavailable")
	Busy        = errors.New("media busy")
)

type Spec struct {
	MIME   string `json:"mime"`
	Size   int64  `json:"size"`
	Digest string `json:"sha256"`
}

func (s Spec) valid() bool {
	digest, err := hex.DecodeString(s.Digest)
	if err != nil || len(digest) != 32 || s.Size <= 0 {
		return false
	}
	switch s.MIME {
	case "video/mp4":
		return s.Size <= 200<<20
	case "image/png", "image/jpeg", "image/webp":
		return s.Size <= 10<<20
	}
	return false
}

// Validate from the exact file later written under a private, unsigned key.
func (s Spec) verify(src io.Reader, file *os.File) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(src, s.Size+1))
	if err != nil {
		return Unavailable
	}
	if n != s.Size || hex.EncodeToString(hash.Sum(nil)) != s.Digest {
		return Invalid
	}
	var header [512]byte
	count, err := file.ReadAt(header[:], 0)
	if err != nil && err != io.EOF {
		return Unavailable
	}
	if http.DetectContentType(header[:count]) != s.MIME {
		return Invalid
	}
	if s.MIME == "video/mp4" {
		return checkMP4(file, n)
	}
	config, _, err := image.DecodeConfig(io.NewSectionReader(file, 0, n))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 16384 || config.Height > 16384 || config.Width*config.Height > 16_000_000 {
		return Invalid
	}
	if _, _, err = image.Decode(io.NewSectionReader(file, 0, n)); err != nil {
		return Invalid
	}
	return nil
}

// Check complete ISO BMFF box boundaries and video track markers. This
// validates the container without decoding untrusted codecs in the API.
func checkMP4(r io.ReaderAt, n int64) error {
	var movie, media bool
	budget := 100000
	var walk func(int64, int64, int) error
	walk = func(start, n int64, depth int) error {
		for offset := start; offset < n; {
			budget--
			if budget < 0 {
				return Invalid
			}
			var h [8]byte
			if _, err := r.ReadAt(h[:], offset); err != nil {
				return Invalid
			}
			name := string(h[4:])
			size := int64(binary.BigEndian.Uint32(h[:4]))
			head := int64(8)
			if size == 1 {
				if _, err := r.ReadAt(h[:], offset+8); err != nil {
					return Invalid
				}
				size = int64(binary.BigEndian.Uint64(h[:]))
				head = 16
			} else if size == 0 {
				size = n - offset
			}
			if size < head || size > n-offset {
				return Invalid
			}
			if depth == 0 && name == "mdat" && size > head {
				media = true
			}
			if depth == 3 && name == "hdlr" && size-head >= 12 {
				var handler [4]byte
				if _, err := r.ReadAt(handler[:], offset+head+8); err != nil {
					return Invalid
				}
				if string(handler[:]) == "vide" {
					movie = true
				}
			}
			if depth < 3 && name == [3]string{"moov", "trak", "mdia"}[depth] {
				if err := walk(offset+head, offset+size, depth+1); err != nil {
					return err
				}
			}
			offset += size
		}
		return nil
	}
	if err := walk(0, n, 0); err != nil {
		return err
	}
	if !movie || !media {
		return Invalid
	}
	return nil
}
