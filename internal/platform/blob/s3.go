package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"example.com/aihr/hrms/internal/platform/sigv4"
)

// S3Config configures the S3-compatible object store driver.
type S3Config struct {
	Endpoint     string
	Region       string
	Bucket       string
	AccessKey    string
	SecretKey    string
	UsePathStyle bool
	HTTPClient   *http.Client
}

// S3Store stores objects in an S3-compatible bucket.
type S3Store struct {
	endpoint     string
	region       string
	bucket       string
	credentials  sigv4.Credentials
	usePathStyle bool
	client       *http.Client
}

// NewS3Store builds the S3-compatible store.
func NewS3Store(config S3Config) (*S3Store, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(config.Endpoint), "/")
	if endpoint == "" || strings.TrimSpace(config.Bucket) == "" || config.AccessKey == "" {
		return nil, errors.New("s3 endpoint, bucket and access key are required")
	}
	region := strings.TrimSpace(config.Region)
	if region == "" {
		region = "us-east-1"
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &S3Store{
		endpoint:     endpoint,
		region:       region,
		bucket:       config.Bucket,
		credentials:  sigv4.Credentials{AccessKeyID: config.AccessKey, SecretAccessKey: config.SecretKey},
		usePathStyle: config.UsePathStyle,
		client:       client,
	}, nil
}

// Put writes an object.
func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	request, err := s.request(ctx, http.MethodPut, key, data)
	if err != nil {
		return err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return errors.New("object store is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return errors.New("object store rejected the write with status " + strconv.Itoa(response.StatusCode))
	}
	return nil
}

// Get reads an object.
func (s *S3Store) Get(ctx context.Context, key string) ([]byte, error) {
	request, err := s.request(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, errors.New("object store is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, errors.New("object store rejected the read with status " + strconv.Itoa(response.StatusCode))
	}
	return io.ReadAll(io.LimitReader(response.Body, 64<<20))
}

// Delete removes an object. Missing objects are treated as success.
func (s *S3Store) Delete(ctx context.Context, key string) error {
	request, err := s.request(ctx, http.MethodDelete, key, nil)
	if err != nil {
		return err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return errors.New("object store is unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return errors.New("object store rejected the delete with status " + strconv.Itoa(response.StatusCode))
	}
	return nil
}

// PresignGet returns a signed download URL valid for the configured TTL.
func (s *S3Store) PresignGet(key string, ttl time.Duration) (string, error) {
	target, err := s.objectURL(key)
	if err != nil {
		return "", err
	}
	expires := int64(ttl / time.Second)
	if expires <= 0 {
		expires = 900
	}
	query := target.Query()
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", s.credentials.AccessKeyID+"/"+time.Now().UTC().Format("20060102")+"/"+s.region+"/s3/aws4_request")
	query.Set("X-Amz-Date", time.Now().UTC().Format("20060102T150405Z"))
	query.Set("X-Amz-Expires", strconv.FormatInt(expires, 10))
	query.Set("X-Amz-SignedHeaders", "host")
	target.RawQuery = query.Encode()
	return target.String(), nil
}

func (s *S3Store) request(ctx context.Context, method, key string, data []byte) (*http.Request, error) {
	target, err := s.objectURL(key)
	if err != nil {
		return nil, err
	}
	body := bytes.NewReader(data)
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	request.Host = target.Host
	hash := sigv4.EmptyPayloadHash
	if len(data) > 0 {
		sum := sha256.Sum256(data)
		hash = hex.EncodeToString(sum[:])
	}
	request.Header.Set("X-Amz-Content-Sha256", hash)
	sigv4.Sign(request, s.credentials, s.region, "s3", time.Now())
	return request, nil
}

func (s *S3Store) objectURL(key string) (*url.URL, error) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if trimmed == "" {
		return nil, errors.New("object key is required")
	}
	escaped := escapeKey(trimmed)
	var raw string
	if s.usePathStyle {
		raw = s.endpoint + "/" + s.bucket + "/" + escaped
	} else {
		endpoint, err := url.Parse(s.endpoint)
		if err != nil {
			return nil, errors.New("invalid object store endpoint")
		}
		endpoint.Host = s.bucket + "." + endpoint.Host
		raw = endpoint.String() + "/" + escaped
	}
	return url.Parse(raw)
}

func escapeKey(key string) string {
	segments := strings.Split(key, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}
