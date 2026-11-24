package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type Item struct {
	SubmissionID string
	Change       rules.Change
	Failed       string
	Conflict     bool
	Theirs       rules.StoredTransaction
}

func (it Item) TxID() string { return TxIDOf(it.Change) }

func (it Item) Submission() Submission {
	return Submission{ID: it.SubmissionID, Changes: []rules.Change{it.Change}}
}

func TxIDOf(c rules.Change) string {
	switch c := c.(type) {
	case rules.NewTransaction:
		return c.TxID
	case rules.EditTransaction:
		return c.TxID
	case rules.DeleteTransaction:
		return c.TxID
	}
	return ""
}

type Queue struct {
	mu    sync.Mutex
	path  string
	items []Item

	running sync.Mutex
	sending string
}

const queueFile = "queue.json"

func OpenQueue(dir string) (*Queue, error) {
	q := &Queue{}
	if dir == "" {
		return q, nil
	}
	q.path = filepath.Join(dir, queueFile)
	data, err := os.ReadFile(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	if q.items, err = decodeQueue(data); err != nil {
		return nil, fmt.Errorf("讀不出排隊中的交易（%s）：%w", q.path, err)
	}
	return q, nil
}

func (q *Queue) Items() []Item {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.items)
}

func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *Queue) Item(txID string) (Item, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := q.index(txID)
	if i < 0 {
		return Item{}, false
	}
	return q.items[i], true
}

func (q *Queue) index(txID string) int {
	return slices.IndexFunc(q.items, func(it Item) bool { return it.TxID() == txID })
}

func (q *Queue) Put(sub Submission) error {
	if len(sub.Changes) != 1 || TxIDOf(sub.Changes[0]) == "" {
		return errors.New("佇列只收 1 筆交易的新增、修改或刪除")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	c := sub.Changes[0]
	i := q.index(TxIDOf(c))
	if i < 0 {
		return q.write(append(slices.Clone(q.items), Item{SubmissionID: sub.ID, Change: c}))
	}
	if q.items[i].SubmissionID == q.sending {
		return errors.New("這筆交易正在送出，送出後再改")
	}
	merged, keep, err := merge(q.items[i], c)
	if err != nil {
		return err
	}
	items := slices.Clone(q.items)
	if !keep {
		return q.write(slices.Delete(items, i, i+1))
	}
	items[i] = Item{SubmissionID: sub.ID, Change: merged}
	return q.write(items)
}

func merge(queued Item, next rules.Change) (rules.Change, bool, error) {
	switch q := queued.Change.(type) {
	case rules.NewTransaction:
		switch n := next.(type) {
		case rules.EditTransaction:
			q.Entry = n.Entry
			return q, true, nil
		case rules.DeleteTransaction:
			return nil, false, nil
		}
	case rules.EditTransaction:
		seen := q.SeenVersion
		if queued.Conflict {
			seen = seenVersionOf(next)
		}
		switch n := next.(type) {
		case rules.EditTransaction:
			q.Entry, q.SeenVersion = n.Entry, seen
			return q, true, nil
		case rules.DeleteTransaction:
			return rules.DeleteTransaction{TxID: q.TxID, SeenVersion: seen}, true, nil
		}
	case rules.DeleteTransaction:
		if n, ok := next.(rules.DeleteTransaction); ok && queued.Conflict {
			return n, true, nil
		}
	}
	return nil, false, errors.New("這筆交易已經排入刪除，不能再改")
}

func seenVersionOf(c rules.Change) int {
	switch c := c.(type) {
	case rules.EditTransaction:
		return c.SeenVersion
	case rules.DeleteTransaction:
		return c.SeenVersion
	}
	return 0
}

func (q *Queue) Drop(txID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.write(slices.DeleteFunc(slices.Clone(q.items), func(it Item) bool { return it.TxID() == txID }))
}

func (q *Queue) Clear() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.write(nil)
}

func (q *Queue) Retry(txID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if i := q.index(txID); i >= 0 {
		q.items[i].Failed, q.items[i].Conflict, q.items[i].Theirs = "", false, rules.StoredTransaction{}
	}
}

