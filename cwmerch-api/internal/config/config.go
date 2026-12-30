// Package config reads cwmerch's configuration from the environment.
package config

import (
	"encoding/json"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/utils"
)

type Config struct {
	Port       string
	MaxWorkers int

	// MySQL/MariaDB shared with WordPress/WooCommerce.
	// DBType is "mysql" or "postgres" (normalized from DB_TYPE).
	DBType                                               string
	DBHost, DBPort, DBUser, DBPassword, DBName, DBPrefix string
	DBSSLMode                                            string
	DBPoolSize                                           int

	JWTSecret          string
	CorsEnabled        bool
	CorsAllowedOrigins []string
	Version            string
	ManifestPath       string
	OtelEndpoint       string
	OtelProto          string
	MaxImageSize       int64
	MaxUploadSize      int64
	// MaxModelSize is a 3D model's limit (.glb, CWMERCH_MAX_MODEL_SIZE).
	MaxModelSize int64
	// ShopifyAPIVersion is the Shopify Admin API version the importer asks for.
	ShopifyAPIVersion string
	APIBaseURL        string
	UIBaseURL         string
	// ShopURL is the storefront's public URL (permalinks, canonical links);
	// defaults to UIBaseURL.
	ShopURL string
	// UploadsDir/UploadsURL: wp-content/uploads (a volume shared with
	// WordPress when it runs alongside), served at /v1/media when no URL is given.
	UploadsDir string
	UploadsURL string
	// WordPressURL is the former WordPress (CWMERCH_WORDPRESS_URL), where the
	// images not copied into cwmerch yet are served from and re-imported from.
	// Empty: WordPress' siteurl option, when it isn't cwmerch's own address.
	WordPressURL string
	// MediaStorage (CWMERCH_MEDIA_STORAGE): db (default) or s3, where new
	// media files' bytes go; never a filesystem (cwmerch is stateless).
	MediaStorage string
	S3Endpoint   string
	S3Region     string
	S3Bucket     string
	S3AccessKey  string
	S3SecretKey  string
	S3Prefix     string
	S3PathStyle  bool
	// AIDownloadStorage (CWMERCH_AI_DOWNLOAD_STORAGE): disk (default) or s3,
	// where the AI assistant's generated files go (s3: any instance serves
	// them); AIDownloadPrefix (CWMERCH_S3_AI_DOWNLOAD_PREFIX) in the bucket.
	AIDownloadStorage string
	AIDownloadPrefix  string
	// PasswordHash is "bcrypt" (WordPress >= 6.8) or "phpass" (older WordPress).
	PasswordHash string
	// APIOnly: no storefront/back-office routes, cwmerch only as an AI
	// agent (+ API keys, MFA, accounting exports) next to WooCommerce.
	APIOnly bool

	OIDCGoogleClientID       string
	OIDCGoogleClientSecret   string
	OIDCGithubClientID       string
	OIDCGithubClientSecret   string
	OIDCKeycloakBaseURL      string
	OIDCKeycloakClientID     string
	OIDCKeycloakClientSecret string
	OIDCKeycloakGroups       []string

	CWCloudAPIURL        string
	CWCloudAPIKey        string
	CWCloudContactFormID string
	EmailFrom            string
	// SMTP server, used when no CWCloud key is set (the shop settings win)
	SMTPHost, SMTPUsername, SMTPPassword, SMTPSecurity, SMTPFrom string
	SMTPPort                                                     int
	// Brevo and SendGrid, by priority after CWCloud and before SMTP
	BrevoAPIKey, BrevoAPIURL, SendgridAPIKey, SendgridAPIURL string
	ConfirmationEmailTTL                                     time.Duration
	ActivationMode                                           string
	DiscordToken                                             string
	// SlackToken is the T.../B.../... of a Slack incoming webhook, independent of
	// Discord: with both, each notice goes to both. Same way to disable it.
	SlackToken  string
	IPInfoToken string
	// Visitor chatbot rate limit: at most VisitorChatMaxPrompts prompts per IP per
	// VisitorChatWindow (shop managers and administrators aren't limited).
	VisitorChatMaxPrompts int
	VisitorChatWindow     time.Duration

	AIDownloadDir      string
	AIDownloadTTL      time.Duration
	AIDownloadMaxBytes int64
	AIDownloadSweep    time.Duration
	// AIToolKeyTTL is how long the assistant's per-prompt ai-agent-* API key
	// lives at most (it is deleted as soon as the answer is done).
	AIToolKeyTTL time.Duration
	// SecretKey seals payment providers' credentials (base64 32 bytes).
	SecretKey string

	// Root administrator kept by a background check (all three or nothing).
	RootUsername, RootEmail, RootPassword string
	RootUserCheck                         string
}

func envInt(name string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func envInt64(name string, def int64) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(name)), 10, 64)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func envDuration(name string, def time.Duration) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name)))
	if err != nil || d <= 0 {
		return def
	}
	return d
}

