package desktop

import (
	"errors"
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type riverInventory struct {
	pointerKey                                 riverInventoryPointerKey
	mouseX, mouseY                             int
	open, warehouse, review, shedTab, dragging bool
	unfocusedBefore, saveTap                   bool
	source                                     *r.State
	ref                                        r.InventoryRef
	quote                                      r.InventoryQuote
	direction                                  r.InventoryDirection
	amount, focus, pressed, pressX, pressY     int
	selected                                   r.QuickItemID
	dragged                                    r.QuickItemID
	message                                    string
}

const (
	invDeposit = iota + 1
	invWithdraw
	invOne
	invFive
	invMax
	invMinus
	invPlus
	invConfirm
	invClose
	invBagTab
	invShedTab
	invUnbind
	invFarmBag
	invHelp
	invSave
	invExit
	invSeeds
	invRod
	invRodMode
	invCollection
	invGrid  = 30
	invCols  = 5
	invGridN = 20
	invQuick = 60
)

const riverInvQuickHint = "Ô nhanh · D-pad trái/lên/phải khi không xây"

var invBoxes = map[int]box{
	invSeeds:      {403, 96, 151, 35},
	invCollection: {725, 439, 297, 32},
	invRod:        {725, 370, 142, 34}, invRodMode: {879, 370, 143, 34},
	invHelp:    {566, 96, 128, 35},
	invFarmBag: {704, 96, 155, 35},
	invSave:    {869, 96, 67, 35},
	invExit:    {559, 514, 126, 34},
	invBagTab:  {246, 158, 215, 40}, invShedTab: {470, 158, 215, 40}, invClose: {946, 95, 88, 36},
	invDeposit: {725, 326, 143, 34}, invWithdraw: {878, 326, 144, 34},
	invOne: {725, 371, 47, 33}, invFive: {778, 371, 47, 33}, invMax: {831, 371, 72, 33},
	invMinus: {912, 371, 32, 33}, invPlus: {990, 371, 32, 33},
	invConfirm: {725, 475, 297, 43}, invUnbind: {725, 475, 297, 43},
}

func invGridBox(i int) box  { return box{246 + (i%invCols)*89, 211 + (i/invCols)*77, 81, 68} }
func invQuickBox(i int) box { return box{726 + i*102, 566, 92, 70} }

func (g *riverGame) quickLinks() *r.QuickSlots {
	if g.quickOwner != g.s {
		g.quickOwner = g.s
		if g.quickActive != 0 {
			g.emptyRiverHand()
		}
	}
	if g.s == nil {
		return &r.QuickSlots{}
	}
	return &g.s.Hotbar
}

func (g *riverGame) openRiverBag() {
	g.miningFeel.settle()
	previous := g.inv.unfocusedBefore
	if !g.inv.open {
		previous = e.IsRunnableOnUnfocused()
		e.SetRunnableOnUnfocused(true)
	}
	g.inv = riverInventory{open: true, amount: 1, focus: invGrid, source: g.s, unfocusedBefore: previous}
	g.quickLinks()
	g.invSelectInitial()
	if g.build && g.quickActive != 0 {
		g.emptyRiverHand()
	}
	g.build = false
	g.held = 0
	g.swing = nil
	g.mouseWorld = false
	g.pressedHUD = 0
	g.armedHUD = 0
}
func (g *riverGame) openRiverShed(ref r.InventoryRef) {
	g.openRiverBag()
	g.inv.warehouse = true
	g.inv.direction = r.InventoryDeposit
	g.inv.ref = ref
}
func (g *riverGame) closeRiverInventory(message string) {
	if g.inv.open {
		e.SetRunnableOnUnfocused(g.inv.unfocusedBefore)
	}
	g.inv = riverInventory{}
	g.stowUnavailableRiverHand()
	g.mouseWorld = false
	g.pressedHUD, g.armedHUD, g.held = 0, 0, 0
	if message != "" {
		g.say(message)
	}
}
func (g *riverGame) inventoryStillOpen() bool {
	if !g.inv.open {
		return false
	}
	if g.inv.source != g.s {
		g.closeRiverInventory("Nông trại đã đổi • Đã đóng túi và kho")
		return false
	}
	if !g.inv.warehouse {
		return true
	}
	i, ok := g.s.InventoryShed(g.inv.ref)
	if !ok {
		g.closeRiverInventory("Kho không còn ở vị trí cũ • Đã đóng kho")
		return false
	}
	if p := g.s.Objects[i].Door().Center(); !(world.Dist2(p, g.s.Player) <= 25*25) {
		g.closeRiverInventory("Bạn đã rời xa cửa kho • Đã đóng kho")
		return false
	}
	return true
}

func (g *riverGame) invItems() [invGridN]r.QuickItemID {
	var items [invGridN]r.QuickItemID
	if g.inv.shedTab {
		if g.invQuantity(r.QuickMaterials) > 0 {
			items[0] = r.QuickMaterials
		}
		return items
	}
	n := 0
	add := func(id r.QuickItemID) {
		if n < len(items) && id.Quantity(g.s) > 0 {
			items[n] = id
			n++
		}
	}
	add(r.QuickMaterials)
	// Basic building pieces come first, matching a new farm's actual supplies.
	for _, k := range []r.Kind{r.Fence, r.Gate, r.Bloom} {
		add(r.QuickConstruction(k))
	}
	for _, k := range r.Buildable {
		if k != r.Fence && k != r.Gate && k != r.Bloom {
			add(r.QuickConstruction(k))
		}
	}
	return items
}

func (g *riverGame) invQuantity(id r.QuickItemID) int {
	if !g.inv.shedTab {
		return id.Quantity(g.s)
	}
	if id != r.QuickMaterials {
		return 0
	}
	if i, ok := g.s.InventoryShed(g.inv.ref); ok {
		return g.s.Objects[i].Stored
	}
	return 0
}
func (g *riverGame) invSelectInitial() {
	g.inv.selected = g.invItems()[0]
	// The storage grid is truly empty, but selecting its empty material line
	// still explains why withdrawal is unavailable.
	if g.inv.shedTab && g.inv.selected == r.QuickEmpty {
		g.inv.selected = r.QuickMaterials
	}
}
func (g *riverGame) invTab(shed bool) {
	if shed && !g.inv.warehouse {
		if ref, ok := g.nearbyShed(); ok {
			g.openRiverShed(ref)
		} else {
			g.inv.message = "Đến gần cửa kho để mở kho nông trại."
			return
		}
	}
	v := &g.inv
	if v.shedTab == shed {
		return
	}
	v.shedTab = shed
	v.direction = r.InventoryDeposit
	if shed {
		v.direction = r.InventoryWithdraw
	}
	v.amount = 1
	v.cancelPointer()
	v.focus = invGrid
	v.message = ""
	g.invSelectInitial()
}

func (g *riverGame) invSource() int {
	if !g.inv.warehouse {
		return 0
	}
	i, ok := g.s.InventoryShed(g.inv.ref)
	if !ok {
		return 0
	}
	if g.inv.direction == r.InventoryWithdraw {
		return g.s.Objects[i].Stored
	}
	return g.s.Wood
}

// invTransferEnabled is the single availability rule for the normal transfer
// view. The review sheet keeps its own confirm/cancel controls.
func (g *riverGame) invTransferEnabled(action, source int) bool {
	v := &g.inv
	if !v.warehouse || v.selected != r.QuickMaterials {
		return false
	}
	switch action {
	case invDeposit, invWithdraw:
		return true
	case invOne, invMax:
		return source > 0
	case invFive:
		return source >= 5
	case invMinus:
		return source > 0 && v.amount > 1
	case invPlus:
		return v.amount < source
	case invConfirm:
		return v.amount >= 1 && v.amount <= source
	}
	return false
}

func (g *riverGame) invFinishTransferReview() {
	v := &g.inv
	v.cancelPointer()
	source := g.invSource()
	v.review = false
	v.quote = r.InventoryQuote{}
	v.amount = max(1, min(v.amount, source))
	v.focus = invConfirm
	if !g.invTransferEnabled(v.focus, source) {
		v.focus = invDeposit
		if v.direction == r.InventoryWithdraw {
			v.focus = invWithdraw
		}
	}
}

func (g *riverGame) invAction(action int) {
	if !g.inventoryStillOpen() {
		return
	}
	v := &g.inv
	// Mouse release consumes its own capture before invoking this function.
	// Other controls may still change what the held button means.
	if v.pressed != 0 {
		defer g.cancelChangedInventoryPointer()
	}
	if action == invCollection && !v.review && !v.dragging && !v.warehouse && !v.shedTab {
		g.closeRiverInventory("")
		g.openCollectionPanel()
		return
	}
	if (action == invRod || action == invRodMode) && !v.review && !v.dragging && !v.warehouse && !v.shedTab {
		if action == invRodMode {
			g.fishingCycleMode()
			return
		}
		g.closeRiverInventory("")
		g.fishingToggle()
		return
	}
	if action == invSeeds && !v.review && !v.dragging {
		g.closeRiverInventory("")
		g.openCropPicker()
		return
	}
	if action == invExit {
		if !v.review && !v.dragging {
			v.cancelPointer()
			g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
		}
		return
	}
	if action == invSave {
		if g.riverBagSaveEnabled() {
			v.saveTap = true
			v.cancelPointer()
		}
		return
	}
	if action == invHelp {
		g.openRiverInventoryHelp()
		return
	}
	if action == invFarmBag && !v.review {
		g.openFarmPanel(farmShipping, -1)
		return
	}
	if action == invClose {
		if v.dragging {
			v.cancelPointer()
			return
		}
		if v.review {
			g.invFinishTransferReview()
			v.message = ""
		} else {
			g.closeRiverInventory("")
		}
		return
	}
	if v.review {
		if action != invConfirm {
			return
		}
		q := v.quote
		err := g.s.CommitInventoryTransfer(q)
		g.invFinishTransferReview()
		if err != nil {
			switch {
			case errors.Is(err, r.ErrInventoryShed), errors.Is(err, r.ErrInventoryRange):
				g.inventoryStillOpen()
			case errors.Is(err, r.ErrInventoryChanged):
				v.message = "Số lượng đã đổi. Hãy kiểm tra lại."
			default:
				v.message = "Không thể chuyển số lượng này."
			}
			return
		}
		if q.Direction == r.InventoryDeposit {
			v.message = fmt.Sprintf("Đã cất %d vật liệu.", q.Amount)
		} else {
			v.message = fmt.Sprintf("Đã lấy %d vật liệu.", q.Amount)
		}
		return
	}
	switch {
	case action == invBagTab || action == invShedTab:
		g.invTab(action == invShedTab)
		return
	case action >= invGrid && action < invGrid+invGridN:
		if item := g.invItems()[action-invGrid]; item != r.QuickEmpty {
			v.selected = item
			v.message = ""
		}
		return
	case action >= invQuick && action < invQuick+r.QuickSlotCount:
		if v.shedTab {
			v.message = "Lấy vật liệu về túi trước khi gắn."
			return
		}
		if !g.quickAssign(action-invQuick, v.selected) {
			v.message = "Chọn một vật đang có trong túi."
		}
		return
	case action == invUnbind:
		g.inventoryUnbind()
		return
	}
	if !v.warehouse {
		if action == invConfirm {
			if ref, ok := g.nearbyShed(); ok {
				g.openRiverShed(ref)
			}
		}
		return
	}
	src := g.invSource()
	if !g.invTransferEnabled(action, src) {
		return
	}
	switch action {
	case invDeposit, invWithdraw:
		// Focus returns to the active direction when the source is depleted.
		// A second confirm there is harmless and leaves the success notice up.
		if src == 0 && v.shedTab == (action == invWithdraw) {
			return
		}
		v.shedTab = action == invWithdraw
		v.direction = r.InventoryDeposit
		if action == invWithdraw {
			v.direction = r.InventoryWithdraw
		}
		v.selected = r.QuickMaterials
		v.amount = 1
	case invOne:
		v.amount = 1
	case invFive:
		v.amount = 5
	case invMax:
		v.amount = src
	case invMinus:
		v.amount--
	case invPlus:
		v.amount++
	case invConfirm:
		q, err := g.s.PreviewInventoryTransfer(v.ref, v.direction, v.amount)
		if err != nil {
			v.message = "Không thể chuyển. Kiểm tra số lượng."
			return
		}
		v.quote = q
		v.review = true
		v.focus = invConfirm
		v.message = ""
		return
	}
	v.message = ""
}

func (g *riverGame) quickAssign(slot int, item r.QuickItemID) bool {
	if g.inv.shedTab || !g.quickLinks().Assign(g.s, slot, item) {
		return false
	}
	g.inv.cancelPointer()
	g.stowUnavailableRiverHand()
	g.inv.message = fmt.Sprintf("Đã gắn %s vào ô %d.", riverInvName(item), slot+6)
	return true
}

func (g *riverGame) inventoryUnbind() {
	v := &g.inv
	q := g.quickLinks()
	if v.focus >= invQuick && v.focus < invQuick+len(*q) {
		if q.Remove(v.focus - invQuick) {
			v.cancelPointer()
			v.message = fmt.Sprintf("Đã gỡ ô %d. Vật vẫn ở trong túi.", v.focus-invQuick+6)
			g.stowUnavailableRiverHand()
		}
		return
	}
	for i, id := range q {
		if id != r.QuickEmpty && id == v.selected {
			q.Remove(i)
			v.cancelPointer()
			v.message = fmt.Sprintf("Đã gỡ ô %d. Vật vẫn ở trong túi.", i+6)
			g.stowUnavailableRiverHand()
			return
		}
	}
	v.message = "Chọn vật đã gắn hoặc chọn một ô nhanh."
}

func (g *riverGame) invActions() []int {
	v := &g.inv
	if v.review {
		return []int{invConfirm, invClose}
	}
	ids := []int{invBagTab, invShedTab, invFarmBag, invHelp}
	if !v.dragging {
		ids = append(ids, invExit, invSeeds)
	}
	if g.riverBagSaveEnabled() {
		ids = append(ids, invSave)
	}
	if !v.warehouse && !v.shedTab && !v.dragging {
		ids = append(ids, invRod, invRodMode, invCollection)
	}
	for i, id := range g.invItems() {
		if i == 0 || id != r.QuickEmpty {
			ids = append(ids, invGrid+i)
		}
	}
	if v.selected == r.QuickMaterials && v.warehouse {
		src := g.invSource()
		for _, id := range [...]int{invDeposit, invWithdraw, invOne, invFive, invMax, invMinus, invPlus, invConfirm} {
			if g.invTransferEnabled(id, src) {
				ids = append(ids, id)
			}
		}
	} else if !v.shedTab && v.selected != r.QuickEmpty {
		for _, id := range g.quickLinks() {
			if id == v.selected {
				ids = append(ids, invUnbind)
				break
			}
		}
	}
	for i := 0; i < r.QuickSlotCount; i++ {
		ids = append(ids, invQuick+i)
	}
	return append(ids, invClose)
}
func invBox(id int) box {
	switch {
	case id >= invGrid && id < invGrid+invGridN:
		return invGridBox(id - invGrid)
	case id >= invQuick && id < invQuick+3:
		return invQuickBox(id - invQuick)
	default:
		return invBoxes[id]
	}
}
func (g *riverGame) invHit(x, y int) int {
	for _, id := range g.invActions() {
		if invBox(id).contains(x, y) {
			return id
		}
	}
	if !g.inv.review {
		// Every visible grid cell is a valid return surface, occupied or vacant.
		for i := 0; i < invGridN; i++ {
			if invGridBox(i).contains(x, y) {
				return invGrid + i
			}
		}
	}
	return 0
}

func (g *riverGame) invNavigate(dx, dy int) {
	v := &g.inv
	here := invBox(v.focus)
	x, y := here.x+here.w/2, here.y+here.h/2
	best, score := 0, 1<<30
	for _, id := range g.invActions() {
		// Keep the existing Up-to-Help/Save path from the grid. The header seed
		// button is one Left from Help, or the direct G/RB shortcut.
		if id == invSeeds && (v.focus != invHelp || dx != -1) {
			continue
		}
		b := invBox(id)
		ax, ay := b.x+b.w/2-x, b.y+b.h/2-y
		primary, cross := ax*dx+ay*dy, ax*dy-ay*dx
		if primary <= 0 {
			continue
		}
		if cross < 0 {
			cross = -cross
		}
		if cost := 32*primary + 70*cross; cost < score {
			best, score = id, cost
		}
	}
	if best == 0 {
		return
	}
	v.cancelPointer()
	v.focus = best
	if best >= invGrid && best < invGrid+invGridN {
		g.invAction(best)
	}
}

func (g *riverGame) invPointer(x, y int, press, down, release bool) {
	v := &g.inv
	v.mouseX, v.mouseY = x, y
	if !g.inventoryPointerHasOwner() {
		v.cancelPointer()
		return
	}
	if press {
		v.cancelPointer()
	} else {
		if !down && !release {
			// A different input may have consumed the physical release.
			v.cancelPointer()
			return
		}
		g.cancelChangedInventoryPointer()
		if v.pressed == 0 {
			return
		}
	}
	hit := g.invHit(x, y)
	if press {
		if hit == 0 {
			return
		}
		v.pressed, v.pressX, v.pressY = hit, x, y
		if !v.review && !v.shedTab {
			switch {
			case hit >= invGrid && hit < invGrid+invGridN:
				v.dragged = g.invItems()[hit-invGrid]
				if v.dragged != r.QuickEmpty {
					v.selected = v.dragged
					v.focus = hit
					v.message = ""
				}
			case hit >= invQuick && hit < invQuick+r.QuickSlotCount:
				v.dragged = g.quickLinks()[hit-invQuick]
			}
		}
		v.pointerKey = g.riverInventoryPointerKey()
	}
	if (down || release) && v.dragged != r.QuickEmpty && (absInv(x-v.pressX) >= 5 || absInv(y-v.pressY) >= 5) {
		v.dragging = true
	}
	if !release {
		return
	}
	from, dragging, id := v.pressed, v.dragging, v.dragged
	v.cancelPointer()
	if dragging {
		switch {
		case from >= invGrid && from < invGrid+invGridN && hit >= invQuick && hit < invQuick+r.QuickSlotCount:
			if g.quickAssign(hit-invQuick, id) {
				v.focus = hit
			}
		case from >= invQuick && from < invQuick+r.QuickSlotCount && hit >= invGrid && hit < invGrid+invGridN:
			v.focus = from
			g.inventoryUnbind()
			v.selected = id
		case from >= invQuick && from < invQuick+r.QuickSlotCount && hit >= invQuick && hit < invQuick+r.QuickSlotCount:
			if g.quickLinks().Move(from-invQuick, hit-invQuick) {
				v.focus = hit
				g.stowUnavailableRiverHand()
				v.message = "Đã đổi vị trí ô nhanh."
			}
		}
		return
	}
	if hit == 0 || hit != from {
		return
	}
	v.focus = hit
	if hit >= invQuick && hit < invQuick+r.QuickSlotCount {
		if !v.shedTab {
			if item := g.quickLinks()[hit-invQuick]; item != r.QuickEmpty {
				v.selected = item
				v.message = ""
			}
		}
		return // Click inspects, only an explicit drag/key binds.
	}
	g.invAction(hit)
}
func absInv(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (g *riverGame) inventoryInput() {
	if !g.inventoryStillOpen() {
		return
	}
	if !e.IsFocused() {
		if g.inv.review {
			g.invFinishTransferReview()
		}
		g.inv.cancelPointer()
		g.mouseWorld = false
		g.pressedHUD, g.armedHUD, g.held = 0, 0, 0
		return
	}
	hit := func(b e.StandardGamepadButton) bool {
		for _, id := range e.AppendGamepadIDs(nil) {
			if e.IsStandardGamepadLayoutAvailable(id) && inpututil.IsStandardGamepadButtonJustPressed(id, b) {
				return true
			}
		}
		return false
	}
	tap := inpututil.IsKeyJustPressed
	if tap(e.KeyEscape) || tap(e.KeyI) || inpututil.IsMouseButtonJustPressed(e.MouseButtonRight) || hit(e.StandardGamepadButtonRightRight) {
		g.invAction(invClose)
		return
	}
	if (tap(e.KeyF1) || hit(e.StandardGamepadButtonRightStick)) && g.openRiverInventoryHelp() {
		return
	}
	if !g.inv.review && (tap(e.KeyG) || hit(e.StandardGamepadButtonFrontTopRight)) {
		g.invAction(invSeeds)
		return
	}
	if !g.inv.review && farmToggleTap() {
		g.openFarmPanel(farmShipping, -1)
		return
	}
	if !g.inv.review && (tap(e.KeyTab) || hit(e.StandardGamepadButtonRightTop)) {
		g.invTab(!g.inv.shedTab)
		return
	}
	for _, dir := range []struct {
		k    e.Key
		b    e.StandardGamepadButton
		x, y int
	}{
		{e.KeyArrowLeft, e.StandardGamepadButtonLeftLeft, -1, 0}, {e.KeyArrowRight, e.StandardGamepadButtonLeftRight, 1, 0},
		{e.KeyArrowUp, e.StandardGamepadButtonLeftTop, 0, -1}, {e.KeyArrowDown, e.StandardGamepadButtonLeftBottom, 0, 1},
	} {
		if tap(dir.k) || hit(dir.b) {
			g.invNavigate(dir.x, dir.y)
			return
		}
	}
	if !g.inv.review && !g.inv.shedTab {
		for i, k := range []e.Key{e.Key6, e.Key7, e.Key8} {
			if tap(k) {
				g.inv.focus = invQuick + i
				g.invAction(g.inv.focus)
				return
			}
		}
	}
	if !g.inv.review && !g.inv.shedTab && (tap(e.KeyDelete) || hit(e.StandardGamepadButtonRightLeft)) {
		g.inventoryUnbind()
		return
	}
	if tap(e.KeyEnter) || hit(e.StandardGamepadButtonRightBottom) {
		g.invAction(g.inv.focus)
		return
	}
	x, y := e.CursorPosition()
	left := e.MouseButtonLeft
	g.invPointer(x, y, inpututil.IsMouseButtonJustPressed(left), e.IsMouseButtonPressed(left), inpututil.IsMouseButtonJustReleased(left))
}

func riverInvName(id r.QuickItemID) string {
	if c, ok := id.Seed(); ok {
		return r.SeedItem(c).Name()
	}
	if id == r.QuickMaterials {
		return "Vật liệu"
	}
	if k, ok := id.Construction(); ok {
		return r.Catalog[k].Name
	}
	return "Ô trống"
}
func (g *riverGame) riverInvIcon(dst *e.Image, id r.QuickItemID, b box) {
	if c, ok := id.Seed(); ok {
		g.drawSeedIcon(dst, c, float64(b.x+b.w/2), float64(b.y+b.h/2), max(1, math.Floor(float64(min(b.w, b.h))/16)))
		return
	}
	var im *e.Image
	if id == r.QuickMaterials {
		im = g.art["materials"]
	} else if k, ok := id.Construction(); ok {
		im = g.art[r.ObjectSpecFor(k).Sprite]
		switch k {
		case r.Fence:
			if im != nil {
				im = cutRiver(im, 16, 0, 16, 16)
			}
		case r.Bloom:
			if im != nil {
				im = cutRiver(im, 16, 32, 16, 16)
			}
		}
	}
	if im == nil {
		return
	}
	iw, ih := float64(im.Bounds().Dx()), float64(im.Bounds().Dy())
	if iw == 0 || ih == 0 {
		return
	}
	sc := min(float64(b.w)/iw, float64(b.h)/ih)
	if sc > 1 {
		sc = math.Floor(sc)
	}
	op := &e.DrawImageOptions{}
	op.GeoM.Scale(sc, sc)
	op.GeoM.Translate(float64(b.x)+(float64(b.w)-iw*sc)/2, float64(b.y)+(float64(b.h)-ih*sc)/2)
	dst.DrawImage(im, op)
}

var (
	invField = rgb{228, 219, 191, 255}
	invLine  = rgb{184, 173, 138, 255}
	invInk   = rgb{75, 83, 62, 255}
	invGreen = rgb{61, 88, 66, 255}
	invLight = rgb{250, 242, 213, 255}
)

func (g *riverGame) invSlot(dst *e.Image, b box, id r.QuickItemID, count int, label string, selected, focused, hover bool) {
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg := invField
	if id != r.QuickEmpty {
		bg = invLight
	}
	if selected {
		bg = honey
	} else if hover {
		bg = white
	}
	fill(dst, x, y, w, h, bg)
	border(dst, x, y, w, h, 1, invLine)
	fill(dst, x+2, y+2, w-4, 1, white)
	if focused {
		border(dst, x, y, w, h, 3, invGreen)
	}
	if selected {
		border(dst, x+4, y+4, w-8, h-8, 1, invGreen)
	}
	if id == r.QuickEmpty {
		g.ui.center(dst, x+w/2, y+h/2-10, "·", 16, invLine)
	} else {
		g.riverInvIcon(dst, id, box{b.x + 8, b.y + 8, b.w - 16, b.h - 22})
		amount := fmt.Sprint(count)
		aw := max(20., g.ui.measure(amount, 13)+8)
		fill(dst, x+w-aw-3, y+h-21, aw, 18, invGreen)
		g.ui.center(dst, x+w-aw/2-3, y+h-21, amount, 13, white)
	}
	if label != "" {
		fill(dst, x+3, y+3, 18, 18, deep)
		g.ui.center(dst, x+12, y+2, label, 13, white)
	}
}

func (g *riverGame) drawRiverInventory(dst *e.Image) {
	if !g.inv.open || g.help {
		return
	}
	u, v := g.ui, &g.inv
	mx, my := v.mouseX, v.mouseY
	hover := g.invHit(mx, my)
	fill(dst, 0, 0, 1280, 720, rgb{10, 24, 18, 180})
	bevel(dst, 218, 77, 844, 590, paper)
	fill(dst, 230, 89, 820, 54, invGreen)
	u.label(dst, 246, 98, "Vật phẩm", 28, invLight)
	if !v.review {
		g.invButton(dst, invSeeds, "Túi hạt · G", !v.dragging, hover)
	}
	closeLabel := "Đóng"
	if v.review {
		closeLabel = "Hủy"
	}
	g.invButton(dst, invClose, closeLabel, true, hover)
	if !v.review {
		g.invButton(dst, invHelp, g.riverHint("Trợ giúp · F1", "Trợ giúp · R3"), true, hover)
		g.invButton(dst, invFarmBag, g.riverHint("Túi nông sản · F2", "Túi nông sản · L3"), true, hover)
		g.invButton(dst, invSave, "Lưu", g.riverBagSaveEnabled(), hover)
	}
	g.invTabButton(dst, invBagTab, "Túi cá nhân", !v.shedTab, hover)
	g.invTabButton(dst, invShedTab, "Kho nông trại", v.shedTab, hover)
	items := g.invItems()
	selectedDrawn := false
	for i, id := range items {
		selected := id != r.QuickEmpty && id == v.selected && !selectedDrawn
		selectedDrawn = selectedDrawn || selected
		b := invGridBox(i)
		g.invSlot(dst, b, id, g.invQuantity(id), "", selected, !v.review && v.focus == invGrid+i, hover == invGrid+i)
	}
	fill(dst, 705, 158, 337, 375, invField)
	border(dst, 705, 158, 337, 375, 1, invLine)
	u.label(dst, 725, 169, "CHI TIẾT VẬT PHẨM", 13, invInk)
	if id := v.selected; id != r.QuickEmpty {
		g.invSlot(dst, box{725, 195, 73, 71}, id, g.invQuantity(id), "", false, false, false)
		u.fitLabel(dst, 810, 203, 211, riverInvName(id), 23, bark)
		place := "Trong túi"
		if v.shedTab {
			place = "Trong kho"
		}
		u.label(dst, 810, 238, fmt.Sprintf("%s: %d", place, g.invQuantity(id)), 16, invInk)
		line := "Dùng để chế tạo công trình."
		if _, ok := id.Construction(); ok {
			line = "Gắn vào ô nhanh để đặt lên bản đồ."
		}
		if v.shedTab {
			line = "Lấy về túi trước khi gắn ô nhanh."
		}
		u.fitLabel(dst, 725, 281, 295, line, 16, bark)
		if v.warehouse && id == r.QuickMaterials {
			g.drawInvTransfer(dst, hover)
		} else {
			quickSlot := 0
			for i, link := range g.quickLinks() {
				if link == id {
					quickSlot = i + 6
					break
				}
			}
			if quickSlot > 0 {
				u.label(dst, 725, 332, fmt.Sprintf("Đang gắn ở ô %d", quickSlot), 18, invGreen)
				if !v.shedTab {
					g.invButton(dst, invUnbind, "Gỡ khỏi ô nhanh", true, hover)
				}
			} else if !v.shedTab {
				u.label(dst, 725, 332, "Kéo vật này xuống ô 6, 7 hoặc 8.", 15, invInk)
			}
		}
	} else {
		u.label(dst, 725, 208, "Chưa chọn vật phẩm", 20, bark)
		u.label(dst, 725, 243, "Chọn một ô có vật phẩm để xem.", 15, invInk)
	}
	count := 0
	for _, id := range items {
		if id != r.QuickEmpty {
			count++
		}
	}
	hint := fmt.Sprintf("%d loại vật phẩm", count)
	if hover >= invGrid && hover < invGrid+invGridN {
		if id := items[hover-invGrid]; id != r.QuickEmpty {
			hint = fmt.Sprintf("%s  •  %d", riverInvName(id), g.invQuantity(id))
		}
	}
	u.fitLabel(dst, 246, 523, 287, hint, 16, invInk)
	if !v.review {
		g.invButton(dst, invExit, "Thoát game", !v.dragging, hover)
	}
	fill(dst, 230, 554, 820, 101, invGreen)
	u.fitLabel(dst, 246, 563, 455, riverInvQuickHint, 21, invLight)
	if v.shedTab {
		u.label(dst, 246, 592, "Lấy đồ về túi trước khi gắn ô nhanh.", 15, invLight)
	} else {
		u.label(dst, 246, 591, "Kéo để gắn hoặc kéo ngược về lưới để gỡ.", 15, invLight)
	}
	u.fitLabel(dst, 246, 616, 455, "6–8 hoặc chọn ô + A để gắn · Delete / X để gỡ", 13, invLight)
	for i, id := range g.quickLinks() {
		b := invQuickBox(i)
		g.invSlot(dst, b, id, id.Quantity(g.s), fmt.Sprint(i+6), false, v.focus == invQuick+i, hover == invQuick+i)
		if v.dragging && !v.shedTab && hover == invQuick+i {
			border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, maize)
		}
	}
	if v.dragging && hover >= invGrid && hover < invGrid+invGridN && v.pressed >= invQuick {
		b := invBox(hover)
		border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 3, invGreen)
	}
	if !v.review && !v.warehouse && !v.shedTab && !v.dragging {
		g.invButton(dst, invRod, g.fishingLabel(), true, hover)
		g.invButton(dst, invRodMode, fishingModeName(g.fishing.mode), true, hover)
		g.invButton(dst, invCollection, "Bộ sưu tập", true, hover)
	}
	if !v.review && v.message != "" {
		u.fitLabel(dst, 725, 420, 297, v.message, 16, bark)
	}
	if v.dragging {
		b := box{min(1219, mx+12), min(659, my+12), 56, 56}
		g.invSlot(dst, b, v.dragged, v.dragged.Quantity(g.s), "", false, true, false)
	}
}

