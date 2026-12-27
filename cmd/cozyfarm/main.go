// Command cozyfarm starts the parallel Go port. It never discovers Odin saves.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const title = "Cozy Farm Golang"

var buildRevision = "development"

func main() {
	if err := launch(); err != nil {
		log.New(os.Stderr, "Cozy Farm Golang: ", 0).Println(err)
		os.Exit(1)
	}
}

func run(args []string, out, errOut io.Writer) error {
	if len(args) == 0 {
		return runRiver(nil, errOut)
	}
	switch args[0] {
	case "--mmo":
		return runMMO(args[1:], errOut)
	case "--river", "--play", "--river-preview", "--river-check", "--river-crops", "--river-debug":
		return runRiver(args, errOut)
	case "--river-content-check":
		return runRiverContentCheck(args[1:], out)
	case "--self-test":
		return runRiver(append([]string{"--river-check"}, args[1:]...), errOut)
	case "--help", "-h", "--version":
		if len(args) != 1 {
			return errors.New("unexpected arguments")
		}
		fmt.Fprintf(out, "%s | River | Go / Ebitengine | build %s\n", title, buildRevision)
		if args[0] != "--version" {
			fmt.Fprintln(out, "Double-click, --river or --play: riverside farm. --river-preview: fresh unsaved farm. --river-check or --self-test: temporary native test. --river-crops: crop review. --river-debug: fast growth, never saves. --river-content-check [--content DIR]: validate offline and print the content digest. --mmo [--server URL]: native online account login (M1 farm preview).")
		}
		return nil
	case "--demo", "--practice", "--recovery", "--smoke", "--review-local-scene":
		return errors.New("Classic has been retired. Use --river-preview for an unsaved farm")
	default:
		return fmt.Errorf("unknown option %q (see --help)", args[0])
	}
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
