package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
)

type Product struct {
	Slug        string
	Name        string
	Description string
	Note        string
	ImageFile   string
	PriceVND    int64
	SortOrder   int
}

type OrderInput struct {
	ProductSlug string
	Quantity    int
	Name        string
	Phone       string
	Address     string
}

type OrderReceipt struct {
	ID          string
	ProductName string
	Quantity    int
	TotalVND    int64
}

var seedProducts = []Product{
	{Slug: "an-xuan", Name: "Hộp quà An Xuân", Description: "Sắc hoa đỏ ấm áp cho một lời chúc bình an.", Note: "Mẫu quà Tết", ImageFile: "an-xuan.webp", PriceVND: 389000, SortOrder: 1},
	{Slug: "loc-xuan", Name: "Hộp quà Lộc Xuân", Description: "Sắc xanh và hoa đào cho ngày đầu năm thêm tươi mới.", Note: "Mẫu quà Tết", ImageFile: "loc-xuan.webp", PriceVND: 429000, SortOrder: 2},
	{Slug: "sum-vay", Name: "Hộp quà Sum Vầy", Description: "Một món quà nhỏ dành cho những cuộc gặp mặt đầu xuân.", Note: "Mẫu quà Tết", ImageFile: "sum-vay.webp", PriceVND: 459000, SortOrder: 3},
	{Slug: "doan-vien", Name: "Hộp quà Đoàn Viên", Description: "Ấm trà, bánh ngọt và không khí Tết trong một khung hình.", Note: "Mẫu quà Tết", ImageFile: "hero-wrap.webp", PriceVND: 349000, SortOrder: 4},
}

func migrateAndSeed(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS shop_products (
			slug TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL,
			note TEXT NOT NULL,
			image_file TEXT NOT NULL,
			price_vnd BIGINT NOT NULL CHECK (price_vnd > 0),
			sort_order INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS shop_orders (
			id TEXT PRIMARY KEY,
			product_slug TEXT NOT NULL REFERENCES shop_products(slug),
			quantity INTEGER NOT NULL CHECK (quantity BETWEEN 1 AND 10),
			unit_price_vnd BIGINT NOT NULL,
			total_vnd BIGINT NOT NULL,
			customer_name TEXT NOT NULL,
			phone TEXT NOT NULL,
			address TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS shop_orders_created_at_idx ON shop_orders (created_at DESC)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	for _, product := range seedProducts {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO shop_products (slug, name, description, note, image_file, price_vnd, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (slug) DO UPDATE SET
				name = EXCLUDED.name,
				description = EXCLUDED.description,
				note = EXCLUDED.note,
				image_file = EXCLUDED.image_file,
				price_vnd = EXCLUDED.price_vnd,
				sort_order = EXCLUDED.sort_order`,
			product.Slug, product.Name, product.Description, product.Note,
			product.ImageFile, product.PriceVND, product.SortOrder)
		if err != nil {
			return fmt.Errorf("seed %s: %w", product.Slug, err)
		}
	}
	return tx.Commit()
}

func listProducts(ctx context.Context, db *sql.DB) ([]Product, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT slug, name, description, note, image_file, price_vnd, sort_order
		FROM shop_products ORDER BY sort_order, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := make([]Product, 0, len(seedProducts))
	for rows.Next() {
		var product Product
		if err := rows.Scan(&product.Slug, &product.Name, &product.Description, &product.Note,
			&product.ImageFile, &product.PriceVND, &product.SortOrder); err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	return products, rows.Err()
}

func findProduct(ctx context.Context, db *sql.DB, slug string) (Product, error) {
	var product Product
	err := db.QueryRowContext(ctx, `
		SELECT slug, name, description, note, image_file, price_vnd, sort_order
		FROM shop_products WHERE slug = $1`, slug,
	).Scan(&product.Slug, &product.Name, &product.Description, &product.Note,
		&product.ImageFile, &product.PriceVND, &product.SortOrder)
	return product, err
}

func createOrder(ctx context.Context, db *sql.DB, input OrderInput) (string, error) {
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	id := hex.EncodeToString(randomBytes)
	err := db.QueryRowContext(ctx, `
		INSERT INTO shop_orders
			(id, product_slug, quantity, unit_price_vnd, total_vnd, customer_name, phone, address)
		SELECT $1::text, slug, $3::integer, price_vnd, price_vnd * $3::integer,
			$4::text, $5::text, $6::text
		FROM shop_products WHERE slug = $2::text
		RETURNING id`,
		id, input.ProductSlug, input.Quantity, input.Name, input.Phone, input.Address,
	).Scan(&id)
	return id, err
}

func findReceipt(ctx context.Context, db *sql.DB, id string) (OrderReceipt, error) {
	var receipt OrderReceipt
	err := db.QueryRowContext(ctx, `
		SELECT o.id, p.name, o.quantity, o.total_vnd
		FROM shop_orders o JOIN shop_products p ON p.slug = o.product_slug
		WHERE o.id = $1`, id,
	).Scan(&receipt.ID, &receipt.ProductName, &receipt.Quantity, &receipt.TotalVND)
	return receipt, err
}
