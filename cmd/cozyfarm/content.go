package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/desktop"
	r "cozyfarm.local/golang/internal/world/river"
)

// Choose only an explicit author directory or this installation's directory.
// Never search parent projects, the process working directory, or save paths.
func riverContentSource(exe, requested string) (*rivercontent.Registry, string, error) {
	if requested != "" {
		path, err := filepath.Abs(requested)
		if err != nil {
			return nil, "", err
		}
		reg, err := rivercontent.LoadDir(path)
		if err != nil {
			return nil, "", fmt.Errorf("River content %s: %w", path, err)
		}
		return reg, path, nil
	}
	dir := filepath.Join(filepath.Dir(exe), "content", "river")
	// Lstat: a broken symlink or a damaged local release is an error, never
	// grounds for silently replacing the author's data with embedded defaults.
	if _, err := os.Lstat(dir); err == nil {
		reg, err := rivercontent.LoadDir(dir)
		if err != nil {
			return nil, "", fmt.Errorf("River content %s: %w", dir, err)
		}
		return reg, dir, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("River content %s: %w", dir, err)
	}
	reg, err := rivercontent.Bundled()
	return reg, "embedded", err
}

func loadLaunchContent(requested string) (*rivercontent.Registry, string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	c, source, err := riverContentSource(exe, requested)
	if err != nil {
		return nil, "", err
	}
	if err := desktop.CheckRiverRenderDefinitions(c); err != nil {
		return nil, "", err
	}
	return c, source, nil
}

func activateRiverContent(requested, artRoot string) error {
	c, _, err := loadLaunchContent(requested)
	if err != nil {
		return err
	}
	// Fail before the normal game opens its save if an authored frame is missing.
	if err := checkContentArt(c, artRoot); err != nil {
		return err
	}
	return r.UseContent(c)
}

// Headless author validation. This path must not start Ebitengine, create a
// game world, request a display or acquire/open a player's save.
func runRiverContentCheck(args []string, out io.Writer) error {
	f := flag.NewFlagSet("river-content-check", flag.ContinueOnError)
	f.SetOutput(out)
	dir := f.String("content", "", "external River JSON directory")
	assets := f.String("assets", "", "optional: also check each declared PNG frame against this art directory")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected content-check arguments")
	}
	c, source, err := loadLaunchContent(*dir)
	if err != nil {
		return err
	}
	if *assets != "" {
		if err := checkContentArt(c, *assets); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "River content v1 OK\nsource: %s\nsha256: %s\n", source, c.Digest())
	return nil
}

// Optional author check: server validation works without art. Use os.Root so
// every configured PNG (including symlinks) must resolve inside the art root.
// Check bounded PNG headers; also verify the two registered walkable plank
// frames have no transparent holes. Never read saves or create GPU textures.
func checkContentArt(c *rivercontent.Registry, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("River assets: %w", err)
	}
	defer root.Close()
	dims := make(map[string]image.Point)
	check := func(id, name string, x, y, w, h int) error {
		size, ok := dims[name]
		if !ok {
			f, err := root.Open(filepath.FromSlash(name))
			if err != nil {
				return fmt.Errorf("%s (%s): %w", id, name, err)
			}
			cfg, err := func() (image.Config, error) {
				defer f.Close()
				st, err := f.Stat()
				if err != nil {
					return image.Config{}, err
				}
				if !st.Mode().IsRegular() {
					return image.Config{}, fmt.Errorf("not a regular PNG")
				}
				return png.DecodeConfig(io.LimitReader(f, 512<<10))
			}()
			if err != nil {
				return fmt.Errorf("%s (%s): %w", id, name, err)
			}
			size = image.Pt(cfg.Width, cfg.Height)
			dims[name] = size
		}
		if x < 0 || y < 0 || w < 1 || h < 1 || size.X > 2048 || size.Y > 2048 || x > size.X-w || y > size.Y-h {
			return fmt.Errorf("%s: frame [%d,%d,%d,%d] outside %s (%d×%d)", id, x, y, w, h, name, size.X, size.Y)
		}
		return nil
	}
	for _, sp := range c.Objects.Sprites {
		b := sp.Source
		if err := check(sp.ID, sp.Path, b[0], b[1], b[2], b[3]); err != nil {
			return err
		}
	}
	a := c.Terrain.Shore.Atlas
	if err := check("shore.atlas", a.Asset, a.X, a.Y, a.Width, a.Height); err != nil {
		return err
	}
	if d := c.Terrain.Dock; d != nil {
		frame := func(label, asset string, b [4]int) error {
			return check(label, asset, b[0], b[1], b[2], b[3])
		}
		for i, row := range d.DeckRows {
			if err := frame(fmt.Sprintf("dock.deck_rows[%d]", i), d.DeckAsset, row); err != nil {
				return err
			}
		}
		for i, piece := range d.Trim {
			if err := frame(fmt.Sprintf("dock.trim[%d]", i), d.DeckAsset, piece.Source); err != nil {
				return err
			}
		}
		if err := frame("dock.boat_source", d.BoatAsset, d.BoatSource); err != nil {
			return err
		}
		// Geometry deliberately stays a rectangle. Reject an authored top
		// with transparent cells rather than letting the feet walk on air.
		// Dimensions and frame bounds were checked above, before PNG decode.
		f, err := root.Open(filepath.FromSlash(d.DeckAsset))
		if err != nil {
			return err
		}
		defer f.Close()
		// Recheck this handle before decoding if the external atlas was
		// replaced while the author checker ran.
		h, err := png.DecodeConfig(io.LimitReader(f, 512<<10))
		if err != nil {
			return fmt.Errorf("dock.deck_asset: %w", err)
		}
		if image.Pt(h.Width, h.Height) != dims[d.DeckAsset] {
			return fmt.Errorf("dock.deck_asset: atlas changed during validation")
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		im, err := png.Decode(io.LimitReader(f, 32<<20))
		if err != nil {
			return fmt.Errorf("dock.deck_asset: %w", err)
		}
		for i, b := range d.DeckRows {
			for y := b[1]; y < b[1]+b[3]; y++ {
				for x := b[0]; x < b[0]+b[2]; x++ {
					if _, _, _, a := im.At(x, y).RGBA(); a != 0xffff {
						return fmt.Errorf("dock.deck_rows[%d]: (%d,%d) must be opaque inside the walkable deck", i, x, y)
					}
				}
			}
		}
	}
	return nil
}
