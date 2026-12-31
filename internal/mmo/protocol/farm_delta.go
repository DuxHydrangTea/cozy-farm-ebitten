package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
)

// Optional encoding of a projected conditional GET. Never pass persisted
// state (including its private seed) to this codec.
const (
	FarmDeltaHeader  = "X-Cozy-Farm-Delta"
	FarmDeltaVersion = "blocks-v1"
	FarmDeltaLimit   = 2 << 20
	MaxDeltaBytes    = 128 << 10
	deltaBlock       = 4096
)

type FarmBlockIndex struct {
	revision int64
	schema   int
	hashes   [][32]byte
}

func IndexFarmView(f FarmResponse) FarmBlockIndex {
	idx := FarmBlockIndex{revision: f.Revision, schema: f.SchemaVersion}
	if len(f.Snapshot) > FarmDeltaLimit {
		return idx
	}
	idx.hashes = make([][32]byte, 0, (len(f.Snapshot)+deltaBlock-1)/deltaBlock)
	for chunk := range slices.Chunk(f.Snapshot, deltaBlock) {
		idx.hashes = append(idx.hashes, sha256.Sum256(chunk))
	}
	return idx
}

type farmDelta struct {
	Base         string      `json:"base" required:"true"`
	BaseRevision int64       `json:"base_revision" required:"true"`
	FarmID       string      `json:"farm_id" required:"true"`
	Schema       int         `json:"schema_version" required:"true"`
	Revision     int64       `json:"revision" required:"true"`
	Time         time.Time   `json:"server_time" required:"true"`
	Cursor       time.Time   `json:"last_simulated_at" required:"true"`
	Nature       bool        `json:"nature_ready" required:"true"`
	Bound        bool        `json:"mode_commands_bound" required:"true"`
	Size         int         `json:"size" required:"true"`
	Blocks       []farmBlock `json:"blocks" required:"true"`
	Check        string      `json:"check" required:"true"`
}
type farmBlock struct {
	Index int    `json:"i" required:"true"`
	Data  string `json:"data" required:"true"`
}

// Bind the reconstruction check to the new opaque token and public bytes.
// It is not an authorization decision or a durable snapshot fingerprint.
func deltaCheck(token string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(token))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func (base FarmBlockIndex) Encode(token, next string, f FarmResponse, current FarmBlockIndex) []byte {
	if len(base.hashes) == 0 || len(current.hashes) == 0 || base.schema != f.SchemaVersion || base.revision >= f.Revision || token == next || !ValidFarmViewToken(token) || !ValidFarmViewToken(next) {
		return nil
	}
	d := farmDelta{Base: token, BaseRevision: base.revision, FarmID: f.FarmID, Schema: f.SchemaVersion, Revision: f.Revision, Time: f.ServerTime, Cursor: f.LastSimulatedAt, Nature: f.NatureReady, Bound: f.ModeCommandsBound, Size: len(f.Snapshot), Blocks: []farmBlock{}}
	for i, hash := range current.hashes {
		if i < len(base.hashes) && hash == base.hashes[i] {
			continue
		}
		if (len(d.Blocks)+1)*deltaBlock > min(MaxDeltaBytes/2, d.Size/2) {
			return nil
		}
		offset := i * deltaBlock
		if offset >= d.Size {
			return nil
		}
		d.Blocks = append(d.Blocks, farmBlock{i, base64.StdEncoding.EncodeToString(f.Snapshot[offset:min(offset+deltaBlock, d.Size)])})
	}
	d.Check = deltaCheck(next, f.Snapshot)
	data, err := json.Marshal(d)
	if err != nil || len(data) >= d.Size || len(data) > MaxDeltaBytes {
		return nil
	}
	return data
}

// Return a detached full envelope for the ordinary client validator.
func ExpandFarmDelta(raw []byte, base FarmResponse, token, next string) ([]byte, bool) {
	var d farmDelta
	if len(raw) > MaxDeltaBytes || !ValidFarmViewToken(token) || !ValidFarmViewToken(next) || token == next ||
		DecodeResponseJSON(bytes.NewReader(raw), MaxDeltaBytes, &d) != nil ||
		d.Base != token || d.BaseRevision != base.Revision || d.Revision <= base.Revision || d.Schema != base.SchemaVersion || d.FarmID != base.FarmID ||
		d.Size <= 0 || d.Size > FarmDeltaLimit || len(base.Snapshot) > FarmDeltaLimit || len(d.Blocks) > MaxDeltaBytes/(2*deltaBlock) {
		return nil, false
	}
	snapshot := make([]byte, d.Size)
	copy(snapshot, base.Snapshot)
	last := -1
	for _, block := range d.Blocks {
		if block.Index <= last || block.Index > (d.Size-1)/deltaBlock {
			return nil, false
		}
		last = block.Index
		offset := last * deltaBlock
		part, err := base64.StdEncoding.Strict().DecodeString(block.Data)
		if err != nil || len(part) != min(deltaBlock, d.Size-offset) {
			return nil, false
		}
		copy(snapshot[offset:], part)
	}
	if deltaCheck(next, snapshot) != d.Check || !ValidResponseObject(snapshot, FarmDeltaLimit) {
		return nil, false
	}
	full := FarmResponse{FarmID: d.FarmID, SchemaVersion: d.Schema, Revision: d.Revision, ServerTime: d.Time, LastSimulatedAt: d.Cursor, Snapshot: snapshot, NatureReady: d.Nature, ModeCommandsBound: d.Bound}
	b, err := json.Marshal(full)
	return b, err == nil
}
