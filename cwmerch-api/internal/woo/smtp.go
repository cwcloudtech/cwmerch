package woo

import (
	"context"
	"net/mail"
	"strings"
)

// The emails' other ways out when no CWCloud API key is set, by priority:
// Brevo, SendGrid, then an SMTP server (cwcloud > brevo > sendgrid > smtp:
// the first one configured sends). Set in the shop settings
// (cwmerch_settings "smtp", the password and API keys sealed with
// CWMERCH_SECRET_KEY), else from the environment (CWMERCH_SMTP_*,
// CWMERCH_BREVO_*, CWMERCH_SENDGRID_*).

// SecretSealer seals and opens the secrets stored in the settings.
type SecretSealer interface {
	Configured() bool
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// SMTP is a mail server and its account.
type SMTP struct {
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"` // sealed when stored
	Security string `json:"security,omitempty"` // starttls (default), tls, none
	From     string `json:"from,omitempty"`     // the sender address the server requires, if any
	// Brevo and SendGrid: their API keys (sealed when stored) and, for the
	// environment, their API addresses
	BrevoAPIKey    string `json:"brevoApiKey,omitempty"`
	SendgridAPIKey string `json:"sendgridApiKey,omitempty"`
	BrevoAPIURL    string `json:"-"`
	SendgridAPIURL string `json:"-"`
}

const smtpSettingName = "smtp"

// SetSMTPDefaults wires the environment's server and the sealer.
func (s *Store) SetSMTPDefaults(env SMTP, sealer SecretSealer) { s.smtpEnv, s.sealer = env, sealer }

func (s *Store) storedSMTP(ctx context.Context) SMTP {
	var v SMTP
	_, _, _ = s.Setting(ctx, smtpSettingName, &v)
	return v
}

// SMTPServer is the effective SMTP server (the settings' over the
// environment's), its password in clear, and where it comes from
// (settings, env or "").
func (s *Store) SMTPServer(ctx context.Context) (SMTP, string) {
	st, env := s.storedSMTP(ctx), s.smtpEnv
	if strings.TrimSpace(st.Host) == "" {
		if strings.TrimSpace(env.Host) == "" {
			return SMTP{}, ""
		}
		return SMTP{Host: env.Host, Port: env.Port, Username: env.Username, Password: env.Password, Security: env.Security, From: env.From}, "env"
	}
	return SMTP{Host: st.Host, Port: st.Port, Username: st.Username, Password: s.open(st.Password), Security: st.Security, From: st.From}, "settings"
}

func (s *Store) open(sealed string) string {
	if sealed == "" || s.sealer == nil {
		return ""
	}
	plain, err := s.sealer.Open(sealed)
	if err != nil {
		return ""
	}
	return plain
}

// EmailProviders is everything the emails can go out with besides CWCloud:
// the SMTP server, the Brevo and SendGrid keys (each the settings' over the
// environment's, in clear) and their API addresses.
func (s *Store) EmailProviders(ctx context.Context) SMTP {
	out, _ := s.SMTPServer(ctx)
	st, env := s.storedSMTP(ctx), s.smtpEnv
	out.BrevoAPIKey = s.open(st.BrevoAPIKey)
	if out.BrevoAPIKey == "" {
		out.BrevoAPIKey = env.BrevoAPIKey
	}
	out.SendgridAPIKey = s.open(st.SendgridAPIKey)
	if out.SendgridAPIKey == "" {
		out.SendgridAPIKey = env.SendgridAPIKey
	}
	out.BrevoAPIURL, out.SendgridAPIURL = env.BrevoAPIURL, env.SendgridAPIURL
	if out.From == "" {
		out.From = st.From
	}
	return out
}

// keySource is where an API key comes from: settings, env or "".
func keySource(stored, env string) string {
	switch {
	case stored != "":
		return "settings"
	case strings.TrimSpace(env) != "":
		return "env"
	}
	return ""
}

// SMTPView is the server as the administration reads it (no password).
type SMTPView struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	PasswordSet bool   `json:"passwordSet"`
	Security    string `json:"security"`
	From        string `json:"from"`
	Source      string `json:"source"` // settings | env | ""
	// CanStorePassword: CWMERCH_SECRET_KEY is set (a password is never
	// stored in clear)
	CanStorePassword bool `json:"canStorePassword"`
	// BrevoKey and SendgridKey tell where each API key comes from
	// (settings, env or "": none)
	BrevoKey    string `json:"brevoKey"`
	SendgridKey string `json:"sendgridKey"`
}

