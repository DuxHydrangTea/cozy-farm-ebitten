package cozykit_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Duyệt cả các tệp có build tag khác máy chạy test.
func TestIndependentPackages(t *testing.T) {
	files := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(files, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			name, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			const core = "cozyfarm.local/golang/pkg/cozykit/"
			adapter := strings.HasPrefix(filepath.ToSlash(path), "ebitenkit/")
			if adapter && (name == "github.com/hajimehoshi/ebiten/v2" || strings.HasPrefix(name, "github.com/hajimehoshi/ebiten/v2/")) {
				continue
			}
			if strings.HasPrefix(name, core) && (adapter || !strings.HasPrefix(name, core+"ebitenkit")) {
				continue
			}
			first, _, _ := strings.Cut(name, "/")
			if strings.Contains(first, ".") || name == "C" || name == "unsafe" {
				t.Errorf("%s phụ thuộc vào %q", files.Position(imp.Pos()), name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
