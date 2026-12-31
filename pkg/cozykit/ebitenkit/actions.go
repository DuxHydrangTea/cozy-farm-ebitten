package ebitenkit

import "github.com/hajimehoshi/ebiten/v2"

// Binding cho phép nhiều thiết bị cùng giữ một hành động.
type Binding struct {
	Keys    []ebiten.Key
	Mouse   []ebiten.MouseButton
	Buttons []ebiten.StandardGamepadButton
}

// Devices xét các tay cầm đã ánh xạ chuẩn. Dùng lại slice giữa các tick.
type Devices struct{ Pads []ebiten.GamepadID }

func (d *Devices) Down(b Binding) bool {
	for _, k := range b.Keys {
		if ebiten.IsKeyPressed(k) {
			return true
		}
	}
	for _, m := range b.Mouse {
		if ebiten.IsMouseButtonPressed(m) {
			return true
		}
	}
	for _, id := range d.Pads {
		for _, key := range b.Buttons {
			if ebiten.IsStandardGamepadButtonPressed(id, key) {
				return true
			}
		}
	}
	return false
}

type Action struct {
	Binding  Binding
	Held     int
	Released bool
	blocked  bool
}

func (a Action) Pressed() bool { return a.Held == 1 }

type Actions map[string]*Action

// Poll gọi một lần ở đầu Update. Chỉ phát cạnh khi trạng thái tổng thay đổi.
func (m Actions) Poll(d *Devices) {
	d.Pads = ebiten.AppendGamepadIDs(d.Pads[:0])
	m.Sample(ebiten.IsFocused(), d.Down)
}

// Sample nhận nguồn thay thế khi phát lại. Sau khi mất focus, phải nhả trước khi bấm lại.
func (m Actions) Sample(focus bool, down func(Binding) bool) {
	for _, a := range m {
		active := down(a.Binding)
		a.Released = focus && a.Held > 0 && !active
		if !focus {
			a.blocked = true
		}
		if focus && !active {
			a.blocked = false
		}
		if active && !a.blocked {
			a.Held++
		} else {
			a.Held = 0
		}
	}
}
