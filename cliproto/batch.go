package cliproto

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type OperationName string

const (
	OpTxAdd                OperationName = "tx_add"
	OpTxEdit               OperationName = "tx_edit"
	OpTxDelete             OperationName = "tx_delete"
	OpCashCountAdd         OperationName = "cash_count_add"
	OpCashCountEdit        OperationName = "cash_count_edit"
	OpCashCountDelete      OperationName = "cash_count_delete"
	OpOpeningBalanceSet    OperationName = "opening_balance_set"
	OpAccountAdd           OperationName = "account_add"
	OpAccountEdit          OperationName = "account_edit"
	OpAccountArchive       OperationName = "account_archive"
	OpAccountUnarchive     OperationName = "account_unarchive"
	OpCategoryAdd          OperationName = "category_add"
	OpCategoryEdit         OperationName = "category_edit"
	OpCategoryArchive      OperationName = "category_archive"
	OpCategoryUnarchive    OperationName = "category_unarchive"
	OpSubcategoryAdd       OperationName = "subcategory_add"
	OpSubcategoryEdit      OperationName = "subcategory_edit"
	OpSubcategoryArchive   OperationName = "subcategory_archive"
	OpSubcategoryUnarchive OperationName = "subcategory_unarchive"
	OpMerchantAdd          OperationName = "merchant_add"
	OpMerchantEdit         OperationName = "merchant_edit"
	OpTagAdd               OperationName = "tag_add"
	OpTagEdit              OperationName = "tag_edit"
	OpBudgetSet            OperationName = "budget_set"
	OpBudgetClear          OperationName = "budget_clear"
	OpRecurringAdd         OperationName = "recurring_add"
	OpRecurringEdit        OperationName = "recurring_edit"
	OpRecurringStop        OperationName = "recurring_stop"
	OpRecurringResume      OperationName = "recurring_resume"
)

type Operation interface {
	Operation() OperationName
}

func (TxAddRequest) Operation() OperationName                { return OpTxAdd }
func (TxEditRequest) Operation() OperationName               { return OpTxEdit }
func (TxDeleteRequest) Operation() OperationName             { return OpTxDelete }
func (CashCountAddRequest) Operation() OperationName         { return OpCashCountAdd }
func (CashCountEditRequest) Operation() OperationName        { return OpCashCountEdit }
func (CashCountDeleteRequest) Operation() OperationName      { return OpCashCountDelete }
func (OpeningBalanceSetRequest) Operation() OperationName    { return OpOpeningBalanceSet }
func (AccountAddRequest) Operation() OperationName           { return OpAccountAdd }
func (AccountEditRequest) Operation() OperationName          { return OpAccountEdit }
func (AccountArchiveRequest) Operation() OperationName       { return OpAccountArchive }
func (AccountUnarchiveRequest) Operation() OperationName     { return OpAccountUnarchive }
func (CategoryAddRequest) Operation() OperationName          { return OpCategoryAdd }
func (CategoryEditRequest) Operation() OperationName         { return OpCategoryEdit }
func (CategoryArchiveRequest) Operation() OperationName      { return OpCategoryArchive }
func (CategoryUnarchiveRequest) Operation() OperationName    { return OpCategoryUnarchive }
func (SubcategoryAddRequest) Operation() OperationName       { return OpSubcategoryAdd }
func (SubcategoryEditRequest) Operation() OperationName      { return OpSubcategoryEdit }
func (SubcategoryArchiveRequest) Operation() OperationName   { return OpSubcategoryArchive }
func (SubcategoryUnarchiveRequest) Operation() OperationName { return OpSubcategoryUnarchive }
func (MerchantAddRequest) Operation() OperationName          { return OpMerchantAdd }
func (MerchantEditRequest) Operation() OperationName         { return OpMerchantEdit }
func (TagAddRequest) Operation() OperationName               { return OpTagAdd }
func (TagEditRequest) Operation() OperationName              { return OpTagEdit }
func (BudgetSetRequest) Operation() OperationName            { return OpBudgetSet }
func (BudgetClearRequest) Operation() OperationName          { return OpBudgetClear }
func (RecurringAddRequest) Operation() OperationName         { return OpRecurringAdd }
func (RecurringEditRequest) Operation() OperationName        { return OpRecurringEdit }
func (RecurringStopRequest) Operation() OperationName        { return OpRecurringStop }
func (RecurringResumeRequest) Operation() OperationName      { return OpRecurringResume }

