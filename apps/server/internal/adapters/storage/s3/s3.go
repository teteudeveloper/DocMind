// Package s3 is an ObjectStorage on the S3 API: AWS S3 or any S3-compatible service.
//
// Layout: s3://<bucket>/<tenant_id>/<key>. A failure of the service is ProviderUnavailable; a
// missing object is NotFound.
package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"docmind/server/internal/adapters/storage"
	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

type Config struct {
	Bucket          string
	Endpoint        string // empty for AWS; otherwise http(s)://host[:port] or host[:port]
	Region          string
	AccessKeyID     string // empty: credentials from the environment / instance role
	SecretAccessKey string
	PathStyle       bool
	CreateBucket    bool // create the bucket at start-up (a local service, not the cloud)
	UseSSL          bool // used when Endpoint has no scheme
	Timeout         time.Duration
}

type Storage struct {
	client *minio.Client
	bucket string
	region string
}

var _ ports.ObjectStorage = (*Storage)(nil)

func unavailable() error { return domain.ProviderUnavailable("The object storage is not available.") }

// endpoint returns host[:port] and whether to use TLS.
func endpoint(cfg Config) (string, bool, error) {
	raw := strings.TrimSpace(cfg.Endpoint)
	if raw == "" {
		return "s3.amazonaws.com", true, nil
	}
	if !strings.Contains(raw, "://") {
		return strings.TrimRight(raw, "/"), cfg.UseSSL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false, fmt.Errorf("invalid S3 endpoint %q", raw)
	}
	return u.Host, u.Scheme == "https", nil
}

// New builds the client. With CreateBucket it creates the bucket when missing.
func New(ctx context.Context, cfg Config) (*Storage, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("the S3 bucket is required")
	}
	host, secure, err := endpoint(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	var creds *credentials.Credentials
	if cfg.AccessKeyID != "" {
		creds = credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, "")
	} else {
		creds = credentials.NewChainCredentials([]credentials.Provider{
			&credentials.EnvAWS{}, &credentials.EnvMinio{}, &credentials.FileAWSCredentials{}, &credentials.IAM{},
		})
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport, err := minio.DefaultTransport(secure)
	if err != nil {
		return nil, err
	}
	transport.ResponseHeaderTimeout = timeout
	client, err := minio.New(host, &minio.Options{
		Creds: creds, Secure: secure, Region: cfg.Region, BucketLookup: lookup,
		Transport: transport, MaxRetries: 3,
	})
	if err != nil {
		return nil, err
	}
	s := &Storage{client: client, bucket: cfg.Bucket, region: cfg.Region}
	if cfg.CreateBucket {
		if err := s.EnsureBucket(ctx); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func objectKey(tc ports.TC, key string) (string, error) {
	clean, err := storage.ValidateKey(key)
	if err != nil {
		return "", err
	}
	return tc.TenantID.String() + "/" + clean, nil
}

func objectPrefix(tc ports.TC, prefix string) (string, error) {
	clean, err := storage.ValidatePrefix(prefix)
	if err != nil {
		return "", err
	}
	return tc.TenantID.String() + "/" + clean + "/", nil
}

func isMissing(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchKey" || resp.Code == "NotFound" || resp.StatusCode == http.StatusNotFound
}

func fail(op string, err error) error {
	slog.Warn("S3 request failed", "op", op, "code", minio.ToErrorResponse(err).Code)
	return unavailable()
}

func (s *Storage) Put(ctx context.Context, tc ports.TC, key string, data []byte, contentType string) error {
	full, err := objectKey(tc, key)
	if err != nil {
		return err
	}
	_, err = s.client.PutObject(ctx, s.bucket, full, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fail("put", err)
	}
	return nil
}

func (s *Storage) Get(ctx context.Context, tc ports.TC, key string) ([]byte, error) {
	full, err := objectKey(tc, key)
	if err != nil {
		return nil, err
	}
	obj, err := s.client.GetObject(ctx, s.bucket, full, minio.GetObjectOptions{})
	if err != nil {
		if isMissing(err) {
			return nil, domain.NotFound("Object '%s' does not exist.", key)
		}
		return nil, fail("get", err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		if isMissing(err) {
			return nil, domain.NotFound("Object '%s' does not exist.", key)
		}
		return nil, fail("get", err)
	}
	return data, nil
}

func (s *Storage) Delete(ctx context.Context, tc ports.TC, key string) error {
	full, err := objectKey(tc, key)
	if err != nil {
		return err
	}
	if err := s.client.RemoveObject(ctx, s.bucket, full, minio.RemoveObjectOptions{}); err != nil && !isMissing(err) {
		return fail("delete", err)
	}
	return nil
}

// DeletePrefix deletes every object whose key starts with prefix/. Returns how many.
func (s *Storage) DeletePrefix(ctx context.Context, tc ports.TC, prefix string) (int, error) {
	start, err := objectPrefix(tc, prefix)
	if err != nil {
		return 0, err
	}
	objects := make(chan minio.ObjectInfo)
	var listErr error
	listed := 0
	go func() {
		defer close(objects)
		for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: start, Recursive: true}) {
			if obj.Err != nil {
				listErr = obj.Err
				return
			}
			listed++
			objects <- obj
		}
	}()
	failed := 0
	for e := range s.client.RemoveObjects(ctx, s.bucket, objects, minio.RemoveObjectsOptions{}) {
		if e.Err != nil {
			failed++
		}
	}
	if listErr != nil {
		return 0, fail("list", listErr)
	}
	return listed - failed, nil
}

// Ping returns ProviderUnavailable if the bucket is not reachable (readiness check).
func (s *Storage) Ping(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fail("head_bucket", err)
	}
	if !ok {
		return domain.ProviderUnavailable("The object storage bucket does not exist.")
	}
	return nil
}

// EnsureBucket creates the bucket if it does not exist.
func (s *Storage) EnsureBucket(ctx context.Context) error {
	ok, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fail("head_bucket", err)
	}
	if ok {
		return nil
	}
	if err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{Region: s.region}); err != nil {
		return fail("create_bucket", err)
	}
	return nil
}
