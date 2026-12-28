package cliproto

import "context"

type VersionResult struct {
	Version string `json:"version"`
}

func (c *Client) Version(ctx context.Context) (Result[VersionResult], error) {
	return call[VersionResult](ctx, c, invocation{args: []string{"version"}})
}
