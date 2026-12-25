package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	originalnpc "cozyfarm.local/golang/internal/desktop/art/original_npc"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

var portraitFinalScenes = []string{"notice", "diary", "gift", "receipt", "story"}
var portraitFinalExpressions = []string{"neutral", "smile", "thoughtful"}

type portraitFinalRow struct {
	id, scene string
	reduced   bool
	g         *riverGame
}

func makePortraitFinalFixture(t *testing.T, face *text.GoTextFaceSource, id, scene string, reduced bool) *riverGame {
	t.Helper()
	g := farmCheckGame()
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}, reduced: reduced}
	// Existing QA routes meet live NPC/counter actors at midday; only the
	// inventory fixture and authored notice/story sample are synthetic.
	g.s.Minutes = 720
	profile, ok := r.AffinityProfile(id)
	if !ok {
		t.Fatal(id)
	}
	g.s.Economy.Bag[profile.Likes[0]] = 8
	g.s.Economy.Bag[profile.Likes[1]] = 4
	g.s.Player = r.FarmTownGate().Center()
	if !g.travelTown() {
		t.Fatal("fixture town entry")
	}
	if err := g.affinityQAMeet(id); err != nil {
		t.Fatal(id, err)
	}
	if scene == "notice" {
		for _, npc := range rc.Active().Town.Residents {
			if npc.ID == id {
				g.say(npc.Name + ": Trời mưa rồi, nhớ giữ ấm nhé. " + npc.Line + " · +1 thiện cảm · Mẩu chuyện mới!")
				g.affinityNoticeID = id
				break
			}
		}
		if g.affinityNoticeID != id {
			t.Fatal("missing notice fixture", id)
		}
		return g
	}
	if err := g.affinityQAOpen(); err != nil {
		t.Fatal(err)
	}
	for i, p := range r.AffinityProfiles() {
		if p.ID == id {
			if err := g.affinityQAClick(affProfile + i); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if g.affinityID() != id {
		t.Fatal("wrong sample resident", id)
	}
	switch scene {
	case "diary":
	case "gift", "receipt":
		if err := g.affinityQAClick(affGift); err != nil {
			t.Fatal(id, err)
		}
		for i, item := range g.affinityGiftItems() {
			if item == profile.Likes[0] && i < affinityGiftPageSize {
				if err := g.affinityQAClick(affItem + i); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		if g.affinityPanel.ticket == nil || g.affinityPanel.focus != affBack {
			t.Fatal("gift preview unsafe default", id)
		}
		if scene == "receipt" {
			if err := g.affinityQAClick(affConfirm); err != nil {
				t.Fatal(err)
			}
			if g.affinityPanel.expression != "smile" || g.s.Economy.TransactionSeq != 1 {
				t.Fatal("gift did not commit exactly once", id)
			}
		}
	case "story":
		// Synthetic unlock exercises genuine story read handler, not a progression
		// claim. It never touches a user profile or changes production rules.
		rec := g.s.Economy.Affinity.Residents[id]
		rec.Score = 25
		g.s.Economy.Affinity.Residents[id] = rec
		if err := g.affinityQAClick(affStory); err != nil {
			t.Fatal(err)
		}
		if g.affinityPanel.mode != 2 {
			t.Fatal("story fixture failed", id)
		}
	default:
		t.Fatal("unknown fixture", scene)
	}
	return g
}
func portraitFinalDraw(row portraitFinalRow, dst *e.Image) {
	dst.Fill(color.RGBA{R: 37, G: 56, B: 48, A: 255})
	if row.scene == "notice" {
		row.g.drawTownWorldHUD(dst, &rc.Active().Town)
	} else {
		row.g.drawAffinity(dst)
	}
}
func portraitFinalState(t *testing.T, g *riverGame) ([]byte, []farmButton, riverAffinityPanel) {
	t.Helper()
	b, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	return b, g.affinityButtons(), g.affinityPanel
}
func portraitFinalFont(t *testing.T) *text.GoTextFaceSource {
	t.Helper()
	data, err := os.ReadFile("webfont/NotoSans.ttf")
	if err != nil {
		t.Fatal(err)
	}
	face, err := text.NewGoTextFaceSource(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return face
}

func checkPortraitFinalDraw(t *testing.T, row portraitFinalRow) {
	t.Helper()
	g, id := row.g, row.id
	for _, expr := range portraitFinalExpressions {
		if !g.largeResidentPortrait(id, expr) {
			t.Fatal("missing exact 64px frame", id, expr)
		}
	}
	// Check the exact current gift labels and hit targets in the existing
	// input-generated diary/preview modes, including cancel default.
	for _, b := range g.affinityButtons() {
		if b.id == affGift && (b.b != (box{490, 369, 633, 46}) || b.label != "Tặng quà · chọn 1 món") {
			t.Fatal("gift changed", b)
		}
		if b.id == affConfirm && (b.b != (box{670, 515, 260, 48}) || b.label != "Tặng 1 món") {
			t.Fatal("confirm changed", b)
		}
		if g.affinityPanel.mode == 3 && b.id == affBack && (b.b != (box{350, 515, 260, 48}) || b.label != "Hủy xem trước") {
			t.Fatal("cancel changed", b)
		}
	}
	before, buttons, panel := portraitFinalState(t, g)
	dst := e.NewImage(1280, 720)
	defer dst.Deallocate()
	portraitFinalDraw(row, dst)
	after, afterButtons, afterPanel := portraitFinalState(t, g)
	if !bytes.Equal(before, after) || !reflect.DeepEqual(buttons, afterButtons) || !reflect.DeepEqual(panel, afterPanel) {
		t.Fatal("draw changed gameplay or controls", id, row.scene)
	}
}

func TestOriginalPortraitAllEightDrawOnly(t *testing.T) {
	if err := originalnpc.Validate(); err != nil {
		t.Fatal(err)
	}
	face := portraitFinalFont(t)
	for _, profile := range r.AffinityProfiles() {
		for _, scene := range portraitFinalScenes {
			for _, reduced := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/reduced=%t", profile.ID, scene, reduced), func(t *testing.T) {
					g := makePortraitFinalFixture(t, face, profile.ID, scene, reduced)
					defer g.closeAffinity(false)
					checkPortraitFinalDraw(t, portraitFinalRow{profile.ID, scene, reduced, g})
				})
			}
		}
	}
}

// Opt-in native renderer captures all eight and all three expressions at
// 1280×720 and GPU-scaled/letterboxed 960×600. Uses actual draw methods with
// synthetic no-save states, not a proprietary world pack or physical input.
func TestRecordOriginalPortraitAllEight(t *testing.T) {
	out := os.Getenv("COZY_PORTRAIT_ALL8_DIR")
	if out == "" {
		t.Skip("opt-in display capture")
	}
	if !filepath.IsAbs(out) {
		t.Fatal("absolute output directory required")
	}
	if stat, err := os.Stat(out); err != nil || !stat.IsDir() {
		t.Fatal("output directory must exist")
	}
	if err := originalnpc.Validate(); err != nil {
		t.Fatal(err)
	}
	face := portraitFinalFont(t)
	var rows []portraitFinalRow
	for _, p := range r.AffinityProfiles() {
		for _, scene := range portraitFinalScenes {
			for _, reduced := range []bool{false, true} {
				g := makePortraitFinalFixture(t, face, p.ID, scene, reduced)
				defer g.closeAffinity(false)
				row := portraitFinalRow{p.ID, scene, reduced, g}
				checkPortraitFinalDraw(t, row)
				rows = append(rows, row)
			}
		}
	}
	film := &portraitFinalFilm{rows: rows, out: out}
	e.SetWindowSize(1280, 720)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(film); err != nil {
		t.Fatal(err)
	}
	if film.err != nil {
		t.Fatal(film.err)
	}
	if film.i != len(rows) {
		t.Fatal("incomplete all-eight capture", film.i, len(rows))
	}
	t.Logf("rendered %d independent all-eight state frames at both viewport sizes", film.i)
}

type portraitFinalFilm struct {
	rows []portraitFinalRow
	out  string
	i    int
	err  error
}

func (q *portraitFinalFilm) Layout(int, int) (int, int) { return 1280, 720 }
func (q *portraitFinalFilm) Update() error {
	if q.i >= len(q.rows) || q.err != nil {
		return e.Termination
	}
	return nil
}
func (q *portraitFinalFilm) Draw(dst *e.Image) {
	if q.i < len(q.rows) && q.err == nil {
		portraitFinalDraw(q.rows[q.i], dst)
	}
}
func (q *portraitFinalFilm) DrawFinalScreen(screen e.FinalScreen, offscreen *e.Image, geo e.GeoM) {
	e.DefaultDrawFinalScreen(screen, offscreen, geo)
	if q.i >= len(q.rows) || q.err != nil {
		return
	}
	row := q.rows[q.i]
	for _, size := range [][2]int{{1280, 720}, {960, 600}} {
		w, h := size[0], size[1]
		frame := e.NewImage(w, h)
		frame.Fill(color.Black)
		scale := float64(w) / 1280
		op := e.DrawImageOptions{}
		op.GeoM.Scale(scale, scale)
		op.GeoM.Translate(0, (float64(h)-720*scale)/2)
		if scale < 1 {
			op.Filter = e.FilterLinear
		}
		frame.DrawImage(offscreen, &op)
		name := fmt.Sprintf("%s-%s-reduced-%t-%dx%d.png", row.id, row.scene, row.reduced, w, h)
		q.err = (&riverCropReview{capture: filepath.Join(q.out, name)}).write(frame)
		frame.Deallocate()
		if q.err != nil {
			return
		}
	}
	q.i++
}

// Cached nil simulates a rejected/missing frame, as returned by fail-closed
// loader validation. The existing labels and input state still render safely.
func TestOriginalPortraitMissingArtFallback(t *testing.T) {
	face := portraitFinalFont(t)
	for _, scene := range []string{"notice", "diary", "gift", "receipt", "story"} {
		t.Run(scene, func(t *testing.T) {
			g := makePortraitFinalFixture(t, face, "lien", scene, true)
			defer g.closeAffinity(false)
			g.affinityPortraits = map[string]*e.Image{"lien/neutral": nil, "lien/smile": nil, "lien/thoughtful": nil}
			before, buttons, panel := portraitFinalState(t, g)
			if g.largeResidentPortrait("lien", "neutral") {
				t.Fatal("missing art selected large geometry")
			}
			dst := e.NewImage(1280, 720)
			defer dst.Deallocate()
			portraitFinalDraw(portraitFinalRow{"lien", scene, true, g}, dst)
			after, afterButtons, afterPanel := portraitFinalState(t, g)
			if !bytes.Equal(before, after) || !reflect.DeepEqual(buttons, afterButtons) || !reflect.DeepEqual(panel, afterPanel) {
				t.Fatal("fallback changed state/controls")
			}
			for _, expr := range portraitFinalExpressions {
				if g.affinityPortraits["lien/"+expr] != nil {
					t.Fatal("unverified fallback art loaded")
				}
			}
		})
	}
}
