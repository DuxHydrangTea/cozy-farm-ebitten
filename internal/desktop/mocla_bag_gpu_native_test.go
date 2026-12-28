//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Opt-in real native Draw witness on an isolated fixture using owner-approved
// local assets. No production account, save, or server command.
func TestMocLaBagNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MOCLA_BAG_GPU") != "1" {
		t.Skip("opt-in native visual witness")
	}
	root, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("need local assets and private output")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	g, _, _ := makeMMOCommandQA(t)
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	g.ui = &Game{font: face, riverMetrics: &riverTextMetrics{}}
	f := newMMOProductionFixture(t)
	target := f.serviceTarget(r.Shed)
	item := r.ProduceItem(r.CropWheat)
	f.s.Economy.Bag[item] = 200
	p := f.serviceQuote(target, protocol.CommandWarehouseDeposit, mmoFarmServiceSelection{choice: mmoServiceChoice{item: item}, selected: true, quantity: 20})
	f.run(p.action, p.payload)
	target, ok := mmoBagWarehouseTarget(f.view())
	if !ok {
		t.Fatal("no exact warehouse")
	}
	m, ok := mmoProductiveRead(f.view(), target)
	if !ok {
		t.Fatal("no warehouse view")
	}
	f.s.Wood = 35
	f.s.Stock[r.Fence] = 10
	g.preview = &riverGame{s: f.s, ui: g.ui}
	if err = g.preview.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	g.loaded.Farm.ModeCommandsBound = true
	q := &mocLaBagWitness{shell: g, model: m, target: target, capture: mmoNativeWitness{out: out, width: width, height: height}}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 5 {
		t.Fatalf("phase=%d err=%v", q.phase, q.err)
	}
}

type mocLaBagWitness struct {
	shell    *mmoShell
	capture  mmoNativeWitness
	target   mmoProductiveTarget
	model    mmoProductiveModel
	phase    int
	captured bool
	err      error
}

func (q *mocLaBagWitness) Layout(_, _ int) (int, int) { return 1280, 720 }
func (q *mocLaBagWitness) Update() error {
	if q.err != nil || q.phase == 5 {
		return e.Termination
	}
	if q.captured {
		q.phase++
		q.captured = false
	}
	if q.phase == 5 {
		return e.Termination
	}
	g := q.shell
	switch q.phase {
	case 0, 1, 2:
		g.openMMOPersonalBag()
		g.selectMMOBagTab(q.phase)
	case 3:
		// Render the actual service panel using the exact read-only model.
		g.shipping = mmoShippingUI{}
		g.productive = mmoProductiveUI{open: true, model: q.model, target: q.target, selection: mmoFarmServiceSelectionDefault(q.model.state, q.target.kind, q.model.service)}
	case 4:
		g.productive = mmoProductiveUI{}
		g.openMMOShipping()
	}
	return nil
}
func (q *mocLaBagWitness) Draw(dst *e.Image) {
	if q.captured || q.phase >= 5 {
		return
	}
	g := q.shell
	before, _ := json.Marshal(g.preview.s)
	dst.Fill(mocLaBack)
	g.drawMMOFarmHeader(dst, "QA · 123456 xu · V12 · rev 1", true)
	g.drawMMOShipping(dst)
	g.drawMMOProductive(dst)
	after, _ := json.Marshal(g.preview.s)
	if !bytes.Equal(before, after) {
		q.err = fmt.Errorf("render mutated snapshot")
		return
	}
	q.err = q.capture.write(dst, []string{"bag-personal", "bag-produce", "bag-warehouse", "warehouse-service", "shipping"}[q.phase])
	q.captured = q.err == nil
}
