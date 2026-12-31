package ebitenkit

import (
	"cmp"
	"image"
	"slices"

	"cozyfarm.local/golang/pkg/cozykit/camera"
	"github.com/hajimehoshi/ebiten/v2"
)

// Queue mượn con trỏ sprite tới Reset. View và vùng bao đều là pixel
// thế giới, vùng bao phải tính cả phần ảnh sau khi xoay.
type Queue struct {
	view  image.Rectangle
	items []item
}
type item struct {
	layer int
	foot  float64
	s     *Sprite
}

func (q *Queue) Reset(view image.Rectangle) {
	clear(q.items)
	q.items = q.items[:0]
	q.view = view
}

// Add giữ trật tự thêm nếu lớp và tọa độ chân giống nhau.
func (q *Queue) Add(s *Sprite, layer int, footY float64, bounds image.Rectangle) {
	if bounds.Overlaps(q.view) {
		q.items = append(q.items, item{layer, footY, s})
	}
}

func (q *Queue) Len() int { return len(q.items) }

func (q *Queue) order() {
	slices.SortStableFunc(q.items, func(a, b item) int {
		if a.layer != b.layer {
			return cmp.Compare(a.layer, b.layer)
		}
		return cmp.Compare(a.foot, b.foot)
	})
}

func (q *Queue) Draw(dst *ebiten.Image, c camera.Transform) {
	q.order()
	for _, v := range q.items {
		v.s.Draw(dst, c)
	}
}
