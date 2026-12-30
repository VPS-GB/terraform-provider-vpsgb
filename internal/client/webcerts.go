package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// WebSite is one item of GET /web-sites (web:read). Never a credential: the
// API has no field that could carry one.
type WebSite struct {
	ID      string            `json:"id"`
	Name    *string           `json:"name"`
	Domain  string            `json:"domain"`
	Aliases []string          `json:"aliases"`
	Plan    string            `json:"plan"`
	Options map[string]string `json:"options"`
	Lifecycle
	State              *string    `json:"state"`
	PHPVersion         *string    `json:"php_version"`
	PHPEnabled         *bool      `json:"php_enabled"`
	StorageGB          *int64     `json:"storage_gb"`
	StorageUsedBytes   *int64     `json:"storage_used_bytes"`
	UsageCheckedAt     *time.Time `json:"usage_checked_at"`
	OverAllowanceSince *time.Time `json:"over_allowance_since"`
	PreviewURL         *string    `json:"preview_url"`
	SFTP               struct {
		Host     *string `json:"host"`
		Port     *int64  `json:"port"`
		Username *string `json:"username"`
	} `json:"sftp"`
	Database struct {
		Host     *string `json:"host"`
		Name     *string `json:"name"`
		Username *string `json:"username"`
	} `json:"database"`
	Price        Price             `json:"price"`
	Payment      Payment           `json:"payment"`
	Cancellation Cancellation      `json:"cancellation"`
	Group        *string           `json:"group"`
	Tags         map[string]string `json:"tags"`
	CreatedAt    time.Time         `json:"created_at"`
	ActivatedAt  *time.Time        `json:"activated_at"`
}

// WebSiteGitDeploy is GET /web-sites/{id}/git-deploy.
type WebSiteGitDeploy struct {
	WebSiteID           string     `json:"web_site_id"`
	RepositoryURL       string     `json:"repository_url"`
	Branch              string     `json:"branch"`
	DeployStatus        string     `json:"deploy_status"`
	LiveCommit          *string    `json:"live_commit"`
	DeployedAt          *time.Time `json:"deployed_at"`
	CheckedAt           *time.Time `json:"checked_at"`
	ConnectedAt         *time.Time `json:"connected_at"`
	LastError           *string    `json:"last_error"`
	ConsecutiveFailures int64      `json:"consecutive_failures"`
}

