package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"errors"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	fTimedToggle  = 90
	fTimedRecipe  = 91
	fTimedPrev    = 93
	fTimedNext    = 94
	fTimedStart   = 95
	fTimedCollect = 96
)

func (p *riverFarmPanel) cancelTimedPreview() {
	if p.timedStart != nil {
		p.timedStart.Cancel()
	}
	if p.timedCollect != nil {
		p.timedCollect.Cancel()
	}
	p.timedStart = nil
	p.timedCollect = nil
	p.timedCollectID = 0
}
func (g *riverGame) timedStationAvailable() bool {
	i := g.farmPanel.object
	return i >= 0 && i < len(g.s.Objects) && (g.s.Objects[i].Kind == r.Mill || g.s.Objects[i].Kind == r.Windmill)
}
func (g *riverGame) timedRecipe() (r.RecipeDefinition, r.Crop, bool) {
	p := &g.farmPanel
	crops := r.TimedRecipeCrops(p.timedKind)
	if len(crops) == 0 {
		return r.RecipeDefinition{}, 0, false
	}
	c := crops[max(0, min(p.timedCrop, len(crops)-1))]
	def, ok := g.s.TimedRecipe(p.timedKind, c)
	return def, c, ok
}
func timedProcessingFeedback(err error) string {
	switch {
	case errors.Is(err, r.ErrEconomyInput):
		return "Thiếu nguyên liệu trong túi."
	case errors.Is(err, r.ErrEconomyCapacity):
		return "Túi đầy; thành phẩm vẫn giữ tại máy."
	case errors.Is(err, r.ErrProcessingFull):
		return "Máy đủ 2 mẻ; thu thành phẩm trước."
	case errors.Is(err, r.ErrProcessingNotReady):
		return "Mẻ chưa xong."
	default:
		return "Đi tới cửa máy hoặc xem lại lựa chọn."
	}
}
func (g *riverGame) timedWorkshopButtons() []farmButton {
	p := &g.farmPanel
	out := []farmButton{{fTimedFleet, box{943, 244, 172, 35}, "Công suất", true}, {fTimedToggle, box{503, 244, 201, 35}, "Mẻ tức thời", true}, {fTimedRecipe, box{166, 290, 259, 42}, "Mứt quả mọng", true}, {fTimedRecipe + 1, box{436, 290, 268, 42}, "Nước ép trái cây", true}, {fTimedPrev, box{166, 351, 50, 39}, "‹", true}, {fTimedNext, box{654, 351, 50, 39}, "›", true}}
	for i, b := range farmWorkshopSizes {
		out = append(out, farmButton{fWorkshopBatch + i, workshopBatchBox(i), fmt.Sprintf("×%d", b), true})
	}
	_, crop, ok := g.timedRecipe()
	label := "Nạp mẻ"
	if p.timedStart != nil {
		label = "Xác nhận nạp"
	}
	_, err := g.s.PreviewStationStart(p.object, p.timedKind, crop, g.workshopBatchCount())
	out = append(out, farmButton{fTimedStart, box{763, 468, 351, 42}, label, ok && err == nil})
	jobs := g.s.ProcessingJobs(p.object)
	for i, j := range jobs {
		label := "Đang chờ"
		if j.Phase(g.s.Minutes) == r.ProcessingWorking {
			label = "Đang làm"
		}
		enabled := j.Phase(g.s.Minutes) == r.ProcessingReady
		if enabled {
			label = "Nhận"
			if _, err := g.s.PreviewStationCollect(p.object, j.ID); err != nil {
				label = "Túi đầy"
				enabled = false
			}
		}
		if p.timedCollect != nil && p.timedCollectID == j.ID {
			label = "Xác nhận"
		}
		out = append(out, farmButton{fTimedCollect + i, box{1007, 289 + i*77, 108, 35}, label, enabled})
	}
	return out
}
func (g *riverGame) timedWorkshopActivate(id int) {
	p := &g.farmPanel
	p.disarmPointer()
	p.focus = id
	p.message = ""
	if id == fTimedToggle {
		p.cancelTimedPreview()
		if !g.timedStationAvailable() {
			return
		}
		p.timedOpen = !p.timedOpen
		p.clearTimedEffects()
		if p.timedOpen {
			p.timedKind = 0
			p.timedCrop = 0
			p.focus = fTimedRecipe
		}
		return
	}
	if !p.timedOpen {
		return
	}
	switch {
	case id == fTimedRecipe || id == fTimedRecipe+1:
		p.cancelTimedPreview()
		p.timedKind = id - fTimedRecipe
		p.timedCrop = 0
	case id == fTimedPrev || id == fTimedNext:
		p.cancelTimedPreview()
		n := len(r.TimedRecipeCrops(p.timedKind))
		if n > 0 {
			step := 1
			if id == fTimedPrev {
				step = -1
			}
			p.timedCrop = (p.timedCrop + n + step) % n
		}
	case id >= fWorkshopBatch && id < fWorkshopBatch+len(farmWorkshopSizes):
		p.cancelTimedPreview()
		p.workshopSize = id - fWorkshopBatch
	case id == fTimedStart:
		if p.timedStart != nil {
			t := p.timedStart
			p.timedStart = nil
			job := t.Job()
			ev, err := g.s.CommitStationStart(p.object, t)
			if err != nil {
				p.message = timedProcessingFeedback(err)
				return
			}
			p.focus = fTimedRecipe + p.timedKind
			g.timedCommitFeel(ev, job, len(g.s.ProcessingJobs(p.object))-1, false)
			p.message = fmt.Sprintf("Đã nạp mẻ %d · Xong %s. Đóng bảng để giờ tiếp tục.", job.ID, processingClock(job.ReadyMinute))
			if g.riverRealClockActive() {
				p.message = fmt.Sprintf("Đã nạp mẻ %d · Còn %s theo giờ thực.", job.ID, realtimeDuration(job.ReadyMinute-g.s.Minutes))
			}
			return
		}
		p.cancelTimedPreview()
		_, crop, ok := g.timedRecipe()
		if !ok {
			return
		}
		t, err := g.s.PreviewStationStart(p.object, p.timedKind, crop, g.workshopBatchCount())
		if err != nil {
			p.message = timedProcessingFeedback(err)
			return
		}
		p.timedStart = t
		p.message = "Xác nhận nạp nguyên liệu · " + processingSchedule(t.Job()) + " · Chưa trừ đồ."
	case id == fTimedCollect || id == fTimedCollect+1:
		jobs := g.s.ProcessingJobs(p.object)
		i := id - fTimedCollect
		if i >= len(jobs) {
			p.cancelTimedPreview()
			return
		}
		j := jobs[i]
		if p.timedCollect != nil && p.timedCollectID == j.ID {
			t := p.timedCollect
			p.timedCollect = nil
			p.timedCollectID = 0
			ev, err := g.s.CommitStationCollect(p.object, t)
			if err != nil {
				p.message = timedProcessingFeedback(err)
				return
			}
			p.focus = fTimedRecipe + p.timedKind
			g.timedCommitFeel(ev, j, i, true)
			p.message = fmt.Sprintf("Đã nhận %d %s vào túi.", j.Outputs[0].Quantity, j.Outputs[0].Item.Name())
			return
		}
		p.cancelTimedPreview()
		t, err := g.s.PreviewStationCollect(p.object, j.ID)
		if err != nil {
			p.message = timedProcessingFeedback(err)
			return
		}
		p.timedCollect, p.timedCollectID = t, j.ID
		p.message = "Xác nhận lấy toàn bộ thành phẩm."
	}
}
func processingClock(minute int) string {
	return fmt.Sprintf("Ngày %d · %02d:%02d", minute/r.Day+1, minute%r.Day/60, minute%60)
}
func processingSchedule(j r.ProcessingJob) string {
	return fmt.Sprintf("Bắt đầu %s · Xong %s", processingClock(j.StartMinute), processingClock(j.ReadyMinute))
}
func (g *riverGame) drawTimedWorkshop(dst *e.Image) {
	p, s, u := &g.farmPanel, g.s, g.ui
	if !g.timedStationAvailable() {
		u.label(dst, 166, 252, "Trạm không còn ở đây", 24, bark)
		return
	}
	u.label(dst, 166, 252, "Công thức theo giờ", 24, bark)
	def, crop, ok := g.timedRecipe()
	if ok {
		input, output := def.Inputs[0], def.Outputs[0]
		batch := g.workshopBatchCount()
		g.farmIcon(dst, input.Item, 244, 371)
		u.fitLabel(dst, 264, 356, 235, input.Item.Name(), 18, bark)
		u.fitLabel(dst, 264, 378, 240, fmt.Sprintf("Có %d / Cần %d", s.BagQty(input.Item), input.Quantity*batch), 16, farmMuted)
		g.farmIcon(dst, output.Item, 620, 370)
		recipeText := fmt.Sprintf(riverTimedRecipeCopy, input.Quantity*batch, input.Item.Name(), output.Quantity*batch, output.Item.Name(), def.DurationMinutes*batch)
		ticket := p.timedStart
		if ticket == nil {
			ticket, _ = s.PreviewStationStart(p.object, p.timedKind, crop, batch)
		}
		if g.riverRealClockActive() {
			recipeText = fmt.Sprintf("%d %s cho %d %s · giờ thực", input.Quantity*batch, input.Item.Name(), output.Quantity*batch, output.Item.Name())
			if ticket != nil {
				j := ticket.Job()
				recipeText += " · " + realtimeDuration(j.ReadyMinute-j.StartMinute)
			}
		}
		u.fitLabel(dst, 166, 401, 535, recipeText, 17, farmGreen)
		if ticket != nil {
			schedule := processingSchedule(ticket.Job())
			if g.riverRealClockActive() {
				schedule = "Dự kiến xong sau " + realtimeDuration(ticket.Job().ReadyMinute-s.Minutes)
			}
			u.fitLabel(dst, 166, 423, 535, schedule, 15, farmMuted)
		}
		u.label(dst, 166, 453, "Cỡ mẻ", 17, bark)
		u.fitLabel(dst, 166, 493, 535, fmt.Sprintf("Giá bán dự kiến: %d xu · Lãi so với bán thô: %d xu", output.Quantity*s.ItemPrice(output.Item)*batch, (output.Quantity*s.ItemPrice(output.Item)-input.Quantity*s.ItemPrice(input.Item))*batch), 16, farmMuted)
	}
	jobs := s.ProcessingJobs(p.object)
	u.fitLabel(dst, 763, 251, 170, fmt.Sprintf("%s · %d/%d mẻ", r.Catalog[s.Objects[p.object].Kind].Name, len(jobs), r.ProcessingQueueCapacity), 20, bark)
	for i, j := range jobs {
		y := 289. + float64(i*77)
		fill(dst, 763, y, 235, 64, farmCream)
		border(dst, 763, y, 235, 64, 1, farmLine)
		if len(j.Outputs) > 0 {
			g.farmIcon(dst, j.Outputs[0].Item, 782, y+21)
			u.fitLabel(dst, 800, y+7, 188, fmt.Sprintf("%d× %s", j.Outputs[0].Quantity, j.Outputs[0].Item.Name()), 16, bark)
		}
		hint := processingClock(j.ReadyMinute)
		switch j.Phase(s.Minutes) {
		case r.ProcessingReady:
			hint = "Xong · sẵn sàng nhận"
		case r.ProcessingWorking:
			hint = fmt.Sprintf("%d%% · %s", int(timedJobProgress(j, s.Minutes)*100), hint)
		case r.ProcessingWaiting:
			hint = "Chờ · " + processingClock(j.StartMinute)
		}
		if g.riverRealClockActive() {
			switch j.Phase(s.Minutes) {
			case r.ProcessingWorking:
				hint = fmt.Sprintf("%d%% · %s", int(timedJobProgress(j, s.Minutes)*100), realtimeDuration(j.ReadyMinute-s.Minutes))
			case r.ProcessingWaiting:
				hint = "Bắt đầu sau " + realtimeDuration(j.StartMinute-s.Minutes)
			}
		}
		u.fitLabel(dst, 774, y+33, 213, hint, 15, farmMuted)
		g.drawTimedJobFeel(dst, j, y)
	}
	if len(jobs) == 0 {
		u.fitLabel(dst, 763, 302, 351, "Máy đang rảnh. Chọn công thức.", 18, farmMuted)
	}
	hint := "Đóng bảng để giờ game tiếp tục."
	if g.riverRealClockActive() {
		hint = "Máy chạy theo giờ thực, cả khi đóng game."
	}
	u.fitLabel(dst, 763, 513, 351, hint, 15, farmMuted)
}
