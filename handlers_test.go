package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateOrder(t *testing.T) {
	valid := OrderInput{Quantity: 2, Name: "Nguyễn An", Phone: "0900000000", Address: "12 Đường Hoa, Quận 1"}
	if got := validateOrder(valid); got != "" {
		t.Fatalf("valid order rejected: %s", got)
	}
	invalid := valid
	invalid.Quantity = 11
	if got := validateOrder(invalid); got == "" {
		t.Fatal("quantity above limit was accepted")
	}
	invalid = valid
	invalid.Phone = "not-a-phone"
	if got := validateOrder(invalid); got == "" {
		t.Fatal("invalid phone was accepted")
	}
}

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "https://go-tet-2027.demo.yopaz.dev/orders", nil)
	r.Header.Set("Origin", "https://go-tet-2027.demo.yopaz.dev")
	if !sameOrigin(r) {
		t.Fatal("same-origin form was rejected")
	}
	r.Header.Set("Origin", "https://other.example")
	if sameOrigin(r) {
		t.Fatal("cross-origin form was accepted")
	}
}

func TestFormatMoney(t *testing.T) {
	if got := formatMoney(389000); got != "389.000 ₫" {
		t.Fatalf("unexpected money format: %q", got)
	}
}

func TestPageTemplatesRender(t *testing.T) {
	shop, err := newApp(nil, nil)
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}
	cases := []struct {
		name string
		view string
		want string
	}{
		{"home", "home", "Hộp quà An Xuân"},
		{"order", "order", "Lưu đơn thử"},
		{"receipt", "receipt", "Đơn thử đã được lưu"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			data := pageData{Title: "Thử nghiệm", Products: seedProducts, Product: seedProducts[0], Receipt: OrderReceipt{ID: "sample", ProductName: seedProducts[0].Name, Quantity: 1, TotalVND: seedProducts[0].PriceVND}}
			switch testCase.view {
			case "home":
				shop.render(response, 200, shop.home, data)
			case "order":
				shop.render(response, 200, shop.order, data)
			case "receipt":
				shop.render(response, 200, shop.receipt, data)
			}
			if !strings.Contains(response.Body.String(), testCase.want) {
				t.Fatalf("rendered page is missing %q", testCase.want)
			}
		})
	}
}
