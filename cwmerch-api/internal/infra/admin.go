package infra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"cwmerch-api/internal/woo"
)

// View is the administration's view: the stored values (secrets left out),
// the effective ones (secrets masked) and where each comes from.
type View struct {
	Settings        Settings          `json:"settings"`
	Secrets         map[string]string `json:"secrets"` // field -> settings | env | ""
	Effective       EffectiveView     `json:"effective"`
	Source          map[string]string `json:"source"`
	CanStoreSecrets bool              `json:"canStoreSecrets"`
}

// EffectiveView is Effective without secrets.
type EffectiveView struct {
	MediaStorage      string `json:"mediaStorage"`
	AIDownloadStorage string `json:"aiDownloadStorage"`
	S3Endpoint        string `json:"s3Endpoint"`
	S3Region          string `json:"s3Region"`
	S3Bucket          string `json:"s3Bucket"`
	S3AccessKey       string `json:"s3AccessKey"`
	S3Prefix          string `json:"s3Prefix"`
	S3PathStyle       bool   `json:"s3PathStyle"`
	S3Configured      bool   `json:"s3Configured"`
	AIDownloadPrefix  string `json:"aiDownloadPrefix"`
	RedisURL          string `json:"redisUrl"` // password masked
	RedisPrefix       string `json:"redisPrefix"`
	RedisConfigured   bool   `json:"redisConfigured"`
}

// Update is the administration's edit. A blank secret keeps the stored one;
// Clear lists the stored secrets to remove (s3.secretKey, redis.url).
type Update struct {
	Settings
	Clear []string `json:"clear,omitempty"`
}

// View reads the settings for the administration.
func (s *Service) View(ctx context.Context) View {
	st := s.load(ctx)
	e := s.resolve(st)
	secretsFrom := map[string]string{"s3.secretKey": "", "redis.url": ""}
	for k := range secretsFrom {
		if src := e.Source[k]; src != "default" {
			secretsFrom[k] = src
		}
	}
	shown := st
	shown.S3.SecretKey, shown.Redis.URL = "", ""
	return View{
		Settings: shown, Secrets: secretsFrom, Source: e.Source, CanStoreSecrets: s.sealer.Configured(),
		Effective: EffectiveView{
			MediaStorage: e.MediaStorage, AIDownloadStorage: e.AIDownloadStorage,
			S3Endpoint: e.S3.Endpoint, S3Region: e.S3.Region, S3Bucket: e.S3.Bucket, S3AccessKey: e.S3.AccessKey,
			S3Prefix: e.S3.Prefix, S3PathStyle: e.S3.PathStyle, S3Configured: e.S3.Configured(), AIDownloadPrefix: e.AIDownloadPrefix,
			RedisURL: MaskURL(e.RedisURL), RedisPrefix: e.RedisPrefix, RedisConfigured: e.RedisURL != "",
		},
	}
}

func refuse(code, msg string) error { return &woo.Error{Status: 400, Code: code, Message: msg} }

// Save applies an edit.
func (s *Service) Save(ctx context.Context, u Update, by uint64) (View, error) {
	st := s.load(ctx)
	in := u.Settings
	switch m := strings.ToLower(strings.TrimSpace(in.MediaStorage)); m {
	case "", woo.StorageDB, woo.StorageS3:
		st.MediaStorage = m
	default:
		return View{}, refuse("errors.invalidStorage", "Media storage must be db or s3")
	}
	switch m := strings.ToLower(strings.TrimSpace(in.AIDownloadStorage)); m {
	case "", AIDownloadDisk, AIDownloadS3:
		st.AIDownloadStorage = m
	default:
		return View{}, refuse("errors.invalidStorage", "AI downloads storage must be disk or s3")
	}
	st.S3.Endpoint = strings.TrimSpace(in.S3.Endpoint)
	st.S3.Region = strings.TrimSpace(in.S3.Region)
	st.S3.Bucket = strings.TrimSpace(in.S3.Bucket)
	st.S3.AccessKey = strings.TrimSpace(in.S3.AccessKey)
	st.S3.Prefix = strings.TrimSpace(in.S3.Prefix)
	st.S3.AIDownloadPrefix = strings.TrimSpace(in.S3.AIDownloadPrefix)
	st.S3.PathStyle = in.S3.PathStyle
	st.Redis.Prefix = strings.TrimSpace(in.Redis.Prefix)
	seal := func(v string) (string, error) {
		sealed, err := s.sealer.Seal(v)
		if err != nil {
			return "", refuse("errors.secretKeyMissing", "Set CWMERCH_SECRET_KEY on the API to store secrets")
		}
		return sealed, nil
	}
	if v := strings.TrimSpace(in.S3.SecretKey); v != "" {
		sealed, err := seal(v)
		if err != nil {
			return View{}, err
		}
		st.S3.SecretKey = sealed
	}
	if v := strings.TrimSpace(in.Redis.URL); v != "" {
		if _, err := redis.ParseURL(v); err != nil {
			return View{}, refuse("errors.invalidRedisUrl", "Invalid Redis URL (redis://user:password@host:6379/0 or rediss://...)")
		}
		sealed, err := seal(v)
		if err != nil {
			return View{}, err
		}
		st.Redis.URL = sealed
	}
	for _, c := range u.Clear {
		switch c {
		case "s3.secretKey":
			st.S3.SecretKey = ""
		case "redis.url":
			st.Redis.URL = ""
		}
	}
	if err := s.woo.SaveSetting(ctx, settingName, st, by); err != nil {
		return View{}, err
	}
	s.forget()
	return s.View(ctx), nil
}

// TestS3 writes, reads and deletes an object with the effective settings.
func (s *Service) TestS3(ctx context.Context) error {
	c := s.Current(ctx).S3
	if !c.Configured() {
		return refuse("errors.s3NotConfigured", "S3 storage is not configured")
	}
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	key := "cwmerch-test-" + hex.EncodeToString(buf)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := c.Put(ctx, key, "text/plain", []byte("cwmerch")); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if _, err := c.Get(ctx, key); err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if err := c.Delete(ctx, key); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

// TestRedis pings Redis with the effective settings.
func (s *Service) TestRedis(ctx context.Context) error {
	c, _ := s.redis(ctx)
	if c == nil {
		return refuse("errors.redisNotConfigured", "Redis is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.Ping(ctx).Err()
}
