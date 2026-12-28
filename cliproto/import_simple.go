package cliproto

import "context"

type SimpleAccountingSource struct {
	CSVPath string
	MapPath string
}

type ImportSimpleAccountingRequest struct {
	SimpleAccountingSource
	Sync bool
}

type SimpleAccountingSummary struct {
	Count               int    `json:"count"`
	ExpenseCount        int    `json:"expense_count"`
	ExpenseTotalMilli   int64  `json:"expense_total_milli"`
	IncomeCount         int    `json:"income_count"`
	IncomeTotalMilli    int64  `json:"income_total_milli"`
	OpeningBalanceMilli int64  `json:"opening_balance_milli"`
	StartDate           string `json:"start_date"`
	EndDate             string `json:"end_date"`
}

type SimpleAccountingImport struct {
	SimpleAccountingSummary
	BackupPath    string `json:"backup_path"`
	LedgerVersion int64  `json:"ledger_version"`
}

type SimpleCategory struct {
	Kind   string `json:"kind"`
	Major  string `json:"major"`
	Minor  string `json:"minor"`
	Detail string `json:"detail"`
}

type UnmappedSimpleCategory struct {
	SimpleCategory
	Count int `json:"count"`
}

type MultiMappedSimpleCategory struct {
	SimpleCategory
	SubcategoryIDs []string `json:"subcategory_ids"`
	Count          int      `json:"count"`
}

type SimpleAccountingPreview struct {
	SimpleAccountingSummary
	Unmapped    []UnmappedSimpleCategory    `json:"unmapped"`
	MultiMapped []MultiMappedSimpleCategory `json:"multi_mapped"`
}

func (s SimpleAccountingSource) args(extra ...string) []string {
	return append([]string{"import", "simple-accounting", "--file=" + s.CSVPath, "--map=" + s.MapPath}, extra...)
}

func (c *Client) PreviewSimpleAccounting(ctx context.Context, src SimpleAccountingSource) (Result[SimpleAccountingPreview], error) {
	return call[SimpleAccountingPreview](ctx, c, invocation{args: src.args("--preview")})
}

func (c *Client) ImportSimpleAccounting(ctx context.Context, req ImportSimpleAccountingRequest) (Result[SimpleAccountingImport], error) {
	args := req.args()
	if req.Sync {
		args = append(args, "--sync")
	}
	return call[SimpleAccountingImport](ctx, c, invocation{args: args})
}
