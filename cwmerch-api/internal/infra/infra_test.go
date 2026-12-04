package infra

import (
	"context"
	"errors"
	"testing"
	"time"

	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/woo"
)

func TestResolveSettingsOverEnv(t *testing.T) {
	sealer, err := secrets.New("0123456789abcdef0123456789abcdef0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil, sealer, Env{MediaStorage: "s3", S3: woo.S3{Bucket: "env-bucket", AccessKey: "env-ak", SecretKey: "env-sk", Region: "eu-west-3"},
		RedisURL: "redis://env:6379/0"})
	sealed, _ := sealer.Seal("db-sk")
	path := true
	e := s.resolve(Settings{AIDownloadStorage: "S3", S3: S3Settings{Bucket: "db-bucket", SecretKey: sealed, PathStyle: &path}})
	if e.S3.Bucket != "db-bucket" || e.Source["s3.bucket"] != "settings" {
		t.Fatalf("bucket: %q from %q", e.S3.Bucket, e.Source["s3.bucket"])
	}
	if e.S3.AccessKey != "env-ak" || e.Source["s3.accessKey"] != "env" {
		t.Fatalf("access key: %q from %q", e.S3.AccessKey, e.Source["s3.accessKey"])
	}
	if e.S3.SecretKey != "db-sk" || !e.S3.PathStyle || e.S3.Region != "eu-west-3" {
		t.Fatalf("secret %q pathStyle %v region %q", e.S3.SecretKey, e.S3.PathStyle, e.S3.Region)
	}
	if e.MediaStorage != "s3" || e.AIDownloadStorage != AIDownloadS3 || e.AIDownloadPrefix != DefaultAIDownloadPrefix {
		t.Fatalf("modes %q %q %q", e.MediaStorage, e.AIDownloadStorage, e.AIDownloadPrefix)
	}
	if e.RedisURL != "redis://env:6379/0" || e.RedisPrefix != "cwmerch:" || e.Source["redis.prefix"] != "default" {
		t.Fatalf("redis %q %q", e.RedisURL, e.RedisPrefix)
	}
}

func TestLocalLock(t *testing.T) {
	s := New(nil, nil, Env{})
	ctx := context.Background()
	l, err := s.Acquire(ctx, "job", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Acquire(ctx, "job", time.Minute); !errors.Is(err, ErrLocked) {
		t.Fatalf("second acquire: %v", err)
	}
	if _, err := s.LockWait(ctx, "job", time.Minute, 300*time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Fatalf("lock wait: %v", err)
	}
	l.Release()
	l.Release()
	release, err := s.LockWait(ctx, "job", time.Minute, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if ok, handled, _ := s.Allow(ctx, "k", 1, time.Minute); !ok || handled {
		t.Fatal("without Redis Allow must leave the limit to the caller")
	}
}

func TestMaskURL(t *testing.T) {
	if got := MaskURL("redis://user:secret@host:6379/0"); got != "redis://user:xxxxx@host:6379/0" {
		t.Fatal(got)
	}
}
