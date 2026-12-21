# Cozy Farm Golang

A **parallel** Windows port of Cozy Hollow Farm to Go and Ebitengine. This is a playable migration in progress, **not a replacement** for the full Odin/raylib game. This directory has its own local Git history. The source lives in [cozy-farm-ebitten](https://github.com/DuxHydrangTea/cozy-farm-ebitten). Executables and progress files stay local.

## Nông trại bên suối • Màn chính trên Windows

Mở **xem-thu.cmd** hoặc chạy `./cozy_farm.exe --river-preview` để dạo quanh một nông trại mới mà không đọc hay ghi tiến độ. [Kiểm tra cảnh và danh mục atlas](docs/river-environment.md).

Nhấp đúp **cozy_farm.exe** hoặc **play-vi.cmd**. Bản đồ 200 × 128 ô dùng bộ PNG của bản Go trong thư mục assets cạnh EXE. Khi thiếu hình cần thiết, màn mới báo lỗi. Không đưa assets vào Git.

- **F1** mở hướng dẫn. Dùng WASD để đi và Shift để chạy. Chọn công cụ **1–5** rồi dùng Space hoặc chuột trái. Nhấn **E** ở cửa để tương tác.
- **B** xây dựng, **Z/X** chọn mẫu, **P** mua, **C** chế tạo, **M** di dời, **R** thu hồi. Dùng **Esc** để hủy.
- **F5** lưu, tự lưu mỗi phút và khi đóng cửa sổ. Hồ sơ riêng nằm ở `%APPDATA%\CozyFarmGolang\river-v1.json`. Xem [hướng dẫn và kiểm thử màn mới](docs/river.md).
- **--river** và **--play** mở màn mới. **--demo --lang vi** mở Demo cổ điển. Lệnh có tên hồ sơ cũ hoặc thư mục dữ liệu chỉ dành cho tương thích với bản cũ.

## Demo cổ điển và công cụ tương thích

Các hướng dẫn còn lại bên dưới mô tả màn cũ.

- Chạy `./cozy_farm.exe --demo` để mở một nông trại Demo. Demo không đọc hoặc ghi tiến độ. Nhấn **F2** để đổi Anh/Việt.
- Với các hồ sơ cũ được chỉ định rõ bằng tham số `--farm` hoặc `--data-root`, bản cổ điển vẫn hỗ trợ đọc và lưu riêng. Tiến độ riêng được lưu trong `%APPDATA%\CozyFarmGolang\go-progress-v1.json`, không phải file của bản Odin. F5 lưu, F9 hỏi trước khi tải lại.
- Di chuyển bằng WASD hoặc phím mũi tên; Shift để chạy. Chọn **2** (hạt lúa mì), đến sát ô đất trống và bấm **E** để gieo. Khi cây chín, chọn **1** (tay không), bấm **E** để thu. Đến nhà sau hoàng hôn để ngủ và chuyển ngày. Đi qua cổng phía đông để đến thị trấn.
- F1 xem phím điều khiển, Z đổi góc nhìn, Esc tạm dừng. Tay cầm hỗ trợ bố cục chuẩn: cần trái di chuyển, A tương tác, LB/RB đổi ô.
- Bản Go nạp hoạt ảnh người chơi và bảy NPC từ thư mục assets cạnh cozy_farm.exe. Khi thiếu bộ hình, game tự vẽ nhân vật thay thế. PNG thương mại chỉ ở máy có quyền sử dụng, không kèm trong Git. Game không tìm hoặc sửa asset, cấu hình hay tiến độ của bản Odin.

## Địa hình và chuồng trại

Khi có bộ ảnh bản quyền cạnh EXE, cỏ thay đổi theo mùa, mép đường đất nối qua các ngã rẽ, lối mòn dừng ở cổng chuồng và sân lát đá nối đài phun nước với phố chợ. Ruộng chỉ hiện luống đã mở; cả 592 vị trí trồng hợp lệ vẫn giữ nguyên. Mở Demo là thấy cảnh này, không cần vào Photo Studio hoặc dùng save riêng. [Chi tiết kiểm tra hình ảnh](docs/LANDSCAPE_REVIEW.md).

## Thị trấn và chế biến

Qua cổng trại, đứng cạnh một quầy rồi nhấn **E**: mua hạt hoặc vật nuôi, xem khế đất, bán nông sản hay dùng quầy công thức. Ở nông trại, đến Xưởng để chế biến. Màn quầy hiện số lượng, chi phí và trạng thái thiếu tiền/hàng/chỗ; giao dịch chỉ thực hiện khi xác nhận. Mira và Theo đi theo lịch ngày/đêm, có vị trí riêng trong ngày hội. Gặp họ để xem hai việc có thể nhận; sau khi nhận, mang đúng hàng tới gặp lại trước khi hết hạn để nhận thưởng. Một số mục nâng cao của Odin vẫn chưa được chuyển.

## Bản đồ và cảnh vật

Nhấn **M** để mở bản đồ, chọn đích rồi **Enter** để ghim. **N** bật đường đi bộ tránh vật cản. Nhấn **H** khi ở ngoài đồng để xem danh sách việc: đánh dấu ô/chuồng chỉ chỉ đường, không tự thu hoạch, mua bán hoặc dịch chuyển. Ghim bản đồ và đánh dấu việc là hai thứ riêng. Xem [phím và thao tác bản đồ](docs/navigation.md).

Khi tìm thấy bộ hình cục bộ, game vẽ năm quầy Town, vật dụng/cảnh quan thị trấn, nhà chuồng và ao vịt, cùng cây viền bản đồ và các biểu tượng thực phẩm đã đối chiếu. Hình ảnh không đổi vị trí tương tác hoặc điều kiện gameplay. Xem [các asset đã gắn và phần còn dùng đồ họa dự phòng](docs/LOCAL_ART.md).

## Nền, tùy chọn và phục hồi

Bản cài có asset sẽ dùng gạch cỏ theo bốn mùa, đường mòn, hai trạng thái đất và hàng rào được nối theo bốn hướng. Nền được ghép theo lưới 16 px của bản gốc, không đổi va chạm, kích thước nông trại hay vị trí chuồng. Lệnh `cozy_farm.exe --check-local-terrain` kiểm tra bốn lớp đã thực sự được vẽ trên máy mà không ghi ảnh hay tiến độ.

- **F4** mở tùy chọn (tương phản cao, giảm chuyển động, góc nhìn, chẩn đoán và ngôn ngữ). Thay đổi áp dụng trong phiên; chọn **Lưu** để giữ cho lần chơi sau. Demo không đọc/ghi tùy chọn hoặc tiến độ.
- Khi đến chuồng, mở **Y** (bảng chăm vật nuôi), rồi nhấn **H** để xét chuyển nhà cho một con vật. Bản xem trước nêu rõ đúng con và lý do chặn; chỉ con không có sản phẩm và không còn khẩu phần đã trả mới đủ điều kiện. Việc chuyển chỉ thực hiện sau lần xác nhận riêng.
- **F6** xem tình trạng bản lưu **Go**. Gặp tiến độ lỗi, dùng `cozy_farm.exe --recovery` để vào màn xem lại thay vì khởi tạo trại mới. Khôi phục không tự chạy: phải chọn bản sao hợp lệ và xác nhận. Nếu có bản chính cũ, game giữ một bản riêng, không thay đổi bản dự phòng đã xem. Chưa áp dụng cho save Odin.

## Túi đồ và kế hoạch gieo trồng

- **I** mở Túi đồ (tay cầm: **Y**); **F** trong túi mở tìm kiếm. Gõ tên tiếng Việt hoặc tiếng Anh, lọc loại và số lượng. Chọn kết quả chỉ đưa về đúng món; **Enter** mới trang bị. **Shift + 2–9** gán vào thanh công cụ. Trang bị tạm vẫn chỉ tồn tại trong phiên. Muốn giữ cách gán thanh công cụ, trong chế độ Play nhấn F4 rồi lưu tùy chọn.
- **C** mở Lịch (tay cầm: **View**). Tạo bản nháp gieo từ Lịch rồi chọn **Lưu danh sách**. Đúng ngày, đi đến rương cạnh nhà, mở bằng **B** rồi nhấn **P** để xem danh sách đã giữ; xem lại và xác nhận để lấy đúng lượng hạt, phân bón. Lập kế hoạch không tự gieo, mua hay rút đồ.
- **Y** trên bàn phím vẫn mở bảng chăm vật nuôi; trên tay cầm dùng **RB + Y**. Khi có asset cục bộ, năm loài dùng khung hình đã đối chiếu; khi thiếu, game vẫn vẽ đàn bằng hình dự phòng.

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

## Xưởng, lịch đi chợ và chụp ảnh (M8)

- **Ở Xưởng:** đến gần rồi nhấn **K** để ủ nông sản hoặc món ăn thành phân. Chọn nguyên liệu, số mẻ và xem số lượng còn lại trước khi bấm *Làm*. **J** mở Sổ bếp: phân biệt món đã đủ nguyên liệu trong túi, món cần chuyển từ Rương và món còn phải sản xuất. Sổ không tự rút đồ hay chế biến.
- **Đi chợ:** mở Bản đồ và chọn *Sổ lộ trình*. Có thể so sánh hai thứ tự ghé tối đa năm quầy cùng ước tính giờ về. Ghim điểm kế tiếp và đánh dấu xong là hai thao tác riêng; đi ngang quầy không tự ghi xong, mua hay bán.
- **Photo Studio:** nhấn **O** hoặc chọn từ Pause. Di chuyển máy ảnh, đổi chủ thể, ánh sáng/thời tiết; **H** ẩn bảng điều khiển. Chỉ trong **Play**, nhấn **F2** hoặc nút chụp ở Studio để ghi một khung hình sạch trong thư mục `CozyFarmGolang/screenshots` của hồ sơ Go. Demo chỉ xem. Ảnh không tự chia sẻ. Ngoài Studio, F2 vẫn đổi ngôn ngữ.

## Save compatibility

The importer reads an **explicit, existing** Odin JSON file only; it does not search for old saves. Use a copy you choose. To validate without writing: `./cozy_farm.exe --check-save <path>`. To make a separate Go profile: `./cozy_farm.exe --import-save <path>`. Import refuses an existing Go profile, including a malformed or newer one. You can supply an absolute, existing sandbox directory with `--data-root` to keep imported test profiles separate from regular play. Unknown or invalid contents are refused. The Go profile has its own format; do **not** copy it back over an Odin save. Some imported fields are retained for future systems without an interactive Go UI yet.

See [migration status](docs/MIGRATION.md), the [original-feature acceptance checklist](docs/ACCEPTANCE.md), and [reference QA inventory](docs/ODIN_QA_INDEX.md). These distinguish a working port from full parity.

## Chơi tiếp: giá chợ, nhật ký và học viện (M9)

Tại quầy Chợ hoặc Đất, **Tab/RB** mở bảng xem trước, không mua bán. Chợ so sánh giá bảy ngày và khoản thật sự có thể nhận nếu ví sắp đầy. Quầy Đất cho xem chi phí và nguyên liệu của bốn cấp. Bấm trở về quầy để giao dịch.

Muốn tập mà không ảnh hưởng nông trại: `.\cozy_farm.exe --practice --lang vi`. Vào Học viện, chọn bài rồi xác nhận bắt đầu. Không dùng chung với `--play`. Ghé bảng lễ hội hoặc ghế ở quảng trường để xem hay nghỉ. Trời mây, mưa, tuyết, hoàng hôn và đèn đêm phản ánh ngày/giờ khi chơi thường.

M10: [Focus and crop transplant, native Go farms, new trade options and large Vietnamese Guide](docs/M10_PARITY.md). Double-click stays read-only Demo; save-capable Play must be chosen explicitly.