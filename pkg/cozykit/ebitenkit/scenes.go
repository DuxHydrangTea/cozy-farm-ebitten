package ebitenkit

import "github.com/hajimehoshi/ebiten/v2"

// Scene có thể triển khai thêm Enter, Exit, Suspend và Resume.
// Chỉ đổi stack từ Update hoặc lúc khởi tạo, không đổi trong callback vòng đời.
type Scene interface {
	Update() error
	Draw(*ebiten.Image)
}

type Scenes struct{ stack []Scene }

func (s *Scenes) Top() Scene {
	if len(s.stack) == 0 {
		return nil
	}
	return s.stack[len(s.stack)-1]
}

func (s *Scenes) Push(next Scene) {
	if old, ok := s.Top().(interface{ Suspend() }); ok {
		old.Suspend()
	}
	s.enter(next)
}

func (s *Scenes) enter(next Scene) {
	s.stack = append(s.stack, next)
	if scene, ok := next.(interface{ Enter() }); ok {
		scene.Enter()
	}
}

func (s *Scenes) exit() {
	if scene, ok := s.Top().(interface{ Exit() }); ok {
		scene.Exit()
	}
	i := len(s.stack) - 1
	s.stack[i] = nil
	s.stack = s.stack[:i]
}

// Replace thay tầng trên cùng, không đánh thức tầng ở dưới.
func (s *Scenes) Replace(next Scene) {
	if len(s.stack) > 0 {
		s.exit()
	}
	s.enter(next)
}

func (s *Scenes) Pop() bool {
	if len(s.stack) == 0 {
		return false
	}
	s.exit()
	if scene, ok := s.Top().(interface{ Resume() }); ok {
		scene.Resume()
	}
	return true
}

func (s *Scenes) Update() error {
	if top := s.Top(); top != nil {
		return top.Update()
	}
	return ebiten.Termination
}

func (s *Scenes) Draw(dst *ebiten.Image) {
	for _, scene := range s.stack {
		scene.Draw(dst)
	}
}
