# Cozy Farm — CI và quy trình phát hành Windows

Tài liệu này mô tả các bước kiểm tra và chuẩn bị release; không tự động tạo tag,
GitHub Release hoặc phát hành binary. Chỉ Dot-On/người có quyền release mới thực
hiện sau khi được duyệt. Mã nguồn Go/Ebitengine và asset cục bộ là hai phần riêng.

## 1. CI cho pull request

Workflow [Cozy Farm CI](../.github/workflows/ci.yml) chạy trên Windows Server 2022
cho pull request vào `main`, kể cả draft PR. Các bước:

1. Checkout merge commit của PR (không giữ credential trong Git).
2. Dùng phiên bản Go từ `go.mod`.
3. `go test ./... -count=1` và `go vet ./...`. Dùng `TEMP`/`TMP` mặc định của
   runner. Trong `TestArtDiscoveryNeverWalksIntoOdin`, canonicalize đường dẫn
   fixture mong đợi bằng `filepath.EvalSymlinks` trước khi so sánh; Windows có
   thể dùng alias tên ngắn 8.3. Vẫn chạy toàn bộ test, kể cả kiểm tra không tự
   tìm art và từ chối TEMP root. Không sửa `artDirectory` production.
4. Build Windows EXE vào thư mục tạm của runner với revision của commit được kiểm tra.
5. Chạy EXE với `--river-content-check --content content/river`, **không** truyền
   `--assets`. Kiểm tra JSON, liên kết/định nghĩa và digest, không xác thực PNG thực tế.

Không dùng `pull_request_target`, token ghi, secret, PAT, cache ghi của chung
hay artifact upload. Không gọi `build.ps1` trong CI: script đó gọi cả
`--river-content-check --assets` và `--river-check --assets`, cần atlas cục bộ
và kiểm tra native. Không được thay các bước đó bằng một CI xanh rồi coi như
đã nghiệm thu hình ảnh hoặc gameplay.

Tên job/check ổn định là **Windows Go validation** (workflow **Cozy Farm CI**).
Sau khi workflow thực sự chạy và có kết quả trên PR, người quản trị chọn đúng
check được GitHub hiển thị trong ruleset `main`. Không thay đổi ruleset chỉ để
bỏ qua lỗi CI; nếu check không chạy hoặc thất bại, sửa hoặc điều tra trước merge.

## 2. Gate nghiệm thu trước khi chọn bản phát hành

1. Merge PR đã được review qua quy trình của nhóm. Không push trực tiếp,
   force-push hoặc bypass protection của `main`.
2. Chọn **một SHA đầy đủ của main đã nghiệm thu**. Dùng checkout/working
   tree mới, sạch tại SHA đó; kiểm `git status --porcelain` và
   `git rev-parse HEAD`. Chỉ copy asset cục bộ đã có giấy phép vào
   thư mục `assets/` của checkout thử.
3. Trên máy Windows có asset hợp lệ, chạy từ thư mục dự án biệt lập:

   ```powershell
   .\build.ps1
   .\cozy_farm.exe --version
   .\cozy_farm.exe --river-content-check --content .\content\river --assets .\assets
   .\cozy_farm.exe --river-check --content .\content\river --assets .\assets
   Get-FileHash -LiteralPath .\cozy_farm.exe -Algorithm SHA256
   ```

   Không dùng thư mục chứa EXE Odin hoặc bản chơi chính. Kiểm revision in ra
   khớp SHA đã chọn (script build gắn 12 ký tự đầu khi checkout sạch). Dùng
   fixture/save synthetic trong thư mục biệt lập theo QA; không đọc hoặc ghi
   tiến độ của người chơi. `--river-preview` mở farm tạm không save; chỉ native
   smoke, capture hoặc input có script không chứng minh đã chơi tương tác hay
   kiểm tay cầm vật lý.

4. Dot-On chơi thử thực tế Windows trên chính EXE ứng viên, kiểm các vòng gameplay
   mới và hành vi save/load của fixture, asset/collision, UI, input và các lỗi hồi
   quy liên quan. Ghi SHA main, Go version, content digest, SHA256 của EXE,
   kết quả test và link ảnh/clip native. Xem [QA](../qa/README.md).
5. Giữ nguyên binary đã nghiệm thu. Nếu build lại, thay asset/cấu hình hoặc
   sửa mã, tính lại hash và nghiệm thu ứng viên mới. Không dùng hash của EXE
   khác để phát hành.

### Gate tương thích save

