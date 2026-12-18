package billing

import (
	"context"
	"sync"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgeralert"
	"sub2api-panel/ent/ledgerwallet"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/usagelog"
)

const ledgerLocalMultiplierConcurrency = 8

// LedgerCardsFor 给账号列表取一批账号的账本摘要，由 WireLedger 注入 core.Server.LedgerCards。
// account、wallet、开启中的告警各用一次批量查询取齐；没有账本记录的账号不出现在结果里。
func LedgerCardsFor(ctx context.Context, s *core.Server, ids []int64) (map[int64]core.LedgerCardSummary, error) {
	out := map[int64]core.LedgerCardSummary{}
	if s == nil || s.Database == nil || len(ids) == 0 {
		return out, nil
	}
	db := s.Database
	accounts, err := db.LedgerAccount.Query().Where(ledgeraccount.AccountIDIn(ids...), ledgeraccount.DeletedAtIsNil()).All(ctx)
	if err != nil || len(accounts) == 0 {
		return out, err
	}
	walletIDs := make([]int, 0, len(accounts))
	seen := map[int64]bool{}
	for _, a := range accounts {
		if !seen[a.WalletID] {
			seen[a.WalletID] = true
			walletIDs = append(walletIDs, int(a.WalletID))
		}
	}
	walletRows, err := db.LedgerWallet.Query().Where(ledgerwallet.IDIn(walletIDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	wallets := make(map[int64]*ent.LedgerWallet, len(walletRows))
	for _, w := range walletRows {
		wallets[int64(w.ID)] = w
	}
	alertRows, err := db.LedgerAlert.Query().Where(ledgeralert.AccountIDIn(ids...), ledgeralert.StatusEQ(ledgerAlertOpen)).All(ctx)
	if err != nil {
		return nil, err
	}
	open := map[int64][]*ent.LedgerAlert{}
	for _, al := range alertRows {
		open[al.AccountID] = append(open[al.AccountID], al)
	}
	lc := ledgerCtx{db: db, loc: s.UsageZone(), now: time.Now(), settings: LoadLedgerSettings(ctx, db), official: s.OfficialDB != nil, officialDB: s.OfficialDB}
	lc.localMultipliers, err = ledgerLocalMultipliers(ctx, s.OfficialDB, accounts)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		card, err := ledgerCard(ctx, lc, a, wallets[a.WalletID], open[a.AccountID])
		if err != nil {
			return nil, err
		}
		out[a.AccountID] = card
	}
	return out, nil
}

func ledgerLocalMultipliers(ctx context.Context, officialDB *officialent.Client, accounts []*ent.LedgerAccount) (map[int64]*float64, error) {
	result := make(map[int64]*float64)
	if officialDB == nil || len(accounts) == 0 {
		return result, nil
	}
	seen := make(map[int64]bool, len(accounts))
	uniqueIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		if account == nil || seen[account.AccountID] {
			continue
		}
		seen[account.AccountID] = true
		uniqueIDs = append(uniqueIDs, account.AccountID)
	}
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	values := make([]*float64, len(uniqueIDs))
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		firstErr error
		errOnce  sync.Once
		wg       sync.WaitGroup
	)
	recordErr := func(err error) {
		errOnce.Do(func() {
			firstErr = err
			cancel()
		})
	}
	jobs := make(chan int, len(uniqueIDs))
	for i := range uniqueIDs {
		jobs <- i
	}
	close(jobs)
	workers := min(ledgerLocalMultiplierConcurrency, len(uniqueIDs))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				var rows []struct {
					AccountRateMultiplier float64 `json:"account_rate_multiplier"`
				}
				err := officialDB.UsageLog.Query().Where(usagelog.AccountIDEQ(uniqueIDs[idx]), usagelog.AccountRateMultiplierNotNil()).
					Order(ent.Desc(usagelog.FieldCreatedAt), ent.Desc(usagelog.FieldID)).
					Limit(1).Select(usagelog.FieldAccountRateMultiplier).Scan(workerCtx, &rows)
				if err != nil {
					recordErr(err)
					return
				}
				if len(rows) > 0 {
					multiplier := rows[0].AccountRateMultiplier
					values[idx] = &multiplier
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	for i, id := range uniqueIDs {
		if values[i] != nil {
			result[id] = values[i]
		}
	}
	return result, nil
}
