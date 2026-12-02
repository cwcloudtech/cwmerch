package woo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"

	"cwmerch-api/internal/php"
)

// The storefront's analytics. Google Analytics and Matomo are configured where
// the WordPress plugins keep them, so a shop coming from WooCommerce finds its
// own settings and both sides stay in step:
//   - Google Analytics for WooCommerce: woocommerce_google_analytics_settings
//     (else Site Kit's measurement id, read only);
//   - WP-Matomo (Connect Matomo): wp-piwik_global-piwik_url, wp-piwik-site_id.
// cwmerch's own switches are in cwmerch_settings ("analytics").

const (
	optGA          = "woocommerce_google_analytics_settings"
	optSiteKit     = "googlesitekit_analytics-4_settings"
	optMatomoURL   = "wp-piwik_global-piwik_url"
	optMatomoSite  = "wp-piwik-site_id"
	optMatomoTrack = "wp-piwik_global-track_mode"
)

type analyticsSwitches struct {
	// nil: follow WordPress (the plugin is active and configured)
	Google  *bool `json:"google,omitempty"`
	Matomo  *bool `json:"matomo,omitempty"`
	CWCloud bool  `json:"cwcloud"`
	// CWCloudSite names the shop in CWCloud's tracker, set once.
	CWCloudSite string `json:"cwcloudSite,omitempty"`
}

// GoogleAnalytics is its configuration, as the back office edits it.
type GoogleAnalytics struct {
	Enabled bool   `json:"enabled"`
	ID      string `json:"id"`
	// Source: where the id comes from (woocommerce, sitekit or "").
	Source string `json:"source"`
	// Ecommerce: the purchases; Events: products seen, added to the cart, checkout.
	Ecommerce bool `json:"ecommerce"`
	Events    bool `json:"events"`
	// Advertising: Google's advertising features (remarketing).
	Advertising bool `json:"advertising"`
}

// MatomoAnalytics is its configuration.
type MatomoAnalytics struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
	SiteID  string `json:"siteId"`
}

// CWCloudAnalytics is CWCloud's tracker: an image of the configured API.
type CWCloudAnalytics struct {
	Enabled bool   `json:"enabled"`
	Site    string `json:"site"`
	Image   string `json:"image"`
}

// Analytics is the whole configuration.
type Analytics struct {
	Google  GoogleAnalytics  `json:"google"`
	Matomo  MatomoAnalytics  `json:"matomo"`
	CWCloud CWCloudAnalytics `json:"cwcloud"`
}

// PublicAnalytics is what the storefront loads (nothing for what is off).
type PublicAnalytics struct {
	Google  *GoogleAnalytics `json:"google,omitempty"`
	Matomo  *MatomoAnalytics `json:"matomo,omitempty"`
	CWCloud string           `json:"cwcloud,omitempty"`
}

var gaID = regexp.MustCompile(`^(?:G|GT)-[A-Z0-9]{4,20}$`)
var matomoSiteID = regexp.MustCompile(`^[0-9]{1,9}$`)

func (s *Store) pluginActive(ctx context.Context, folder string) bool {
	for _, p := range s.OptionArray(ctx, "active_plugins").StringList() {
		if strings.HasPrefix(p, folder+"/") {
			return true
		}
	}
	return false
}

// matomoBase is the instance's base address ("" when it isn't one).
func matomoBase(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "//") {
		v = "https:" + v
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return ""
	}
	path := u.Path
	for _, f := range []string{"matomo.php", "piwik.php", "index.php", "matomo.js", "piwik.js"} {
		path = strings.TrimSuffix(path, f)
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(path, "/")
}

// trackerSite is the shop's name in CWCloud's tracker: readable, safe in an
// address and unique ("jardins-sidi-amor-3f2a91c0").
func trackerSite(name, site string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimRight(site, "/")) + "|" + name))
	slug := Slugify(name)
	if len(slug) > 40 {
		slug = strings.Trim(slug[:40], "-")
	}
	if slug == "" {
		slug = "cwmerch"
	}
	return slug + "-" + hex.EncodeToString(sum[:4])
}

// Analytics reads the configuration.
func (s *Store) Analytics(ctx context.Context) Analytics {
	var sw analyticsSwitches
	_, _, _ = s.Setting(ctx, "analytics", &sw)
	out := Analytics{}

	ga := s.OptionArray(ctx, optGA)
	yes := func(key string, def bool) bool {
		if v := ga.String(key); v != "" {
			return v == "yes"
		}
		return def
	}
	out.Google = GoogleAnalytics{ID: strings.ToUpper(strings.TrimSpace(ga.String("ga_id"))), Ecommerce: yes("ga_ecommerce_tracking_enabled", true),
		Events: yes("ga_event_tracking_enabled", true), Advertising: yes("ga_support_display_advertising", false)}
	active := false
	if out.Google.ID != "" {
		out.Google.Source = "woocommerce"
		active = s.pluginActive(ctx, "woocommerce-google-analytics-integration")
	} else if sk := s.OptionArray(ctx, optSiteKit); strings.TrimSpace(sk.String("measurementID")) != "" {
		out.Google.ID, out.Google.Source = strings.ToUpper(strings.TrimSpace(sk.String("measurementID"))), "sitekit"
		snippet, set := phpBool(sk.Get("useSnippet"))
		active = s.pluginActive(ctx, "google-site-kit") && (snippet || !set)
	}
	out.Google.Enabled = active
	if sw.Google != nil {
		out.Google.Enabled = *sw.Google
	}
	out.Google.Enabled = out.Google.Enabled && gaID.MatchString(out.Google.ID)

	out.Matomo = MatomoAnalytics{URL: matomoBase(s.Option(ctx, optMatomoURL)), SiteID: strings.TrimSpace(s.Option(ctx, optMatomoSite))}
	mode := s.Option(ctx, optMatomoTrack)
	out.Matomo.Enabled = mode != "" && mode != "disabled" && s.pluginActive(ctx, "wp-piwik")
	if sw.Matomo != nil {
		out.Matomo.Enabled = *sw.Matomo
	}
	out.Matomo.Enabled = out.Matomo.Enabled && out.Matomo.URL != "" && matomoSiteID.MatchString(out.Matomo.SiteID)

	out.CWCloud = CWCloudAnalytics{Enabled: sw.CWCloud, Site: sw.CWCloudSite}
	if out.CWCloud.Site == "" {
		out.CWCloud.Site = trackerSite(s.Option(ctx, "blogname"), s.SiteURL)
	}
	if api, _ := s.CWCloudAPI(ctx); api != "" {
		out.CWCloud.Image = strings.TrimSuffix(strings.TrimRight(api, "/"), "/v1") + "/v1/tracker/img/" + url.PathEscape(out.CWCloud.Site)
	}
	return out
}

