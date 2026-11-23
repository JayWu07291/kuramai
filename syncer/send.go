package syncer

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/JayWu07291/kuramai/rules"
)

type Submission struct {
	ID      string
	Changes []rules.Change
}

type UnconfirmedError struct{ err error }

func (e *UnconfirmedError) Error() string { return e.err.Error() }

func (e *UnconfirmedError) Unwrap() error { return e.err }

func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var backoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

const maxStale = 5

var errStaleLedger = errors.New("帳本一直有新的送出，這次沒有送出，請稍後再試")

const sendTimeout = 60 * time.Second

func (s *Sync) Send(ctx context.Context, sub Submission) (ledgerVersion int, err error) {
	s.sending.Lock()
	defer s.sending.Unlock()
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	unknown := false
	ledgerVersion, err = s.sendOnce(ctx, sub, &unknown)
	for _, wait := range backoff {
		if !isTemporary(err) || s.sleep(ctx, wait) != nil {
			break
		}
		ledgerVersion, err = s.sendOnce(ctx, sub, &unknown)
	}
	if err != nil && unknown {
		return 0, &UnconfirmedError{err}
	}
	return ledgerVersion, err
}

func (s *Sync) sleep(ctx context.Context, d time.Duration) error {
	if s.cfg.Sleep != nil {
		return s.cfg.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Sync) sendOnce(ctx context.Context, sub Submission, unknown *bool) (int, error) {
	for range maxStale {
		version, err := s.tryLedger(ctx, sub, unknown)
		var read *rules.LedgerVersionError
		if !errors.Is(err, errStaleLedger) && !errors.As(err, &read) {
			return version, err
		}
		s.dropLedger()
	}
	return 0, errStaleLedger
}

func (s *Sync) tryLedger(ctx context.Context, sub Submission, unknown *bool) (int, error) {
	began, dropped := s.cache.now(), s.droppedLedgers()
	a, again := s.unanswered[sub.ID]
	if !again {
		var err error
		if a, err = s.prepare(ctx, sub, began, dropped); err != nil {
			return 0, err
		}
	}
	*unknown = again
	l := a.ledger
	version, err := s.post(ctx, sub.ID, l.Version(), a.commit)
	if err != nil {
		switch {
		case mayHaveArrived(err):
			s.unanswered[sub.ID], *unknown = a, true
		case rejected(err):
			delete(s.unanswered, sub.ID)
			*unknown = false
		}
		return 0, err
	}
	delete(s.unanswered, sub.ID)
	if version != l.Version()+1 {
		s.ExpireCache()
		return version, nil
	}
	after := l.Apply(a.commit, version)
	s.cache.advance(began, l.Version(), version, changedBy(a.commit, l, after))
	s.keepLedger(after, dropped)
	return version, nil
}

type attempt struct {
	ledger rules.Ledger
	commit rules.Commit
}

func (s *Sync) prepare(ctx context.Context, sub Submission, began moment, dropped int) (attempt, error) {
	l, err := s.readLedger(ctx, began.latest, settingsPaths)
	if err != nil {
		return attempt{}, err
	}
	l, commit, err := s.assemble(ctx, l, sub.Changes)
	if err != nil {
		return attempt{}, err
	}
	s.keepLedger(l, dropped)
	return attempt{l, commit}, nil
}

func rejected(err error) bool {
	var status *StatusError
	return errors.Is(err, errStaleLedger) || errors.As(err, &status) && status.Status == http.StatusBadRequest
}

func mayHaveArrived(err error) bool {
	var network *networkError
	if errors.As(err, &network) {
		return !network.neverSent()
	}
	return isTemporary(err)
}

func (s *Sync) droppedLedgers() int {
	s.ledgerMu.Lock()
	defer s.ledgerMu.Unlock()
	return s.dropped
}

func (s *Sync) keepLedger(l rules.Ledger, dropped int) {
	s.ledgerMu.Lock()
	defer s.ledgerMu.Unlock()
	if dropped == s.dropped {
		s.ledger = &l
	}
}

func (s *Sync) dropLedger() {
	s.ledgerMu.Lock()
	defer s.ledgerMu.Unlock()
	s.ledger = nil
	s.dropped++
}

func (s *Sync) readLedger(ctx context.Context, version int, paths []string) (rules.Ledger, error) {
	s.ledgerMu.Lock()
	kept := s.ledger
	s.ledgerMu.Unlock()
	if kept != nil && kept.Version() == version {
		return *kept, nil
	}
	entries, oneVersion, err := s.readEntries(ctx, paths)
	if err != nil {
		return rules.Ledger{}, err
	}
	if !oneVersion {
		return rules.Ledger{}, errStaleLedger
	}
	settings, err := decodeSettings(bodiesOf(entries))
	if err != nil {
		return rules.Ledger{}, err
	}
	return rules.NewLedger(entries[0].LedgerVersion, settings), nil
}

func (s *Sync) assemble(ctx context.Context, l rules.Ledger, changes []rules.Change) (rules.Ledger, rules.Commit, error) {
	in := rules.AssembleInput{Changes: changes, Now: s.cfg.Now(), Actor: s.cfg.Actor}
	for round := 0; ; round++ {
		commit, err := l.Assemble(in)
		var missing *rules.MissingError
		if !errors.As(err, &missing) || round == maxRounds {
			return l, commit, err
		}
		if l, err = s.fill(ctx, l, missing.Items, &in.Rates); err != nil {
			return l, rules.Commit{}, err
		}
	}
}

func (s *Sync) fill(ctx context.Context, l rules.Ledger, items []rules.MissingItem, rates *rules.Rates) (rules.Ledger, error) {
	var ids []string
	for _, it := range items {
		var r Read
		var err error
		switch it.Kind {
		case rules.MissingTransaction:
			ids = append(ids, it.ID)
		case rules.MissingCurrency:
			if r, err = s.FxTransactions(ctx, it.ID); err == nil {
				l, err = l.WithCurrency(r.LedgerVersion, it.ID, r.Transactions)
			}
		case rules.MissingAccount:
			if r, err = s.AccountTransactions(ctx, it.ID); err == nil {
				l, err = l.WithAccount(r.LedgerVersion, it.ID, r.Transactions)
			}
		case rules.MissingMarketRate:
			rates.Unavailable = append(rates.Unavailable, rules.RateDay{Currency: it.ID, Date: it.Date})
		}
		if err != nil {
			return l, err
		}
	}
	if len(ids) == 0 {
		return l, nil
	}
	r, err := s.TransactionsByID(ctx, ids)
	if err != nil {
		return l, err
	}
	return l.WithTransactions(r.LedgerVersion, r.Transactions)
}

type commitBody struct {
	CommitID      string `json:"commitId"`
	LedgerVersion int    `json:"ledgerVersion"`
	rules.Commit
}

func (s *Sync) post(ctx context.Context, id string, ledgerVersion int, c rules.Commit) (int, error) {
	const path = "/api/commit"
	body, err := json.Marshal(commitBody{CommitID: id, LedgerVersion: ledgerVersion, Commit: c})
	if err != nil {
		return 0, err
	}
	answer, err := s.request(ctx, http.MethodPost, path, body)
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusConflict {
		return 0, errStaleLedger
	}
	if err != nil {
		return 0, err
	}
	var got struct {
		LedgerVersion *int `json:"ledgerVersion"`
	}
	if json.Unmarshal(answer, &got) != nil || got.LedgerVersion == nil {
		return 0, &networkError{fmt.Errorf("%s 的回應無法解析", path)}
	}
	return *got.LedgerVersion, nil
}
