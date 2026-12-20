// Package bag ports the Odin Satchel's read-only search and explicit tool assignments.
package bag

import (
	f "cozyfarm.local/golang/internal/farm"
	"strconv"
	"strings"
	"unicode"
)

const QueryLimit = 32

type Input string

func (s Input) Add(r rune) Input {
	if len(s) >= QueryLimit {
		return s
	}
	if r == '-' || r == ' ' {
		if len(s) == 0 || s[len(s)-1] == ' ' {
			return s
		}
		return s + " "
	}
	c := fold(r)
	if c == 0 {
		return s
	}
	return s + Input(c)
}
func (s Input) Back() Input {
	if len(s) == 0 {
		return s
	}
	return s[:len(s)-1]
}
func (s Input) Value() string { return strings.TrimSuffix(string(s), " ") }
func Normalize(s string) (q Input) {
	for _, r := range s {
		q = q.Add(r)
		if len(q) == QueryLimit {
			break
		}
	}
	return Input(q.Value())
}
func fold(r rune) rune {
	r = unicode.ToLower(r)
	if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
		return r
	}
	for _, set := range [...]string{"aàáạảãăằắặẳẵâầấậẩẫ", "dđ", "eèéẹẻẽêềếệểễ", "iìíịỉĩ", "oòóọỏõôồốộổỗơờớợởỡ", "uùúụủũưừứựửữ", "yỳýỵỷỹ"} {
		if strings.ContainsRune(set, r) {
			return rune(set[0])
		}
	}
	return 0
}

type Family int

const (
	Any Family = iota
	Seeds
	Crops
	Animal
	Crafted
	Supplies
)

var vi = [f.NumItems]string{"Tay trống", "Hạt lúa mì", "Hạt quả mọng", "Hạt dưa", "Hạt bí ngô", "Lúa mì", "Quả mọng", "Dưa", "Bí ngô", "Trứng gà", "Sữa", "Len", "Trứng vịt", "Mật ong", "Phân bón", "Bánh mì", "Phô mai", "Bánh len", "Hạt củ cải tuyết", "Hạt hướng dương", "Hạt mận trăng", "Củ cải tuyết", "Hướng dương", "Mận trăng", "Bánh tart quả mọng", "Bánh giòn hướng dương", "Mứt mận trăng"}

func Vietnamese(item int) string {
	if item <= 0 || item >= f.NumItems {
		return f.ItemName(item)
	}
	return vi[item]
}
func Category(item int) Family {
	if f.SeedCrop(item) != 0 {
		return Seeds
	}
	for c := f.CropWheat; c <= f.CropMoonPlum; c++ {
		if f.Rule(c).Produce == item {
			return Crops
		}
	}
	switch item {
	case f.Egg, f.Milk, f.Wool, f.DuckEgg, f.Honey:
		return Animal
	case f.Bread, f.Cheese, f.WoolCake, f.BerryTart, f.SunflowerCrunch, f.MoonPreserve:
		return Crafted
	case f.Fertilizer:
		return Supplies
	}
	return Any
}
func family(a, b string) (Family, int) {
	switch a {
	case "seeds":
		return Seeds, 1
	case "crops", "crop":
		return Crops, 1
	case "animal", "animals":
		return Animal, 1
	case "crafted", "craft":
		return Crafted, 1
	case "supply", "supplies":
		return Supplies, 1
	case "hat":
		if b == "giong" {
			return Seeds, 2
		}
	case "nong":
		if b == "san" {
			return Crops, 2
		}
	case "chan":
		if b == "nuoi" {
			return Animal, 2
		}
	case "che":
		if b == "bien" {
			return Crafted, 2
		}
	case "vat":
		if b == "tu" {
			return Supplies, 2
		}
	}
	return Any, 0
}

type filter struct {
	terms     []string
	family    Family
	low, high int
	valid     bool
}

func compile(s string) (q filter) {
	q.high = int(^uint(0) >> 1)
	xs := strings.Fields(s)
	if len(xs) > 16 {
		return
	}
	for i := 0; i < len(xs); {
		a, b := xs[i], ""
		if i+1 < len(xs) {
			b = xs[i+1]
		}
		floor, ceiling := a == "min" || a == "it" && b == "nhat", a == "max" || a == "toi" && b == "da"
		if floor || ceiling {
			i++
			if a == "it" || a == "toi" {
				i++
			}
			if i >= len(xs) {
				return
			}
			v, err := strconv.Atoi(xs[i])
			if err != nil || v < 0 {
				return
			}
			if floor {
				q.low = max(q.low, v)
			} else {
				q.high = min(q.high, v)
			}
			i++
			continue
		}
		if want, k := family(a, b); k != 0 {
			if q.family != Any && q.family != want {
				return
			}
			q.family = want
			i += k
			continue
		}
		q.terms = append(q.terms, a)
		i++
	}
	q.valid = q.low <= q.high
	return
}

type Hit struct{ Item, Count, Rank int }

var names = func() (out [f.NumItems][2]string) {
	for i := 1; i < f.NumItems; i++ {
		out[i] = [2]string{Normalize(f.ItemName(i)).Value(), Normalize(Vietnamese(i)).Value()}
	}
	return
}()

func wordRank(words []string, term string) int {
	best := 4
	for _, w := range words {
		switch {
		case w == term:
			return 1
		case strings.HasPrefix(w, term):
			best = min(best, 2)
		case strings.Contains(w, term):
			best = min(best, 3)
		}
	}
	return best
}

// Search matches EN and VI together and never inspects the Chest or equips.
func Search(g *f.State, needle string) []Hit {
	if g == nil {
		return nil
	}
	q := compile(Normalize(needle).Value())
	if !q.valid {
		return nil
	}
	phrase := strings.Join(q.terms, " ")
	var bands [4][]Hit
	for i := 1; i < f.NumItems; i++ {
		n := g.Inv[i]
		if n <= 0 || n < q.low || n > q.high || q.family != Any && q.family != Category(i) {
			continue
		}
		ns := names[i]
		rank := 0
		if phrase != "" && phrase != ns[0] && phrase != ns[1] {
			e, v := strings.Fields(ns[0]), strings.Fields(ns[1])
			for _, term := range q.terms {
				rank = max(rank, min(wordRank(e, term), wordRank(v, term)))
				if rank == 4 {
					break
				}
			}
		}
		if rank < 4 {
			bands[rank] = append(bands[rank], Hit{i, n, rank})
		}
	}
	out := make([]Hit, 0)
	for _, x := range bands {
		out = append(out, x...)
	}
	return out
}
