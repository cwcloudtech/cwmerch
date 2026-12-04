// Package infra holds what lets several instances of the API run side by side
// behind a load balancer: the S3 bucket (media files, AI downloads) and an
// optional Redis (shared locks and rate limits). Each value comes from the
// shop's "infrastructure" setting, stored in the database, else from the
// environment: the database wins, field by field.
package infra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"cwmerch-api/internal/aidownload"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/woo"
)

const settingName = "infrastructure"

// Storage modes.
const (
	AIDownloadDisk = "disk"
	AIDownloadS3   = "s3"
)

// DefaultAIDownloadPrefix is where the AI downloads go in the bucket.
const DefaultAIDownloadPrefix = "cwmerch/ai-downloads/"

// Settings is the stored "infrastructure" setting; an empty field falls back
// to the environment. Secrets are sealed (CWMERCH_SECRET_KEY).
type Settings struct {
	MediaStorage      string        `json:"mediaStorage,omitempty"`      // db | s3
	AIDownloadStorage string        `json:"aiDownloadStorage,omitempty"` // disk | s3
	S3                S3Settings    `json:"s3"`
	Redis             RedisSettings `json:"redis"`
}

// S3Settings is the bucket (media files and, as an option, AI downloads).
type S3Settings struct {
	Endpoint         string `json:"endpoint,omitempty"`
	Region           string `json:"region,omitempty"`
	Bucket           string `json:"bucket,omitempty"`
	AccessKey        string `json:"accessKey,omitempty"`
	SecretKey        string `json:"secretKey,omitempty"` // sealed
	Prefix           string `json:"prefix,omitempty"`
	PathStyle        *bool  `json:"pathStyle,omitempty"`
	AIDownloadPrefix string `json:"aiDownloadPrefix,omitempty"`
}

// RedisSettings is the optional Redis shared by the instances.
type RedisSettings struct {
	URL    string `json:"url,omitempty"` // sealed: it may carry a password
	Prefix string `json:"prefix,omitempty"`
}

// Env is the environment fallback.
type Env struct {
	MediaStorage      string
	AIDownloadStorage string
	S3                woo.S3
	AIDownloadPrefix  string
	RedisURL          string
	RedisPrefix       string
}

// Effective is the resolved configuration.
type Effective struct {
	MediaStorage      string
	AIDownloadStorage string
	S3                *woo.S3
	AIDownloadPrefix  string
	RedisURL          string
	RedisPrefix       string
	// Source tells, per field, where the value comes from: settings, env or
	// default.
	Source map[string]string
}

// Service resolves the configuration (cached a few seconds, so that the other
// instances follow an edit) and gives the shared primitives.
type Service struct {
	woo    *woo.Store
	sealer *secrets.Sealer
	env    Env

	mu       sync.Mutex
	cached   *Effective
	cachedAt time.Time
	client   *redis.Client
	clientOf string

	locals map[string]bool // the locks taken without Redis (this process)
}

// cacheFor is how long a resolved configuration is reused.
const cacheFor = 10 * time.Second

// New builds the service.
func New(w *woo.Store, sealer *secrets.Sealer, env Env) *Service {
	return &Service{woo: w, sealer: sealer, env: env, locals: map[string]bool{}}
}

func (s *Service) load(ctx context.Context) Settings {
	var st Settings
	if s.woo != nil {
		_, _, _ = s.woo.Setting(ctx, settingName, &st)
	}
	return st
}

func (s *Service) open(sealed string) string {
	if sealed == "" {
		return ""
	}
	plain, err := s.sealer.Open(sealed)
	if err != nil {
		slog.Warn("infrastructure secret cannot be opened", "error", err)
		return ""
	}
	return plain
}

// pick returns the stored value when set, else the environment's, else def,
// and records where it came from.
func pick(src map[string]string, field, stored, env, def string) string {
	switch {
	case strings.TrimSpace(stored) != "":
		src[field] = "settings"
		return strings.TrimSpace(stored)
	case strings.TrimSpace(env) != "":
		src[field] = "env"
		return strings.TrimSpace(env)
	}
	src[field] = "default"
	return def
}

