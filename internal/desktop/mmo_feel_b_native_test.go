//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func feelBFixture(t *testing.T, kind protocol.CommandType, cell r.Cell, before r.Plot, hasBefore bool) (*mmoShell, *cadenceDesktopMock, protocol.CommandRequest) {
	t.Helper()
	g, m, _ := makeCadenceDesktopQA(t)
	if hasBefore {
		g.preview.s.Fields[cell.ID()] = before
	} else {
		delete(g.preview.s.Fields, cell.ID())
	}
	pos := cell.Add(1, 0).Center()
	g.movement.hasPose = true
	g.movement.pose = client.FarmPose{Revision: g.loaded.Farm.Revision, Generation: m.lease.Generation, X: pos.X, Y: pos.Y}
	q, err := client.NewToolIntent(g.loaded.Farm.Revision, kind, cell.Row, cell.Col, uint8(r.CropWheat))
	if err != nil {
		t.Fatal(err)
	}
	g.captureCadenceFeel(q, m.lease)
	if g.cadence.feel.pending.id != q.RequestID {
		t.Fatal("witness not captured")
	}
	return g, m, q
}
func feelBCommit(t *testing.T, g *mmoShell, q protocol.CommandRequest, post r.Plot, hasPost bool, result string, at time.Time) {
	t.Helper()
	cell := g.cadence.feel.pending.target
	if hasPost {
		g.preview.s.Fields[cell.ID()] = post
	} else {
		delete(g.preview.s.Fields, cell.ID())
	}
	g.loaded.Farm.Revision = q.ExpectedRevision + 1
	g.commitCadenceFeel(q, &protocol.CommandResponse{Revision: q.ExpectedRevision + 1, Result: json.RawMessage(result)}, q.ExpectedRevision+1, at)
}
func TestFeelBReceiptVisualExactTargetAndAge(t *testing.T) {
	target := r.At(59, 94)
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		name               string
		kind               protocol.CommandType
		before, post       r.Plot
		hasBefore, hasPost bool
		result             string
		tool               r.Tool
		gesture            bool
	}{
		{"sow", protocol.CommandSow, r.Plot{}, r.Plot{Planted: true, Crop: r.CropWheat}, true, true, `{"affected":1}`, r.Sow, true},
		{"reap", protocol.CommandHarvest, r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1}, r.Plot{}, true, true, `{"affected":1,"item_id":32,"quantity":100}`, r.Reap, true},
		{"hoe", protocol.CommandHoe, r.Plot{Bare: true}, r.Plot{}, true, true, `{"affected":2}`, r.Hoe, false},
		{"water", protocol.CommandWater, r.Plot{Moist: 3}, r.Plot{Moist: 100}, true, true, `{"affected":4}`, r.Pour, false},
		{"clear", protocol.CommandClear, r.Plot{Planted: true, Crop: r.CropWheat}, r.Plot{}, true, true, `{"affected":1}`, r.Clear, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, m, q := feelBFixture(t, tc.kind, target, tc.before, tc.hasBefore)
			// Aim changes after dispatch; must not affect motion/particles.
			g.preview.aim = target.Add(0, 4)
			feelBCommit(t, g, q, tc.post, tc.hasPost, tc.result, now)
			if impact := g.cadence.feel.impact; impact.witness.id != q.RequestID || impact.fx.cell != target || impact.fx.tool != tc.tool || impact.fx.gesture != tc.gesture {
				t.Fatalf("wrong receipt visual: %+v", impact)
			}
			before, _ := json.Marshal(g.preview.s)
			oldFX := []fieldEffect{{cell: target.Add(0, 3), life: 90}}
			g.preview.effects = oldFX
			calls := 0
			g.withCadenceFeel(now.Add(100*time.Millisecond), func() {
				calls++
				if len(g.preview.effects) != 1 || g.preview.effects[0].cell != target || g.preview.effects[0].age != 6 {
					t.Fatal("not exact target or local tick age")
				}
			})
			if calls != 1 || len(g.preview.effects) != 1 || g.preview.effects[0] != oldFX[0] {
				t.Fatal("presentation not restored")
			}
			// Same receipt cannot re-arm an already consumed witness.
			prior := g.cadence.feel.impact.start
			g.commitCadenceFeel(q, &protocol.CommandResponse{Revision: 2, Result: json.RawMessage(tc.result)}, 2, now.Add(time.Second))
			if g.cadence.feel.impact.start != prior {
				t.Fatal("duplicate receipt restarted effect")
			}
			g.withCadenceFeel(now.Add(time.Second), func() {
				if len(g.preview.effects) != 1 || g.preview.effects[0] != oldFX[0] {
					t.Fatal("expired effect retained")
				}
			})
			m.lease.Generation++
			g.withCadenceFeel(now.Add(110*time.Millisecond), func() {
				if g.preview.effects[0] != oldFX[0] {
					t.Fatal("old lease flashed")
				}
			})
			after, _ := json.Marshal(g.preview.s)
			if !bytes.Equal(before, after) {
				t.Fatal("visual changed authoritative state")
			}
		})
	}
}
func TestFeelBRejectUnprovenReceiptOrScope(t *testing.T) {
	target := r.At(59, 94)
	for _, name := range []string{"cancelled", "new_owner", "new_lease", "new_epoch", "new_revision", "wrong_crop", "no_change", "no_receipt", "foreign_id", "foreign_payload"} {
		t.Run(name, func(t *testing.T) {
			before := r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1}
			g, m, q := feelBFixture(t, protocol.CommandHarvest, target, before, true)
			post := r.Plot{}
			rev := int64(2)
			result := `{"affected":1,"item_id":32,"quantity":100}`
			switch name {
			case "cancelled":
				g.clearCadenceFeel()
			case "new_owner":
				g.auth.Account.ID = "other"
			case "new_lease":
				m.lease.Connection++
			case "new_epoch":
				g.sessionEpoch++
			case "new_revision":
				rev = 3
			case "wrong_crop":
				result = `{"affected":1,"item_id":33,"quantity":100}`
			case "no_change":
				post = before
			case "foreign_id":
				q.RequestID = "no"
			case "foreign_payload":
				q.Payload = json.RawMessage(`{"row":1,"col":2}`)
			}
			g.preview.s.Fields[target.ID()] = post
			g.loaded.Farm.Revision = rev
			receipt := &protocol.CommandResponse{Revision: 2, Result: json.RawMessage(result)}
			if name == "no_receipt" {
				receipt = nil
			}
			g.commitCadenceFeel(q, receipt, rev, time.Unix(100, 0))
			if g.cadence.feel.impact.witness.id != "" {
				t.Fatal("unproven visual")
			}
		})
	}
}
