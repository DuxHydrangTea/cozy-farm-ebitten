package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func syntheticNatureRoot(t *testing.T, variant string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	req, ok := r.CollectionNatureRequirements()
	if !ok {
		t.Fatal("native registry invalid")
	}
	ims := map[string]*image.NRGBA{}
	for i, row := range req {
		im := ims[row.Asset]
		if im == nil {
			im = image.NewNRGBA(image.Rect(0, 0, 128, 128))
			if variant == "oversize" {
				im = image.NewNRGBA(image.Rect(0, 0, 2049, 128))
			}
			ims[row.Asset] = im
		}
		for j, q := range row.Frames {
			if variant == "transparent" && i == 0 {
				continue
			}
			idx := i*3 + j + 1
			if variant == "duplicate" && i < 3 {
				idx = 1
			}
			if variant == "static-loop" && i == 3 {
				idx = 10
			}
			for y := q[1]; y < q[1]+q[3]; y++ {
				for x := q[0]; x < q[0]+q[2]; x++ {
					im.SetNRGBA(x, y, color.NRGBA{R: uint8(idx * 17), G: 34, B: 103, A: 255})
				}
			}
		}
	}
	for path, im := range ims {
		if variant == "missing" && path == "Animals/Butterfly/Butterfly.png" {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(path))
		if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			t.Fatal(e)
		}
		if variant == "oversize-file" {
			f, e := os.Create(target)
			if e != nil {
				t.Fatal(e)
			}
			e = f.Truncate(maxNaturePNG + 1)
			f.Close()
			if e != nil {
				t.Fatal(e)
			}
			continue
		}
		if variant == "bad-png" {
			if e := os.WriteFile(target, []byte("not png"), 0600); e != nil {
				t.Fatal(e)
			}
			continue
		}
		file, e := os.Create(target)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(file, im)
		file.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
func verifiedNature(t *testing.T) NatureReadiness {
	t.Helper()
	n, e := VerifyNatureContent(syntheticNatureRoot(t, "good"))
	if e != nil || !n.Ready() {
		t.Fatal(e)
	}
	return n
}
func TestNatureReadinessAllNativeFramesOrNone(t *testing.T) {
	if (NatureReadiness{}).Ready() {
		t.Fatal("zero token enabled")
	}
	if n, e := VerifyNatureContent(nil); !errors.Is(e, ErrNatureContent) || n.Ready() {
		t.Fatal(n, e)
	}
	n := verifiedNature(t)
	again := verifiedNature(t)
	if n != again {
		t.Fatal("nondeterministic digest")
	}
	req, ok := r.CollectionNatureRequirements()
	if !ok || len(req) != 4 {
		t.Fatal(req)
	}
	frames := 0
	for _, row := range req {
		frames += len(row.Frames)
		id, ok := protocol.NatureObservationID(row.FixtureID)
		if !ok || id != row.ObservationID {
			t.Fatal(row)
		}
		if row.FixtureID == "garden-butterfly" && (row.VisibleMinutes != [2]int{420, 1080} || row.HoldTicks != 9 || len(row.Frames) != 2) {
			t.Fatal(row)
		}
	}
	if frames != 5 {
		t.Fatal(frames)
	}
	req[0].Frames[0][0]++
	req[0].Asset = "changed"
	if !n.Ready() {
		t.Fatal("escaped mutable registration")
	}
	for _, bad := range []string{"missing", "transparent", "duplicate", "static-loop", "oversize", "oversize-file", "bad-png"} {
		t.Run(bad, func(t *testing.T) {
			n, e := VerifyNatureContent(syntheticNatureRoot(t, bad))
			if !errors.Is(e, ErrNatureContent) || n.Ready() {
				t.Fatal(n, e)
			}
		})
	}
}
func natureFarm(t *testing.T, at time.Time) (Farm, r.Cell) {
	t.Helper()
	f, e := NewFarm(context.Background(), at)
	if e != nil {
		t.Fatal(e)
	}
	s := decoded(t, f)
	gate := r.FarmTownGate()
	s.Player = gate.Center()
	s.Player.X++
	return fieldSnapshot(t, s), gate
}
func naturePose(t *testing.T, f Farm, fixture string) TownCommandPose {
	t.Helper()
	s := decoded(t, f)
	if !s.TryTravel() {
		t.Fatal("travel")
	}
	req, _ := r.CollectionNatureRequirements()
	for _, row := range req {
		if row.FixtureID != fixture {
			continue
		}
		for _, d := range []r.Cell{{Row: 0, Col: -1}, {Row: 0, Col: 0}, {Row: 0, Col: 1}, {Row: -1, Col: 0}, {Row: 1, Col: 0}} {
			p := r.At(row.Anchor.Row+d.Row, row.Anchor.Col+d.Col).Center()
			s.Player = p
			for _, o := range s.CollectionObservations(true) {
				if o.ID == fixture {
					return TownCommandPose{Position: p, Facing: protocol.DirectionDown}
				}
			}
		}
	}
	t.Fatalf("fixture not visible/reachable at minute %d: %s", s.Minutes, fixture)
	return TownCommandPose{}
}
func natureCmd(kind protocol.CommandType, fixture string) Command {
	var raw []byte
	if kind == protocol.CommandCollectionObserve {
		raw, _ = json.Marshal(protocol.CollectionObservePayload{FixtureID: fixture})
	} else {
		raw, _ = json.Marshal(protocol.CollectionClaimPayload{MilestoneID: fixture})
	}
	return Command{Type: string(kind), Payload: raw}
}
func natureObserve(t *testing.T, f Farm, n NatureReadiness, fixture string, rev int64) (Farm, Result) {
	t.Helper()
	p, e := PrepareCommandWithNature(context.Background(), f.LastSimulatedAt, rev, natureCmd(protocol.CommandCollectionObserve, fixture), n)
	if e != nil {
		t.Fatal(e)
	}
	next, raw, e := p.MutateTownAt(f, naturePose(t, f, fixture))
	if e != nil {
		t.Fatal(fixture, e)
	}
	var result Result
	if e = json.Unmarshal(raw, &result); e != nil {
		t.Fatal(e)
	}
	return next, result
}
func natureSync(t *testing.T, f Farm, to time.Time) Farm {
	t.Helper()
	for f.LastSimulatedAt.Before(to) {
		step := f.LastSimulatedAt.Add(720 * time.Minute)
		if step.After(to) {
			step = to
		}
		v, e := Sync(context.Background(), f, step)
		if e != nil {
			t.Fatal(e)
		}
		f = v.Farm
	}
	return f
}
func TestNatureAuthoritativeObservationAndExactMilestones(t *testing.T) {
	ctx := context.Background()
	n := verifiedNature(t)
	f, _ := natureFarm(t, epoch)
	before := decoded(t, f)
	gate := before.Player
	coins, wood, seq := before.Coins, before.Wood, before.Economy.TransactionSeq
	orig := bytes.Clone(f.Data)
	cmd := natureCmd(protocol.CommandCollectionObserve, "meadow-gold")
	disabled, e := PrepareCommand(ctx, epoch, 0, cmd)
	if e != nil {
		t.Fatal(e)
	}
	enabled, e := PrepareCommandWithNature(ctx, epoch, 0, cmd, n)
	if e != nil || enabled.Hash != disabled.Hash {
		t.Fatal("policy changed fingerprint", e)
	}
	pose := naturePose(t, f, "meadow-gold")
	if next, _, e := disabled.MutateTownAt(f, pose); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal(e)
	}
	if next, _, e := enabled.Mutate(f); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal("generic mode", e)
	}
	if next, _, e := enabled.MutateTownAt(f, TownCommandPose{Position: r.TownExit().Center(), Facing: protocol.DirectionUp}); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
		t.Fatal("remote observe", e)
	}
	ids := []string{"meadow-gold", "garden-butterfly", "central-cluster-a", "central-cluster-b"}
	for i, id := range ids {
		var out Result
		f, out = natureObserve(t, f, n, id, int64(i))
		s := decoded(t, f)
		obs, _ := protocol.NatureObservationID(id)
		if out.Affected != 1 || out.ItemID != nil || out.Quantity != 0 || out.Social == nil || out.Social.FixtureID != id || out.Social.ObservationID != obs || s.Player != gate || s.InTown() || s.Coins != coins || s.Wood != wood || s.Economy.TransactionSeq != seq || !reflect.DeepEqual(s.Economy.Bag, before.Economy.Bag) || s.Collection.Cursor != uint64(i+1) {
			t.Fatal(id, out, s.Collection)
		}
		for tier, want := range map[string]int{"nature:25": 1, "nature:50": 2, "nature:100": 4} {
			m, ok := s.Collection.Milestones[tier]
			if ok != (i+1 >= want) || ok && m.TotalAtEarn != 4 {
				t.Fatal(tier, m)
			}
		}
		p, _ := PrepareCommandWithNature(ctx, f.LastSimulatedAt, int64(i+1), natureCmd(protocol.CommandCollectionObserve, id), n)
		if next, _, e := p.MutateTownAt(f, naturePose(t, f, id)); !errors.Is(e, ErrInvalidAction) || next.Data != nil {
			t.Fatal("same dawn duplicate", e)
		}
	}
	if !bytes.Equal(orig, fieldSnapshot(t, before).Data) {
		t.Fatal("original changed")
	}
	for i, tier := range []string{"nature:25", "nature:50", "nature:100"} {
		cmd := natureCmd(protocol.CommandCollectionClaim, tier)
		old, _ := PrepareCommand(ctx, f.LastSimulatedAt, int64(10+i), cmd)
		p, _ := PrepareCommandWithNature(ctx, f.LastSimulatedAt, int64(10+i), cmd, n)
		if old.Hash != p.Hash {
			t.Fatal("claim fingerprint")
		}
		if _, _, e := old.Mutate(f); !errors.Is(e, ErrInvalidAction) {
			t.Fatal("disabled claim", e)
		}
		var raw []byte
		f, raw, e = p.Mutate(f)
		if e != nil {
			t.Fatal(tier, e)
		}
		var out Result
		_ = json.Unmarshal(raw, &out)
		if out.Social.CoinDelta != []int{300, 500, 1000}[i] {
			t.Fatal(out)
		}
		if _, _, e := p.Mutate(f); !errors.Is(e, ErrInvalidAction) {
			t.Fatal("double claim", e)
		}
	}
	s := decoded(t, f)
	if s.Coins != coins+1800 || s.Collection.Cursor != 4 || s.Economy.TransactionSeq != seq+3 {
		t.Fatal("claim ledger", s.Coins, s.Collection)
	}
	f = natureSync(t, f, f.LastSimulatedAt.Add(24*time.Hour))
	f, _ = natureObserve(t, f, n, "meadow-gold", 20)
	s = decoded(t, f)
	if s.Collection.Discoveries["nature.flower-purple"].Quantity != 2 || len(s.Collection.Milestones) != 3 || s.Collection.Cursor != 5 {
		t.Fatal("next dawn", s.Collection)
	}
}
func TestNatureVisibilityHoursAndMaliciousHistoricalDenominator(t *testing.T) {
	n := verifiedNature(t)
	ctx := context.Background()
	f, _ := natureFarm(t, epoch.Add(-time.Minute))
	fixed := TownCommandPose{Position: r.At(19, 10).Center(), Facing: protocol.DirectionDown}
	p, _ := PrepareCommandWithNature(ctx, f.LastSimulatedAt, 0, natureCmd(protocol.CommandCollectionObserve, "garden-butterfly"), n)
	if _, _, e := p.MutateTownAt(f, fixed); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("06:59 visible", e)
	}
	f = natureSync(t, f, epoch)
	p, _ = PrepareCommandWithNature(ctx, f.LastSimulatedAt, 0, natureCmd(protocol.CommandCollectionObserve, "garden-butterfly"), n)
	next, _, e := p.MutateTownAt(f, fixed)
	if e != nil {
		t.Fatal("07:00 not visible", e)
	}
	s := decoded(t, next)
	m := s.Collection.Milestones["nature:25"]
	m.TotalAtEarn = 1
	s.Collection.Milestones["nature:25"] = m
	forged := fieldSnapshot(t, s)
	claim, _ := PrepareCommandWithNature(ctx, forged.LastSimulatedAt, 1, natureCmd(protocol.CommandCollectionClaim, "nature:25"), n)
	if _, _, e := claim.Mutate(forged); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("wrong denominator granted", e)
	}
	// unobserved fixture, same real stance, at 17:59 and 18:00.
	f = natureSync(t, f, epoch.Add(10*time.Hour+59*time.Minute))
	p, _ = PrepareCommandWithNature(ctx, f.LastSimulatedAt, 1, natureCmd(protocol.CommandCollectionObserve, "garden-butterfly"), n)
	if _, _, e := p.MutateTownAt(f, fixed); e != nil {
		t.Fatal("17:59", e)
	}
	f = natureSync(t, f, epoch.Add(11*time.Hour))
	p, _ = PrepareCommandWithNature(ctx, f.LastSimulatedAt, 1, natureCmd(protocol.CommandCollectionObserve, "garden-butterfly"), n)
	if _, _, e := p.MutateTownAt(f, fixed); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("18:00", e)
	}
	if reward, ok := collection.MilestoneRewardForSchema(collection.UnitSchemaVersion, "nature:100"); !ok || reward.Coins != 1000 {
		t.Fatal(reward)
	}
}
