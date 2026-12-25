package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/desktop"
)

func runRiver(args []string, out io.Writer) error {
	check := len(args) > 0 && args[0] == "--river-check"
	f := flag.NewFlagSet("river", flag.ContinueOnError)
	f.SetOutput(out)
	assets := f.String("assets", "", "local assets directory")
	content := f.String("content", "", "River content directory (default: content/river beside the executable, if present)")
	page := f.Int("page", 0, "crop review page (1-based)")
	capture := f.String("capture", "", "crop review or river debug: interior-starter, interior-empty, interior-decorated, interior-decorated-f8, interior-preview, interior-blocked, interior-review, new PNG in a TEMP subdirectory")
	growth := f.Int("growth", 120, "river debug: growth multiplier (1–120)")
	scene := f.String("scene", "", "river debug: forge-polish-rapid, forge-polish-reduced, forge-shop, forge-review, forge-bought, forge-hoe-preview, forge-hoe-impact, forge-axe-hit, fishing-intro, fishing-pond, fishing-lake-pier, fishing-river-bridge, fishing-wait, fishing-bite, fishing-reel, fishing-pending, fishing-full, fishing-claimed, fishing-release, fishing-assist, fishing-town-cast-early, fishing-town-cast-mid, fishing-town-cast-late, fishing-town-reel-mid, fishing-farm-cast-early, fishing-farm-cast-mid, fishing-farm-cast-late, fishing-farm-reel-mid, fishing-town-cast-reduced, fishing-farm-reel-reduced, fishing-town-bite-reduced, fishing-farm-bite-reduced, fishing-farm-layout-f8, surface-mining-ready, surface-mining-hit, surface-mining-depleted, surface-mining-full, surface-mining-respawn, surface-mining-polish-rapid, surface-mining-polish-reduced, surface-mining-polish-pin-f8, surface-mining-polish-pin-f8-reduced, resident-orders-missing, resident-orders-ready, resident-orders-pinned, resident-orders-confirm, resident-orders-delivered, resident-orders-polish-press, resident-orders-polish-early, resident-orders-polish-mid, resident-orders-polish-wallet, wood-before, wood-hit, wood-fallen, wood-after, foot-brush, foot-brush-off, crop, crop-keyboard, crop-pad, crop-hover, crop-hover-off, crop-hover-seed, crop-hover-ripe, crop-hover-fruit, timed-workshop-idle, timed-workshop-preview, timed-workshop-running, timed-workshop-ready, timed-workshop-full, timed-workshop-collected, timed-workshop-juice-ready, timed-workshop-queue-preview, timed-workshop-queue-running, timed-workshop-queue-second, workshop-batch, workshop-made, workshop-fodder-ready, workshop-fodder-wait, workshop-fodder-full, legacy-start, legacy-running, legacy-sold, greenhouse-seeds, greenhouse-seeds-after, stall-review, stall-reviewed, orders, orders-paid, tool-hint, tool-footprint, tool-footprint-gray, tool-full-bag, seed-picker, seed-shop, farm-gesture-seed-ready, farm-gesture-seed, farm-gesture-workshop-ready, farm-gesture-workshop, orchard, orchard-clear, annual-uproot-quote, annual-uproot-replant, coop, pen-feed-preview, pen-feed-after, coop-forecast, coop-collect, coop-collect-after, barn, shipping, shipping-filter, shipping-date-soon, shipping-date-next, shipping-send, shipping-send-after, shipping-withdraw, shipping-withdraw-after, shipping-grid-neighbor, seed-grid-neighbor, seed-slots, seed-slots-bag, seed-slots-page2, receipt, rocks, visitor, sleep-aim, sleep-door, sleep-hud-stale, sleep-hud-fresh, sleep-dawn-key, sleep-dawn-hud, sleep-dawn-fresh, build-fence, build-sealed, build-cultivation-blocked, build-cultivation-placed, build-buy-preview, build-buy-placed, build-mouse-buy-ready, build-mouse-buy-fresh, gate-orientation, collision-pen-inside, collision-yard, collision-yard-off, collision-props, collision-props-off, collision-gates, collision-gates-off, collision-bridge, shore-lake, shore-lake-off, shore-bridge, shore-bridge-off, shore-dock, shore-dock-off, content-tree:<id>, content-tree-off:<id>, town-gate, town-square, town-map, town-survey-native (1:1 world pixels), town-night, town-life-noon, town-life-evening, town-life-bubble, town-life-plaza, town-west-street, town-mews, town-paving, town-landmark:<id> (town-residential-entry/block/yard), town-gardens, town-boundaries, town-forecourt, town-forge (append -f8 for collisions), town-collision, town-talk, town-seed-counter, town-produce-counter, town-seed-list, town-produce-list, town-seed-buy, town-produce-sell, town-return, controller-night, reclaim-weeds, reclaim-decor, reclaim-path, building-return-review, building-return-stock, building-return-replace, bag-room, bag-room-blocked, tile-grid, tile-grid-off, tile-atlas-grass, tile-atlas-road, tile-atlas-falls, tile-atlas-paving, tile-atlas-soil-dry, tile-atlas-soil-wet, tile-atlas-soil-off, tile-atlas-soil-bare, tile-atlas-soil-edge, tile-atlas-land-rock, tile-atlas-water-rock, tile-atlas-water-rock-next, tile-atlas-no-aim, controller-bag, controller-save, controller-exit, controller-help, controller-help-back, pad-quick, pad-quick-help, warehouse-empty, map, map-crops, map-crops-gray, map-rain, weather-onset-dry, weather-onset-wet, map-pin, map-pin-world, map-pointer-pin, map-pointer-close, help-paused, help-resume, save-notice-io, notice-stack-pair, notice-stack-grid, notice-stack-grid-edge, notice-stack-grid-edge-plain, notice-stack-save, notice-stack-world, notice-stack-bag, notice-stack-exit, save-modal, save-conflict, save-busy-exit, order-journey, farm-combined-feed, farm-combined-receipt, farm-combined-crop, recovery-journey, seed-recovery-hint, seed-warehouse-hint, seed-warehouse-bought, legacy-recovery-journey, guide, or guide-grow")
	size := f.String("size", "1280x720", "river debug window: 1280x720 or 960x600")
	if len(args) > 0 {
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
	}
	if f.NArg() != 0 {
		return errors.New("unexpected river arguments")
	}
	debug := len(args) > 0 && args[0] == "--river-debug"
	debugFlags := false
	f.Visit(func(flag *flag.Flag) {
		if flag.Name == "growth" || flag.Name == "scene" || flag.Name == "size" {
			debugFlags = true
		}
	})
	if debugFlags && !debug {
		return errors.New("--growth/--scene/--size require --river-debug")
	}
	root, err := artDirectory(*assets, false)
	if err != nil {
		return err
	}
	if err := activateRiverContent(*content, root); err != nil {
		return err
	}
	if debug {
		if *page != 0 || *capture != "" && *scene == "" {
			return errors.New("--river-debug: --capture requires --scene and does not use --page")
		}
		width, height := 1280, 720
		switch *size {
		case "1280x720":
		case "960x600":
			width, height = 960, 600
		default:
			return errors.New("--river-debug: --size must be 1280x720 or 960x600")
		}
		if *capture != "" {
			*capture, err = captureTarget(*capture)
			if err != nil {
				return err
			}
		}
		return desktop.RunRiverFarmDebug(root, *scene, *capture, width, height, *growth)
	}
	if len(args) > 0 && args[0] == "--river-crops" {
		if *page == 0 {
			*page = 1
		}
		if *capture != "" {
			*capture, err = captureTarget(*capture)
			if err != nil {
				return err
			}
		}
		return desktop.RunRiverCropReview(root, *page, *capture)
	}
	if *page != 0 || *capture != "" {
		return errors.New("--page/--capture require --river-crops or a --river-debug scene")
	}
	if len(args) > 0 && args[0] == "--river-preview" {
		return desktop.RunRiver(root, "", false)
	}
	var dir string
	if check {
		dir, err = os.MkdirTemp("", "river-probe-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	} else {
		dir, err = os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(dir, "CozyFarmGolang")
	}
	return desktop.RunRiver(root, filepath.Join(dir, "river-v1.json"), check)
}