var operationDecoders = map[OperationName]func(json.RawMessage) (Operation, error){
	OpTxAdd:                decodeOperation[TxAddRequest],
	OpTxEdit:               decodeOperation[TxEditRequest],
	OpTxDelete:             decodeOperation[TxDeleteRequest],
	OpCashCountAdd:         decodeOperation[CashCountAddRequest],
	OpCashCountEdit:        decodeOperation[CashCountEditRequest],
	OpCashCountDelete:      decodeOperation[CashCountDeleteRequest],
	OpOpeningBalanceSet:    decodeOperation[OpeningBalanceSetRequest],
	OpAccountAdd:           decodeOperation[AccountAddRequest],
	OpAccountEdit:          decodeOperation[AccountEditRequest],
	OpAccountArchive:       decodeOperation[AccountArchiveRequest],
	OpAccountUnarchive:     decodeOperation[AccountUnarchiveRequest],
	OpCategoryAdd:          decodeOperation[CategoryAddRequest],
	OpCategoryEdit:         decodeOperation[CategoryEditRequest],
	OpCategoryArchive:      decodeOperation[CategoryArchiveRequest],
	OpCategoryUnarchive:    decodeOperation[CategoryUnarchiveRequest],
	OpSubcategoryAdd:       decodeOperation[SubcategoryAddRequest],
	OpSubcategoryEdit:      decodeOperation[SubcategoryEditRequest],
	OpSubcategoryArchive:   decodeOperation[SubcategoryArchiveRequest],
	OpSubcategoryUnarchive: decodeOperation[SubcategoryUnarchiveRequest],
	OpMerchantAdd:          decodeOperation[MerchantAddRequest],
	OpMerchantEdit:         decodeOperation[MerchantEditRequest],
	OpTagAdd:               decodeOperation[TagAddRequest],
	OpTagEdit:              decodeOperation[TagEditRequest],
	OpBudgetSet:            decodeOperation[BudgetSetRequest],
	OpBudgetClear:          decodeOperation[BudgetClearRequest],
	OpRecurringAdd:         decodeOperation[RecurringAddRequest],
	OpRecurringEdit:        decodeOperation[RecurringEditRequest],
	OpRecurringStop:        decodeOperation[RecurringStopRequest],
	OpRecurringResume:      decodeOperation[RecurringResumeRequest],
}

func decodeOperation[T Operation](raw json.RawMessage) (Operation, error) {
	var op T
	err := decodeStrict(raw, &op)
	return op, err
}

func decodeStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

type BatchApplyRequest struct {
	Operations []Operation
}

type operationEnvelope struct {
	Op    OperationName   `json:"op"`
	Input json.RawMessage `json:"input,omitempty"`
}

type batchEnvelope struct {
	Operations []operationEnvelope `json:"operations"`
}

func (r BatchApplyRequest) MarshalJSON() ([]byte, error) {
	out := batchEnvelope{Operations: make([]operationEnvelope, len(r.Operations))}
	for i, op := range r.Operations {
		raw, err := marshal(op)
		if err != nil {
			return nil, fmt.Errorf("第 %d 筆操作：%w", i+1, err)
		}
		if raw = bytes.TrimSpace(raw); isNull(raw) {
			return nil, fmt.Errorf("第 %d 筆操作是 nil", i+1)
		}
		out.Operations[i] = operationEnvelope{Op: op.Operation(), Input: raw}
	}
	return marshal(out)
}

func (r *BatchApplyRequest) UnmarshalJSON(raw []byte) error {
	var in batchEnvelope
	if err := decodeStrict(raw, &in); err != nil {
		return err
	}
	r.Operations = make([]Operation, len(in.Operations))
	for i, item := range in.Operations {
		op, err := item.decode()
		if err != nil {
			return fmt.Errorf("第 %d 筆操作：%w", i+1, err)
		}
		r.Operations[i] = op
	}
	return nil
}

func (e operationEnvelope) decode() (Operation, error) {
	decode, ok := operationDecoders[e.Op]
	if !ok {
		return nil, fmt.Errorf("不認得的 op %q", e.Op)
	}
	if isNull(e.Input) {
		if e.Op == OpBudgetClear {
			return BudgetClearRequest{}, nil
		}
		return nil, errors.New("缺少 input")
	}
	op, err := decode(e.Input)
	if err != nil {
		return nil, fmt.Errorf("%s：%w", e.Op, err)
	}
	return op, nil
}

type OperationResult struct {
	Op               OperationName `json:"op"`
	ID               string        `json:"id"`
	IdempotentReplay bool          `json:"idempotent_replay"`
}

type BatchApplyResult struct {
	LedgerVersion         int64             `json:"ledger_version"`
	AppliedCount          int               `json:"applied_count"`
	Results               []OperationResult `json:"results"`
	ChangedTransactionIDs []string          `json:"changed_transaction_ids"`
}

func (c *Client) BatchApply(ctx context.Context, req BatchApplyRequest, opts RatedWriteOptions) (Result[BatchApplyResult], error) {
	return call[BatchApplyResult](ctx, c, invocation{args: append([]string{"batch", "apply"}, opts.args()...), input: req})
}
