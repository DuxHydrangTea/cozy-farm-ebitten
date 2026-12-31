package ebitenkit

import (
	"errors"

	"cozyfarm.local/golang/pkg/cozykit/mathx"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
)

// Images sở hữu từng ảnh gốc do load trả về. Không nạp SubImage.
// Chỉ dùng lúc nạp cảnh. Dùng trực tiếp ảnh đã nhận trong Draw.
type Images struct{ byName map[string]*ebiten.Image }

func (a *Images) Get(name string, load func(string) (*ebiten.Image, error)) (*ebiten.Image, error) {
	if img := a.byName[name]; img != nil {
		return img, nil
	}
	img, err := load(name)
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, errors.New("ebitenkit: nil image")
	}
	if a.byName == nil {
		a.byName = make(map[string]*ebiten.Image)
	}
	a.byName[name] = img
	return img, nil
}

// Clear chỉ gọi khi đã ngừng dùng mọi ảnh và frame con.
func (a *Images) Clear() {
	for _, img := range a.byName {
		img.Deallocate()
	}
	clear(a.byName)
}

type voice interface {
	Play()
	IsPlaying() bool
	Rewind() error
	SetVolume(float64)
	PauseAndStopReading()
}

// Sound giới hạn số lần cùng một hiệu ứng có thể phát chồng lên nhau.
type Sound struct{ voices []voice }

// NewSound dùng PCM stereo 16 bit little endian cùng tần số với ctx.
// Giữ nguyên dữ liệu PCM tới khi Close. Dùng chung context của ứng dụng.
func NewSound(ctx *audio.Context, pcm []byte, capacity int) (*Sound, error) {
	if ctx == nil || len(pcm) == 0 || len(pcm)%4 != 0 || capacity <= 0 {
		return nil, errors.New("ebitenkit: invalid sound")
	}
	s := &Sound{make([]voice, capacity)}
	for i := range s.voices {
		s.voices[i] = ctx.NewPlayerFromBytes(pcm)
	}
	return s, nil
}

// Play bỏ lượt khi tắt tiếng hoặc tất cả player đang bận.
func (s *Sound) Play(volume float64) (bool, error) {
	if !(volume > 0) {
		return false, nil
	}
	for _, v := range s.voices {
		if v.IsPlaying() {
			continue
		}
		if err := v.Rewind(); err != nil {
			return false, err
		}
		v.SetVolume(mathx.Unit(volume))
		v.Play()
		return true, nil
	}
	return false, nil
}

// Close dừng đọc PCM trước khi bỏ tham chiếu. Có thể gọi nhiều lần.
func (s *Sound) Close() {
	for _, v := range s.voices {
		v.PauseAndStopReading()
	}
	s.voices = nil
}
