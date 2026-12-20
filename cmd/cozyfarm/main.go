// Command cozyfarm starts the parallel Go port. It never discovers Odin saves.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/save"
)

const title = "Cozy Farm Golang"

var buildRevision = "development"

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		log.New(os.Stderr, "Cozy Farm Golang: ", 0).Println(err)
		os.Exit(1)
	}
}

func run(args []string, out, errOut io.Writer) error {
	if len(args) > 0 && args[0] == "--review-local-scene" {
		return ownerReview(args[1:], out)
	}
	f := flag.NewFlagSet("cozy_farm", flag.ContinueOnError)
	f.SetOutput(errOut)
	demo := f.Bool("demo", false, "start a disposable farm; saving is disabled (default)")
	practice := f.Bool("practice", false, "open the practice academy in a fresh disposable Demo; only --lang may be combined")
	play := f.Bool("play", false, "play/resume using only the separate Go profile")
	recovery := f.Bool("recovery", false, "open a guarded review of the separate Go profile/backup; no automatic restore or gameplay")
	lang := f.String("lang", "en", "display language: en or vi")
	smoke := f.Bool("smoke", false, "render a short deterministic native Demo and exit")
	localArt := f.Bool("check-local-art", false, "verify all local actor sheets in one unsaved offscreen native frame; writes no image")
	localTerrain := f.Bool("check-local-terrain", false, "load four seasonal local grass tiles, a path, soils and the fence, then verify map layer drawing without a capture or save")
	localWorld := f.String("check-local-world", "", "verify private local artwork drawn in the native farm or town; no image or save")
	assets := f.String("assets", "", "optional local art root; interactive launch defaults to assets next to the Go executable")
	scene := f.String("smoke-scene", "", "native synthetic scene: farm, seeds, market, mira, chest, pen, quest, crops, herd, pair, courier, inventory, bag, calendar, draft, prep, pickup, prefs, contrast, health, health-review, rehome, terrain, map, chores, walk-route, choreflag, town-art, town-art-hc, pens, trees, studio, studio-clean, studio-weather, studio-clear, favor, stories, pantry, compost, compost-scraps, errands, errands-best, market-outlook, land-plan, festival, festival-plaza, festival-bench, town-corners, weather-clear, weather-cloudy, weather-rain, weather-snow, weather-winter-clear, weather-dawn, weather-dusk, weather-night, weather-lanterns, weather-town-clear, practice, practice-field, practice-neighbor, daybook, daybook-summary, focus, focus-next, focus-stale, guide-vi, guide-large, guide-market, guide-save, controls, controls-town, transplant, transplant-source, transplant-moved, profile, profile-picker, cultivated-field, town-lanes, pen-yard, terrain-spring, terrain-summer, terrain-autumn, terrain-winter, terrain-hc, courier-breakfast, courier-specialty, market-spare, market-buyback, courier-deed")
	width := f.Int("width", 0, "smoke-only window width, 840..1920; pass with --height")
	height := f.Int("height", 0, "smoke-only window height, 480..1080; pass with --width")
	capture := f.String("capture", "", "optional new PNG under the system temp directory (requires --smoke)")
	check := f.String("check-save", "", "parse only the named Odin save; report summary without writing")
	importFile := f.String("import-save", "", "import an explicitly chosen Odin save into a NEW Go profile; never overwrites")
	farmName := f.String("farm", "", "existing named Go farm; valid only with --play or --recovery; no implicit creation")
	root := f.String("data-root", "", "absolute existing parent of the private Go profile (default: user config)")
	self := f.Bool("self-test", false, "test one farm day and a save/reload in a new temporary profile")
	version := f.Bool("version", false, "print the build identity and exit")
	f.Usage = func() {
		fmt.Fprintf(errOut, "%s\nDouble-click starts Demo. Pass --play to keep progress in the Go profile.\n", title)
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected positional argument; use --help")
	}
	modes := 0
	for _, active := range []bool{*demo, *practice, *play, *recovery, *smoke, *localArt, *localTerrain, *localWorld != "", *check != "", *importFile != "", *self, *version} {
		if active {
			modes++
		}
	}
	if modes > 1 {
		return errors.New("choose only one launch mode")
	}
	if *practice {
		var bad bool
		f.Visit(func(v *flag.Flag) {
			if v.Name != "practice" && v.Name != "lang" {
				bad = true
			}
		})
		if bad {
			return errors.New("--practice accepts only --lang; it never opens a progress file")
		}
	}
	if *lang != "en" && *lang != "vi" {
		return errors.New("--lang must be en or vi")
	}
	if *farmName != "" && ((!*play && !*recovery) || !save.ValidFarmID(*farmName)) {
		return errors.New("--farm requires --play or --recovery and an exact farm ID")
	}
	if *root != "" && !*play && !*recovery && *importFile == "" {
		return errors.New("--data-root is only valid with --play, --recovery or --import-save")
	}
	if *scene != "" || *width != 0 || *height != 0 {
		if !*smoke {
			return errors.New("smoke scene and size require --smoke")
		}
		if !knownSmokeScene(*scene) {
			return errors.New("unknown smoke scene")
		}
		if (*width != 0 || *height != 0) && (*width < 840 || *width > 1920 || *height < 480 || *height > 1080) {
			return errors.New("provide both smoke width (840..1920) and height (480..1080)")
		}
	}
	if *capture != "" {
		if !*smoke {
			return errors.New("--capture requires --smoke")
		}
		clean, err := captureTarget(*capture)
		if err != nil {
			return err
		}
		*capture = clean
	}
	if *assets != "" && (*version || *self || *check != "" || *importFile != "") {
		return errors.New("--assets is valid only for a graphical run")
	}
	if *localWorld != "" {
		if *assets != "" {
			return errors.New("--check-local-world checks only assets next to the Go executable")
		}
		scene := ""
		switch *localWorld {
		case "farm":
			scene = "pens"
		case "town":
			scene = "town-art"
		default:
			return errors.New("--check-local-world accepts farm or town")
		}
		dir, e := artDirectory("", false)
		if e != nil {
			return e
		}
		e = desktop.Run(desktop.Options{Demo: true, Smoke: true, SmokeScene: scene, RequireLocalWorld: true, Assets: dir, Vietnamese: *lang == "vi"})
		if e == nil {
			fmt.Fprintf(out, "PASS: verified native local %s art, trees and HUD item including visible actors; no image or save written.\n", *localWorld)
		}
		return e
	}
	if *localTerrain {
		if *assets != "" {
			return errors.New("--check-local-terrain checks only assets next to this Go executable")
		}
		dir, e := artDirectory("", false)
		if e != nil {
			return e
		}
		e = desktop.Run(desktop.Options{Demo: true, Smoke: true, SmokeScene: "terrain", RequireLocalTerrain: true, Assets: dir, Vietnamese: *lang == "vi"})
		if e == nil {
			fmt.Fprintln(out, "PASS: local seasonal grass (4), path (1), soils (2) and fence atlas (1) present; real grass, path, soil and rail layers drawn on the native map; no image or save written.")
		}
		return e
	}
	if *localArt {
		if *assets != "" {
			return errors.New("--check-local-art checks only assets next to this Go executable")
		}
		dir, e := artDirectory("", false)
		if e != nil {
			return e
		}
		e = desktop.Run(desktop.Options{Demo: true, Smoke: true, RequireLocalArt: true, Assets: dir, Vietnamese: *lang == "vi"})
		if e == nil {
			fmt.Fprintln(out, "PASS: verified 6 player layers and 7 NPC sheets from local Go assets; rendered player in a native offscreen Demo frame; no capture or save.")
		}
		return e
	}
	if *version {
		fmt.Fprintf(out, "%s | Go / Ebitengine | Odin gameplay reference R25 | build %s\n", title, buildRevision)
		return nil
	}
	if *self {
		return selfTest(out)
	}
	if *check != "" || *importFile != "" {
		path := *check
		if path == "" {
			path = *importFile
		}
		snap, err := save.ImportOdin(path)
		if err != nil {
			return err
		}
		st, err := snap.Farm()
		if err != nil {
			return err
		}
		if *check != "" {
			fmt.Fprintf(out, "Odin V%d accepted: day=%d level=%d coins=%d (read-only)\n", snap.SourceVersion, st.Day, st.Level, st.Coins)
			return nil
		}
		store, err := save.OpenStore(*root)
		if err != nil {
			return err
		}
		if err = store.SaveNew(snap); err != nil {
			return fmt.Errorf("import refused: %w", err)
		}
		fmt.Fprintf(out, "Imported day %d into the new Go profile: %s\nOriginal save was read only.\n", st.Day, store.Path())
		return nil
	}
	artRoot, err := artDirectory(*assets, *smoke)
	if err != nil {
		return err
	}
	opts := desktop.Options{StartPractice: *practice, Assets: artRoot, Demo: !*play && !*recovery, Smoke: *smoke, Vietnamese: *lang == "vi", CapturePath: *capture, SmokeScene: *scene, Width: *width, Height: *height}
	if *play || *recovery {
		store, e := save.OpenStore(*root)
		if e != nil {
			return e
		}
		requestedLang := false
		f.Visit(func(chosen *flag.Flag) {
			if chosen.Name == "lang" {
				requestedLang = true
			}
		})
		if *farmName != "" {
			store, e = store.Farm(*farmName)
			if e != nil {
				return e
			}
		}
		if e = configureProfile(&opts, store, *recovery, requestedLang); e != nil {
			return e
		}
	}
	return desktop.Run(opts)
}

