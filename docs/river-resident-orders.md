# Đơn cư dân (P1.2)

## Cách chơi

- Làm quen cư dân ở Phố Bến Sậy bằng **E / X** tại vị trí cư dân thật đang đứng/đi, hoặc mở quầy của người bán. Chỉ đi ngang nghe bóng thoại không tính đã gặp. Lối về và quầy mua/bán giữ ưu tiên tương tác.
- Mở **Đơn cư dân** trong Nông vụ → Đơn khách ở nông trại, hoặc **F2 / cần trái (LS)** / nút Đơn cư dân tại phố. Bảng xem tối đa hai đơn cư dân bên cạnh đơn khách thường dùng bảng cũ. Đơn thường giữ nguyên giá, vòng lặp và nút giao hiện có.
- Các đơn mới chỉ lấy nguyên liệu trong túi, không lấy đồ đã gửi hoặc nằm trong máy. Đến đúng **Chợ Nông Sản** (quầy đỏ đã có) để giao; không phải đợi NPC đi về nhà. Nút Chỉ đường mở sơ đồ thật; ở trại ghim cổng sang phố. Thao tác xem/ghim được thực hiện ở bất kỳ đâu và không trừ đồ.
- Ghim giữ yêu cầu và giá đến khi giao/bỏ ghim, không phạt. Đơn mới luân phiên lúc 06:00 theo cư dân đã gặp và vật phẩm có thể sản xuất; nếu đã mở bảng trong ngày, mới gặp thêm người thì đơn mới vào ngày sau. Không trưng bày vật phẩm chưa mở.
- Chọn hàng, xem đủ/thiếu và thưởng, bấm Xem phiếu giao. Xác nhận hoặc hủy, focus mặc định là Hủy để một lần A/Enter thừa không tiêu hao tài nguyên. Khi giao thành công, bảng hiện Đã hoàn thành và xu nhận ngay. Hàng đã giao không giao lại, kể cả reload. Phím mũi tên/D-pad/Tab chọn, Enter/A xác nhận, Esc/B quay lại. Chuột yêu cầu nhấn và thả trên đúng nút của cùng phiếu.

## Dữ liệu và B0

- Giữ item ID và catalog chung B0. Template dùng ID cư dân hiện có `thao`, `tu`, `hoa`, `lien`; chỉ dùng nông sản, trứng, sữa, bột và phô mai hiện đã có, không dựng atlas mới và không đòi cá/món chưa mở. UI dùng `farmIcon` hiện hành; biểu tượng hình học có sẵn tiếp tục là fallback cho món không có ảnh.
- Một record optional `farmEconomy.residentOrders` giữ map cư dân đã gặp, seed xoay đơn cố định từ lúc gặp đầu tiên và book. Save trước P1.2 không có record này, không sinh quà khi đọc. Các bản lưu v1 ở trại hoặc v2 trong phố giữ chung túi/ví và book. Không suy đoán met từ lịch hoặc cache hiển thị. Pack thay cư dân vẫn giữ đơn cũ đã ghim để giao tại chợ hoặc bỏ ghim.
- Hai slot mới chỉ phát sinh đúng một lượt theo care day, lựa chọn weighted deterministic từ catalog sắp ID, mỗi người tối đa một offer đang hiển thị. Không reroll khi mở bảng nhiều lần hay reload. Snapshot gồm ID `resident-order/<template>/<day>`, requirement, đơn giá gốc, premium 115–125%, bonus 0–10, optional reward item, pinned/fulfilled; thưởng tính số nguyên làm tròn nửa lên. Catalog và snapshot kiểm ID, số lượng, tổng sức chứa, giới hạn và giá; từ chối trạng thái hỏng.
- Preview ở board dùng B0 `PreviewEconomyTransaction`, giữ ticket state-bound một lần, trên commit kiểm lại vị trí, ngày, offer, số lượng thực và trạng thái. SourceID là OfferID, kind `EventOrderFulfilled`. Trừ tất cả input trước xét output capacity, dùng chính ví/túi B0. Khi commit thành công, đánh dấu fulfilled trong cùng synchronous Update trước trả event hoặc lưu; không tạo journal phụ, không replay lúc load. Event đi ra đúng một lần để P4 sau này nhận; chưa tạo điểm thiện cảm. Nếu coin cap, túi đầy, quote hết hạn, ngoài quầy hoặc cancel, không thay đổi tài nguyên/tiến độ.
- Record tiến độ trong FarmEconomy, đặt validation ở ValidateEconomy và rotate ở settleFarm dùng mốc chăm sóc hiện có. Không đụng layout/tilemap/collision, raw PNG, legacy LocalOrder hoặc state object của P1.1/P1.3.

