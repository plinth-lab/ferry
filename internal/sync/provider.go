package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ferry/internal/config"
)

// ErrNotFound indicates the requested remote object does not exist yet.
var ErrNotFound = errors.New("remote object not found")

// Provider abstracts minimal object storage operations across WebDAV and S3/R2 backends.
type Provider interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, data []byte) error
	List(ctx context.Context, prefix string) ([]string, error)
	Test(ctx context.Context) error
}

// NewProvider instantiates a concrete sync provider from device-local SyncConfig.
func NewProvider(cfg config.SyncConfig) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "webdav", "":
		return NewWebDAVProvider(cfg.Endpoint, cfg.Prefix, cfg.Username, cfg.Password)
	case "s3":
		return NewS3Provider(cfg.Endpoint, cfg.Bucket, cfg.Region, cfg.Prefix, cfg.AccessKey, cfg.SecretKey)
	default:
		return nil, fmt.Errorf("不支持的云同步协议: %s", cfg.Provider)
	}
}

func cleanKey(key string) string {
	key = strings.TrimSpace(key)
	key = strings.TrimPrefix(key, "/")
	return key
}