func (it Item) CanKeepMine() bool { return it.Conflict && it.Theirs.DeletedAt == nil }

func (q *Queue) KeepMine(txID string) (Item, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i, err := q.conflict(txID)
	if err != nil {
		return Item{}, err
	}
	it := q.items[i]
	if !it.CanKeepMine() {
		return Item{}, fmt.Errorf("別台已刪除交易 %s，只能保留別台的版本", txID)
	}
	kept := Item{SubmissionID: NewID()}
	switch c := it.Change.(type) {
	case rules.EditTransaction:
		c.SeenVersion = it.Theirs.Version
		kept.Change = c
	case rules.DeleteTransaction:
		c.SeenVersion = it.Theirs.Version
		kept.Change = c
	default:
		return Item{}, fmt.Errorf("交易 %s 的衝突不是修改或刪除", txID)
	}
	items := slices.Clone(q.items)
	items[i] = kept
	if err := q.write(items); err != nil {
		return Item{}, err
	}
	return kept, nil
}

func DeletedOnBothSides(c rules.Change, err error) bool {
	var conflict *rules.ConflictError
	_, deleting := c.(rules.DeleteTransaction)
	return deleting && errors.As(err, &conflict) && conflict.Theirs.DeletedAt != nil
}

func (q *Queue) KeepTheirs(txID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	i, err := q.conflict(txID)
	if err != nil {
		return err
	}
	return q.write(slices.Delete(slices.Clone(q.items), i, i+1))
}

func (q *Queue) conflict(txID string) (int, error) {
	i := q.index(txID)
	if i < 0 || !q.items[i].Conflict {
		return 0, fmt.Errorf("交易 %s 不是衝突", txID)
	}
	return i, nil
}

func (q *Queue) write(items []Item) error {
	if q.path != "" {
		data, err := encodeQueue(items)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(q.path), 0o700); err != nil {
			return err
		}
		if err := WriteFile(q.path, data); err != nil {
			return err
		}
	}
	q.items = items
	return nil
}

const queueVersion = 1

type queueDoc struct {
	Version int         `json:"version"`
	Items   []queueLine `json:"items"`
}

type queueLine struct {
	Op           string          `json:"op"`
	TxID         string          `json:"txId"`
	Kind         rules.Kind      `json:"kind,omitempty"`
	Input        json.RawMessage `json:"input,omitempty"`
	SeenVersion  int             `json:"seenVersion,omitempty"`
	SubmissionID string          `json:"submissionId"`
	CreatedAt    *time.Time      `json:"createdAt,omitempty"`
}

const (
	opNew    = "new"
	opEdit   = "edit"
	opDelete = "delete"
)

func encodeQueue(items []Item) ([]byte, error) {
	doc := queueDoc{Version: queueVersion, Items: []queueLine{}}
	for _, it := range items {
		line := queueLine{TxID: it.TxID(), SubmissionID: it.SubmissionID}
		var entry rules.Entry
		switch c := it.Change.(type) {
		case rules.NewTransaction:
			line.Op, entry, line.CreatedAt = opNew, c.Entry, &c.CreatedAt
		case rules.EditTransaction:
			line.Op, entry, line.SeenVersion = opEdit, c.Entry, c.SeenVersion
		case rules.DeleteTransaction:
			line.Op, line.SeenVersion = opDelete, c.SeenVersion
		}
		if entry != nil {
			kind, err := KindOf(entry)
			if err != nil {
				return nil, err
			}
			if line.Input, err = json.Marshal(entry); err != nil {
				return nil, err
			}
			line.Kind = kind
		}
		doc.Items = append(doc.Items, line)
	}
	return json.Marshal(doc)
}

func KindOf(e rules.Entry) (rules.Kind, error) {
	switch e.(type) {
	case rules.Expense:
		return rules.KindExpense, nil
	case rules.Income:
		return rules.KindIncome, nil
	case rules.Transfer:
		return rules.KindTransfer, nil
	case rules.CashCount:
		return rules.KindCashCount, nil
	case rules.OpeningBalance:
		return rules.KindOpeningBalance, nil
	}
	return "", fmt.Errorf("佇列存不了 %T 的交易", e)
}