## Kiểm thử và capture

`go test ./internal/world/river ./internal/save ./internal/desktop -run 'TestResidentOrder|TestResidentBoard|TestLocalOrder' -count=1`

Test domain: eligibility/met, deterministic catalog, pin qua 06:00 và nhiều ngày, unpin không reroll, snapshot giữ giá khi catalog đổi, invalid/duplicate ID, requirements, aggregate capacity, stale/edited quote, off-board, optional reward full bag, duplicate/reload. Test integration thật: NPC xuất hiện và tương tác có reach, counter ưu tiên, view không đánh dấu met; B0 ticket stale khi bag, coin, sequence, day hoặc location đổi; reward item synthetic khi full bag và vừa giải phóng slot; shipping không phải input. Save thật bằng temp fixture v1/v2 trước/sau 05:59→06:00, giao+flag+sequence cùng snapshot, không replay. Test UI: board entry farm/town, safe focus cancel, stale pointer release, navigation disarm, confirmation/feedback, no double commit, route, chuẩn bị các scene native.

Trên Windows có assets local, dùng bản build từ PR/merged commit. Mỗi tên file PNG đầu ra phải mới; các scene chạy trong farm thử **không lưu** và dùng route/counter/controls/renderer thật. Chỉ nông sản trong túi được dựng fixture thu hoạch; không ghi save thật.

```powershell
.\cozy_farm.exe --river-debug --scene resident-orders-missing --capture "$env:TEMP\resident-orders-missing.png"
.\cozy_farm.exe --river-debug --scene resident-orders-ready --capture "$env:TEMP\resident-orders-ready.png"
.\cozy_farm.exe --river-debug --scene resident-orders-pinned --capture "$env:TEMP\resident-orders-pinned.png"
.\cozy_farm.exe --river-debug --scene resident-orders-confirm --capture "$env:TEMP\resident-orders-confirm.png"
.\cozy_farm.exe --river-debug --scene resident-orders-delivered --capture "$env:TEMP\resident-orders-delivered.png"
```

Thêm `--size 960x600` và đường dẫn PNG khác để kiểm viewport nhỏ. Ảnh này là bằng chứng render native dùng thao tác scripted, không giả làm test tay cầm vật lý. Dot-On kiểm thực tế F2/menu/chuột/keyboard/controller focus, bố cục, chữ tiếng Việt, không đè hotbar/notice, asset icon thật, cancel/confirm và save/reload. Chỉ gửi ảnh/clip gameplay sau khi merge, không phân phối atlas. Cloud không có licensed PNG và không thể thay native Windows playtest.

Đã đối chiếu tài liệu skill pin `47ad654288b1dfa9056d8109af64e0e337e9e4d9`: Ebitengine architecture/testing, game UI/UX, save systems và game feel. Logic nằm River, Update xử lý action edge; Draw đọc projection; feedback từ event thành công, không rung camera hoặc khóa input.

### Review chéo — ngắt input khi save/exit

Nếu xác nhận đóng game hoặc lưu thất bại mở hộp thoại save-exit khi đang giữ chuột trên Xác nhận giao đơn, input board bị ngắt: hủy phiếu/ticket, bỏ armed press, giữ bảng, đơn đã chọn/ghim và số dư nguyên. Chọn Ở lại không khiến nhả chuột cũ giao đơn. Cần mở phiếu mới (focus mặc định Hủy) và thao tác xác nhận mới. Cùng handler được dùng khi mất focus; không đóng bảng hoặc thay đổi progress. Regression gọi root Update thực tế, cả hai loại overlay, nhả chuột cũ rồi preview + nhấn/thả mới, kiểm túi/xu/sequence/fulfilled/giờ game. Bổ sung hai regression độc lập do Pauli nêu: projection/copy chỉ đọc và hai ticket cùng một offer không trả thưởng hai lần, coin overflow làm quote mất hiệu lực nhưng không mutate, quote mới hoạt động khi khôi phục đủ chỗ ví. Không ghi save thật.
