# Cho Claude điều khiển PC

App host PCDash (1.31 trở lên) có thể mở một địa chỉ riêng để Claude gửi lệnh tới PC qua chính điện thoại ở nhà. Claude làm được những việc giống PCDash Remote: bật PC (Wake-on-LAN), ngủ, ngủ đông, khoá, đăng xuất, tắt máy, khởi động lại, huỷ lệnh tắt, xem số liệu, biểu đồ, quota và nhật ký. Không cần Termux hay máy chủ riêng.

## Cài đặt (3 bước)

1. **Tailscale, làm một lần** (trên [trang quản trị Tailscale](https://login.tailscale.com/admin)):
   - Trang **DNS**: bật MagicDNS (thường đã bật sẵn) và bật **HTTPS Certificates**.
   - Trang **Access controls**: chính sách phải cho thiết bị thuộc tính `funnel`. Chính sách mặc định đã có sẵn đoạn `"nodeAttrs": [{"target": ["autogroup:member"], "attr": ["funnel"]}]`; nếu bạn đã sửa chính sách thì thêm lại đoạn này.
   - Nên làm: trang **Machines**, chọn `pcdash-host`, chọn **Disable key expiry** để điện thoại không bị đăng xuất sau vài tháng.
2. **Trên điện thoại ở nhà**: cập nhật app host lên 1.31, mở **Thiết bị điều khiển từ xa**, ở thẻ **Cho Claude điều khiển** bấm **Bật**. Chờ dòng trạng thái chuyển sang "Đang bật", rồi bấm **Sao chép địa chỉ**.
3. **Trong Claude** (claude.ai trên web): **Cài đặt → Connectors → Thêm connector tùy chỉnh**, đặt tên (ví dụ "PC ở nhà"), dán địa chỉ vừa chép, không cần OAuth, rồi **Thêm**.

Xong. Giờ chỉ cần nhắn Claude "mở PC ở nhà".

## Nếu thẻ báo lỗi

- **"Tailscale Funnel chưa được phép cho điện thoại này"**: làm lại phần Access controls ở bước 1, rồi tắt và bật lại công tắc.
- **"Bật HTTPS Certificates..."**: làm lại phần DNS ở bước 1, rồi tắt và bật lại.
- **"Đang chờ Tailscale kết nối..."** mãi không đổi: app host chưa đăng nhập Tailscale, hoặc điện thoại mất mạng.

## Cần biết

- **Ai có địa chỉ là điều khiển được PC.** Chỉ dán địa chỉ vào Claude. Lỡ để lộ thì bấm **Đổi địa chỉ** (địa chỉ cũ hết hiệu lực ngay) rồi sửa connector trong Claude, hoặc bấm **Tắt**.
- Tắt máy, khởi động lại, đăng xuất và ngủ đông luôn chờ bạn đồng ý trong cuộc trò chuyện. Lệnh giống nhau gửi liền nhau trong vài giây bị bỏ qua.
- Claude hiện trong danh sách thiết bị đã ghép đôi với tên "Claude". Xoá mục đó là cắt quyền của Claude ngay. Mọi lệnh Claude gửi đều ghi trong **Nhật ký** dưới tên "Claude".
- Địa chỉ đi qua Tailscale Funnel: Tailscale chuyển tiếp kết nối đã mã hoá tới điện thoại, chứng chỉ HTTPS nằm trên điện thoại. Khi công tắc tắt, địa chỉ không mở được nữa.
