# Cozy Farm: build web và cập nhật theo main

## Chạy thử trên máy

1. Dùng PowerShell 7 và Go theo `go.mod`. Build từ một commit đã lưu:
   `pwsh -File ./build-web.ps1 -OutputDirectory dist/web`.
2. Mở **riêng** thư mục `dist/web` bằng HTTP server tĩnh (không mở trực tiếp
   `file://`, không phục vụ cả thư mục repo). Ví dụ nếu đã có Python 3:
   `python -m http.server --bind 127.0.0.1 --directory dist/web 8080`,
   rồi mở `http://127.0.0.1:8080/`.
3. Sử dụng nút nhập thư mục asset trong trình duyệt; chọn thư mục đã được
   cấp phép của bạn. Không tải thư mục đó lên GitHub hay server. Bộ nhớ asset
   và save nằm trên trình duyệt/origin, không phải save Windows.
4. Sửa code mới thì build ra thư mục output mới; script không ghi đè bundle cũ.
   `build.json` ghi SHA commit, phiên bản Go và SHA256 từng file để đối chiếu.

Workflow dựng bundle code-only cho mọi push lên main; PR chỉ chạy kiểm tra,
không tạo bản công khai. Trên main, xem **Actions → Cozy Farm Web → Artifacts**
để tải bundle từ đợt build phiên bản tương ứng. Khi Pages được bật, workflow
đẩy bản mới nhất đã build thành công cùng đường dẫn; nó không thay URL
thành mỗi commit. Build/deploy lỗi không nên được coi là bản đã phát hành.

## Bật GitHub Pages sau khi đã nghiệm thu trên trình duyệt

GitHub Pages là website công khai. Chỉ bật khi chủ dự án xác nhận code và
asset **gốc của dự án** trong bundle được công khai, và đã kiểm tra
luồng nhập asset, chơi, lưu/mở lại, chuột/phím và tải manifest trên trình
duyệt. Không cấp quyền Pages cho PR.

1. Trong **Settings → Pages → Build and deployment**, đặt **Source: GitHub Actions**.
2. Với environment `github-pages`, kiểm tra deployment branch chỉ là `main`.
3. Trong **Settings → Secrets and variables → Actions → Variables**, thêm
   repository variable `COZYFARM_ENABLE_PAGES` giá trị `true`. Không cần PAT,
   service login hay secret bên ngoài. Thiếu biến thì build vẫn có artifact,
   không publish.
4. Chạy **Cozy Farm Web → Run workflow → main** cho bản đầu; mở URL output của
   job publish. Các push main tiếp theo tự build/deploy. Workflow kiểm tra
   chính xác SHA từ `build.json` trên site sau publish.
5. Để dừng cập nhật, bỏ biến hoặc đổi thành `false`. Nếu cần gỡ bản đang sống,
   vào **Settings → Pages → Unpublish site**; dừng workflow không gỡ bản cũ.

## Asset và đường dẫn tải

- `assets/` chứa pack trả phí, không được chia sẻ lại dưới dạng raw/artifact.
  Build không nhận đường dẫn asset, không copy cả checkout, không có biến hay secret
  để tải pack. Chỉ HTML/CSS/JS được liệt kê, WASM, `wasm_exec.js` từ
  cùng Go, notice và manifest xuất ra ngoài. Dữ liệu River đã nhúng trong Go.
- Chỉ thêm PNG được phép công khai (ví dụ icon tự vẽ, có provenance) vào một
  đường dẫn tracked riêng, không vào pack gốc; nếu Go nhúng file mới thì phải
  review và cập nhật từng đường dẫn chính xác trong `web/embed-allowlist.txt`.
- Dùng URL tương đối (không bắt đầu `/`) vì site cấp project nằm dưới
  `/cozy-farm-ebitten/`. `wasm_exec.js` phải đến từ chính toolchain build từ
  `go env GOROOT`, không tải riêng theo bản gần đúng.
- Cài đặt Pages: https://docs.github.com/en/pages/getting-started-with-github-pages/using-custom-workflows-with-github-pages
