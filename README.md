# Nhà Xuân · Go Tết 2027

Ứng dụng Go phục vụ danh sách bốn hộp quà Tết và form đặt mua thử. Sản phẩm và đơn được lưu trong PostgreSQL. Ảnh sản phẩm nằm trong bucket S3 riêng; ứng dụng đọc ảnh qua API S3 và phục vụ lại ở `/images/*`.

## Chạy

1. Sao chép `.env.example` thành file môi trường riêng và thay giá trị bằng dịch vụ của bạn. Không commit secret.
2. Chạy `go mod download` và `go run .`.
3. Mở `http://localhost:8080`; kiểm tra `/healthz` trả `ok` khi PostgreSQL và S3 hoạt động.

Trên Vibe, cài preset PostgreSQL `url` và bộ biến S3, rồi deploy ZIP. Dịch vụ cấp `PORT` cho runtime. Không cần Dockerfile.

## Luồng dữ liệu

- Khi khởi động, ứng dụng tạo `shop_products`, `shop_orders`, seed bốn sản phẩm và tải bốn ảnh WebP lên `products/*` trong bucket S3. Khởi động lại giữ nguyên các đơn đã lưu.
- Form `POST /orders` kiểm tra Origin, giới hạn kích thước, xác thực dữ liệu và ghi đơn bằng SQL có tham số. Trang kết quả đọc lại đơn bằng mã ngẫu nhiên, không hiển thị thông tin cá nhân.
- Trang này là demo: giá chỉ để minh họa, không có thanh toán hoặc giao hàng. Dùng dữ liệu mẫu khi thử đặt mua.

Ảnh demo lấy từ `public/images/` của dự án Tết Xuân trong workspace của người dùng.
