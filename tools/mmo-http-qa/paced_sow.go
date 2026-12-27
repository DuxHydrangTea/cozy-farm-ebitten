package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
)

// Narrow read-only V12 projection. These IDs are the existing stable River
// schema: 128 rows x 200 columns, crop IDs 0..27 == seed item IDs. The zero
// wheat crop is omitted by the real Plot JSON encoder.
type sowTarget struct{ Row, Col, Crop int }
type sowEvidence struct {
	Planted, Bare bool
	Crop, Seeds   int
}

func exactInt(v any) (int, error) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, errors.New("expected integer JSON number")
	}
	x, e := strconv.ParseInt(string(n), 10, 32)
	if e != nil || x < 0 {
		return 0, errors.New("invalid nonnegative integer")
	}
	return int(x), nil
}

// Go's object decoder otherwise silently accepts duplicate keys. Check the
// actual bounded HTTP bytes before trusting any collapsed map. This applies
// only to the opt-in paced V12 probe; the legacy harness is unchanged.
func requireUniqueJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 128 {
			return errors.New("paced JSON nesting limit")
		}
		tok, e := d.Token()
		if e != nil {
			return errors.New("invalid paced JSON")
		}
		switch tok {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				key, ok := k.(string)
				if e != nil || !ok || seen[key] {
					return errors.New("duplicate or invalid paced JSON object key")
				}
				seen[key] = true
				if e = value(depth + 1); e != nil {
					return e
				}
			}
			if tok, e = d.Token(); e != nil || tok != json.Delim('}') {
				return errors.New("invalid paced JSON object")
			}
		case json.Delim('['):
			for d.More() {
				if e = value(depth + 1); e != nil {
					return e
				}
			}
			if tok, e = d.Token(); e != nil || tok != json.Delim(']') {
				return errors.New("invalid paced JSON array")
			}
		case json.Delim('}'), json.Delim(']'):
			return errors.New("invalid paced JSON delimiter")
		}
		return nil
	}
	if e := value(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("trailing paced JSON")
	}
	return nil
}

func checkPacedFarmEnvelope(r Response) error {
	if e := requireUniqueJSON(r.Raw); e != nil {
		return e
	}
	x, ok := lookup(r.Node, "schema_version")
	if !ok {
		return errors.New("missing farm schema_version")
	}
	n, e := exactInt(x)
	if e != nil || n != 12 {
		return errors.New("expected V12 farm envelope")
	}
	return nil
}
func parseSowTarget(raw []byte) (sowTarget, error) {
	if e := requireUniqueJSON(raw); e != nil {
		return sowTarget{}, e
	}
	n, e := decode(raw)
	if e != nil {
		return sowTarget{}, errors.New("invalid sow payload")
	}
	m, ok := n.(map[string]any)
	if !ok || len(m) != 3 {
		return sowTarget{}, errors.New("expected row, col, crop_id")
	}
	row, e1 := exactInt(m["row"])
	col, e2 := exactInt(m["col"])
	crop, e3 := exactInt(m["crop_id"])
	if e1 != nil || e2 != nil || e3 != nil || row >= 128 || col >= 200 || crop >= 28 {
		return sowTarget{}, errors.New("invalid V12 sow target")
	}
	return sowTarget{row, col, crop}, nil
}
func inspectSow(f Farm, t sowTarget) (sowEvidence, error) {
	v, e := exactInt(f.Snapshot["Version"])
	if e != nil || v != 12 {
		return sowEvidence{}, errors.New("missing V12 snapshot version")
	}
	p, e := obj(f.Snapshot, "Fields."+strconv.Itoa(t.Row*200+t.Col))
	if e != nil {
		return sowEvidence{}, errors.New("missing sow target plot")
	}
	planted, ok := p["Planted"].(bool)
	bare, ok2 := p["Bare"].(bool)
	if !ok || !ok2 {
		return sowEvidence{}, errors.New("missing plot flags")
	}
	crop := 0
	if x, ok := p["crop"]; ok {
		crop, e = exactInt(x)
		if e != nil || crop >= 28 {
			return sowEvidence{}, errors.New("invalid plot crop")
		}
	}
	bag, e := obj(f.Snapshot, "farmEconomy.Bag")
	if e != nil {
		return sowEvidence{}, errors.New("missing V12 seed ledger")
	}
	seeds := 0
	if x, ok := bag[strconv.Itoa(t.Crop)]; ok {
		seeds, e = exactInt(x)
		if e != nil {
			return sowEvidence{}, errors.New("invalid seed quantity")
		}
	}
	return sowEvidence{Planted: planted, Bare: bare, Crop: crop, Seeds: seeds}, nil
}
func (s sowEvidence) validateBefore() error {
	if s.Planted || s.Bare || s.Seeds < 1 {
		return errors.New("sow target must be tilled, empty, and seed available")
	}
	return nil
}
func checkSowReceipt(r Response) error {
	if e := requireUniqueJSON(r.Raw); e != nil {
		return e
	}
	m, e := obj(r.Node, "result")
	if e != nil || len(m) != 1 {
		return errors.New("expected sole sow result.affected")
	}
	n, e := exactInt(m["affected"])
	if e != nil || n != 1 {
		return errors.New("expected sow result.affected=1")
	}
	return nil
}
func verifySow(f Farm, t sowTarget, before sowEvidence) error {
	a, e := inspectSow(f, t)
	if e != nil {
		return e
	}
	if !a.Planted || a.Bare || a.Crop != t.Crop || a.Seeds != before.Seeds-1 {
		return errors.New("expected target planted with selected crop and exactly one seed consumed")
	}
	return nil
}
