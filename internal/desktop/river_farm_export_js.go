//go:build js && wasm

package desktop

import (
	"fmt"
	"syscall/js"
	"time"
)

// Direct local download. No fetch, upload, filesystem mount, storage
// transaction or Save bridge involved. Browser chooses its download location.
func deliverFarmJPEG(data []byte, now time.Time) (name string, err error) {
	defer func() {
		if v := recover(); v != nil {
			name = ""
			err = fmt.Errorf("trình duyệt không tải được ảnh: %v", v)
		}
	}()
	window := js.Global()
	array := window.Get("Uint8Array").New(len(data))
	if js.CopyBytesToJS(array, data) != len(data) {
		return "", fmt.Errorf("không sao chép đủ JPEG")
	}
	parts := window.Get("Array").New(1)
	parts.SetIndex(0, array)
	blob := window.Get("Blob").New(parts, map[string]any{"type": "image/jpeg"})
	url := window.Get("URL")
	href := url.Call("createObjectURL", blob).String()
	// Defer release if any operation fails, otherwise allow the browser
	// time to consume the URL after the user-requested download.
	armed := true
	defer func() {
		if armed {
			url.Call("revokeObjectURL", href)
		}
	}()
	doc := window.Get("document")
	link := doc.Call("createElement", "a")
	filename := farmJPEGFilename(now)
	link.Set("href", href)
	link.Set("download", filename)
	link.Get("style").Set("display", "none")
	doc.Get("body").Call("appendChild", link)
	defer link.Call("remove")
	link.Call("click")
	// A timer releases the Blob after the navigation/download performs its read.
	var release js.Func
	release = js.FuncOf(func(this js.Value, args []js.Value) any {
		url.Call("revokeObjectURL", href)
		release.Release()
		return nil
	})
	window.Call("setTimeout", release, 30000)
	armed = false
	return "Đã gửi tải JPEG: " + filename, nil
}