func riverInvTransferLabels(q r.InventoryQuote) (bagLabel, storedLabel, confirm string) {
	bag, stored := q.Wood-q.Amount, q.Stored+q.Amount
	action := "cất"
	if q.Direction == r.InventoryWithdraw {
		bag, stored = q.Wood+q.Amount, q.Stored-q.Amount
		action = "lấy"
	}
	return fmt.Sprintf("Túi: %d sang %d", q.Wood, bag),
		fmt.Sprintf("Kho: %d sang %d", q.Stored, stored),
		fmt.Sprintf("Xác nhận %s %d", action, q.Amount)
}

func (g *riverGame) drawInvTransfer(dst *e.Image, hover int) {
	v, u := &g.inv, g.ui
	if v.review {
		bag, stored, confirm := riverInvTransferLabels(v.quote)
		u.label(dst, 725, 324, "KIỂM TRA TRƯỚC KHI CHUYỂN", 13, invInk)
		u.fitLabel(dst, 725, 354, 297, bag, 19, bark)
		u.fitLabel(dst, 725, 388, 297, stored, 19, bark)
		g.invButton(dst, invConfirm, confirm, true, hover)
		return
	}
	src := g.invSource()
	button := func(id int, label string) {
		g.invButton(dst, id, label, g.invTransferEnabled(id, src), hover)
	}
	button(invDeposit, "Cất vào kho")
	button(invWithdraw, "Lấy về túi")
	button(invOne, "1")
	button(invFive, "5")
	button(invMax, "Tối đa")
	button(invMinus, "−")
	button(invPlus, "+")
	if src > 0 {
		u.center(dst, 966, 377, fmt.Sprint(v.amount), 16, bark)
	} else {
		u.center(dst, 966, 377, "–", 16, invInk)
	}
	label := "Xem trước"
	if src == 0 {
		label = "Túi hết vật liệu"
		if v.direction == r.InventoryWithdraw {
			label = "Kho hết vật liệu"
		}
	}
	button(invConfirm, label)
}
func (g *riverGame) invTabButton(dst *e.Image, id int, label string, active bool, hover int) {
	b := invBoxes[id]
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg := invField
	ink := bark
	if hover == id {
		bg = white
	}
	if active {
		bg = invGreen
		ink = invLight
	}
	fill(dst, x, y, w, h, bg)
	border(dst, x, y, w, h, 1, invLine)
	if active {
		fill(dst, x+2, y+h-3, w-4, 3, maize)
	}
	if g.inv.focus == id {
		border(dst, x, y, w, h, 3, oak)
	}
	g.ui.center(dst, x+w/2, y+7, label, 18, ink)
}
func (g *riverGame) invButton(dst *e.Image, id int, label string, enabled bool, hover int) {
	b := invBoxes[id]
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	bg, ink := invLight, bark
	if !enabled {
		bg, ink = invField, invInk
	}
	if (id == invDeposit && g.inv.direction == r.InventoryDeposit) || (id == invWithdraw && g.inv.direction == r.InventoryWithdraw) {
		bg = honey
	}
	if id == invConfirm && enabled {
		bg, ink = invGreen, white
	}
	if hover == id && enabled && id != invConfirm {
		bg = white
	}
	fill(dst, x, y, w, h, bg)
	border(dst, x, y, w, h, 1, invLine)
	if enabled && id == g.inv.focus {
		border(dst, x, y, w, h, 3, oak)
	}
	g.ui.center(dst, x+w/2, y+(h-22)/2, label, 16, ink)
}
func (g *riverGame) nearbyShed() (r.InventoryRef, bool) {
	i := g.s.Nearby(g.aim)
	if i < 0 || g.s.Objects[i].Kind != r.Shed {
		return r.InventoryRef{}, false
	}
	return g.s.InventoryShedRef(i)
}
