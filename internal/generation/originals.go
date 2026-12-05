package generation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

// Original freezes a current, selected application original before preparation.
// These are facts, not permission to open it or reuse a historical pin.
type Original struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Bytes    int64  `json:"byte_size"`
	Name     string `json:"name"`
	MIME     string `json:"mime_type"`
	SHA256   string `json:"sha256"`
}

func originalSet(d planDocument, originals []Original) bool {
	if len(d.References) != len(originals) {
		return false
	}
	for i, o := range originals {
		digest, err := hex.DecodeString(o.SHA256)
		if o.ID != d.References[i] || o.Revision < 0 || o.Bytes < 1 || o.Bytes > coregeneration.MaxOriginalBytes || o.Name == "" || o.MIME == "" || err != nil || len(digest) != 32 || hex.EncodeToString(digest) != o.SHA256 {
			return false
		}
	}
	return true
}

// BindOriginals finishes planning before the durable preparing decision. It
// never changes task IDs or request parameters and performs no IO.
func (p Plan) BindOriginals(originals []Original) (Plan, error) {
	d, err := p.document()
	if err != nil {
		return Plan{}, err
	}
	items := slices.Clone(originals)
	slices.SortFunc(items, func(a, b Original) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	if !originalSet(d, items) {
		return Plan{}, invalid()
	}
	if len(d.Originals) > 0 && !slices.Equal(d.Originals, items) {
		return Plan{}, invalid()
	}
	d.Originals = items
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > maxPrivatePlanBytes {
		return Plan{}, invalid()
	}
	sum := sha256.Sum256(raw)
	return Plan{raw: raw, digest: hex.EncodeToString(sum[:])}, nil
}

// OriginalsReady is required for new business admission. Older pure planning
// records can still be inspected but missing original facts confer no new work.
func (p Plan) OriginalsReady() bool {
	d, err := p.document()
	return err == nil && originalSet(d, d.Originals)
}
func (p Plan) Originals() ([]Original, error) { d, err := p.document(); return d.Originals, err }
