# Player FSM trên main-mmo

Mục tiêu là dùng cùng một máy trạng thái cho ý định của người chơi MMO tại Farm, Town và Indoor.
Giữ nguyên giới hạn tương tác, dự đoán, giao dịch và thẩm quyền của server.

## Kế hoạch và các mốc kiểm tra

1. Ghi nhận hành vi phím, hướng, focus, nhả phím và chuyển khu vực của bản gốc.
2. Xây FSM có trạng thái hiện tại, trước đó, tick bắt đầu, xử lý vào/ra và ràng buộc hành động theo khu vực.
3. Farm dùng đầu ra FSM cho movement và prediction. Kiểm tra tool, câu cá, refill, map.
4. Town dùng cùng FSM. Kiểm tra khóa menu, nhả phím, chuyển kênh và prediction.
5. Indoor dùng cùng FSM. Kiểm tra busy, xác nhận dừng thật, build, mất kết nối và quay lại Farm.
6. Kiểm tra các nhánh Update kết thúc sớm, reset phiên, chạy toàn bộ test, vet và mở bản Windows cô lập.

Áp dụng ebitengine-game và input-systems. Chỉ chuyển trạng thái trên luồng Update.
Phím giữ điều khiển hướng, cạnh nhấn dành cho hành động một lần. Draw không đọc cạnh phím hoặc điều khiển FSM.

## Luồng xử lý

Mỗi `mmoShell` sở hữu một `playerFSM` trong [mmo_player_native.go](../internal/desktop/mmo_player_native.go).
Trạng thái gồm khu vực và hành động. Chuyển khu vực luôn kết thúc trạng thái cũ, kể cả khi hành động trùng tên.
Khi trạng thái đổi, `onExit` xóa hướng di chuyển cũ, `previous` lưu trạng thái vừa rời và `onEnter` ghi `enteredTick`.
Đổi hướng liên tục trong Moving giữ nguyên tick bắt đầu.

| Sự kiện | Kết quả | Điều kiện |
| --- | --- | --- |
| Cấp lại quyền điều khiển | Idle hoặc Moving ngay trong tick | Khu vực đang hoạt động, hướng hợp lệ và các điều kiện tại khu vực đã thỏa |
| Đổi hướng hoặc nhả phím | Moving hoặc Idle | Chỉ xử lý trong Idle và Moving |
| Thao tác công cụ | UsingTool | Farm, theo trạng thái lệnh và animation hiện có |
| Câu cá | Fishing | Farm hoặc Town, theo phiên câu cá hiện có |
| UI chặn điều khiển, mất focus, chuyển cảnh hoặc recovery | Locked | Chỉ gửi hướng dừng khi luồng vận chuyển hiện có yêu cầu |
| Kết thúc phiên | Xóa FSM | Không kế thừa hướng, lịch sử hoặc tick từ tài khoản trước |

Các trạng thái ngoài Moving đều trả về Stop. FSM không tự mở socket hoặc gửi thêm gói tin.
`finishPlayerTick` xử lý các nhánh Update kết thúc trước khi lấy hướng và các thay đổi muộn sau khi lấy hướng.
Phần dự đoán và animation tiếp tục dùng hướng đã duyệt cùng thông tin server theo thứ tự cũ.

- Farm kiểm tra prediction trước khi nhả khóa. Châm nước kiểm tra lại hướng trên bản sao FSM và không xóa cờ chờ nhả phím.
- Town giữ riêng hướng vật lý và hướng được phép gửi. Sau khi bị ngắt, phải nhả trước khi nhận hướng mới.
- Indoor ưu tiên bàn phím, sau đó tới cần analog. Chỉ xác nhận nhả khi có input dừng thật, phòng sẵn sàng và server không bận.
  Socket quyết định chấp nhận xác nhận đó. Mở bảng nội thất không thay thế thao tác nhả.

## Kiểm chứng

- `TestMMOPlayerPhysicalDirections` và `TestMMOPlayerFarmReleaseOrder` ghi nhận hành vi trước khi thay FSM.
- `TestMMOPlayerLifecycle`, `TestMMOPlayerActivityGuards` và `TestMMOPlayerTickAcrossScenes` kiểm tra vòng đời, khóa hành động và chuyển khu vực.
- `TestMMOPlayerFarmInterruptions`, `TestMMOPlayerTownNeutral` và `TestMMOPlayerIndoorStopWitness` kiểm tra các điều kiện riêng.
- `TestMMOPlayerInactiveSceneCannotGrantMovement`, `TestMMOPlayerTownHandoffPreservesNeutral` và `TestMMOPlayerProbePreservesNeutral` kiểm tra rằng chỉ khu vực đang hoạt động được nhận hướng và xử lý nhả phím.
- Các test TCP Town, prediction và Indoor đi qua FSM. Test Indoor kiểm tra thêm trạng thái sau mất focus và ngắt socket.
- Đối chiếu tạm bằng Go overlay với mã tại `bafe119` cho kết quả khớp trong khu vực đang hoạt động ở 65.536 tổ hợp Farm, 72 tổ hợp Town và 144 tổ hợp Indoor. Không cần giữ bản sao logic cũ trong source.

Các lệnh sau chạy trên Windows và bỏ qua các test cần PostgreSQL khi không có DB kiểm thử cô lập.

```powershell
$env:COZYFARM_MMO_TEST_DSN = ''
go test -count=1 ./internal/desktop -run '^TestMMO(Player|State|FarmPrediction|TownPrediction|TownNativeShellRealTCP|Indoor|Cadence|Focus)'
go test -p 3 -count=1 ./...
go vet ./...
```
