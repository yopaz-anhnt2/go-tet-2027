package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type objectStore struct {
	client    *http.Client
	endpoint  string
	region    string
	bucket    string
	accessKey string
	secretKey string
}

var productImageFiles = map[string]string{
	"an-xuan.webp":   "products/an-xuan.webp",
	"loc-xuan.webp":  "products/loc-xuan.webp",
	"sum-vay.webp":   "products/sum-vay.webp",
	"hero-wrap.webp": "products/hero-wrap.webp",
}

func newStorageClient(_ context.Context, config appConfig) (*objectStore, error) {
	endpoint, err := url.Parse(config.s3Endpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, fmt.Errorf("invalid S3 endpoint")
	}
	return &objectStore{
		client:    &http.Client{Timeout: 15 * time.Second},
		endpoint:  strings.TrimRight(endpoint.String(), "/"),
		region:    config.s3Region,
		bucket:    config.s3Bucket,
		accessKey: os.Getenv("AWS_ACCESS_KEY_ID"),
		secretKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
	}, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacDigest(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

func (store *objectStore) sign(request *http.Request, payload []byte) {
	now := time.Now().UTC()
	date := now.Format("20060102")
	amzDate := now.Format("20060102T150405Z")
	payloadHash := sha256Hex(payload)
	request.Header.Set("X-Amz-Date", amzDate)
	request.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders := "host:" + strings.ToLower(request.URL.Host) + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		request.Method, request.URL.EscapedPath(), "", canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	scope := date + "/" + store.region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))
	key := hmacDigest([]byte("AWS4"+store.secretKey), date)
	key = hmacDigest(key, store.region)
	key = hmacDigest(key, "s3")
	key = hmacDigest(key, "aws4_request")
	signature := hex.EncodeToString(hmacDigest(key, stringToSign))
	request.Header.Set("Authorization",
		"AWS4-HMAC-SHA256 Credential="+store.accessKey+"/"+scope+
			", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func (store *objectStore) request(ctx context.Context, method, key string, payload []byte) (*http.Response, error) {
	target := store.endpoint + "/" + store.bucket + "/" + key
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPut {
		request.Header.Set("Content-Type", "image/webp")
	}
	store.sign(request, payload)
	response, err := store.client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		response.Body.Close()
		return nil, fmt.Errorf("S3 %s returned HTTP %d", method, response.StatusCode)
	}
	return response, nil
}

func (store *objectStore) putImage(ctx context.Context, key string, data []byte) error {
	response, err := store.request(ctx, http.MethodPut, key, data)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func (store *objectStore) getImage(ctx context.Context, key string) (io.ReadCloser, error) {
	response, err := store.request(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

func (store *objectStore) headImage(ctx context.Context, key string) error {
	response, err := store.request(ctx, http.MethodHead, key, nil)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func seedImages(ctx context.Context, store *objectStore) error {
	for imageFile, objectKey := range productImageFiles {
		data, err := appFiles.ReadFile("assets/" + imageFile)
		if err != nil {
			return fmt.Errorf("read %s: %w", imageFile, err)
		}
		if err := store.putImage(ctx, objectKey, data); err != nil {
			return fmt.Errorf("upload %s: %w", imageFile, err)
		}
	}
	return nil
}
