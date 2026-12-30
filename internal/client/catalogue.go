package client

import (
	"context"
	"net/url"
)

// The public catalogue (GET /server-plans, /server-images, ...): what can be
// bought, for every product line. Public: no token. Field names are the API's.

// Availability is carried by every catalogue item. UnavailableReason is an
// OPEN set (not_yet_available, by_request, unpriced, incompatible,
// plan_too_small, not_enabled today); never validate it.
type Availability struct {
	Orderable          bool    `json:"orderable"`
	UnavailableReason  *string `json:"unavailable_reason"`
	UnavailableMessage *string `json:"unavailable_message"`
}

// ServerPlan is one item of GET /server-plans.
type ServerPlan struct {
	Code         string             `json:"code"`
	Name         string             `json:"name"`
	Family       string             `json:"family"`
	VCPU         float64            `json:"vcpu"`
	CPUShare     *float64           `json:"cpu_share"`
	MemoryMB     int64              `json:"memory_mb"`
	DiskGB       int64              `json:"disk_gb"`
	Architecture string             `json:"architecture"`
	Price        *Money             `json:"price"`
	Options      []ServerPlanOption `json:"options"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// ServerPlanOption is one storage option of a server plan; its availability
// is for that plan with that option.
type ServerPlanOption struct {
	Group       string `json:"group"`
	GroupName   string `json:"group_name"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	ExtraDiskGB int64  `json:"extra_disk_gb"`
	Price       Money  `json:"price"`
	Default     bool   `json:"default"`
	Availability
}

// ServerImage is one item of GET /server-images.
type ServerImage struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	OSFamily     string `json:"os_family"`
	OSVersion    string `json:"os_version"`
	Architecture string `json:"architecture"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// LoadBalancerPlan is one item of GET /load-balancer-plans.
type LoadBalancerPlan struct {
	Code                  string `json:"code"`
	Name                  string `json:"name"`
	MaxListeners          int64  `json:"max_listeners"`
	MaxTargetsPerListener int64  `json:"max_targets_per_listener"`
	PublicAddress         bool   `json:"public_address"`
	Price                 *Money `json:"price"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// ObjectStoragePlan is one item of GET /object-storage-plans.
type ObjectStoragePlan struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	StorageGB    int64  `json:"storage_gb"`
	S3Compatible bool   `json:"s3_compatible"`
	Price        *Money `json:"price"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// WebSitePlan is one item of GET /web-site-plans.
type WebSitePlan struct {
	Code        string              `json:"code"`
	Name        string              `json:"name"`
	StorageGB   *int64              `json:"storage_gb"`
	BandwidthGB *int64              `json:"bandwidth_gb"`
	PHPVersion  *string             `json:"php_version"`
	Price       *Money              `json:"price"`
	Options     []WebSitePlanOption `json:"options"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// WebSitePlanOption is one option of one group of a web site plan.
type WebSitePlanOption struct {
	Group     string `json:"group"`
	GroupName string `json:"group_name"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	StorageGB *int64 `json:"storage_gb"`
	Price     Money  `json:"price"`
	Default   bool   `json:"default"`
}

// CertificatePlan is one item of GET /certificate-plans.
type CertificatePlan struct {
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	Brand         *string `json:"brand"`
	Validation    string  `json:"validation"`
	Wildcard      bool    `json:"wildcard"`
	MultiDomain   bool    `json:"multi_domain"`
	IncludedNames *int64  `json:"included_names"`
	MaxNames      *int64  `json:"max_names"`
	TermMonths    int64   `json:"term_months"`
	Price         Money   `json:"price"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// GameTitle is one item of GET /game-titles.
type GameTitle struct {
	Code                string `json:"code"`
	Name                string `json:"name"`
	Category            string `json:"category"`
	MinMemoryMB         *int64 `json:"min_memory_mb"`
	RecommendedMemoryMB *int64 `json:"recommended_memory_mb"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// GameServerPlan is one item of GET /game-server-plans.
type GameServerPlan struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	VCPU      float64 `json:"vcpu"`
	MemoryMB  int64   `json:"memory_mb"`
	StorageGB int64   `json:"storage_gb"`
	Price     Money   `json:"price"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// ManagedServicePlan is one item of GET /managed-service-plans.
type ManagedServicePlan struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Category    string  `json:"category"`
	Unit        struct {
		Code       string `json:"code"`
		Name       string `json:"name"`
		NamePlural string `json:"name_plural"`
	} `json:"unit"`
	Quantity struct {
		Min     int64 `json:"min"`
		Max     int64 `json:"max"`
		Default int64 `json:"default"`
	} `json:"quantity"`
	UnitPrice        *Money                     `json:"unit_price"`
	StorageGBPerUnit *int64                     `json:"storage_gb_per_unit"`
	OnboardingHours  *int64                     `json:"onboarding_hours"`
	Options          []ManagedServicePlanOption `json:"options"`
	Availability
	RegionIDs []string `json:"region_ids"`
}

// ManagedServicePlanOption is one option of one group of a managed service.
type ManagedServicePlanOption struct {
	Group     string `json:"group"`
	GroupName string `json:"group_name"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Price     Money  `json:"price"`
	PerUnit   bool   `json:"per_unit"`
	StorageGB *int64 `json:"storage_gb"`
	Default   bool   `json:"default"`
}

func listCatalogue[T any](ctx context.Context, c *Client, path string, q url.Values) ([]T, error) {
	out := []T{}
	err := ListAll(ctx, c, path, q, func(page []T) { out = append(out, page...) })
	return out, err
}

func (c *Client) ListServerPlans(ctx context.Context) ([]ServerPlan, error) {
	return listCatalogue[ServerPlan](ctx, c, "/server-plans", nil)
}

func (c *Client) ListServerImages(ctx context.Context) ([]ServerImage, error) {
	return listCatalogue[ServerImage](ctx, c, "/server-images", nil)
}

func (c *Client) ListLoadBalancerPlans(ctx context.Context) ([]LoadBalancerPlan, error) {
	return listCatalogue[LoadBalancerPlan](ctx, c, "/load-balancer-plans", nil)
}

func (c *Client) ListObjectStoragePlans(ctx context.Context) ([]ObjectStoragePlan, error) {
	return listCatalogue[ObjectStoragePlan](ctx, c, "/object-storage-plans", nil)
}

func (c *Client) ListWebSitePlans(ctx context.Context) ([]WebSitePlan, error) {
	return listCatalogue[WebSitePlan](ctx, c, "/web-site-plans", nil)
}

func (c *Client) ListCertificatePlans(ctx context.Context) ([]CertificatePlan, error) {
	return listCatalogue[CertificatePlan](ctx, c, "/certificate-plans", nil)
}

// ListGameTitles lists titles; category ("games", "apps", "databases") filters
// server-side when non-empty.
func (c *Client) ListGameTitles(ctx context.Context, category string) ([]GameTitle, error) {
	var q url.Values
	if category != "" {
		q = url.Values{"category": {category}}
	}
	return listCatalogue[GameTitle](ctx, c, "/game-titles", q)
}

func (c *Client) ListGameServerPlans(ctx context.Context) ([]GameServerPlan, error) {
	return listCatalogue[GameServerPlan](ctx, c, "/game-server-plans", nil)
}

func (c *Client) ListManagedServicePlans(ctx context.Context) ([]ManagedServicePlan, error) {
	return listCatalogue[ManagedServicePlan](ctx, c, "/managed-service-plans", nil)
}