func (s *Store) smtpView(ctx context.Context) SMTPView {
	c, src := s.SMTPServer(ctx)
	sec := c.Security
	if sec == "" {
		sec = "starttls"
	}
	st := s.storedSMTP(ctx)
	from := c.From
	if from == "" {
		from = st.From
	}
	return SMTPView{Host: c.Host, Port: c.Port, Username: c.Username, PasswordSet: c.Password != "", Security: sec, From: from,
		Source: src, CanStorePassword: s.sealer != nil && s.sealer.Configured(),
		BrevoKey: keySource(st.BrevoAPIKey, s.smtpEnv.BrevoAPIKey), SendgridKey: keySource(st.SendgridAPIKey, s.smtpEnv.SendgridAPIKey)}
}

// SMTPInput edits the server (nil = unchanged; a blank password keeps the
// stored one; an empty host removes the server from the settings).
type SMTPInput struct {
	Host          *string `json:"host"`
	Port          *int    `json:"port"`
	Username      *string `json:"username"`
	Password      *string `json:"password"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
	Security      *string `json:"security"`
	From          *string `json:"from"`
	// a blank key keeps the stored one; Clear... removes it
	BrevoAPIKey         *string `json:"brevoApiKey"`
	ClearBrevoAPIKey    bool    `json:"clearBrevoApiKey,omitempty"`
	SendgridAPIKey      *string `json:"sendgridApiKey"`
	ClearSendgridAPIKey bool    `json:"clearSendgridApiKey,omitempty"`
}

func (s *Store) saveSMTP(ctx context.Context, in SMTPInput) error {
	st := s.storedSMTP(ctx)
	if in.Host != nil {
		h := strings.TrimSpace(*in.Host)
		if strings.ContainsAny(h, " /:@") {
			return refuse(400, "errors.smtpInvalidHost", "The SMTP server is a host name (smtp.example.com), without port or protocol")
		}
		st.Host = h
	}
	if in.Port != nil {
		if *in.Port < 0 || *in.Port > 65535 {
			return refuse(400, "errors.smtpInvalidPort", "Invalid SMTP port")
		}
		st.Port = *in.Port
	}
	if in.Username != nil {
		st.Username = strings.TrimSpace(*in.Username)
	}
	if in.Security != nil {
		switch v := strings.ToLower(strings.TrimSpace(*in.Security)); v {
		case "", "starttls", "tls", "none":
			st.Security = v
		default:
			return refuse(400, "errors.smtpInvalidSecurity", "The SMTP security is starttls, tls or none")
		}
	}
	if in.From != nil {
		v := strings.TrimSpace(*in.From)
		if v != "" {
			if _, err := mail.ParseAddress(v); err != nil {
				return refuse(400, "errors.invalidEmail", "Please add a valid email")
			}
		}
		st.From = v
	}
	seal := func(v string) (string, error) {
		if s.sealer == nil || !s.sealer.Configured() {
			return "", refuse(400, "errors.secretKeyMissing", "Set CWMERCH_SECRET_KEY on the API to store secrets")
		}
		return s.sealer.Seal(v)
	}
	secret := func(dst *string, in *string, clear bool) error {
		if clear {
			*dst = ""
			return nil
		}
		// a pasted key may carry spaces or line breaks (never part of a key)
		if in != nil && strings.TrimSpace(*in) != "" {
			sealed, err := seal(strings.TrimSpace(*in))
			if err != nil {
				return err
			}
			*dst = sealed
		}
		return nil
	}
	if in.ClearPassword {
		st.Password = ""
	} else if in.Password != nil && *in.Password != "" {
		sealed, err := seal(*in.Password)
		if err != nil {
			return err
		}
		st.Password = sealed
	}
	if err := secret(&st.BrevoAPIKey, in.BrevoAPIKey, in.ClearBrevoAPIKey); err != nil {
		return err
	}
	if err := secret(&st.SendgridAPIKey, in.SendgridAPIKey, in.ClearSendgridAPIKey); err != nil {
		return err
	}
	if st.Host == "" { // no server: nothing of it kept
		st.Port, st.Username, st.Password, st.Security = 0, "", "", ""
	}
	return s.SaveSetting(ctx, smtpSettingName, st, 0)
}