Trước khi nâng cấp, đóng tất cả phiên game và sao chép hồ sơ River
(`%APPDATA%\CozyFarmGolang\river-v1.json` trên Windows) cùng các bản sao lưu
hiện có sang thư mục riêng. `river-v1.json.pre-farm-economy.bak` chỉ là bản sao
từ lần di trú kinh tế cũ, không phải ảnh chụp trước mỗi cập nhật.

Phiên bản lưu phải phản ánh tính năng bền vững cao nhất đang có, không chỉ
vị trí của nhân vật:

| Version | Điều kiện khi không có tính năng phiên bản cao hơn |
| --- | --- |
| 1 | Ở nông trại |
| 2 | Đang ở phố |
| 3 | Có dữ liệu nội thất |
| 4 | Có dữ liệu thiện cảm cư dân |
| 5 | Có dữ liệu vườn cộng đồng |
| 6 | Có dữ liệu chuồng bền vững (ID, chế độ, cấp hoặc bộ đếm ID chuồng) |
| 7 | Có dữ liệu kho chung hoặc silo bền vững, kể cả mẫu đã mua/chế tạo chưa đặt |

V3–V7 không hạ phiên bản khi ra khỏi nội thất, về trại hay lưu lại.
V1/V2 có thể đổi theo khu vực khi chưa có tính năng bền vững cao hơn,
nhưng cùng số Version **không** bảo đảm tương thích với EXE cũ:
vật phẩm, công việc đang chế biến, sổ, giao dịch và trường dữ liệu mới
có thể không được EXE đó hiểu. Không hỗ trợ downgrade; không sửa Version
hay dùng EXE cũ để ghi vào hồ sơ đã được bản mới ghi.
V6 được thiết lập khi thao tác thành công tạo dữ liệu chuồng bền vững,
bao gồm mua một con trong chuồng Standard cũ, xây Custom, chuyển đổi
hoặc nâng cấp. Mở, xem trước, hủy và thao tác thất bại không nâng phiên bản.
Khi lần đầu lưu V6, game không tự tạo một bản backup V5 riêng; giữ bản sao
trước nâng cấp và giữ bản dựng V6 để sửa tiến nếu cần.
V7 bắt đầu ngay khi mua/chế mẫu kho hoặc silo thành công, hoặc giao dịch kho chung thành công. Xem trước/hủy/thất bại không nâng phiên bản; chỉ đặt kho/silo mới tăng sức chứa. Marker V7 không mất khi kho trống hoặc mẫu được thu hồi. Gỗ Stored riêng tại từng kho cũ được giữ nguyên. Bản V6 phải từ chối V7, kể cả khi chưa xây. Giữ bản sao trước nâng cấp; không hạ Version.

Nếu cần quay lại EXE cũ, giữ nguyên hồ sơ hiện tại và bản sao gốc.
Chỉ thử một bản sao của backup **trước khi nâng cấp**, tương thích
với đúng EXE cũ, trong hồ sơ thử biệt lập. Nếu không có backup
tương thích, dùng EXE mới; không thử thay thế/xóa dữ liệu thật.
Web lưu riêng trong IndexedDB cùng site/profile, không đồng bộ Windows
và chưa có nhập/xuất save; không xóa dữ liệu trang để thử rollback.

Ghi kết quả từng mục trên SHA ứng viên bằng fixture riêng (không đọc
hoặc ghi tiến độ người chơi):

- [ ] Bản hiện tại mở các fixture v1–v6 hợp lệ; lưu và đọc lại ở trại/phố/nội thất,
  giữ vật phẩm, job, thiện cảm, nội thất, vườn, sổ, giao dịch và dữ liệu chuồng đã có.
- [ ] Đi lại giữa các khu không làm v3–v7 giảm Version; EXE trước tính năng
  tương ứng từ chối fixture phiên bản cao hơn trước mọi ghi. So SHA256
  của fixture trước/sau thử mở để chứng minh không mất dữ liệu.
- [ ] Fixture V5 riêng có vườn cộng đồng và chuồng Standard chưa có ID: mở,
  xem trước/hủy và mua thất bại giữ nguyên Version và dữ liệu; mua thành công
  một con rồi F5 tạo V6. Mở lại trên bản mới giữ đúng đàn, xu, ID chuồng,
  vườn và tiến độ đã có. Thử EXE cuối hỗ trợ V5 trên **bản sao V6**, xác nhận
  từ chối trước khi ghi, so SHA256 file chính/các backup trước và sau; không
  đổi tên Version hoặc thay hồ sơ thực. Trên web dùng profile QA cách ly,
  không xóa dữ liệu site; kiểm tra xung đột giữa tab cũ và tab mới.
