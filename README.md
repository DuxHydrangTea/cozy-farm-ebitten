# Cozy Farm Golang

A **parallel** Windows port of Cozy Hollow Farm to Go and Ebitengine. This is a playable migration in progress, **not a replacement** for the full Odin/raylib game. This directory has its own local Git history. The source lives in [cozy-farm-ebitten](https://github.com/DuxHydrangTea/cozy-farm-ebitten). Executables and progress files stay local.

## Nông trại bên suối • Màn chính trên Windows

Mở **xem-thu.cmd** hoặc chạy `./cozy_farm.exe --river-preview` để dạo quanh một nông trại mới mà không đọc hay ghi tiến độ. [Kiểm tra cảnh và danh mục atlas](docs/river-environment.md).

Nhấp đúp **cozy_farm.exe** hoặc **play-vi.cmd**. Bản đồ 200 × 128 ô dùng bộ PNG của bản Go trong thư mục assets cạnh EXE. Khi thiếu hình cần thiết, màn mới báo lỗi. Không đưa assets vào Git.

- **F1** mở hướng dẫn. Dùng WASD để đi và Shift để chạy. Chọn công cụ **1–5** rồi dùng Space hoặc chuột trái. Nhấn **E** ở cửa để tương tác.
- **B** xây dựng, **Z/X** chọn mẫu, **P** mua, **C** chế tạo, **M** di dời, **R** thu hồi. Dùng **Esc** để hủy.
- **F5** lưu, tự lưu mỗi phút và khi đóng cửa sổ. Hồ sơ riêng nằm ở `%APPDATA%\CozyFarmGolang\river-v1.json`. Xem [hướng dẫn và kiểm thử màn mới](docs/river.md).
- **--river** và **--play** đều mở Nông trại bên suối. Đây là màn chơi duy nhất. Game giữ nguyên dữ liệu cũ và không tự nhập vào River.

## Build và kiểm tra

Chạy `./build.ps1` trong PowerShell với Go và thư mục assets cục bộ. Script chạy test, build rồi kiểm tra River bằng dữ liệu tạm trước khi thay EXE. Dùng `./cozy_farm.exe --help` để xem các tùy chọn.

[Tài liệu lịch sử Classic](docs/classic-history.md) chỉ áp dụng cho các phiên bản trước.
