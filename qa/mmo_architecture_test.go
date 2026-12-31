package qa_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Inspect production sources regardless of build tags. Keep input sampling
// centralized and reject direct snapshot writes in presentation methods.
func TestMMOArchitecture(t *testing.T) {
	files := token.NewFileSet()
	for _, layer := range []string{"world/river", "mmo", "desktop"} {
		root := filepath.Join("..", "internal", layer)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			shell := layer == "desktop" && strings.HasPrefix(name, "mmo_")
			if layer == "desktop" && !shell && !strings.HasPrefix(name, "river") {
				return nil
			}
			mode := parser.ImportsOnly
			if layer == "desktop" {
				mode = 0
			}
			f, err := parser.ParseFile(files, path, nil, mode)
			if err != nil {
				return err
			}
			engine := map[string]bool{}
			for _, imp := range f.Imports {
				src, _ := strconv.Unquote(imp.Path.Value)
				isEngine := strings.HasPrefix(src, "github.com/hajimehoshi/ebiten/")
				if layer != "desktop" && (isEngine || strings.Contains(src, "/internal/desktop") || layer == "world/river" && strings.Contains(src, "/internal/mmo")) {
					t.Errorf("%s: %s depends on %s", files.Position(imp.Pos()), layer, src)
				}
				if isEngine {
					alias := "ebiten"
					if strings.HasSuffix(src, "/inpututil") {
						alias = "inpututil"
					}
					if imp.Name != nil {
						alias = imp.Name.Name
					}
					engine[alias] = true
				}
			}
			if layer != "desktop" {
				return nil
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				render := strings.HasPrefix(strings.ToLower(fn.Name.Name), "draw")
				switch fn.Name.Name {
				case "withPresentation", "withMMOMapPose", "withRenderView":
					render = true
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					switch v := n.(type) {
					case *ast.SelectorExpr:
						id, ok := v.X.(*ast.Ident)
						if !ok || !engine[id.Name] || !shell || name == "mmo_input_frame_native.go" {
							break
						}
						method := v.Sel.Name
						for _, prefix := range []string{"IsKey", "IsMouseButton", "CursorPosition", "IsGamepad", "IsStandardGamepad", "AppendGamepad", "StandardGamepadAxisValue", "AppendInputChars", "AppendTouch", "TouchPosition"} {
							if strings.HasPrefix(method, prefix) {
								t.Errorf("%s: sample %s in the input frame", files.Position(n.Pos()), method)
							}
						}
					case *ast.AssignStmt:
						if render {
							for _, lhs := range v.Lhs {
								checkRenderWrite(t, files, lhs)
							}
						}
					case *ast.IncDecStmt:
						if render {
							checkRenderWrite(t, files, v.X)
						}
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func checkRenderWrite(t *testing.T, files *token.FileSet, lhs ast.Expr) {
	for {
		switch node := lhs.(type) {
		case *ast.SelectorExpr:
			if node.Sel.Name == "s" {
				t.Errorf("%s: snapshot write during rendering", files.Position(lhs.Pos()))
				return
			}
			lhs = node.X
		case *ast.IndexExpr:
			lhs = node.X
		case *ast.StarExpr:
			lhs = node.X
		case *ast.ParenExpr:
			lhs = node.X
		default:
			return
		}
	}
}
