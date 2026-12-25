package ledger

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/JayWu07291/kuramai/ledger/view"
	"github.com/JayWu07291/kuramai/rules"
	"github.com/egoist/mygo/plugins/sqlite"
)

const busyTimeout = 5 * time.Second

const (
	ledgerVersionSQL = "SELECT ledger_version FROM ledger_meta WHERE id = 1"
	liveTxCountSQL   = "SELECT COUNT(*) FROM transactions WHERE deleted_at IS NULL"

	storeIDCounterBits = 24
	storeIDCounterMask = (uint64(1) << storeIDCounterBits) - 1
)

type OpenOptions struct {
	Defaults *rules.Settings
}

type storeIDGenerator struct {
	mu     sync.Mutex
	prefix uint64
	seq    uint64
}

func randomStoreIDPrefix() uint64 {
	var buf [8]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			panic(err)
		}
		if p := binary.LittleEndian.Uint64(buf[:]) >> storeIDCounterBits; p != 0 {
			return p
		}
	}
}

func (g *storeIDGenerator) next() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.prefix == 0 || g.seq >= storeIDCounterMask {
		next := randomStoreIDPrefix()
		for next == g.prefix {
			next = randomStoreIDPrefix()
		}
		g.prefix = next
		g.seq = 0
	}
	g.seq++
	return (g.prefix << storeIDCounterBits) | g.seq
}

var (
	_        view.LedgerReader = (*Store)(nil)
	storeIDs storeIDGenerator
)

type Store struct {
	mu            sync.RWMutex
	db            *sqlite.DB
	path          string
	id            uint64
	generation    uint64
	beforeWrite   func()
	afterReadStep func(step readStep)
	wrapQuerier   func(querier) querier
}

func Open(ctx context.Context, path string, opts OpenOptions) (*Store, error) {
	db, err := openConn(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := prepare(ctx, db, opts); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db, path: path, id: storeIDs.next(), generation: 1}, nil
}

func openConn(ctx context.Context, path string) (*sqlite.DB, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{BusyTimeout: busyTimeout})
	if err != nil {
		return nil, fmt.Errorf("開啟帳本 %s：%w", path, err)
	}
	for _, pragma := range []string{"PRAGMA foreign_keys = ON", fmt.Sprintf("PRAGMA busy_timeout = %d", busyTimeout.Milliseconds())} {
		if _, err := db.Query(ctx, pragma); err != nil {
			return nil, errors.Join(fmt.Errorf("%s：%w", pragma, err), db.Close())
		}
	}
	mode, err := scalar(ctx, db, "PRAGMA journal_mode = WAL")
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if text(mode) != "wal" {
		return nil, errors.Join(fmt.Errorf("帳本 %s 無法改用 WAL，目前是 %v", path, mode), db.Close())
	}
	return db, nil
}

func prepare(ctx context.Context, db *sqlite.DB, opts OpenOptions) error {
	v, err := scalar(ctx, db, "PRAGMA user_version")
	if err != nil {
		return err
	}
	switch uv := integer(v); {
	case uv > userVersion:
		return fmt.Errorf("帳本的 user_version 是 %d，這個版本只認得 %d 以下：%w", uv, userVersion, view.ErrUnsupportedUserVersion)
	case uv == userVersion:
		return nil
	}
	tables, err := scalar(ctx, db, "SELECT COUNT(*) FROM sqlite_master")
	if err != nil {
		return err
	}
	if integer(tables) > 0 {
		return fmt.Errorf("帳本的 user_version 是 0，但裡面已經有資料表")
	}
	stmts := make([]sqlite.Statement, 0, len(schemaV1))
	for _, sql := range schemaV1 {
		stmts = append(stmts, sqlite.Statement{SQL: sql})
	}
	if opts.Defaults != nil {
		defaults, err := settingsStatements(rowsOf(*opts.Defaults))
		if err != nil {
			return err
		}
		stmts = append(stmts, defaults...)
	}
	if _, err := db.Transaction(ctx, stmts); err != nil {
		return fmt.Errorf("建立帳本資料表：%w", err)
	}
	return nil
}

func rowsOf(s rules.Settings) rules.Rows {
	r := rules.Rows{
		PaymentAccounts: s.PaymentAccounts, Categories: s.Categories, Subcategories: s.Subcategories,
		Tags: s.Tags, Merchants: s.Merchants, RecurringRules: s.RecurringRules,
	}
	if s.Budget.Total != 0 || len(s.Budget.ByCategory) > 0 {
		b := s.Budget
		r.Budget = &b
	}
	return r
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *Store) conn() (*sqlite.DB, error) {
	if s.db == nil {
		return nil, sqlite.ErrClosed
	}
	return s.db, nil
}

func (s *Store) read(ctx context.Context, sql string, args ...any) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	db, err := s.conn()
	if err != nil {
		return nil, err
	}
	return scalar(ctx, db, sql, args...)
}

func (s *Store) LedgerVersion(ctx context.Context) (int64, error) {
	v, err := s.read(ctx, ledgerVersionSQL)
	return integer(v), err
}

func (s *Store) UserVersion(ctx context.Context) (int, error) {
	v, err := s.read(ctx, "PRAGMA user_version")
	return int(integer(v)), err
}

func (s *Store) LiveTxCount(ctx context.Context) (int, error) {
	v, err := s.read(ctx, liveTxCountSQL)
	return int(integer(v)), err
}

func (s *Store) Settings(ctx context.Context) (rules.Settings, error) {
	var out rules.Settings
	err := s.reading(func(q querier) error {
		var err error
		out, err = loadSettings(ctx, q)
		return err
	})
	return out, err
}
