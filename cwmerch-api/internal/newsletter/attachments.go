package newsletter

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"cwmerch-api/internal/email"
	"cwmerch-api/internal/woo"
)

// The attachments' limits: what every email transport takes. CWCloud's API
// refuses a request over 10 MB, and base64 adds a third; SendGrid takes
// 30 MB per email.
const (
	MaxAttachments     = 5
	MaxAttachmentBytes = 7 << 20 // a campaign's files together
)

// attachmentTypes are the files a campaign may carry: Brevo refuses any
// other extension, and the mailboxes reject programs and scripts.
var attachmentTypes = map[string]string{
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".odt":  "application/vnd.oasis.opendocument.text",
	".rtf":  "application/rtf",
	".txt":  "text/plain",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".csv":  "text/csv",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".ics":  "text/calendar",
	".zip":  "application/zip",
	".mp3":  "audio/mpeg",
	".mp4":  "video/mp4",
}

// Attachment is a file sent with a campaign's emails.
type Attachment struct {
	ID          uint64 `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// AttachmentInput is a file to attach as JSON: downloaded from an address
// (one of the shop's own files, or any public https address) or given in
// base64. A browser sends it as multipart instead.
type AttachmentInput struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Content  string `json:"content"`
}

// attachmentName is a file name safe to write in an email's headers and its
// type; ok is false for a type that can't be sent.
func attachmentName(name string) (clean, contentType string, ok bool) {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, name))
	ext := strings.ToLower(path.Ext(name))
	contentType, ok = attachmentTypes[ext]
	base := strings.TrimSpace(name[:len(name)-len(ext)])
	if !ok || base == "" {
		return "", "", false
	}
	return cut(base, 180) + ext, contentType, true
}

// fillAttachments reads the campaigns' files (without their content).
func (s *Service) fillAttachments(ctx context.Context, cs []Campaign) error {
	if len(cs) == 0 {
		return nil
	}
	ids, at := make([]any, len(cs)), map[uint64]int{}
	for i := range cs {
		cs[i].Attachments = []Attachment{}
		ids[i], at[cs[i].ID] = cs[i].ID, i
	}
	rows, err := s.db().QueryContext(ctx, `SELECT campaign_id, id, filename, content_type, size FROM `+s.t("cwmerch_mail_attachments")+
		` WHERE campaign_id IN (`+placeholders(len(ids))+`) ORDER BY id`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var campaign uint64
		var a Attachment
		if err := rows.Scan(&campaign, &a.ID, &a.Filename, &a.ContentType, &a.Size); err != nil {
			return err
		}
		c := &cs[at[campaign]]
		c.Attachments = append(c.Attachments, a)
	}
	return rows.Err()
}

// Attach adds a file to a campaign that has not started.
func (s *Service) Attach(ctx context.Context, id uint64, filename string, data []byte, by uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, id)
	if err != nil {
		return Campaign{}, err
	}
	if !editable(c) {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStarted", "A campaign can't be changed once it has started: duplicate it")
	}
	name, ctype, ok := attachmentName(filename)
	if !ok {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.attachmentType", "This type of file can't be attached (PDF, Word, Excel, PowerPoint, OpenDocument, text, CSV, JPEG, PNG, GIF, ICS, ZIP, MP3 or MP4)")
	}
	if len(data) == 0 {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.attachmentEmpty", "The file is empty")
	}
	if len(c.Attachments) >= MaxAttachments {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.attachmentTooMany", fmt.Sprintf("A campaign has %d attachments at most", MaxAttachments))
	}
	total := int64(len(data))
	for _, a := range c.Attachments {
		total += a.Size
	}
	if total > MaxAttachmentBytes {
		return Campaign{}, tooLarge()
	}
	if _, err := s.db().ExecContext(ctx, `INSERT INTO `+s.t("cwmerch_mail_attachments")+` (campaign_id, filename, content_type, size, data, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, ctype, len(data), data, nullIfZero(by)); err != nil {
		return Campaign{}, err
	}
	return s.Campaign(ctx, id)
}

func tooLarge() error {
	return refuse(http.StatusBadRequest, "errors.attachmentTooLarge", fmt.Sprintf("A campaign's attachments can't exceed %d MB together", MaxAttachmentBytes>>20))
}

// AttachInput is Attach from a JSON body.
func (s *Service) AttachInput(ctx context.Context, id uint64, in AttachmentInput, by uint64) (Campaign, error) {
	name := strings.TrimSpace(in.Filename)
	if src := strings.TrimSpace(in.URL); src != "" {
		found, data, err := s.fetchAttachment(ctx, src)
		if err != nil {
			return Campaign{}, err
		}
		if name == "" {
			name = found
		}
		return s.Attach(ctx, id, name, data, by)
	}
	data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(in.Content), ""))
	if err != nil || name == "" {
		return Campaign{}, refuse(http.StatusBadRequest, "errors.attachmentInvalid", "Give the file's url, or its filename and its content in base64")
	}
	return s.Attach(ctx, id, name, data, by)
}