func Load() Config {
	activation := utils.GetEnv("CWMERCH_ACTIVATION_MODE", models.ActivationModeAuto)
	if !models.IsValidActivationMode(activation) {
		activation = models.ActivationModeAuto
	}
	manifest := utils.GetEnv("CWMERCH_MANIFEST_PATH", "manifest.json")
	ui := utils.GetBaseUrlFromEnvWithFallback("CWMERCH_UI_URL", "http://localhost:3000")
	api := utils.GetBaseUrlFromEnvWithFallback("CWMERCH_API_URL", "http://localhost:8080")
	uploadsDir := os.Getenv("CWMERCH_UPLOADS_DIR")
	uploadsURL := strings.TrimRight(os.Getenv("CWMERCH_UPLOADS_URL"), "/")
	if uploadsURL == "" && uploadsDir != "" {
		uploadsURL = api + "/v1/media"
	}
	dbType, err := db.NormalizeType(firstEnv("mysql", "DB_TYPE"))
	if err != nil {
		slog.Warn("unknown DB_TYPE, using mysql", "type", os.Getenv("DB_TYPE"))
		dbType = db.MySQL
	}
	return Config{
		Port:                     utils.GetEnv("PORT", "8080"),
		MaxWorkers:               envInt("MAX_WORKERS", 5),
		DBType:                   dbType,
		DBHost:                   firstEnv("localhost", "DB_HOST", "MYSQL_HOST"),
		DBPort:                   firstEnv(db.DefaultPort(dbType), "DB_PORT", "MYSQL_PORT"),
		DBUser:                   firstEnv("wordpress", "DB_USER", "MYSQL_USER"),
		DBPassword:               firstEnv("", "DB_PASSWORD", "MYSQL_PASSWORD"),
		DBName:                   firstEnv("wordpress", "DB_NAME", "MYSQL_DATABASE"),
		DBPrefix:                 firstEnv("wp_", "DB_TABLE_PREFIX", "WP_TABLE_PREFIX"),
		DBPoolSize:               envInt("DB_POOL_SIZE", envInt("MYSQL_POOL_SIZE", 10)),
		DBSSLMode:                firstEnv("disable", "DB_SSLMODE"),
		JWTSecret:                os.Getenv("JWT_SECRET"),
		CorsEnabled:              utils.IsTrue(os.Getenv("CWMERCH_CORS_ENABLED")),
		CorsAllowedOrigins:       strings.Split(utils.GetEnv("CWMERCH_CORS_ALLOWED_ORIGINS", "*"), ","),
		Version:                  versionFromManifest(manifest, utils.GetEnv("APP_VERSION", "1.0.0")),
		ManifestPath:             manifest,
		OtelEndpoint:             os.Getenv("CWMERCH_OTEL_ENDPOINT"),
		OtelProto:                utils.GetEnv("CWMERCH_OTEL_PROTO", "otlp/grpc"),
		MaxImageSize:             envInt64("CWMERCH_MAX_IMAGE_SIZE", 2<<20),
		MaxUploadSize:            envInt64("CWMERCH_MAX_UPLOAD_SIZE", 10<<20),
		MaxModelSize:             envInt64("CWMERCH_MAX_MODEL_SIZE", 50<<20),
		ShopifyAPIVersion:        utils.GetEnv("CWMERCH_SHOPIFY_API_VERSION", "2026-10"),
		APIBaseURL:               api,
		UIBaseURL:                ui,
		ShopURL:                  utils.GetBaseUrlFromEnvWithFallback("CWMERCH_SHOP_URL", ui),
		UploadsDir:               uploadsDir,
		UploadsURL:               uploadsURL,
		WordPressURL:             strings.TrimRight(utils.GetEnv("CWMERCH_WORDPRESS_URL", ""), "/"),
		MediaStorage:             strings.ToLower(strings.TrimSpace(utils.GetEnv("CWMERCH_MEDIA_STORAGE", "db"))),
		S3Endpoint:               utils.GetEnv("CWMERCH_S3_ENDPOINT", ""),
		S3Region:                 utils.GetEnv("CWMERCH_S3_REGION", "us-east-1"),
		S3Bucket:                 utils.GetEnv("CWMERCH_S3_BUCKET", ""),
		S3AccessKey:              utils.GetEnv("CWMERCH_S3_ACCESS_KEY", ""),
		S3SecretKey:              utils.GetEnv("CWMERCH_S3_SECRET_KEY", ""),
		S3Prefix:                 utils.GetEnv("CWMERCH_S3_PREFIX", "cwmerch/media/"),
		S3PathStyle:              utils.IsTrue(utils.GetEnv("CWMERCH_S3_PATH_STYLE", "false")),
		AIDownloadStorage:        strings.ToLower(strings.TrimSpace(utils.GetEnv("CWMERCH_AI_DOWNLOAD_STORAGE", ""))),
		AIDownloadPrefix:         utils.GetEnv("CWMERCH_S3_AI_DOWNLOAD_PREFIX", ""),
		PasswordHash:             utils.GetEnv("CWMERCH_PASSWORD_HASH", "bcrypt"),
		APIOnly:                  utils.IsTrue(os.Getenv("CWMERCH_API_ONLY")),
		OIDCGoogleClientID:       os.Getenv("CWMERCH_OIDC_GOOGLE_CLIENT_ID"),
		OIDCGoogleClientSecret:   os.Getenv("CWMERCH_OIDC_GOOGLE_CLIENT_SECRET"),
		OIDCGithubClientID:       os.Getenv("CWMERCH_OIDC_GITHUB_CLIENT_ID"),
		OIDCGithubClientSecret:   os.Getenv("CWMERCH_OIDC_GITHUB_CLIENT_SECRET"),
		OIDCKeycloakBaseURL:      utils.GetBaseUrlFromEnv("CWMERCH_OIDC_KEYCLOAK_BASE_URL"),
		OIDCKeycloakClientID:     os.Getenv("CWMERCH_OIDC_KEYCLOAK_CLIENT_ID"),
		OIDCKeycloakClientSecret: os.Getenv("CWMERCH_OIDC_KEYCLOAK_CLIENT_SECRET"),
		OIDCKeycloakGroups:       utils.SplitList(os.Getenv("CWMERCH_OIDC_KEYCLOAK_GROUPS")),
		CWCloudAPIURL:            utils.GetBaseUrlFromEnvWithFallback("CWCLOUD_API_URL", "https://api.cwcloud.tech"),
		CWCloudAPIKey:            os.Getenv("CWCLOUD_API_KEY"),
		CWCloudContactFormID:     os.Getenv("CWCLOUD_CONTACT_FORM_ID"),
		EmailFrom:                utils.GetEnv("CWMERCH_MAIL_FROM", "noreply@cwcloud.tech"),
		SMTPHost:                 utils.GetEnv("CWMERCH_SMTP_HOST", ""),
		SMTPPort:                 envInt("CWMERCH_SMTP_PORT", 0),
		SMTPUsername:             utils.GetEnv("CWMERCH_SMTP_USERNAME", ""),
		SMTPPassword:             utils.GetEnv("CWMERCH_SMTP_PASSWORD", ""),
		SMTPSecurity:             strings.ToLower(utils.GetEnv("CWMERCH_SMTP_SECURITY", "starttls")),
		SMTPFrom:                 utils.GetEnv("CWMERCH_SMTP_FROM", ""),
		BrevoAPIKey:              utils.GetEnv("CWMERCH_BREVO_API_KEY", ""),
		BrevoAPIURL:              utils.GetEnv("CWMERCH_BREVO_API_URL", "https://api.brevo.com/v3"),
		SendgridAPIKey:           utils.GetEnv("CWMERCH_SENDGRID_API_KEY", ""),
		SendgridAPIURL:           utils.GetEnv("CWMERCH_SENDGRID_API_URL", "https://api.sendgrid.com/v3"),
		ConfirmationEmailTTL:     time.Duration(envInt("CWMERCH_CONFIRMATION_EMAIL_EXPIRATION", 24)) * time.Hour,
		ActivationMode:           activation,
		DiscordToken:             os.Getenv("DISCORD_TOKEN"),
		SlackToken:               os.Getenv("SLACK_TOKEN"),
		IPInfoToken:              os.Getenv("CWMERCH_IPINFO_TOKEN"),
		VisitorChatMaxPrompts:    int(envInt64("CWMERCH_VISITOR_CHAT_MAX_PROMPTS", 1)),
		VisitorChatWindow:        envDuration("CWMERCH_VISITOR_CHAT_WINDOW", 10*time.Minute),
		AIDownloadDir:            utils.GetEnv("CWMERCH_AI_DOWNLOAD_DIR", "storage"),
		AIDownloadTTL:            envDuration("CWMERCH_AI_DOWNLOAD_TTL", 30*time.Minute),
		AIDownloadMaxBytes:       envInt64("CWMERCH_AI_DOWNLOAD_MAX_BYTES", 25<<20),
		SecretKey:                os.Getenv("CWMERCH_SECRET_KEY"),
		AIDownloadSweep:          envDuration("CWMERCH_AI_DOWNLOAD_SWEEP_INTERVAL", 5*time.Minute),
		AIToolKeyTTL:             time.Duration(envInt("CWMERCH_AI_TOOL_KEY_TTL_HOURS", 2)) * time.Hour,
		RootUsername:             strings.TrimSpace(os.Getenv("CWMERCH_ROOT_USERNAME")),
		RootEmail:                strings.TrimSpace(os.Getenv("CWMERCH_ROOT_EMAIL")),
		RootPassword:             os.Getenv("CWMERCH_ROOT_PASSWORD"),
		RootUserCheck:            strings.TrimSpace(os.Getenv("CWMERCH_ROOT_USER_CHECK")),
	}
}

func versionFromManifest(path, fallback string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &m); err != nil || utils.IsBlank(m.Version) {
		return fallback
	}
	return m.Version
}

// firstEnv is the first non-empty variable among names (the generic DB_*
// ones first, then the former MYSQL_* names), else def.
func firstEnv(def string, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v
		}
	}
	return def
}
