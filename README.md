# Cozy Farm Golang

A **parallel** Windows port of Cozy Hollow Farm to Go and Ebitengine. This is a playable migration in progress, **not a replacement** for the full Odin/raylib game. This directory has its own local Git history. The source lives in [cozy-farm-ebitten](https://github.com/DuxHydrangTea/cozy-farm-ebitten). Executables and progress files stay local.

## Chơi thử trên Windows

- Nhấp đúp **cozy_farm.exe** để mở một nông trại Demo. Demo không đọc hoặc ghi tiến độ. Nhấn **F2** để đổi Anh/Việt.
- Muốn chơi và lưu riêng: chạy **play-vi.cmd** hoặc `./cozy_farm.exe --play --lang vi` từ PowerShell. Tiến độ riêng được lưu trong `%APPDATA%\CozyFarmGolang\go-progress-v1.json`, không phải file của bản Odin. F5 lưu, F9 hỏi trước khi tải lại.
- Di chuyển bằng WASD hoặc phím mũi tên; Shift để chạy. Chọn **2** (hạt lúa mì), đến sát ô đất trống và bấm **E** để gieo. Khi cây chín, chọn **1** (tay không), bấm **E** để thu. Đến nhà sau hoàng hôn để ngủ và chuyển ngày. Đi qua cổng phía đông để đến thị trấn.
- F1 xem phím điều khiển, Z đổi góc nhìn, Esc tạm dừng. Tay cầm hỗ trợ bố cục chuẩn: cần trái di chuyển, A tương tác, LB/RB đổi ô.
- Bản Go nạp hoạt ảnh người chơi và bảy NPC từ thư mục assets cạnh cozy_farm.exe. Khi thiếu bộ hình, game tự vẽ nhân vật thay thế. PNG thương mại chỉ ở máy có quyền sử dụng, không kèm trong Git. Game không tìm hoặc sửa asset, cấu hình hay tiến độ của bản Odin.

## Thị trấn và chế biến

Qua cổng trại, đứng cạnh một quầy rồi nhấn **E**: mua hạt hoặc vật nuôi, xem khế đất, bán nông sản hay dùng quầy công thức. Ở nông trại, đến Xưởng để chế biến. Màn quầy hiện số lượng, chi phí và trạng thái thiếu tiền/hàng/chỗ; giao dịch chỉ thực hiện khi xác nhận. Mira và Theo đi theo lịch ngày/đêm, có vị trí riêng trong ngày hội. Gặp họ để xem hai việc có thể nhận; sau khi nhận, mang đúng hàng tới gặp lại trước khi hết hạn để nhận thưởng. Một số mục nâng cao của Odin vẫn chưa được chuyển.

## Ghép công thức và giao hàng

- **Tại Xưởng:** mở quầy rồi nhấn **P** (tay cầm: R3) để ghép hai công thức khác nhau. Đặt 1–5 mẻ cho mỗi công thức, xem tổng nguyên liệu và chỗ trống, sau đó xác nhận. Nếu không đủ, game không trừ nguyên liệu.
- **Tại Chợ:** mở quầy rồi nhấn **P** để xem đơn vận chuyển trong ngày. Có thể nhận tiền hoặc tiền kèm phân bón; cùng một ngày chỉ nhận thưởng một lần. Khi chuyển hàng vào rương, game cảnh báo nếu làm lỡ một đơn có thể giao.
- Khi có bộ asset hợp lệ cạnh EXE, lúa mì, quả mọng, bí ngô, hướng dương, nhà, xưởng và rương có hình tương ứng. Các loại cây chưa đối chiếu giữ hình vẽ dự phòng. Đàn vật nuôi hiển thị trạng thái đói/có sản phẩm trong chuồng.

## Rương và chuồng

Đứng gần rương cạnh nhà rồi bấm **B** để chuyển hàng giữa túi và rương; kiểm tra số lượng trước khi xác nhận. Đến cạnh chuồng và bấm **Y** để xem sản phẩm đang chờ, số có thể thu và số sẽ còn lại. Không thu được sản phẩm nào nếu túi thiếu chỗ cho cả sản phẩm lẫn phần thưởng kèm theo.

## Local graphics

Normal launch uses only the assets directory next to the Go executable (or an explicit directory passed via `--assets`). Source users can run `go run ./cmd/cozyfarm --assets ./assets`; a plain `go run` normally sees an executable in Go's temporary directory, so uses the procedural fallback. `cozy_farm.exe --check-local-art` verifies the six-layer player and seven NPC sheets in one unsaved, offscreen Windows render. It writes no image. Regression screenshots use only geometric graphics or generated synthetic markers, never the commercial PNGs.

## Build and verify

Requires **Go 1.25+**. Ebitengine is pinned in `go.mod` and dependencies in `go.sum`. Run these from this directory:

```powershell
go test -p 2 ./...
go build -trimpath -o cozy_farm.exe ./cmd/cozyfarm
.\cozy_farm.exe --self-test
.\cozy_farm.exe --demo --lang vi
```

`--self-test` exercises movement, planting, growth, harvest, sleep and a create-only Go save/reopen in a disposable directory. It is a deterministic logic check, not a claim of hands-on input. To smoke-test the real renderer, choose a **new** PNG within a temporary directory; do not reuse an existing file:

```powershell
$d = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("cozy-go-" + [guid]::NewGuid()))
.\cozy_farm.exe --smoke --lang vi --capture (Join-Path $d.FullName "farm.png")
```

## Save compatibility

The importer reads an **explicit, existing** Odin JSON file only; it does not search for old saves. Use a copy you choose. To validate without writing: `./cozy_farm.exe --check-save <path>`. To make a separate Go profile: `./cozy_farm.exe --import-save <path>`. Import refuses an existing Go profile, including a malformed or newer one. You can supply an absolute, existing sandbox directory with `--data-root` to keep imported test profiles separate from regular play. Unknown or invalid contents are refused. The Go profile has its own format; do **not** copy it back over an Odin save. Some imported fields are retained for future systems without an interactive Go UI yet.

See [migration status](docs/MIGRATION.md) for what the current slice does and does not cover.