func captureTarget(path string) (string, error) {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".png") {
		return "", errors.New("capture must be an absolute .png filename below the system temp directory")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(temp, dir)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == "." {
		return "", errors.New("capture requires an existing subdirectory of TEMP")
	}
	dst := filepath.Join(dir, filepath.Base(path))
	if _, err = os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("capture destination already exists or is inaccessible")
	}
	return dst, nil
}

func artDirectory(requested string, smoke bool) (string, error) {
	if requested != "" {
		dir, err := filepath.Abs(requested)
		if err != nil {
			return "", err
		}
		if !smoke {
			return filepath.Clean(dir), nil
		}
		// Smoke captures are QA artifacts. Real commercial art must never be sampled by default.
		// Explicit test atlases are accepted only beneath a newly chosen TEMP subtree.
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		temp, err := filepath.EvalSymlinks(os.TempDir())
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(temp, dir)
		if err != nil || filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", errors.New("smoke assets must be an explicit synthetic subtree of TEMP")
		}
		return dir, nil
	}
	if smoke {
		return "", nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Only this Go installation's own assets folder. Do not discover the original project.
	return filepath.Join(filepath.Dir(exe), "assets"), nil
}

func knownSmokeScene(scene string) bool {
	switch scene {
	case "", "farm", "seeds", "market", "mira", "chest", "pen", "quest", "crops", "herd", "pair", "courier", "inventory", "bag", "calendar", "draft", "prep", "pickup", "prefs", "contrast", "health", "health-review", "rehome", "terrain", "map", "chores", "walk-route", "choreflag", "town-art", "town-art-hc", "pens", "trees", "studio", "studio-clean", "studio-weather", "studio-clear", "favor", "stories", "pantry", "compost", "compost-scraps", "errands", "errands-best", "market-outlook", "land-plan", "festival", "festival-plaza", "festival-bench", "town-corners", "weather-clear", "weather-cloudy", "weather-rain", "weather-snow", "weather-winter-clear", "weather-dawn", "weather-dusk", "weather-night", "weather-lanterns", "weather-town-clear", "practice", "practice-field", "practice-neighbor", "daybook", "daybook-summary", "focus", "focus-next", "focus-stale", "guide-vi", "guide-large", "guide-market", "guide-save", "controls", "controls-town", "transplant", "transplant-source", "transplant-moved", "profile", "profile-picker", "cultivated-field", "town-lanes", "pen-yard", "terrain-spring", "terrain-summer", "terrain-autumn", "terrain-winter", "terrain-hc", "courier-breakfast", "courier-specialty", "market-spare", "market-buyback", "courier-deed":
		return true
	}
	return false
}