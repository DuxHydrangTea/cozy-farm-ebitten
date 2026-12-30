package farmservice

import (
	"bytes"
	"context"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestCadenceDeltaOnlyKnownCommitAndReleaseBudget(t *testing.T) {
	for _, mode := range []string{"success", "rollback", "lost-commit", "budget"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			s, repo, clock := testCadence(t, nil)
			l, _ := openTest(t, s, owner, farmID, "a")
			before, e := repo.GetFarm(ctx, owner, farmID)
			if e != nil {
				t.Fatal(e)
			}
			q := toolReq(990, 0, "sow", `{"row":59,"col":94,"crop_id":0}`)
			armTest(t, s, l, q)
			releaseTest(t, s, l, q)
			clock.Advance(time.Second)
			repo.failCommit = mode == "rollback"
			repo.lost = mode == "lost-commit"
			var released, captured, notified int
			s.RunDueActionsNotifyDelta(ctx, 1, func(c ActionCompletion) ActionDeltaCapture {
				captured++
				if c.OwnerID != owner || c.FarmID != farmID || c.Generation != l.generation || c.SessionID != "a" || c.RequestID != q.RequestID || c.BaseRevision != 0 {
					t.Fatal("wrong capture scope")
				}
				if mode == "budget" {
					return ActionDeltaCapture{Reason: "budget"}
				}
				return ActionDeltaCapture{BaseViewHash: protocol.ToolIntentHashText([32]byte{1}), ContentDigest: "fixture", Release: func() { released++ }}
			}, func(c ActionCompletion) {
				notified++
				// This callback runs after the actual repository transaction and farm
				// lock; the independent repo read returns the exact durable image.
				after, e := repo.GetFarm(ctx, owner, farmID)
				if e != nil {
					t.Fatal(e)
				}
				if mode == "rollback" || mode == "lost-commit" {
					if c.Err == nil || c.Delta != nil || c.Receipt != nil {
						t.Fatal("unconfirmed commit exposed delta")
					}
					want := int64(0)
					if mode == "lost-commit" {
						want = 1
					}
					if after.Revision != want {
						t.Fatal("wrong durable outcome")
					}
					return
				}
				if c.Err != nil || c.Receipt == nil || after.Revision != 1 {
					t.Fatal("no known commit", c.Err)
				}
				if mode == "budget" {
					if c.Delta != nil || c.DeltaReason != "budget" {
						t.Fatal("overbudget image allocated")
					}
					return
				}
				d := c.Delta
				if d == nil || !bytes.Equal(d.Before.Data, before.Data) || !bytes.Equal(d.After.Data, after.Data) || d.Before.Revision != 0 || d.After.Revision != 1 || d.Before.LastSimulatedAt != before.LastSimulatedAt || d.After.LastSimulatedAt != after.LastSimulatedAt {
					t.Fatal("not exact transactional before/after")
				}
			})
			want := 1
			if mode == "budget" {
				want = 0
			}
			if captured != 1 || notified != 1 || released != want {
				t.Fatal("capture lifecycle", captured, notified, released)
			}
			if mode == "lost-commit" {
				out, e := s.StatusAction(ctx, owner, farmID, "a", l, q)
				if e != nil || out.Receipt == nil || !out.Receipt.Replayed || repo.commits != 1 {
					t.Fatal("lost commit not exactly once recovered", e)
				}
			}
		})
	}
}