func (s *Service) resolve(st Settings) *Effective {
	src := map[string]string{}
	e := &Effective{Source: src}
	e.MediaStorage = strings.ToLower(pick(src, "mediaStorage", st.MediaStorage, s.env.MediaStorage, woo.StorageDB))
	e.AIDownloadStorage = strings.ToLower(pick(src, "aiDownloadStorage", st.AIDownloadStorage, s.env.AIDownloadStorage, AIDownloadDisk))
	c := &woo.S3{
		Endpoint:  pick(src, "s3.endpoint", st.S3.Endpoint, s.env.S3.Endpoint, ""),
		Region:    pick(src, "s3.region", st.S3.Region, s.env.S3.Region, "us-east-1"),
		Bucket:    pick(src, "s3.bucket", st.S3.Bucket, s.env.S3.Bucket, ""),
		AccessKey: pick(src, "s3.accessKey", st.S3.AccessKey, s.env.S3.AccessKey, ""),
		SecretKey: pick(src, "s3.secretKey", s.open(st.S3.SecretKey), s.env.S3.SecretKey, ""),
		Prefix:    pick(src, "s3.prefix", st.S3.Prefix, s.env.S3.Prefix, "cwmerch/media/"),
		PathStyle: s.env.S3.PathStyle,
	}
	src["s3.pathStyle"] = "env"
	if st.S3.PathStyle != nil {
		c.PathStyle, src["s3.pathStyle"] = *st.S3.PathStyle, "settings"
	}
	e.S3 = c
	e.AIDownloadPrefix = pick(src, "s3.aiDownloadPrefix", st.S3.AIDownloadPrefix, s.env.AIDownloadPrefix, DefaultAIDownloadPrefix)
	e.RedisURL = pick(src, "redis.url", s.open(st.Redis.URL), s.env.RedisURL, "")
	e.RedisPrefix = pick(src, "redis.prefix", st.Redis.Prefix, s.env.RedisPrefix, "cwmerch:")
	return e
}

// Current is the effective configuration.
func (s *Service) Current(ctx context.Context) *Effective {
	s.mu.Lock()
	if s.cached != nil && time.Since(s.cachedAt) < cacheFor {
		e := s.cached
		s.mu.Unlock()
		return e
	}
	s.mu.Unlock()
	e := s.resolve(s.load(ctx))
	s.mu.Lock()
	s.cached, s.cachedAt = e, time.Now()
	s.mu.Unlock()
	return e
}

func (s *Service) forget() {
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
}

// Media is woo.Store.Resolve: where new media files go and the bucket.
func (s *Service) Media(ctx context.Context) (string, *woo.S3) {
	e := s.Current(ctx)
	return e.MediaStorage, e.S3
}

// AIDownloads is aidownload.Store.Remote: the bucket when the AI downloads
// are stored on S3 (and it is configured), else nil (the disk).
func (s *Service) AIDownloads(ctx context.Context) aidownload.Remote {
	e := s.Current(ctx)
	if e.AIDownloadStorage != AIDownloadS3 || !e.S3.Configured() {
		return nil
	}
	return remote{e.S3.WithPrefix(e.AIDownloadPrefix)}
}

type remote struct{ c *woo.S3 }

func (r remote) Put(ctx context.Context, key, ct string, data []byte) error {
	return r.c.Put(ctx, key, ct, data)
}
func (r remote) Get(ctx context.Context, key string) ([]byte, error) { return r.c.Get(ctx, key) }
func (r remote) Delete(ctx context.Context, key string) error       { return r.c.Delete(ctx, key) }
func (r remote) List(ctx context.Context, prefix string) ([]aidownload.RemoteObject, error) {
	objects, err := r.c.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	out := make([]aidownload.RemoteObject, 0, len(objects))
	for _, o := range objects {
		out = append(out, aidownload.RemoteObject{Key: o.Key, Modified: o.Modified})
	}
	return out, nil
}

