# Codixel — công cụ pixel art cho Dot

Đây là bộ skill/workflow portable dành cho **công việc art**, không phải thư viện runtime của Cozy Farm. Dùng JavaScript trên máy Dot có Node.js, không cần npm install, Claude Code, Codex API hoặc gọi mạng. Repo không tự cài đặt skill vào Dot; nếu môi trường hỗ trợ skill, dùng thư mục này theo cơ chế import được hỗ trợ, hoặc đưa [SKILL.md](SKILL.md) vào ngữ cảnh và gọi các script trực tiếp.

## Dùng thử (từ root repo)

```sh
node tools/art/codixel-pixel-art/scripts/smoke.cjs .qa/codixel-demo
```

Thư mục cha .qa phải có sẵn, và codixel-demo phải là thư mục mới. Có thể dùng một thư mục scratch mới khác. Đây là ví dụ **chuông đồng tự vẽ**, không phải asset gameplay. Kết quả:

- copper-windbell-sheet.png: atlas RGBA 72×48, 6 frame 24×24, trong suốt.
- copper-windbell-preview.png: bảng xem từng frame đánh số.
- copper-windbell-preview.gif: preview 96×96, 6 frame, vòng lặp 600 ms.
- copper-windbell-static.png: frame tĩnh 24×24; copper-windbell.json: kích thước, pivot, bố cục và timing.

Các ảnh chỉ được tạo khi chạy lệnh ở trên; không đưa ảnh demo vào assets hoặc web. Có thể kiểm tra hai lần tạo độc lập và đối chiếu hash tại [references/demo-sha256.txt](references/demo-sha256.txt).

## Dùng cho Cozy Farm

Đọc [SKILL.md](SKILL.md), [renderer reference](references/renderer.md) và [DESIGN_ENV.md](../../../DESIGN_ENV.md) nếu art phục vụ cảnh môi trường. Kiểm kê asset tương ứng, xem sprite ở kích thước thật và ưu tiên dùng bộ đã mua. Chỉ vẽ thêm phần được yêu cầu và thiếu thật sự; không sao chép/đóng gói tấm atlas thương mại làm sản phẩm hoặc đưa vào Git. Chỉ dùng ảnh tham chiếu được phép và chuẩn hóa ảnh cục bộ trước khi dùng trình đọc PNG nhẹ của Codixel.

Generator xuất PNG trong suốt + metadata, preview PNG/GIF riêng. Review silhouette, hướng sáng, màu, frame, pivot, kích thước; review lại trong game sau khi được giao tích hợp. Tool không sửa importer, collision, save, runtime hay CI.

## Nguồn và giấy phép

[Codixel](https://github.com/mankidev/codixel/tree/604a9dcbcc4e386bc48188b5f7f49099f5d04db7), MIT © 2026 mankidev. Bản pin core/pixel.js được giữ nguyên byte, đổi phần mở rộng thành scripts/pixel.cjs để tương thích CommonJS. [LICENSE](LICENSE) giữ nguyên bản quyền và điều khoản MIT; tài liệu adapter, exporter và sample generator được cung cấp cùng điều khoản MIT. Không kèm artwork minh họa upstream hoặc asset thương mại.