// Certificate is one item of GET /certificates (certificates:read).
type Certificate struct {
	ID               string   `json:"id"`
	Name             *string  `json:"name"`
	Product          string   `json:"product"`
	CommonName       string   `json:"common_name"`
	AdditionalNames  []string `json:"additional_names"`
	ValidationMethod string   `json:"validation_method"`
	ApproverEmail    *string  `json:"approver_email"`
	ServerType       string   `json:"server_type"`
	Organization     *struct {
		Name               string  `json:"name"`
		RegistrationNumber *string `json:"registration_number"`
		Address            *string `json:"address"`
		City               *string `json:"city"`
		Region             *string `json:"region"`
		PostalCode         *string `json:"postal_code"`
		Country            *string `json:"country"`
		Phone              *string `json:"phone"`
	} `json:"organization"`
	CSR        string `json:"csr"`
	TermMonths int64  `json:"term_months"`
	Lifecycle
	Validation *struct {
		HTTPFile *struct {
			Path    string `json:"path"`
			Name    string `json:"name"`
			Content string `json:"content"`
		} `json:"http_file"`
		DNS *struct {
			Name  string `json:"name"`
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"dns"`
		Email *struct {
			Approver string `json:"approver"`
		} `json:"email"`
	} `json:"validation"`
	CertificatePEM *string           `json:"certificate_pem"`
	ChainPEM       *string           `json:"chain_pem"`
	NotBefore      *time.Time        `json:"not_before"`
	NotAfter       *time.Time        `json:"not_after"`
	Price          Price             `json:"price"`
	Payment        Payment           `json:"payment"`
	Cancellation   Cancellation      `json:"cancellation"`
	Group          *string           `json:"group"`
	Tags           map[string]string `json:"tags"`
	CreatedAt      time.Time         `json:"created_at"`
}

// CertificateApprovers is GET /certificate-approvers.
type CertificateApprovers struct {
	Domain    string   `json:"domain"`
	Approvers []string `json:"approvers"`
	Source    string   `json:"source"`
}

func (f ListFilter) query() url.Values {
	q := url.Values{}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if f.Group != "" {
		q.Set("group", f.Group)
	}
	keys := make([]string, 0, len(f.Tags))
	for k := range f.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		q.Add("tag", k+":"+f.Tags[k])
	}
	return q
}

func (c *Client) ListWebSites(ctx context.Context, f ListFilter) ([]WebSite, error) {
	out := []WebSite{}
	err := ListAll(ctx, c, "/web-sites", f.query(), func(p []WebSite) { out = append(out, p...) })
	return out, err
}

func (c *Client) GetWebSite(ctx context.Context, id string) (*WebSite, error) {
	var w WebSite
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/web-sites/" + url.PathEscape(id)}, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

// GetWebSiteGitDeploy returns nil, nil when no repository is connected.
func (c *Client) GetWebSiteGitDeploy(ctx context.Context, id string) (*WebSiteGitDeploy, error) {
	var g WebSiteGitDeploy
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/web-sites/" + url.PathEscape(id) + "/git-deploy"}, &g); err != nil {
		if IsNotFound(err) && HasReason(err, "not_connected") {
			return nil, nil
		}
		return nil, err
	}
	return &g, nil
}

func (c *Client) ListCertificates(ctx context.Context, f ListFilter) ([]Certificate, error) {
	out := []Certificate{}
	err := ListAll(ctx, c, "/certificates", f.query(), func(p []Certificate) { out = append(out, p...) })
	return out, err
}

func (c *Client) GetCertificate(ctx context.Context, id string) (*Certificate, error) {
	var cert Certificate
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/certificates/" + url.PathEscape(id)}, &cert); err != nil {
		return nil, err
	}
	return &cert, nil
}

func (c *Client) GetCertificateApprovers(ctx context.Context, product, domain string) (*CertificateApprovers, error) {
	var a CertificateApprovers
	q := url.Values{"product": {product}, "domain": {domain}}
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/certificate-approvers", Query: q}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// HasReason reports whether err is an APIError whose details.reason is reason.
func HasReason(err error, reason string) bool {
	var ae *APIError
	if !errors.As(err, &ae) || len(ae.Details) == 0 {
		return false
	}
	var d struct {
		Reason string `json:"reason"`
	}
	return json.Unmarshal(ae.Details, &d) == nil && d.Reason == reason
}

// WebSiteCredentials is GET /web-sites/{id}/credentials (scope
// web:credentials, which Full access never includes): the SFTP and database
// logins. Every field but the id may be null; every read is recorded.
type WebSiteCredentials struct {
	WebSiteID        string  `json:"web_site_id"`
	SFTPHost         *string `json:"sftp_host"`
	SFTPUsername     *string `json:"sftp_username"`
	SFTPPassword     *string `json:"sftp_password"`
	DatabaseName     *string `json:"database_name"`
	DatabaseUsername *string `json:"database_username"`
	DatabasePassword *string `json:"database_password"`
}

// GetWebSiteCredentials reads a website's logins: 409 wrong_state until it is
// active.
func (c *Client) GetWebSiteCredentials(ctx context.Context, id string) (*WebSiteCredentials, error) {
	var w WebSiteCredentials
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/web-sites/" + url.PathEscape(id) + "/credentials"}, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

// SFTPAddress is one address allowed to reach a website's SFTP login. ID is
// the API's integer.
type SFTPAddress struct {
	ID        int64     `json:"id"`
	CIDR      string    `json:"cidr"`
	CreatedAt time.Time `json:"created_at"`
}

func sftpAddressesPath(webSiteID string) string {
	return "/web-sites/" + url.PathEscape(webSiteID) + "/sftp-addresses"
}

func (c *Client) ListSFTPAddresses(ctx context.Context, webSiteID string) ([]SFTPAddress, error) {
	out := []SFTPAddress{}
	err := ListAll(ctx, c, sftpAddressesPath(webSiteID), url.Values{}, func(p []SFTPAddress) { out = append(out, p...) })
	return out, err
}

func (c *Client) AddSFTPAddress(ctx context.Context, webSiteID, address string) (*SFTPAddress, error) {
	var a SFTPAddress
	r := Request{Method: http.MethodPost, Path: sftpAddressesPath(webSiteID), Body: map[string]any{"address": address}, IdempotencyKey: NewIdempotencyKey()}
	if _, err := c.Do(ctx, r, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func (c *Client) DeleteSFTPAddress(ctx context.Context, webSiteID, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: sftpAddressesPath(webSiteID) + "/" + url.PathEscape(id)}, nil)
	return err
}
