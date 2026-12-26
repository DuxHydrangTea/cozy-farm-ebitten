package desktop

import (
	"fmt"
	"syscall/js"
)

// Browser storage and matchMedia may throw when privacy settings or a sandbox
// forbid access. Leave the current session functional without touching saves.
func browserMotionDefault() (reduced bool) {
	defer func() { _ = recover() }()
	match := js.Global().Get("matchMedia")
	if match.Type() == js.TypeFunction {
		reduced = js.Global().Call("matchMedia", "(prefers-reduced-motion: reduce)").Get("matches").Bool()
	}
	return
}

func browserMotionKey() (key string, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("browser preference namespace unavailable")
		}
	}()
	path := js.Global().Get("URL").New(".", js.Global().Get("location").Get("href")).Get("pathname").String()
	return "cozy-farm:river-ui:v1:" + path + ":reduced-motion", nil
}

func newBrowserRiverMotionPreference() riverMotionPreference {
	fallback := browserMotionDefault()
	key, err := browserMotionKey()
	if err != nil {
		return riverMotionPreference{reduced: fallback, status: "Chỉ áp dụng trong phiên này."}
	}
	read := func() (raw string, found bool, err error) {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("browser preference read unavailable")
			}
		}()
		value := js.Global().Get("localStorage").Call("getItem", key)
		if value.IsNull() {
			return "", false, nil
		}
		if value.Type() != js.TypeString {
			return "", false, fmt.Errorf("browser preference invalid")
		}
		return value.String(), true, nil
	}
	write := func(v string) (err error) {
		defer func() {
			if x := recover(); x != nil {
				err = fmt.Errorf("browser preference write unavailable")
			}
		}()
		js.Global().Get("localStorage").Call("setItem", key, v)
		return nil
	}
	return loadRiverBrowserMotion(fallback, read, write)
}
