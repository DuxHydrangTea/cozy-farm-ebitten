package farmservice

import (
	"bytes"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"time"
)

func TestPauliP22DensePGImpactAB(t *testing.T) {
	ctx, repo, db, _ := p21ProbePG(t)
	fixture, _ := p21ProbeSeed(t, ctx, repo, true)
	for round := 0; round < 3; round++ {
		var times []time.Duration
		var digest [32]byte
		for n := 0; n < 10; n++ {
			idx := round*10 + n
			who := fmt.Sprintf("00000000-0000-4000-8000-%012d", 2000+idx)
			farm := fmt.Sprintf("00000000-0000-4000-8000-%012d", 3000+idx)
			snap := fixture
			snap.OwnerID = who
			snap.FarmID = farm
			a := storage.Account{ID: who, Username: fmt.Sprintf("qa_p22_%d", idx), UsernameNorm: fmt.Sprintf("qa_p22_%d", idx), PasswordHash: "opaque-qa-only", CreatedAt: snap.LastSimulatedAt}
			if err := repo.CreateAccountAndFarm(ctx, a, snap); err != nil {
				t.Fatal(err)
			}
			clock := realtime.NewFakeClock(snap.LastSimulatedAt)
			s := p21ProbeService(t, repo, clock)
			l, p := openTest(t, s, who, farm, "qa-p22")
			e, err := s.movement.acquire(farm, false, false)
			if err != nil {
				t.Fatal(err)
			}
			aView := e.actor.view
			pos := r.Locate(e.actor.pos)
			var req = toolReq(1, p.Revision, "harvest", `{"row":0,"col":0}`)
			found := false
			for dy := -4; dy <= 4 && !found; dy++ {
				for dx := -4; dx <= 4 && !found; dx++ {
					q := pos.Add(dy, dx)
					if !q.Valid() {
						continue
					}
					req = toolReq(1, p.Revision, "harvest", fmt.Sprintf(`{"row":%d,"col":%d}`, q.Row, q.Col))
					i, x := domain.PrepareToolIntent(req)
					if x == nil {
						_, x = domain.LockTool(aView, e.actor.pos, i)
						found = x == nil
					}
				}
			}
			s.movement.release(farm, e)
			if !found {
				t.Fatal("no ripe reachable harvest")
			}
			armTest(t, s, l, req)
			releaseTest(t, s, l, req)
			i, _ := domain.PrepareToolIntent(req)
			clock.Advance(i.ImpactDelay())
			start := time.Now()
			done := s.RunDueActions(ctx, 1)
			times = append(times, time.Since(start))
			if len(done) != 1 || done[0].Err != nil || done[0].Receipt == nil {
				t.Fatal("impact", done)
			}
			after, err := repo.GetFarm(ctx, who, farm)
			if err != nil || after.Revision != p.Revision+1 {
				t.Fatal("bad committed revision", after.Revision, err)
			}
			var rec []byte
			var count int
			if err = db.QueryRowContext(ctx, "SELECT response FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", farm, req.RequestID).Scan(&rec); err != nil || !bytes.Equal(rec, done[0].Receipt.Response) {
				t.Fatal("receipt", err)
			}
			if err = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1", farm).Scan(&count); err != nil || count != 1 {
				t.Fatal("receipt count", count, err)
			}
			var res struct{ Result domain.Result }
			if err = json.Unmarshal(rec, &res); err != nil || res.Result.Affected != 1 || res.Result.Quantity <= 0 {
				t.Fatal("result", err)
			}
			q := sha256.Sum256(append(bytes.Clone(after.Data), rec...))
			if n == 0 {
				digest = q
			} else if digest != q {
				t.Fatal("snapshot and receipt drift")
			}
		}
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		t.Logf("ROUND %d PG impact+publish p50=%s p95=%s hash=%x", round, (times[4]+times[5])/2, times[9], digest)
	}
}
