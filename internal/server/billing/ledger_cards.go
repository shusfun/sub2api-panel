package billing

import (
	"context"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgeralert"
	"sub2api-panel/ent/ledgerwallet"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/internal/server/core"
)

// LedgerCardsFor returns ledger card summaries for a batch of accounts, injected
// into core.Server.LedgerCards by WireLedger.
func LedgerCardsFor(ctx context.Context, s *core.Server, ids []int64) (map[int64]core.LedgerCardSummary, error) {
	return LedgerCardsForSite(ctx, s, 0, ids)
}

// LedgerCardsForSite returns ledger card summaries scoped to siteID (0 means all sites).
// Accounts, wallets, alerts, and local multipliers from SiteAccount are each fetched in a single batch query.
func LedgerCardsForSite(ctx context.Context, s *core.Server, siteID int64, ids []int64) (map[int64]core.LedgerCardSummary, error) {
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
	lc := ledgerCtx{
		db:          db,
		loc:         s.UsageZone(),
		now:         time.Now(),
		settings:    LoadLedgerSettings(ctx, db),
		centerUsage: true,
		siteID:      siteID,
	}
	lc.localMultipliers, err = ledgerLocalMultipliers(ctx, db, siteID, accounts)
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

// ledgerLocalMultipliers reads local account rate multipliers (stored in int64 micros)
// from center DB SiteAccount snapshots instead of querying an official database directly.
func ledgerLocalMultipliers(ctx context.Context, db *ent.Client, siteID int64, accounts []*ent.LedgerAccount) (map[int64]*int64, error) {
	result := make(map[int64]*int64)
	if db == nil || len(accounts) == 0 {
		return result, nil
	}
	seen := make(map[int64]bool, len(accounts))
	uniqueIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		if account == nil || account.AccountID <= 0 || seen[account.AccountID] {
			continue
		}
		seen[account.AccountID] = true
		uniqueIDs = append(uniqueIDs, account.AccountID)
	}
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	// catalog:history
	q := db.SiteAccount.Query().Where(siteaccount.AccountIDIn(uniqueIDs...))
	if siteID > 0 {
		q = q.Where(siteaccount.SiteIDEQ(siteID))
	}
	rows, err := q.Order(ent.Desc(siteaccount.FieldUpdatedAt), ent.Desc(siteaccount.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, exists := result[row.AccountID]; exists {
			continue
		}
		m := row.RateMicros
		result[row.AccountID] = &m
	}
	return result, nil
}
