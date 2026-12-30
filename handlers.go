package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var phonePattern = regexp.MustCompile(`^0[0-9]{9,10}$`)

type app struct {
	db      *sql.DB
	storage *objectStore
	home    *template.Template
	order   *template.Template
	receipt *template.Template
}

type pageData struct {
	Title    string
	Products []Product
	Product  Product
	Form     OrderInput
	Receipt  OrderReceipt
	Error    string
}

func newApp(db *sql.DB, storage *objectStore) (*app, error) {
	parse := func(page string) (*template.Template, error) {
		return template.New("layout").Funcs(template.FuncMap{"money": formatMoney}).
			ParseFS(appFiles, "web/layout.html", "web/"+page+".html")
	}
	home, err := parse("home")
	if err != nil {
		return nil, err
	}
	order, err := parse("order")
	if err != nil {
		return nil, err
	}
	receipt, err := parse("receipt")
	if err != nil {
		return nil, err
	}
	return &app{db: db, storage: storage, home: home, order: order, receipt: receipt}, nil
}

func formatMoney(amount int64) string {
	digits := strconv.FormatInt(amount, 10)
	var output strings.Builder
	for index, digit := range digits {
		if index > 0 && (len(digits)-index)%3 == 0 {
			output.WriteByte('.')
		}
		output.WriteRune(digit)
	}
	return output.String() + " ₫"
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", a.showHome)
	mux.HandleFunc("GET /order/{slug}", a.showOrder)
	mux.HandleFunc("POST /orders", a.placeOrder)
	mux.HandleFunc("GET /thank-you/{id}", a.showReceipt)
	mux.HandleFunc("GET /images/{name}", a.showImage)
	mux.HandleFunc("GET /assets/site.css", a.showStyles)
	mux.HandleFunc("GET /healthz", a.health)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self'; style-src 'self'; script-src 'none'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func (a *app) render(w http.ResponseWriter, status int, view *template.Template, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := view.ExecuteTemplate(w, "layout", data); err != nil {
		slog.Error("render page", "error", err)
	}
}

func (a *app) showHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	products, err := listProducts(r.Context(), a.db)
	if err != nil {
		slog.Error("list products", "error", err)
		http.Error(w, "Tạm thời không tải được sản phẩm. Vui lòng thử lại.", http.StatusServiceUnavailable)
		return
	}
	a.render(w, http.StatusOK, a.home, pageData{Title: "Quà Tết mang chuyện về nhà", Products: products})
}

func (a *app) showOrder(w http.ResponseWriter, r *http.Request) {
	product, err := findProduct(r.Context(), a.db, r.PathValue("slug"))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("find product", "error", err)
		http.Error(w, "Tạm thời không tải được sản phẩm. Vui lòng thử lại.", http.StatusServiceUnavailable)
		return
	}
	a.render(w, http.StatusOK, a.order, pageData{Title: "Đặt " + product.Name, Product: product, Form: OrderInput{Quantity: 1}})
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Referer()
	}
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && strings.EqualFold(parsed.Host, r.Host)
}

func validateOrder(input OrderInput) string {
	if input.Quantity < 1 || input.Quantity > 10 {
		return "Số lượng phải từ 1 đến 10."
	}
	if length := utf8.RuneCountInString(input.Name); length < 2 || length > 80 {
		return "Tên người nhận cần từ 2 đến 80 ký tự."
	}
	if !phonePattern.MatchString(input.Phone) {
		return "Số điện thoại cần 10 hoặc 11 chữ số và bắt đầu bằng 0."
	}
	if length := utf8.RuneCountInString(input.Address); length < 8 || length > 200 || strings.ContainsAny(input.Address, "\r\n") {
		return "Địa chỉ cần từ 8 đến 200 ký tự trên một dòng."
	}
	return ""
}

func (a *app) placeOrder(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Yêu cầu không hợp lệ. Vui lòng đặt mua từ trang sản phẩm.", http.StatusForbidden)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		http.Error(w, "Định dạng biểu mẫu không hợp lệ.", http.StatusUnsupportedMediaType)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 12<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Biểu mẫu quá lớn hoặc không hợp lệ.", http.StatusBadRequest)
		return
	}
	if r.PostFormValue("website") != "" {
		http.Error(w, "Yêu cầu không hợp lệ.", http.StatusBadRequest)
		return
	}
	quantity, _ := strconv.Atoi(r.PostFormValue("quantity"))
	input := OrderInput{
		ProductSlug: r.PostFormValue("product_slug"),
		Quantity:    quantity,
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Phone:       strings.TrimSpace(r.PostFormValue("phone")),
		Address:     strings.TrimSpace(r.PostFormValue("address")),
	}
	product, err := findProduct(r.Context(), a.db, input.ProductSlug)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("find order product", "error", err)
		http.Error(w, "Tạm thời không thể đặt mua. Vui lòng thử lại.", http.StatusServiceUnavailable)
		return
	}
	if message := validateOrder(input); message != "" {
		a.render(w, http.StatusUnprocessableEntity, a.order, pageData{Title: "Đặt " + product.Name, Product: product, Form: input, Error: message})
		return
	}
	id, err := createOrder(r.Context(), a.db, input)
	if err != nil {
		slog.Error("create order", "error", err)
		a.render(w, http.StatusServiceUnavailable, a.order, pageData{Title: "Đặt " + product.Name, Product: product, Form: input, Error: "Chưa lưu được đơn. Vui lòng thử lại sau."})
		return
	}
	slog.Info("demo order saved", "order_id", id, "product", product.Slug)
	http.Redirect(w, r, "/thank-you/"+id, http.StatusSeeOther)
}

func (a *app) showReceipt(w http.ResponseWriter, r *http.Request) {
	receipt, err := findReceipt(r.Context(), a.db, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("find receipt", "error", err)
		http.Error(w, "Tạm thời không tải được đơn.", http.StatusServiceUnavailable)
		return
	}
	a.render(w, http.StatusOK, a.receipt, pageData{Title: "Đã lưu đơn thử", Receipt: receipt})
}

func (a *app) showImage(w http.ResponseWriter, r *http.Request) {
	key, ok := productImageFiles[r.PathValue("name")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	image, err := a.storage.getImage(ctx, key)
	if err != nil {
		slog.Error("read product image", "image", r.PathValue("name"), "error", err)
		http.Error(w, "Không tải được ảnh sản phẩm.", http.StatusBadGateway)
		return
	}
	defer image.Close()
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if _, err := io.Copy(w, image); err != nil {
		slog.Error("stream product image", "image", r.PathValue("name"), "error", err)
	}
}

func (a *app) showStyles(w http.ResponseWriter, _ *http.Request) {
	content, err := appFiles.ReadFile("web/site.css")
	if err != nil {
		http.Error(w, "Styles unavailable.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(content)
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.db.PingContext(ctx); err != nil {
		slog.Error("database health", "error", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	err := a.storage.headImage(ctx, productImageFiles["an-xuan.webp"])
	if err != nil {
		slog.Error("storage health", "error", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "ok")
}
