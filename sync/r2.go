package sync

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxErrorBody       = 512
	DefaultHTTPTimeout = 30 * time.Second
)

type S3Config struct {
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	HTTP            *http.Client
	Timeout         time.Duration
	Now             func() time.Time
}

type ObjectMeta struct {
	Key          string
	LastModified time.Time
	Size         int64
}

type S3Client interface {
	PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error
	GetObject(ctx context.Context, key string) ([]byte, error)
	ListObjectsV2(ctx context.Context, prefix, startAfter string) ([]ObjectMeta, error)
	DeleteObject(ctx context.Context, key string) error
}

type s3Client struct {
	cfg    S3Config
	signer signer
}

func NewS3Client(cfg S3Config) S3Client {
	if cfg.HTTP == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = DefaultHTTPTimeout
		}
		cfg.HTTP = &http.Client{Timeout: timeout}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &s3Client{cfg: cfg, signer: signer{accessKeyID: cfg.AccessKeyID, secretAccessKey: cfg.SecretAccessKey, region: "auto", service: "s3"}}
}

func (c *s3Client) do(ctx context.Context, method, key string, query url.Values, header http.Header, body []byte) (int, []byte, error) {
	u, err := url.Parse(strings.TrimRight(c.cfg.Endpoint, "/"))
	if err != nil {
		return 0, nil, fmt.Errorf("R2 endpoint：%w", err)
	}
	u.Path += "/" + c.cfg.Bucket + "/" + key
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(req.Header, header)
	c.signer.sign(req, hexSHA256(body), c.cfg.Now())
	resp, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

type HTTPStatusError struct {
	Op, Key string
	Status  int
	Body    string
}

func (e HTTPStatusError) Error() string {
	return fmt.Sprintf("%s %s：HTTP %d %s", e.Op, e.Key, e.Status, e.Body)
}

func statusErr(op, key string, status int, body []byte) error {
	switch status {
	case http.StatusForbidden:
		return fmt.Errorf("%s %s：%w", op, key, ErrAuthFailed)
	case http.StatusNotFound:
		return fmt.Errorf("%s %s：%w", op, key, ErrObjectNotFound)
	}
	if len(body) > maxErrorBody {
		body = body[:maxErrorBody]
	}
	return HTTPStatusError{Op: op, Key: key, Status: status, Body: strings.TrimSpace(string(body))}
}

func (c *s3Client) PutObjectIfNoneMatch(ctx context.Context, key string, body []byte) error {
	status, data, err := c.do(ctx, http.MethodPut, key, nil, http.Header{"If-None-Match": {"*"}}, body)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	case http.StatusPreconditionFailed, http.StatusConflict:
		return fmt.Errorf("PutObject %s：HTTP %d：%w", key, status, ErrPreconditionFailed)
	}
	return statusErr("PutObject", key, status, data)
}

func (c *s3Client) GetObject(ctx context.Context, key string) ([]byte, error) {
	status, data, err := c.do(ctx, http.MethodGet, key, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, statusErr("GetObject", key, status, data)
	}
	return data, nil
}

func (c *s3Client) DeleteObject(ctx context.Context, key string) error {
	status, data, err := c.do(ctx, http.MethodDelete, key, nil, nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return statusErr("DeleteObject", key, status, data)
	}
	return nil
}

type listBucketResult struct {
	Contents []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		Size         int64  `xml:"Size"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

func (c *s3Client) ListObjectsV2(ctx context.Context, prefix, startAfter string) ([]ObjectMeta, error) {
	var out []ObjectMeta
	token := ""
	for {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if startAfter != "" && token == "" {
			q.Set("start-after", startAfter)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		status, data, err := c.do(ctx, http.MethodGet, "", q, nil, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, statusErr("ListObjectsV2", prefix, status, data)
		}
		var page listBucketResult
		if err := xml.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("ListObjectsV2 回應不是 XML：%w", err)
		}
		for _, obj := range page.Contents {
			mod, err := time.Parse(time.RFC3339Nano, obj.LastModified)
			if err != nil {
				return nil, fmt.Errorf("ListObjectsV2 %s 的 LastModified %q：%w", obj.Key, obj.LastModified, err)
			}
			out = append(out, ObjectMeta{Key: obj.Key, LastModified: mod, Size: obj.Size})
		}
		if !page.IsTruncated {
			return out, nil
		}
		if page.NextContinuationToken == "" || page.NextContinuationToken == token {
			return nil, fmt.Errorf("ListObjectsV2 回報還有下一頁卻沒有新的 continuation token")
		}
		token = page.NextContinuationToken
	}
}
