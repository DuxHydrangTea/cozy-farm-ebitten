//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/actors"
	mmoauth "cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Opt-in native renderer witness. Real HTTP to a disposable mock server,
// not a production connection or physical controller playtest.
func TestMMONativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_GPU") != "1" {
		t.Skip("set COZY_MMO_GPU=1 and COZY_QA_ASSETS for a native witness")
	}
	root := os.Getenv("COZY_QA_ASSETS")
	out := os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if root == "" || out == "" {
		t.Fatal("need owner-authorized local assets and private capture directory")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	farm := mmoTestSnapshot(t)
	now := farm.ServerTime
	access, err := mmoauth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	refresh, err := mmoauth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	auth := client.Auth{AccessToken: access, AccessExpiresAt: now.Add(time.Minute), RefreshToken: refresh, RefreshExpiresAt: now.Add(time.Hour), Account: client.Account{ID: "acct-qa", Username: "pink_qa"}, FarmID: farm.FarmID}
	var fail, loggedOut atomic.Bool
	var registers atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/auth/register":
			var form struct{ Username, Password string }
			if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&form) != nil || form.Username != "pink_qa" || form.Password != "qa-mock-pass-123!" {
				w.WriteHeader(400)
				return
			}
			registers.Add(1)
			time.Sleep(200 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(auth)
		case "/api/v1/me":
			if req.Header.Get("Authorization") != "Bearer "+auth.AccessToken {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(client.Profile{Account: auth.Account, FarmID: auth.FarmID, AppearanceID: "default"})
		case "/api/v1/farm":
			time.Sleep(100 * time.Millisecond)
			if req.Header.Get("Authorization") != "Bearer "+auth.AccessToken {
				w.WriteHeader(401)
				return
			}
			if fail.Load() {
				w.WriteHeader(503)
				return
			}
			_ = json.NewEncoder(w).Encode(farm)
		case "/api/v1/auth/logout":
			if req.Header.Get("Authorization") != "Bearer "+auth.AccessToken {
				w.WriteHeader(401)
				return
			}
			loggedOut.Store(true)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	api, err := client.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	sprites, _ := actors.Load(root)
	q := &mmoNativeWitness{shell: &mmoShell{
		mmoNetwork:      mmoNetwork{api: api},
		mmoPresentation: mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, sprites: sprites, root: root},
	}, out: out, width: width, height: height, fail: &fail, loggedOut: &loggedOut, n: &registers, started: time.Now()}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 8 || registers.Load() != 1 || !loggedOut.Load() {
		t.Fatalf("native witness phase=%d registers=%d logout=%v err=%v", q.phase, registers.Load(), loggedOut.Load(), q.err)
	}
}

type mmoNativeWitness struct {
	shell                *mmoShell
	firstPreview         *riverGame
	out                  string
	width, height, phase int
	captured             bool
	err                  error
	fail, loggedOut      *atomic.Bool
	n                    *atomic.Int32
	started              time.Time
}

func (q *mmoNativeWitness) Layout(w, h int) (int, int) { return q.shell.Layout(w, h) }
func (q *mmoNativeWitness) Update() error {
	if q.err != nil || q.phase == 8 {
		return e.Termination
	}
	if time.Since(q.started) > 45*time.Second {
		return fmt.Errorf("MMO native witness timeout at phase %d", q.phase)
	}
	g := q.shell
	g.poll()
	if q.phase >= 4 && q.phase <= 6 {
		g.tickMMORecovery(time.Now())
	}
	if !q.captured {
		return nil
	}
	switch q.phase {
	case 0:
		g.register = true
		g.username = "pink_qa"
		g.password = "qa-mock-pass-123!"
		g.focus = 1
	case 1:
		g.submit()
		g.submit()
	case 2:
		if g.pending != nil {
			return nil
		}
		if g.preview == nil {
			return fmt.Errorf("register/load: %s", g.notice)
		}
	case 3:
		q.firstPreview = g.preview
		q.fail.Store(true)
		// Test-only forced full-read fault to capture the real automatic
		// recovery panel. Recovery itself is never driven by manual sync.
		g.reconnect()
	case 4:
		if g.pending != nil {
			return nil
		}
		if g.preview != nil || g.auth.AccessToken == "" || g.notice == "" || !g.recovery.active {
			return fmt.Errorf("reconnect did not hide preview")
		}
		q.fail.Store(false)
		// The Update-thread coordinator schedules the next exact full read.
		// No key, click, manual retry or explicit reconnect here.
	case 5:
		if g.pending != nil || g.recovery.active {
			return nil
		}
		if g.preview == nil {
			return fmt.Errorf("retry failed: %s", g.notice)
		}
		if g.preview != q.firstPreview {
			return fmt.Errorf("same-session reconnect reloaded renderer")
		}
	case 6:
		g.logout()
	case 7:
		if g.pending != nil {
			return nil
		}
		if !q.loggedOut.Load() || g.auth.AccessToken != "" || g.preview != nil || g.cachedPreview != nil {
			return fmt.Errorf("logout retained farm or failed revoke")
		}
	}
	q.phase++
	q.captured = false
	return nil
}
func (q *mmoNativeWitness) Draw(dst *e.Image) {
	g := q.shell
	// The asynchronous result drives the error/logout states. Loading
	// states use the exact same UI as the normal native client.
	if (q.phase == 4 || q.phase == 7) && g.pending != nil || q.phase == 4 && !g.recovery.active || q.phase == 5 && g.recovery.active && g.pending == nil {
		g.Draw(dst)
		return
	}
	var before []byte
	if g.preview != nil {
		before, _ = json.Marshal(g.preview.s)
	}
	g.Draw(dst)
	if g.preview != nil {
		after, _ := json.Marshal(g.preview.s)
		if !bytes.Equal(before, after) {
			q.err = fmt.Errorf("preview mutated durable farm")
			return
		}
	}
	if q.captured {
		return
	}
	names := []string{"login", "registration-masked", "loading", "farm-read-only", "auto-recovery-outage", "auto-recovery-read", "auto-recovery-complete", "logout"}
	if q.phase >= len(names) {
		return
	}
	q.err = q.write(dst, names[q.phase])
	if q.err == nil {
		q.captured = true
	}
}
func (q *mmoNativeWitness) write(src *e.Image, name string) error {
	// Capture the same logical frame using Ebitengine's default filtering and letterbox scale;
	// 960x600 contains 960x540 content, centered like the live window.
	target := e.NewImage(q.width, q.height)
	defer target.Deallocate()
	s := float64(q.width) / 1280
	op := &e.DrawImageOptions{}
	if s < 1 {
		op.Filter = e.FilterLinear
	} // Match Ebitengine default final-screen downscale.
	op.GeoM.Scale(s, s)
	op.GeoM.Translate(0, (float64(q.height)-720*s)/2)
	target.DrawImage(src, op)
	img := image.NewRGBA(image.Rect(0, 0, q.width, q.height))
	target.ReadPixels(img.Pix)
	f, err := os.OpenFile(filepath.Join(q.out, "mmo-"+strconv.Itoa(q.width)+"-"+name+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
