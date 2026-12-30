package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ObjectStorage is GET /object-storage: the account's one subscription. ID is
// its order reference. AllowanceEnforced and S3Endpoint are read live and are
// nil until it is active or when the store could not be read.
type ObjectStorage struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Plan   string `json:"plan"`
	Region string `json:"region"`
	Lifecycle
	State             *string           `json:"state"`
	StorageGB         int64             `json:"storage_gb"`
	AllowanceEnforced *bool             `json:"allowance_enforced"`
	S3Endpoint        *string           `json:"s3_endpoint"`
	S3Region          string            `json:"s3_region"`
	S3PathStyle       bool              `json:"s3_path_style"`
	Price             Price             `json:"price"`
	Payment           Payment           `json:"payment"`
	Cancellation      Cancellation      `json:"cancellation"`
	Group             *string           `json:"group"`
	Tags              map[string]string `json:"tags"`
	CreatedAt         time.Time         `json:"created_at"`
}

// ObjectStorageUsage is GET /object-storage/usage. The totals trail writes by
// seconds.
type ObjectStorageUsage struct {
	ObjectStorageID    string `json:"object_storage_id"`
	BytesUsed          int64  `json:"bytes_used"`
	BucketCount        int64  `json:"bucket_count"`
	ObjectCount        int64  `json:"object_count"`
	PercentOfAllowance *int64 `json:"percent_of_allowance"`
}

// ObjectStorageBucket is one bucket. Public is nil in the list (it is read per
// bucket); GetObjectStorageBucket fills it.
type ObjectStorageBucket struct {
	Name            string  `json:"name"`
	ObjectStorageID string  `json:"object_storage_id"`
	Public          *bool   `json:"public"`
	PublicURL       *string `json:"public_url"`
	ObjectCount     int64   `json:"object_count"`
	Bytes           int64   `json:"bytes"`
}

// ObjectStorageAccessKey is an S3 access key id. There is deliberately no
// secret field: no read returns one.
type ObjectStorageAccessKey struct {
	AccessKeyID     string     `json:"access_key_id"`
	ObjectStorageID string     `json:"object_storage_id"`
	CreatedAt       *time.Time `json:"created_at"`
	Description     *string    `json:"description"`
}

// GetObjectStorage is GET /object-storage. A 404 means the account has never
// had a subscription.
func (c *Client) GetObjectStorage(ctx context.Context) (*ObjectStorage, error) {
	var os ObjectStorage
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/object-storage"}, &os); err != nil {
		return nil, err
	}
	return &os, nil
}

// GetObjectStorageUsage is GET /object-storage/usage.
func (c *Client) GetObjectStorageUsage(ctx context.Context) (*ObjectStorageUsage, error) {
	var u ObjectStorageUsage
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/object-storage/usage"}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// ListObjectStorageBuckets reads every page of GET /object-storage/buckets.
func (c *Client) ListObjectStorageBuckets(ctx context.Context) ([]ObjectStorageBucket, error) {
	var out []ObjectStorageBucket
	err := ListAll(ctx, c, "/object-storage/buckets", nil, func(page []ObjectStorageBucket) { out = append(out, page...) })
	return out, err
}

// GetObjectStorageBucket is GET /object-storage/buckets/{name}, with Public set.
func (c *Client) GetObjectStorageBucket(ctx context.Context, name string) (*ObjectStorageBucket, error) {
	var b ObjectStorageBucket
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/object-storage/buckets/" + url.PathEscape(name)}, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// ListObjectStorageAccessKeys reads every page of GET /object-storage/access-keys.
func (c *Client) ListObjectStorageAccessKeys(ctx context.Context) ([]ObjectStorageAccessKey, error) {
	var out []ObjectStorageAccessKey
	err := ListAll(ctx, c, "/object-storage/access-keys", nil, func(page []ObjectStorageAccessKey) { out = append(out, page...) })
	return out, err
}

// ObjectStorageAccessKeyCreated is the 201 of POST
// /object-storage/access-keys: the new key WITH its secret, which no later
// read returns (and a replay of the request is 409 secret_not_replayable).
type ObjectStorageAccessKeyCreated struct {
	AccessKeyID     string    `json:"access_key_id"`
	SecretAccessKey string    `json:"secret_access_key"`
	ObjectStorageID string    `json:"object_storage_id"`
	CreatedAt       time.Time `json:"created_at"`
	Description     *string   `json:"description"`
}

// CreateObjectStorageAccessKey is POST /object-storage/access-keys (scope
// object_storage:credentials). description may be nil (sent as null). The
// caller passes the Idempotency-Key; see CreateToken for what a retry meets.
func (c *Client) CreateObjectStorageAccessKey(ctx context.Context, description *string, idempotencyKey string) (*ObjectStorageAccessKeyCreated, error) {
	body := struct {
		Description *string `json:"description"`
	}{description}
	var k ObjectStorageAccessKeyCreated
	if _, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/object-storage/access-keys", Body: body, IdempotencyKey: idempotencyKey}, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// GetObjectStorageAccessKey is GET /object-storage/access-keys/{id}: never a
// secret. 404 when it is not this account's (or no longer exists).
func (c *Client) GetObjectStorageAccessKey(ctx context.Context, id string) (*ObjectStorageAccessKey, error) {
	var k ObjectStorageAccessKey
	if _, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/object-storage/access-keys/" + url.PathEscape(id)}, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// DeleteObjectStorageAccessKey is DELETE /object-storage/access-keys/{id}:
// revoked at once; 404 when it is not there.
func (c *Client) DeleteObjectStorageAccessKey(ctx context.Context, id string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodDelete, Path: "/object-storage/access-keys/" + url.PathEscape(id), Idempotent: true}, nil)
	return err
}
