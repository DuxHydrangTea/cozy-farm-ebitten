package main

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall/js"

	rivercontent "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/desktop"
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

const browserArtRoot = "/cozyfarm-assets"

func launch() error {
	bridge := js.Global().Get("cozyFarmBrowser")
	if bridge.IsUndefined() || bridge.IsNull() || bridge.Get("invoke").Type() != js.TypeFunction {
		return errors.New("Cozy Farm requires its browser launcher")
	}
	c, err := rivercontent.Bundled()
	if err != nil {
		return err
	}
	if err := desktop.CheckRiverRenderDefinitions(c); err != nil {
		return err
	}
	if err := checkLaunchContentArt(c, browserArtRoot); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w. Hãy tải lại trang và chọn lại thư mục ảnh đầy đủ của game", err)
		}
		return err
	}
	if err := r.UseContent(c); err != nil {
		return err
	}
	state, write, err := save.OpenRiverRecord(browserRecord{bridge})
	if err != nil {
		return fmt.Errorf("cannot open saved farm (%w)", err)
	}
	bridge.Call("ready")
	return desktop.RunRiverBrowser(browserArtRoot, state, write)
}

type browserRecord struct{ bridge js.Value }

func (b browserRecord) call(op string, args ...any) (js.Value, error) {
	type reply struct {
		value js.Value
		err   error
	}
	done := make(chan reply, 1)
	callback := js.FuncOf(func(this js.Value, values []js.Value) any {
		if len(values) != 3 {
			done <- reply{err: errors.New("invalid browser storage response")}
			return nil
		}
		if values[0].IsNull() {
			done <- reply{value: values[2]}
			return nil
		}
		var base error
		switch values[0].String() {
		case "conflict":
			base = save.ErrRiverSaveConflict
		case "protected":
			base = save.ErrProtected
		case "permission":
			base = fs.ErrPermission
		default:
			base = errors.New("browser storage write/read failed")
		}
		done <- reply{err: fmt.Errorf("%w: %s", base, values[1].String())}
		return nil
	})
	defer callback.Release()
	argv := append([]any{op, callback}, args...)
	b.bridge.Call("invoke", argv...)
	res := <-done
	return res.value, res.err
}

func browserBytes(v js.Value) ([]byte, error) {
	if v.IsNull() {
		return nil, nil
	}
	if v.IsUndefined() || !v.InstanceOf(js.Global().Get("Uint8Array")) {
		return nil, save.ErrProtected
	}
	n := v.Length()
	if n == 0 || n > save.RiverRecordLimit {
		return nil, save.ErrProtected
	}
	out := make([]byte, n)
	if js.CopyBytesToGo(out, v) != n {
		return nil, save.ErrProtected
	}
	return out, nil
}

func browserValue(data []byte) any {
	if data == nil {
		return js.Null()
	}
	out := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(out, data)
	return out
}

func (b browserRecord) Read() ([]byte, []byte, error) {
	v, err := b.call("read")
	if err != nil {
		return nil, nil, err
	}
	if v.Type() != js.TypeObject || v.IsNull() {
		return nil, nil, save.ErrProtected
	}
	raw, err := browserBytes(v.Get("primary"))
	if err != nil {
		return nil, nil, err
	}
	backup, err := browserBytes(v.Get("legacy"))
	return raw, backup, err
}

// ReadRealtime requires the extended bridge response. An old cached runtime
// cannot silently discard the pre-realtime backup on upgrade.
func (b browserRecord) ReadRealtime() ([]byte, []byte, []byte, error) {
	v, err := b.call("read")
	if err != nil {
		return nil, nil, nil, err
	}
	if v.Type() != js.TypeObject || v.IsNull() {
		return nil, nil, nil, save.ErrProtected
	}
	raw, err := browserBytes(v.Get("primary"))
	if err != nil {
		return nil, nil, nil, err
	}
	legacy, err := browserBytes(v.Get("legacy"))
	if err != nil {
		return nil, nil, nil, err
	}
	realtime, err := browserBytes(v.Get("realtimeBackup"))
	return raw, legacy, realtime, err
}

func (b browserRecord) CompareAndSwapRealtime(observed, next, newLegacy, newRealtime []byte) error {
	_, err := b.call("save", browserValue(observed), browserValue(next), browserValue(newLegacy), browserValue(newRealtime))
	return err
}

func (b browserRecord) CompareAndSwap(observed, next, newLegacy []byte) error {
	_, err := b.call("save", browserValue(observed), browserValue(next), browserValue(newLegacy))
	return err
}
