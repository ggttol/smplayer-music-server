package storage

import (
	"context"
	"io"
	"net/http"
	"time"

	"smplayer/internal/cd2"
)

// CD2 adapts a CloudDrive2 client to the Source interface.
type CD2 struct {
	Client *cd2.Client
}

// NewCD2 wraps a CloudDrive2 client as a storage.Source.
func NewCD2(c *cd2.Client) *CD2 { return &CD2{Client: c} }

func (c *CD2) Mode() string                   { return "cd2" }
func (c *CD2) Ready() bool                    { return c.Client != nil && c.Client.Ready() }
func (c *CD2) Pace(ctx context.Context) error { return c.Client.Pace(ctx) }
func (c *CD2) Hold() func()                   { return c.Client.Hold() }
func (c *CD2) Playing(g time.Duration) bool   { return c.Client.Playing(g) }
func (c *CD2) Input(rel string) (string, error) {
	return c.Client.URL(rel)
}

func (c *CD2) Read(ctx context.Context, rel string, limit int64, paced bool) ([]byte, error) {
	if paced {
		if err := c.Client.Pace(ctx); err != nil {
			return nil, err
		}
	}
	u, err := c.Client.URL(rel)
	if err != nil {
		return nil, err
	}
	rctx := ctx
	if paced {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPStatusError{Code: resp.StatusCode}
	}
	if limit <= 0 {
		limit = 40 << 20
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (c *CD2) OpenLocal(string) (LocalFile, error) {
	return nil, ErrRemote
}

// FetchRange performs a single upstream HTTP range request without hidden
// retries; callers control retry policy explicitly.
func (c *CD2) FetchRange(ctx context.Context, method, rel, rangeHdr, ifRange string) (*http.Response, error) {
	u, err := c.Client.URL(rel)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	if rangeHdr != "" {
		req.Header.Set("Range", rangeHdr)
	}
	if ifRange != "" {
		req.Header.Set("If-Range", ifRange)
	}
	return c.Client.HTTP.Do(req)
}
