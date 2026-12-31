//go:build !js

package desktop

import (
	"time"
)

func (g *mmoShell) finishTown(res *mmoTownResult) {
	if res == nil {
		return
	}
	t := &g.town
	switch res.kind {
	case "list":
		if t.panel == nil {
			return
		}
		if res.err != nil {
			t.panel.channelsError(townErrorCode(res.err))
		} else {
			_ = t.panel.channelsResponse(res.list)
		}
	case "join":
		if t.mode != "joining" || res.epoch != t.epoch || res.target != t.target {
			if res.conn != nil {
				_ = res.conn.Close()
			}
			return
		}
		if res.joined.ChannelID != "" && townJoinSnapshotValid(g.auth, t.revisionFloor, res.auth, res.loaded, res.state) {
			// A valid private checkpoint observed before a failed town attach is
			// still a durable revision floor on all later recovery branches.
			t.revisionFloor = max(t.revisionFloor, res.loaded.Farm.Revision)
		}
		if res.err != nil || res.conn == nil {
			// Only a definite rejection of the first POST can preserve an old
			// connected mode. Once a join response arrived, the old lease is
			// invalid even if attaching the new WS failed.
			if townJoinCanKeepOld(t.previous, t.uncertain, res.joined.ChannelID != "", t.conn != nil && t.hasFrame && freshTownFrame(time.Now(), t.frame), res.err) {
				t.mode = t.previous
				t.panel.joined(t.epoch, t.target, "", townErrorCode(res.err))
				return
			}
			if res.joined.ChannelID != "" {
				g.closeFarmMovement()
				g.closeTownStream()
				t.joined = res.joined
				if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID {
					g.auth = res.auth
				}
			}
			t.mode = "recover_join"
			t.uncertain = true
			g.notify(msgVerifyChannel)
			return
		}
		// A typed self frame alone is not mutation/refresh readiness. Require the
		// owned private checkpoint at the retained revision floor, then install.
		validSnapshot := townJoinSnapshotValid(g.auth, t.revisionFloor, res.auth, res.loaded, res.state)
		_, validPose := mmoTownProjection(res.state, res.frame)
		if !validSnapshot || !validPose || !freshTownFrame(time.Now(), res.frame) || res.frame.Generation != res.conn.Generation() || res.frame.Self.PublicActorID != res.joined.PublicActorID || res.frame.Snapshot.ChannelID != res.joined.ChannelID {
			_ = res.conn.Close()
			g.closeFarmMovement()
			g.closeTownStream()
			if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID {
				g.auth = res.auth
			}
			t.joined = res.joined
			t.uncertain = true
			t.mode = "recover_join"
			return
		}
		g.closeFarmMovement()
		g.closeTownStream()
		g.auth = res.auth
		if !g.installMMOSnapshot(res.loaded, res.state) {
			_ = res.conn.Close()
			t.joined = res.joined
			t.uncertain = true
			t.mode = "recover_join"
			return
		}
		g.enterTown(res)
		g.notify(msgTownEntered)
		t.panel.refreshChannels()
	case "leave", "recover_farm":
		if res.err != nil || res.farm == nil {
			if res.auth.AccessToken != "" && res.auth.Account == g.auth.Account && res.auth.FarmID == g.auth.FarmID && res.auth.AccessToken != g.auth.AccessToken {
				g.closeFarmMovement()
				g.closeTownStream()
				g.auth = res.auth
			}
			if res.kind == "recover_farm" && t.recoverFrom == "recover_join" {
				t.mode = "recover_join"
			} else {
				t.mode = "recover_leave"
			}
			g.notify(msgVerifyReturn)
			return
		}
		if res.auth.Account != g.auth.Account || res.auth.FarmID != g.auth.FarmID || res.loaded.Farm.Revision < t.revisionFloor {
			res.farm.Close()
			t.mode = "recover_leave"
			return
		}
		g.exitTownForFarm()
		g.auth = res.auth
		if !g.installMMOSnapshot(res.loaded, res.state) {
			res.farm.Close()
			return
		}
		g.finishFarmMovement(mmoMovementResult{movement: res.farm})
	}
}