var upgrades = map[int]func(json.RawMessage) (json.RawMessage, error){}

func decodeQueue(data []byte) ([]Item, error) {
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, err
	}
	if head.Version < 1 || head.Version > queueVersion {
		return nil, fmt.Errorf("不認得第 %d 版的格式", head.Version)
	}
	for v := head.Version; v < queueVersion; v++ {
		var err error
		if data, err = upgrades[v](data); err != nil {
			return nil, err
		}
	}
	var doc queueDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	items := []Item{}
	for _, line := range doc.Items {
		it, err := line.item()
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, nil
}

func (l queueLine) item() (Item, error) {
	it := Item{SubmissionID: l.SubmissionID}
	var entry rules.Entry
	if l.Op != opDelete {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(l.Input, &fields); err != nil || fields == nil {
			return Item{}, fmt.Errorf("交易 %s 的輸入不是 JSON 物件：%v", l.TxID, err)
		}
		fields["kind"], _ = json.Marshal(l.Kind)
		withKind, err := json.Marshal(fields)
		if err != nil {
			return Item{}, err
		}
		if entry, err = rules.Decode(rules.StoredTransaction{TransactionRow: rules.TransactionRow{ID: l.TxID, Kind: string(l.Kind), Input: withKind}}); err != nil {
			return Item{}, err
		}
	}
	switch l.Op {
	case opNew:
		if l.CreatedAt == nil {
			return Item{}, fmt.Errorf("新增的交易 %s 沒有建立時間", l.TxID)
		}
		it.Change = rules.NewTransaction{TxID: l.TxID, Entry: entry, CreatedAt: *l.CreatedAt}
	case opEdit:
		it.Change = rules.EditTransaction{TxID: l.TxID, Entry: entry, SeenVersion: l.SeenVersion}
	case opDelete:
		it.Change = rules.DeleteTransaction{TxID: l.TxID, SeenVersion: l.SeenVersion}
	default:
		return Item{}, fmt.Errorf("交易 %s 的操作 %q 不認得", l.TxID, l.Op)
	}
	return it, nil
}

func (q *Queue) Sent(id string, err error) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sending == id {
		q.sending = ""
	}
	i := slices.IndexFunc(q.items, func(it Item) bool { return it.SubmissionID == id })
	switch {
	case i < 0 || err != nil && waits(err):
		return nil
	case err == nil || DeletedOnBothSides(q.items[i].Change, err):
		return q.write(slices.Delete(slices.Clone(q.items), i, i+1))
	}
	var conflict *rules.ConflictError
	q.items[i].Failed, q.items[i].Conflict = err.Error(), errors.As(err, &conflict)
	q.items[i].Theirs = rules.StoredTransaction{}
	if q.items[i].Conflict {
		q.items[i].Theirs = conflict.Theirs
	}
	return nil
}

func waits(err error) bool {
	return IsTemporary(err) || IsLoginRequired(err) || IsUpdateRequired(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (q *Queue) next(tried map[string]bool) (Item, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, it := range q.items {
		if it.Failed == "" && !it.Conflict && !tried[it.SubmissionID] {
			q.sending = it.SubmissionID
			return it, true
		}
	}
	return Item{}, false
}

func (s *Sync) SendQueue(ctx context.Context, q *Queue, sent func(sub Submission, ledgerVersion int, err error)) error {
	q.running.Lock()
	defer q.running.Unlock()
	tried := map[string]bool{}
	for {
		it, ok := q.next(tried)
		if !ok {
			return nil
		}
		tried[it.SubmissionID] = true
		sub := it.Submission()
		version, err := s.Send(ctx, sub)
		written := q.Sent(sub.ID, err)
		sent(sub, version, err)
		switch {
		case written != nil:
			return written
		case err != nil && waits(err):
			return err
		}
	}
}
