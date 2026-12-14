package woo

import (
	"context"
	"net/mail"
	"strings"
)

// The SMTP server, the emails' second way out: used when no CWCloud API
// key is set (CWCloud always wins when both are). Set in the shop settings
// (cwmerch_settings "smtp", the password sealed with CWMERCH_SECRET_KEY),
// else from the environment (CWMERCH_SMTP_*), field by field.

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
}

const smtpSettingName = "smtp"

// SetSMTPDefaults wires the environment's server and the sealer.
func (s *Store) SetSMTPDefaults(env SMTP, sealer SecretSealer) { s.smtpEnv, s.sealer = env, sealer }

func (s *Store) storedSMTP(ctx context.Context) SMTP {
	var v SMTP
	_, _, _ = s.Setting(ctx, smtpSettingName, &v)
	return v
}

// SMTPServer is the effective server (the settings' fields over the
// environment's), its password in clear, and where it comes from
// (settings, env or "").
func (s *Store) SMTPServer(ctx context.Context) (SMTP, string) {
	st, env := s.storedSMTP(ctx), s.smtpEnv
	if strings.TrimSpace(st.Host) == "" {
		if strings.TrimSpace(env.Host) == "" {
			return SMTP{}, ""
		}
		return env, "env"
	}
	if st.Password != "" && s.sealer != nil {
		plain, err := s.sealer.Open(st.Password)
		if err != nil {
			plain = ""
		}
		st.Password = plain
	}
	return st, "settings"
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
}

func (s *Store) smtpView(ctx context.Context) SMTPView {
	c, src := s.SMTPServer(ctx)
	sec := c.Security
	if sec == "" {
		sec = "starttls"
	}
	return SMTPView{Host: c.Host, Port: c.Port, Username: c.Username, PasswordSet: c.Password != "", Security: sec, From: c.From,
		Source: src, CanStorePassword: s.sealer != nil && s.sealer.Configured()}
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
	if in.ClearPassword {
		st.Password = ""
	} else if in.Password != nil && *in.Password != "" {
		if s.sealer == nil || !s.sealer.Configured() {
			return refuse(400, "errors.secretKeyMissing", "Set CWMERCH_SECRET_KEY on the API to store secrets")
		}
		sealed, err := s.sealer.Seal(*in.Password)
		if err != nil {
			return err
		}
		st.Password = sealed
	}
	if st.Host == "" {
		st = SMTP{} // no server: nothing kept
	}
	return s.SaveSetting(ctx, smtpSettingName, st, 0)
}
