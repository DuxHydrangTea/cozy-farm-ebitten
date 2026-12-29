package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

var ErrNatureContent = errors.New("verified nature content unavailable")

const maxNaturePNG = 16 << 20
const maxNatureDimension = 2048

// NatureReadiness is an opaque server boot witness. Its zero value is disabled.
// No public constructor accepts a bool, raw digest, path from a request or
// fabricated client manifest. Only the private local asset verifier sets it.
// Digests are internal, not serialized/logged or returned to a client.
type NatureReadiness struct {
	registry, png [32]byte
	verified      bool
}

func (n NatureReadiness) Ready() bool {
	if !n.verified || n.png == ([32]byte{}) {
		return false
	}
	_, digest, ok := natureRegistry()
	return ok && digest == n.registry
}
func natureRegistry() ([]r.CollectionNatureRequirement, [32]byte, bool) {
	req, ok := r.CollectionNatureRequirements()
	if !ok || len(req) != 4 {
		return nil, [32]byte{}, false
	}
	for _, row := range req {
		observation, found := protocol.NatureObservationID(row.FixtureID)
		if !found || observation != row.ObservationID {
			return nil, [32]byte{}, false
		}
	}
	data, e := json.Marshal(req)
	if e != nil {
		return nil, [32]byte{}, false
	}
	return req, sha256.Sum256(data), true
}

// VerifyNatureContent reads only the two exact locally authorized PNGs through
// an explicit os.Root. It does not copy art, upload, log paths or retain image
// bytes. Invalid/partial/oversize/malformed resources fail closed. Native crop
// visibility, distinct flowers and animated two-frame check are identical.
func VerifyNatureContent(root *os.Root) (NatureReadiness, error) {
	req, registry, ok := natureRegistry()
	if root == nil || !ok {
		return NatureReadiness{}, ErrNatureContent
	}
	images := make(map[string]image.Image, 2)
	digest := sha256.New()
	var flowers [][]byte
	frames := 0
	for _, row := range req {
		im := images[row.Asset]
		if im == nil {
			if len(images) >= 2 {
				return NatureReadiness{}, ErrNatureContent
			}
			raw, e := readNaturePNG(root, row.Asset)
			if e != nil {
				return NatureReadiness{}, ErrNatureContent
			}
			cfg, e := png.DecodeConfig(bytes.NewReader(raw))
			if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxNatureDimension || cfg.Height > maxNatureDimension {
				return NatureReadiness{}, ErrNatureContent
			}
			im, e = png.Decode(bytes.NewReader(raw))
			if e != nil || im.Bounds().Dx() != cfg.Width || im.Bounds().Dy() != cfg.Height {
				return NatureReadiness{}, ErrNatureContent
			}
			images[row.Asset] = im
			// Fixed per-file digest, keyed by the exact audited path, avoids
			// ambiguous concatenation and retains no PNG payload.
			sum := sha256.Sum256(raw)
			_, _ = digest.Write([]byte(row.Asset))
			_, _ = digest.Write([]byte{0})
			_, _ = digest.Write(sum[:])
		}
		var prior []byte
		for _, q := range row.Frames {
			if q[0] < 0 || q[1] < 0 || q[2] < 1 || q[3] < 1 || q[2] > im.Bounds().Dx() || q[3] > im.Bounds().Dy() || q[0] > im.Bounds().Dx()-q[2] || q[1] > im.Bounds().Dy()-q[3] {
				return NatureReadiness{}, ErrNatureContent
			}
			box := image.Rect(q[0], q[1], q[0]+q[2], q[1]+q[3])
			crop := image.NewNRGBA(image.Rect(0, 0, q[2], q[3]))
			draw.Draw(crop, crop.Bounds(), im, box.Min, draw.Src)
			visible := false
			for i := 3; i < len(crop.Pix); i += 4 {
				if crop.Pix[i] > 0 {
					visible = true
					break
				}
			}
			if !visible || bytes.Equal(prior, crop.Pix) {
				return NatureReadiness{}, ErrNatureContent
			}
			if len(row.Frames) == 1 {
				for _, other := range flowers {
					if bytes.Equal(other, crop.Pix) {
						return NatureReadiness{}, ErrNatureContent
					}
				}
				flowers = append(flowers, crop.Pix)
			}
			prior = crop.Pix
			frames++
		}
	}
	if len(images) != 2 || len(flowers) != 3 || frames != 5 {
		return NatureReadiness{}, ErrNatureContent
	}
	var hash [32]byte
	copy(hash[:], digest.Sum(nil))
	return NatureReadiness{registry: registry, png: hash, verified: true}, nil
}
func readNaturePNG(root *os.Root, path string) ([]byte, error) {
	// Check before open as well (an accidental FIFO must not block boot).
	pre, e := root.Stat(path)
	if e != nil || !pre.Mode().IsRegular() || pre.Size() < 1 || pre.Size() > maxNaturePNG {
		return nil, ErrNatureContent
	}
	f, e := root.Open(path)
	if e != nil {
		return nil, ErrNatureContent
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > maxNaturePNG {
		return nil, ErrNatureContent
	}
	raw, e := io.ReadAll(io.LimitReader(f, maxNaturePNG+1))
	if e != nil || len(raw) < 1 || len(raw) > maxNaturePNG {
		return nil, ErrNatureContent
	}
	return raw, nil
}