// ownFile is the id of one of the shop's stored files (/v1/files/{id}/...).
func (s *Service) ownFile(src string) uint64 {
	p := strings.TrimPrefix(src, s.APIBaseURL)
	rest, ok := strings.CutPrefix(p, "/v1/files/")
	if !ok {
		return 0
	}
	id, _, _ := strings.Cut(rest, "/")
	n, _ := strconv.ParseUint(id, 10, 64)
	return n
}

// fetchAttachment reads a file from the shop's own ones, or downloads it.
func (s *Service) fetchAttachment(ctx context.Context, src string) (string, []byte, error) {
	if id := s.ownFile(src); id != 0 {
		m, err := s.woo.DBMedia(ctx, id)
		return m.Filename, m.Data, err
	}
	bad := func(detail string) error {
		return refuse(http.StatusBadRequest, "errors.attachmentUrl", "The file could not be downloaded: "+detail)
	}
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", nil, bad("a public https address is needed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", nil, bad("invalid address")
	}
	req.Header.Set("User-Agent", "cwmerch-attachment-import")
	resp, err := publicClient.Do(req)
	if err != nil {
		if errors.Is(err, errPrivateAddress) {
			return "", nil, bad(errPrivateAddress.Error())
		}
		return "", nil, bad("the address doesn't answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, bad(fmt.Sprintf("the address answered %d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxAttachmentBytes+1))
	if err != nil {
		return "", nil, bad("the download was interrupted")
	}
	if len(data) > MaxAttachmentBytes {
		return "", nil, tooLarge()
	}
	return path.Base(resp.Request.URL.Path), data, nil
}

var errPrivateAddress = errors.New("this address is not public")

// publicClient only reaches public addresses (checked on the address really
// dialled, redirects included): what it downloads is sent to customers, and
// must not come from the server's own network.
var publicClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if !publicIP(net.ParseIP(host)) {
			return errPrivateAddress
		}
		return nil
	}}).DialContext, TLSHandshakeTimeout: 10 * time.Second},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return errPrivateAddress
		}
		return nil
	},
}

var sharedNet = &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}

func publicIP(ip net.IP) bool {
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedNet.Contains(ip)
}

// AttachmentFile is one of a campaign's files with its content.
func (s *Service) AttachmentFile(ctx context.Context, campaign, id uint64) (Attachment, []byte, error) {
	a := Attachment{ID: id}
	var data []byte
	err := s.db().QueryRowContext(ctx, `SELECT filename, content_type, size, data FROM `+s.t("cwmerch_mail_attachments")+` WHERE id = ? AND campaign_id = ?`, id, campaign).
		Scan(&a.Filename, &a.ContentType, &a.Size, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil, woo.ErrNotFound
	}
	return a, data, err
}

// Detach removes a file from a campaign that has not started.
func (s *Service) Detach(ctx context.Context, campaign, id uint64) (Campaign, error) {
	c, err := s.Campaign(ctx, campaign)
	if err != nil {
		return Campaign{}, err
	}
	if !editable(c) {
		return Campaign{}, refuse(http.StatusConflict, "errors.campaignStarted", "A campaign can't be changed once it has started: duplicate it")
	}
	res, err := s.db().ExecContext(ctx, `DELETE FROM `+s.t("cwmerch_mail_attachments")+` WHERE id = ? AND campaign_id = ?`, id, campaign)
	if err != nil {
		return Campaign{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Campaign{}, woo.ErrNotFound
	}
	return s.Campaign(ctx, campaign)
}

// copyAttachments gives a campaign's files to its copy.
func (s *Service) copyAttachments(ctx context.Context, from, to, by uint64) error {
	table := s.t("cwmerch_mail_attachments")
	rows, err := s.db().QueryContext(ctx, `SELECT id FROM `+table+` WHERE campaign_id = ? ORDER BY id`, from)
	if err != nil {
		return err
	}
	ids := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		a, data, err := s.AttachmentFile(ctx, from, id)
		if err != nil {
			return err
		}
		if _, err := s.db().ExecContext(ctx, `INSERT INTO `+table+` (campaign_id, filename, content_type, size, data, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
			to, a.Filename, a.ContentType, a.Size, data, nullIfZero(by)); err != nil {
			return err
		}
	}
	return nil
}

// emailAttachments are a campaign's files as the transports send them.
func (s *Service) emailAttachments(ctx context.Context, c Campaign) ([]email.Attachment, error) {
	out := []email.Attachment{}
	for _, x := range c.Attachments {
		a, data, err := s.AttachmentFile(ctx, c.ID, x.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, email.Attachment{MimeType: a.ContentType, FileName: a.Filename, B64: base64.StdEncoding.EncodeToString(data)})
	}
	return out, nil
}
