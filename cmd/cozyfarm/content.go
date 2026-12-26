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
	"cozyfarm.local/golang/internal/actors"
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
	// Required authored frames must pass before opening the normal save;
	// optional fauna can be absent from an older installed pack.
	if err := checkLaunchContentArt(c, artRoot); err != nil {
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

// Launch preflight is shared by native and browser entry points.
func checkLaunchContentArt(c *rivercontent.Registry, dir string) error {
	return checkContentArtMode(c, dir, false)
}

// Strict author validation includes optional looks. All configured PNGs must
// resolve inside the art root; no save or GPU access.
func checkContentArt(c *rivercontent.Registry, dir string) error {
	return checkContentArtMode(c, dir, true)
}

// Check bounded PNG headers and the opaque walkable planks / continuous rims.
func checkContentArtMode(c *rivercontent.Registry, dir string, author bool) error {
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
	// Share the renderer's complete sheet/clip validator. The author command
	// diagnoses every declared look; launch enforces required looks only.
	// Optional art is atomically accepted or skipped by the actual renderer.
	if err := desktop.CheckTownYardArtwork(root, c.TownAnimals, author); err != nil {
		return err
	}
	for _, m := range c.Town.FloorMaterials {
		if q := m.GrassOverlap; q != nil {
			if err := desktop.CheckTownGrassOverlapArtwork(root, q); err != nil {
				return fmt.Errorf("town.floor_materials.%s.grass_overlap: %w", m.ID, err)
			}
		}
		for name, b := range m.Frames {
			if err := check(name, m.Asset, b[0], b[1], b[2], b[3]); err != nil {
				return err
			}
		}
	}
	for _, p := range c.Town.BoundaryProfiles {
		for _, f := range p.Frames {
			b := f.Source
			if err := check(fmt.Sprintf("town.boundary.%s.%d", p.ID, f.Mask), p.Asset, b[0], b[1], b[2], b[3]); err != nil {
				return err
			}
		}
	}
	for _, p := range c.Town.Art {
		if a := p.Loop; a != nil {
			if a.OptionalCosmetic {
				if author {
					if err := desktop.CheckTownOptionalLoopArtwork(root, p); err != nil {
						return err
					}
				}
				continue
			}
			for i := 0; i < a.Frames; i++ {
				q := a.Frame(i)
				if err := check(fmt.Sprintf("town.art.%s.loop:%d", p.ID, i), a.Asset, q[0], q[1], q[2], q[3]); err != nil {
					return err
				}
			}
		}
	}
	for _, p := range c.Town.Art {
		if p.Loop != nil && p.Loop.OptionalCosmetic {
			continue
		}
		b := p.Source
		if err := check("town.art."+p.ID, p.Asset, b[0], b[1], b[2], b[3]); err != nil {
			return err
		}
	}
	if inlay := c.Town.PlazaInlay; inlay != nil {
		name := inlay.Asset
		// Only absence is optional. A corrupt atlas, directory, dangling link or
		// frame beyond its actual extent is an authored pack error, not a fallback.
		_, err := root.Lstat(filepath.FromSlash(name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("town.plaza_inlay (%s): %w", name, err)
		}
		if err == nil {
			b := inlay.Source
			if err := check("town.plaza_inlay", name, b[0], b[1], b[2], b[3]); err != nil {
				return err
			}
		}
	}
	// Town-only frames may restore source pixels without changing that same
	// sprite at the farm. A pack replacing the underlying sheet keeps its
	// own authored crop instead of sampling coordinates on a different PNG.
	for _, f := range c.Town.Frames {
		for _, sp := range c.Objects.Sprites {
			if sp.ID != f.Sprite || sp.Path != f.IfAsset {
				continue
			}
			b := f.Source
			if err := check("town.frames."+f.Sprite, sp.Path, b[0], b[1], b[2], b[3]); err != nil {
				return err
			}
			break
		}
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
		// Rims may use a different source atlas from the planks and pilings.
		if rim := d.Rim; rim != nil {
			for name, crop := range rim.Frames {
				if err := frame(name, rim.Asset, crop); err != nil {
					return err
				}
			}
		}
		if err := frame("dock.boat_source", d.BoatAsset, d.BoatSource); err != nil {
			return err
		}
		// Only surfaces promised to carry the player or to form continuous
		// timber need full PNGs. Headers for these handles are rechecked
		// against the same rooted, bounded data examined above.
		decoded := map[string]image.Image{}
		pixels := func(name string) (image.Image, error) {
			if im := decoded[name]; im != nil {
				return im, nil
			}
			f, err := root.Open(filepath.FromSlash(name))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			h, err := png.DecodeConfig(io.LimitReader(f, 512<<10))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			if image.Pt(h.Width, h.Height) != dims[name] {
				return nil, fmt.Errorf("%s: atlas changed during validation", name)
			}
			if _, err = f.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
			im, err := png.Decode(io.LimitReader(f, 32<<20))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			decoded[name] = im
			return im, nil
		}
		im, err := pixels(d.DeckAsset)
		if err != nil {
			return err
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
		if rim := d.Rim; rim != nil {
			im, err := pixels(rim.Asset)
			if err != nil {
				return err
			}
			for _, side := range []struct {
				id   string
				band rivercontent.DockBand
			}{{"north", rim.North}, {"south", rim.South}} {
				// At least one aligned opaque row must connect each cap to
				// every repeat. Other rows (e.g. the rounded post crowns) may
				// be transparent; no per-pixel walk collider is inferred.
				seam := false
				b := side.band
				for dy := 0; dy < b.Body[3] && !seam; dy++ {
					solid := true
					for i, q := range [3][4]int{b.West, b.Body, b.East} {
						y := q[1] + dy
						if i != 1 {
							y += b.CapLift
						}
						for x := q[0]; x < q[0]+q[2]; x++ {
							if _, _, _, alpha := im.At(x, y).RGBA(); alpha != 0xffff {
								solid = false
								break
							}
						}
						if !solid {
							break
						}
					}
					seam = solid
				}
				if !seam {
					return fmt.Errorf("dock.rim.%s: west, body and east frames do not form a continuous opaque timber row", side.id)
				}
			}
		}
	}
	return actors.CheckTownCastAssets(dir, &c.TownLife)
}