- [ ] Fixture V6: kiểm tra mẫu kho/silo chưa đặt sau F5 là V7, giá trả đúng, sức chứa chưa tăng; mở lại giữ nguyên mẫu và xu/gỗ. V6 từ chối trước mọi ghi, kiểm SHA file/backup. Kiểm tra kho chung, gỗ riêng, silo cám, di dời/thu hồi, và hai tab CAS.
- [ ] Hai phiên hợp tác (desktop hoặc hai tab web): phiên cũ nhận xung đột
  khi bản mới đã lưu, không ghi đè; reload thấy đúng tiến độ mới.
- [ ] Windows: ghi rõ **PASS / FAIL / CHƯA CHẠY** cho chơi thử tương tác
  bàn phím/chuột trên đúng EXE đã hash, với pack hợp lệ. CI, headless,
  screenshot và input scripted không thay thế bước này.
- [ ] Web: nếu nghiệm thu, dùng profile thử riêng cùng origin/site-path,
  F5 trong game lưu, Ctrl+R tải lại, kiểm save không mất và manifest
  đúng revision. Không dùng profile/save thật để thử.

Không đánh dấu các mục chưa chạy là PASS; ghi rõ loại bằng chứng,
SHA, người nghiệm thu và lý do/gate còn thiếu.

## 3. Chuẩn bị draft release (chỉ sau khi được duyệt)

- Chọn phiên bản/tag chưa tồn tại, ví dụ `vX.Y.Z`, thống nhất changelog và
  phạm vi thay đổi. Xác nhận tag trỏ đúng **SHA main đã nghiệm thu**, không
  mặc định dùng HEAD đang thay đổi. Người được phép tạo/tag/push tag qua GitHub
  theo quy trình của nhóm; xác minh tag trên remote trước khi tạo draft.
- Tạo GitHub Release ở trạng thái **draft** cho tag đã xác minh; không đánh dấu
  latest, không publish đến khi nội dung và quyền phân phối được review.
- Changelog: tính năng/sửa lỗi, điều kiện nâng cấp save, thay đổi input,
  hạn chế đã biết, bước cài đặt. Ghi đầy đủ SHA commit, content digest,
  tên file & SHA256 (có thể gửi dạng `SHA256SUMS.txt`), kết quả CI và nghiệm thu
  Windows; mô tả chính xác bằng chứng và những gì chưa được kiểm.
- Chỉ khi được owner duyệt phân phối binary, đính kèm **đúng EXE ứng viên đã
  nghiệm thu** với SHA256 khớp; không rebuild hoặc đóng gói ngầm. Kiểm tra
  giấy phép của binary và mọi file đi kèm trước khi upload. Cần ghi rõ game
  cần thư mục `assets/` cục bộ hợp lệ cạnh EXE; nếu có bộ JSON ngoài, dùng
  đúng `content/river/` của SHA đã nghiệm thu. EXE nhận bộ JSON nhúng nếu
  thư mục ngoài hoàn toàn không có; thư mục ngoài lỗi/thiếu file có thể khiến
  game dừng. Không hứa một gói standalone nếu không kèm asset được cấp phép.
- Không commit hoặc upload atlas, sprite thương mại, save/backup, EXE chơi
  chính/EXE Odin, credential hoặc file cá nhân. Không đưa asset cục bộ vào
  workflow/artifact. Từ máy khác không có asset, CI vẫn chỉ là một gate mã nguồn.
- Dot-On/owner kiểm tên file, checksum, mục tiêu tag, nội dung draft, quyền
  phân phối và hướng dẫn trước khi quyết định publish. Không có release
  tự động hoặc trigger release từ PR trong workflow này.

## 4. Sau phát hành (khi có)

Tải lại file công bố từ draft/release được phép truy cập, so SHA256 với
ứng viên đã nghiệm thu, kiểm tag/SHA và link release. Báo rõ trạng thái
draft hoặc published; chỉ gọi là phát hành khi đã kiểm trạng thái thực tế.

Tham chiếu của dự án đã đối chiếu: Ebitengine
[CI/release](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/references/ci-and-release.md),
[project/builds](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/references/project-and-builds.md)
và [architecture/testing](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/ebitengine/ebitengine-game/references/architecture-and-testing.md):
giữ phiên bản Go/engine, phân biệt cross-build với native/playtest, kiểm
phiên bản binary, quyền workflow và giấy phép. Không nhập code/asset upstream.