// redis is the shared client, nil without Redis (or with an invalid URL).
func (s *Service) redis(ctx context.Context) (*redis.Client, string) {
	e := s.Current(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.RedisURL == "" {
		if s.client != nil {
			_ = s.client.Close()
			s.client, s.clientOf = nil, ""
		}
		return nil, ""
	}
	if s.client != nil && s.clientOf == e.RedisURL {
		return s.client, e.RedisPrefix
	}
	opts, err := redis.ParseURL(e.RedisURL)
	if err != nil {
		slog.Warn("invalid Redis URL: running without Redis", "error", err)
		return nil, ""
	}
	if s.client != nil {
		_ = s.client.Close()
	}
	s.client, s.clientOf = redis.NewClient(opts), e.RedisURL
	return s.client, e.RedisPrefix
}

// HasRedis reports a configured Redis.
func (s *Service) HasRedis(ctx context.Context) bool {
	c, _ := s.redis(ctx)
	return c != nil
}

// MaskURL hides a URL's password.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, ok := u.User.Password(); ok {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}

// ErrLocked: another instance (or this one) holds the lock.
var ErrLocked = errors.New("infra: locked")

// Lease is a held lock.
type Lease struct {
	once    sync.Once
	release func()
}

// Release frees the lock (safe to call twice).
func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.release != nil {
			l.release()
		}
	})
}

// ReleaseWhen releases the lock once done() reports true (polled every two
// seconds): for a background job whose end the caller can only observe.
func (l *Lease) ReleaseWhen(done func() bool) {
	if l == nil {
		return
	}
	go func() {
		for !done() {
			time.Sleep(2 * time.Second)
		}
		l.Release()
	}()
}

func randomToken() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

var releaseScript = redis.NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("del", KEYS[1]) end return 0`)
var renewScript = redis.NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("pexpire", KEYS[1], ARGV[2]) end return 0`)

// Acquire takes the named lock: in Redis when configured (renewed while held,
// so a crashed instance frees it after ttl), else in this process.
func (s *Service) Acquire(ctx context.Context, name string, ttl time.Duration) (*Lease, error) {
	if ttl <= 0 {
		ttl = time.Minute
	}
	if c, prefix := s.redis(ctx); c != nil {
		key := prefix + "lock:" + name
		token := randomToken()
		ok, err := c.SetNX(ctx, key, token, ttl).Result()
		if err == nil {
			if !ok {
				return nil, ErrLocked
			}
			stop := make(chan struct{})
			go func() {
				t := time.NewTicker(ttl / 3)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case <-t.C:
						_ = renewScript.Run(context.Background(), c, []string{key}, token, ttl.Milliseconds()).Err()
					}
				}
			}()
			return &Lease{release: func() {
				close(stop)
				_ = releaseScript.Run(context.Background(), c, []string{key}, token).Err()
			}}, nil
		}
		slog.Warn("Redis lock unavailable: locking this instance only", "lock", name, "error", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locals[name] {
		return nil, ErrLocked
	}
	s.locals[name] = true
	return &Lease{release: func() {
		s.mu.Lock()
		delete(s.locals, name)
		s.mu.Unlock()
	}}, nil
}

// LockWait is Acquire, retried until wait has passed.
func (s *Service) LockWait(ctx context.Context, name string, ttl, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		l, err := s.Acquire(ctx, name, ttl)
		if err == nil {
			return l.Release, nil
		}
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Allow counts a hit on key in Redis (fixed window): handled is false without
// Redis (or when it fails), then the caller applies its own limit.
func (s *Service) Allow(ctx context.Context, key string, max int, window time.Duration) (allowed, handled bool, retry time.Duration) {
	c, prefix := s.redis(ctx)
	if c == nil || window <= 0 {
		return true, false, 0
	}
	slot := time.Now().UnixNano() / int64(window)
	k := fmt.Sprintf("%srate:%s:%d", prefix, key, slot)
	n, err := c.Incr(ctx, k).Result()
	if err != nil {
		slog.Warn("Redis rate limit unavailable: limiting per instance", "error", err)
		return true, false, 0
	}
	if n == 1 {
		_ = c.Expire(ctx, k, window).Err()
	}
	if n > int64(max) {
		end := time.Unix(0, (slot+1)*int64(window))
		return false, true, time.Until(end)
	}
	return true, true, 0
}
