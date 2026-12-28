package cliproto

import "context"

type ImportPreparedRequest struct {
	File string
	Sync bool
}

type ImportPreparedTotals struct {
	TransactionCount int `json:"transaction_count"`
	ImportSummary
}

type ImportPreparedPreview struct {
	ImportPreparedTotals
	SubcategoryCount int `json:"subcategory_count"`
	MerchantCount    int `json:"merchant_count"`
	TagCount         int `json:"tag_count"`
}

type ImportPreparedResult struct {
	ImportPreparedTotals
	AddedSubcategoryCount int    `json:"added_subcategory_count"`
	AddedMerchantCount    int    `json:"added_merchant_count"`
	AddedTagCount         int    `json:"added_tag_count"`
	BackupPath            string `json:"backup_path"`
	LedgerVersion         int64  `json:"ledger_version"`
}

func (c *Client) ImportPrepared(ctx context.Context, req ImportPreparedRequest) (Result[ImportPreparedResult], error) {
	args := []string{"import", "prepared", "--file=" + req.File}
	if req.Sync {
		args = append(args, "--sync")
	}
	return call[ImportPreparedResult](ctx, c, invocation{args: args})
}

func (c *Client) PreviewImportPrepared(ctx context.Context, file string) (Result[ImportPreparedPreview], error) {
	return call[ImportPreparedPreview](ctx, c, invocation{args: []string{"import", "prepared", "--file=" + file, "--preview"}})
}
