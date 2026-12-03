package woo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// AWS's documented example ("GET Object", Signature Version 4 for S3).
func TestSignV4AWSExample(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	req.Header.Set("X-Amz-Content-Sha256", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
	signV4(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1",
		time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, " +
		"Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("authorization\n got %s\nwant %s", got, want)
	}
}

func TestS3PutGetDeletePathStyle(t *testing.T) {
	objects := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=ak/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("<Error><Code>NoSuchKey</Code></Error>"))
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	c := &S3{Endpoint: srv.URL, Bucket: "shop", AccessKey: "ak", SecretKey: "sk", Prefix: "media/", PathStyle: true}
	ctx := t.Context()
	if err := c.Put(ctx, "abc.jpg", "image/jpeg", []byte("jpeg")); err != nil {
		t.Fatal(err)
	}
	if _, ok := objects["/shop/media/abc.jpg"]; !ok {
		t.Fatalf("stored at %v", objects)
	}
	b, err := c.Get(ctx, "abc.jpg")
	if err != nil || string(b) != "jpeg" {
		t.Fatalf("get %q %v", b, err)
	}
	if err := c.Delete(ctx, "abc.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, "abc.jpg"); err == nil || !strings.Contains(err.Error(), "404 NoSuchKey") {
		t.Fatalf("get after delete: %v", err)
	}
}
