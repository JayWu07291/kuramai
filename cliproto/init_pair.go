package cliproto

import "context"

type InitRequest struct {
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
}

type InitResult struct {
	Env         Env    `json:"env"`
	KeyID       string `json:"key_id"`
	RecoveryKey string `json:"recovery_key"`
}

type PairResult struct {
	Env        Env    `json:"env"`
	PairString string `json:"pair_string"`
}

type RotateKeyRequest struct {
	AccessKeyID     string
	SecretAccessKey string
}

type RotateKeyResult struct {
	Env           Env    `json:"env"`
	KeyID         string `json:"key_id"`
	RecoveryKey   string `json:"recovery_key"`
	Seq           uint64 `json:"seq"`
	LedgerVersion *int64 `json:"ledger_version"`
}

func (c *Client) Init(ctx context.Context, req InitRequest) (Result[InitResult], error) {
	return call[InitResult](ctx, c, invocation{args: []string{
		"init",
		"--endpoint=" + req.Endpoint,
		"--bucket=" + req.Bucket,
		"--access-key=" + req.AccessKeyID,
		"--secret-key=" + req.SecretAccessKey,
	}})
}

func (c *Client) Pair(ctx context.Context) (Result[PairResult], error) {
	return call[PairResult](ctx, c, invocation{args: []string{"pair"}})
}

func (c *Client) RotateKey(ctx context.Context, req RotateKeyRequest) (Result[RotateKeyResult], error) {
	args := []string{"rotate-key"}
	if req != (RotateKeyRequest{}) {
		args = append(args, "--access-key="+req.AccessKeyID, "--secret-key="+req.SecretAccessKey)
	}
	return call[RotateKeyResult](ctx, c, invocation{args: args})
}
