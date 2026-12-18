// Package storage abstracts S3-compatible object storage.
package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ObjectStore is the minimal interface the application needs.
type ObjectStore interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	// PresignGet returns a short-lived URL. downloadName sets Content-Disposition when non-empty.
	PresignGet(ctx context.Context, key string, ttl time.Duration, downloadName string, inline bool) (string, error)
	Ping(ctx context.Context) error
}

// S3Config configures the S3 store.
type S3Config struct {
	Endpoint, PublicEndpoint string
	AccessKey, SecretKey     string
	Bucket, Region           string
	UseSSL, PublicUseSSL     bool
	// CreateBucket creates the bucket when missing (needs admin rights). Turn off for hosted S3 with scoped keys.
	CreateBucket bool
}

type S3Store struct {
	client  *minio.Client
	signer  *minio.Client // configured with the public endpoint, used only to presign
	bucket  string
}

func NewS3(ctx context.Context, c S3Config) (*S3Store, error) {
	creds := credentials.NewStaticV4(c.AccessKey, c.SecretKey, "")
	client, err := minio.New(c.Endpoint, &minio.Options{Creds: creds, Secure: c.UseSSL, Region: c.Region})
	if err != nil {
		return nil, err
	}
	signer, err := minio.New(c.PublicEndpoint, &minio.Options{Creds: creds, Secure: c.PublicUseSSL, Region: c.Region})
	if err != nil {
		return nil, err
	}
	s := &S3Store{client: client, signer: signer, bucket: c.Bucket}
	if !c.CreateBucket {
		return s, nil
	}
	exists, err := client.BucketExists(ctx, c.Bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket: %w", err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, c.Bucket, minio.MakeBucketOptions{Region: c.Region}); err != nil {
			return nil, fmt.Errorf("create bucket: %w", err)
		}
	}
	return s, nil
}

func (s *S3Store) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

func (s *S3Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	return s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

func (s *S3Store) PresignGet(ctx context.Context, key string, ttl time.Duration, name string, inline bool) (string, error) {
	params := url.Values{}
	if name != "" {
		disp := "attachment"
		if inline {
			disp = "inline"
		}
		params.Set("response-content-disposition", fmt.Sprintf(`%s; filename="%s"`, disp, sanitizeFilename(name)))
	}
	u, err := s.signer.PresignedGetObject(ctx, s.bucket, key, ttl, params)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (s *S3Store) Ping(ctx context.Context) error {
	_, err := s.client.BucketExists(ctx, s.bucket)
	return err
}

func sanitizeFilename(n string) string {
	out := make([]rune, 0, len(n))
	for _, r := range n {
		if r < 32 || r == '"' || r == '\\' || r > 126 {
			r = '_'
		}
		out = append(out, r)
	}
	return string(out)
}

// MemoryStore is an in-memory ObjectStore used in tests and for local experiments without S3.
type MemoryStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func NewMemory() *MemoryStore { return &MemoryStore{data: map[string][]byte{}} }

func (m *MemoryStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = b
	return nil
}

func (m *MemoryStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[key]
	if !ok {
		return nil, fmt.Errorf("object %s not found", key)
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *MemoryStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *MemoryStore) PresignGet(_ context.Context, key string, ttl time.Duration, _ string, _ bool) (string, error) {
	return fmt.Sprintf("memory://%s?expires=%d", key, int(ttl.Seconds())), nil
}

func (m *MemoryStore) Ping(context.Context) error { return nil }

func (m *MemoryStore) Has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.data[key]
	return ok
}
