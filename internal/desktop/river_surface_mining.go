package desktop

import (
	"fmt"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

const (
	surfaceStoneArt  = "surfaceStone"
	surfaceOreArt    = "surfaceOre"
	surfaceStoneIcon = "surfaceStoneIcon"
	surfaceOreIcon   = "surfaceOreIcon"
)

func surfaceRockArt(item r.FarmItem) string {
	switch item {
	case r.StoneItem:
		return surfaceStoneArt
	case r.OreItem:
		return surfaceOreArt
	}
	return ""
}

func surfaceResourceIcon(item r.FarmItem) string {
	switch item {
	case r.StoneItem:
		return surfaceStoneIcon
	case r.OreItem:
		return surfaceOreIcon
	}
	return ""
}

type riverMiningSwing struct {
	farm *r.State
	node r.SurfaceResource
}

func (g *riverGame) queueRiverMining() bool {
	node, ok := g.s.SurfaceResourceAt(g.aim)
	if !ok {
		return false
	}
	// Consume only a stale surface-mining release. Returning false would
	// accidentally let the same invalid gesture reach the legacy tool path.
	if g.miningReleaseDenied {
		return true
	}
	switch g.s.SurfaceTarget(node) {
	case r.Ready:
		g.velocity = world.Vec{}
		g.swing = &toolSwing{action: actors.Mine, mining: riverMiningSwing{farm: g.s, node: node}}
		g.animateStep(g.s.Player)
		g.notice = 0
	case r.BagFull:
		g.say("Túi đầy. Mỏ vẫn còn, dọn chỗ rồi quay lại.")
	default:
		g.say("Đến gần điểm khai thác và nhắm vào chỗ không bị chắn.")
	}
	// A denied mining command must never fall through to the legacy tool.
	return true
}

func (g *riverGame) strikeRiverMining(a riverMiningSwing) {
	if a.farm != g.s || g.tool != r.Clear || g.aim != a.node.Anchor {
		g.say("Điểm khai thác đã đổi. Hãy nhắm lại.")
		return
	}
	hit, receipt := g.s.StrikeSurface(a.node)
	switch hit {
	case r.ResourceHitDamaged, r.ResourceHitDepleted:
		g.miningFeel.struck(g.s, a.node)
		g.effects = append(g.effects, fieldEffect{cell: a.node.Anchor, tool: r.Clear, kind: r.Rock, life: 16})
		if hit == r.ResourceHitDamaged {
			g.say(fmt.Sprintf("%s • Còn %d nhát", a.node.Item.Name(), a.node.Remaining-1))
		} else {
			g.miningFeel.collected(g.s, a.node, receipt)
			g.say(fmt.Sprintf("Đã nhặt %d %s", a.node.Quantity, a.node.Item.Name()))
		}
	case r.ResourceHitRewardBlocked:
		if !g.s.CanCarry(a.node.Item, a.node.Quantity) {
			g.say("Túi đầy. Mỏ vẫn còn, dọn chỗ rồi quay lại.")
		} else {
			g.say("Chưa thu được vật liệu. Mỏ vẫn còn.")
		}
	default:
		g.say("Không thể khai thác tại đây. Hãy nhắm lại.")
	}
}