// PublicAnalytics is what the storefront loads.
func (s *Store) PublicAnalytics(ctx context.Context) PublicAnalytics {
	a := s.Analytics(ctx)
	out := PublicAnalytics{}
	if a.Google.Enabled {
		out.Google = &a.Google
	}
	if a.Matomo.Enabled {
		out.Matomo = &a.Matomo
	}
	if a.CWCloud.Enabled {
		out.CWCloud = a.CWCloud.Image
	}
	return out
}

// AnalyticsInput edits it (a nil part is unchanged; an empty id removes it).
type AnalyticsInput struct {
	Google  *GoogleAnalytics `json:"google"`
	Matomo  *MatomoAnalytics `json:"matomo"`
	CWCloud *struct {
		Enabled bool `json:"enabled"`
	} `json:"cwcloud"`
}

// SaveAnalytics validates then writes it, in the plugins' own options.
func (s *Store) SaveAnalytics(ctx context.Context, in AnalyticsInput, by uint64) (Analytics, error) {
	cur := s.Analytics(ctx)
	var sw analyticsSwitches
	if _, _, err := s.Setting(ctx, "analytics", &sw); err != nil {
		return Analytics{}, err
	}
	if in.Google != nil {
		in.Google.ID = strings.ToUpper(strings.TrimSpace(in.Google.ID))
		if in.Google.ID != "" && !gaID.MatchString(in.Google.ID) {
			return Analytics{}, refuse(400, "errors.invalidGaId", "The Google Analytics id must look like G-XXXXXXXXXX")
		}
		if in.Google.Enabled && in.Google.ID == "" {
			return Analytics{}, refuse(400, "errors.invalidGaId", "A Google Analytics id is required (G-XXXXXXXXXX)")
		}
	}
	if in.Matomo != nil {
		in.Matomo.URL, in.Matomo.SiteID = strings.TrimSpace(in.Matomo.URL), strings.TrimSpace(in.Matomo.SiteID)
		if in.Matomo.URL != "" {
			base := matomoBase(in.Matomo.URL)
			if base == "" {
				return Analytics{}, refuse(400, "errors.invalidMatomo", "The Matomo address must start with https://")
			}
			in.Matomo.URL = base
		}
		if in.Matomo.SiteID != "" && !matomoSiteID.MatchString(in.Matomo.SiteID) || in.Matomo.Enabled && (in.Matomo.URL == "" || in.Matomo.SiteID == "") {
			return Analytics{}, refuse(400, "errors.invalidMatomo", "Matomo needs its address and the site's id (a number)")
		}
	}
	if in.CWCloud != nil && in.CWCloud.Enabled && cur.CWCloud.Image == "" {
		return Analytics{}, refuse(400, "errors.cwcloudApiRequired", "Set the CWCloud API URL first (Email & Contact)")
	}

	if g := in.Google; g != nil {
		on := g.Enabled
		sw.Google = &on
		ga := s.OptionArray(ctx, optGA)
		// Site Kit's id stays Site Kit's as long as it isn't changed here
		if !(cur.Google.Source == "sitekit" && g.ID == cur.Google.ID) {
			ga.Set("ga_id", g.ID)
		}
		for k, v := range map[string]bool{"ga_ecommerce_tracking_enabled": g.Ecommerce, "ga_event_tracking_enabled": g.Events, "ga_support_display_advertising": g.Advertising} {
			ga.Set(k, yesNo(v))
		}
		if err := s.SetOption(ctx, optGA, php.Marshal(ga)); err != nil {
			return Analytics{}, err
		}
	}
	if m := in.Matomo; m != nil {
		on := m.Enabled
		sw.Matomo = &on
		for k, v := range map[string]string{optMatomoURL: m.URL, optMatomoSite: m.SiteID} {
			if v != "" && k == optMatomoURL {
				v += "/" // as the plugin writes it
			}
			if err := s.SetOption(ctx, k, v); err != nil {
				return Analytics{}, err
			}
		}
	}
	if in.CWCloud != nil {
		sw.CWCloud = in.CWCloud.Enabled
		if sw.CWCloud {
			sw.CWCloudSite = cur.CWCloud.Site // kept when the shop is renamed
		}
	}
	if err := s.SaveSetting(ctx, "analytics", sw, by); err != nil {
		return Analytics{}, err
	}
	return s.Analytics(ctx), nil
}
