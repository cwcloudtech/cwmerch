// Package infra holds what lets several instances of the API run side by side
// behind a load balancer: the S3 bucket (media files, AI downloads), from the
// shop's "infrastructure" setting stored in the database, else from the
// environment (the database wins, field by field), and the locks and rate
// limits the instances share, kept in the database too (cwmerch_locks,
// cwmerch_rate_limits): no other dependency.
package infra

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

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
	MediaStorage      string     `json:"mediaStorage,omitempty"`      // db | s3
	AIDownloadStorage string     `json:"aiDownloadStorage,omitempty"` // disk | s3
	S3                S3Settings `json:"s3"`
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

// Env is the environment fallback.
type Env struct {
	MediaStorage      string
	AIDownloadStorage string
	S3                woo.S3
	AIDownloadPrefix  string
}

// Effective is the resolved configuration.
type Effective struct {
	MediaStorage      string
	AIDownloadStorage string
	S3                *woo.S3
	AIDownloadPrefix  string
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

	locals map[string]bool // the locks taken in this process (no database)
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
func (r remote) Delete(ctx context.Context, key string) error        { return r.c.Delete(ctx, key) }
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
