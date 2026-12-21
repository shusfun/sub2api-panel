package collect

import (
	"context"
	"fmt"
	"sort"
	"time"

	"sub2api-panel/internal/fleetproto"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/usagelog"
)

type accountBucketKey struct {
	hourUnix  int64
	groupID   int64
	accountID int64
	model     string
}

type keyBucketKey struct {
	hourUnix int64
	apiKeyID int64
	model    string
}

type usageTotals struct {
	requests            int64
	inputTokens         int64
	outputTokens        int64
	cacheReadTokens     int64
	cacheCreationTokens int64
	totalCostMicros     int64
	actualCostMicros    int64
	accountCostMicros   int64
}

func (u *usageTotals) add(other usageTotals) {
	u.requests += other.requests
	u.inputTokens += other.inputTokens
	u.outputTokens += other.outputTokens
	u.cacheReadTokens += other.cacheReadTokens
	u.cacheCreationTokens += other.cacheCreationTokens
	u.totalCostMicros += other.totalCostMicros
	u.actualCostMicros += other.actualCostMicros
	u.accountCostMicros += other.accountCostMicros
}

// usageAggregator keeps only unsealed hourly buckets in memory. Once an hour
// falls before the current hour (or total open hours exceed maxOpenHours),
// buckets are emitted once with Sealed=true and evicted to keep memory bounded.
type usageAggregator struct {
	maxOpenHours int
	openAccount  map[accountBucketKey]*usageTotals
	openKey      map[keyBucketKey]*usageTotals
	dirtyAccount map[accountBucketKey]struct{}
	dirtyKey     map[keyBucketKey]struct{}
}

func newUsageAggregator(maxOpenHours int) *usageAggregator {
	if maxOpenHours < 1 {
		maxOpenHours = defaultMaxOpenHours
	}
	return &usageAggregator{
		maxOpenHours: maxOpenHours,
		openAccount:  make(map[accountBucketKey]*usageTotals),
		openKey:      make(map[keyBucketKey]*usageTotals),
		dirtyAccount: make(map[accountBucketKey]struct{}),
		dirtyKey:     make(map[keyBucketKey]struct{}),
	}
}

func (a *usageAggregator) clone() *usageAggregator {
	cp := &usageAggregator{
		maxOpenHours: a.maxOpenHours,
		openAccount:  make(map[accountBucketKey]*usageTotals, len(a.openAccount)),
		openKey:      make(map[keyBucketKey]*usageTotals, len(a.openKey)),
		dirtyAccount: make(map[accountBucketKey]struct{}, len(a.dirtyAccount)),
		dirtyKey:     make(map[keyBucketKey]struct{}, len(a.dirtyKey)),
	}
	for k, v := range a.openAccount {
		vc := *v
		cp.openAccount[k] = &vc
	}
	for k, v := range a.openKey {
		vc := *v
		cp.openKey[k] = &vc
	}
	for k := range a.dirtyAccount {
		cp.dirtyAccount[k] = struct{}{}
	}
	for k := range a.dirtyKey {
		cp.dirtyKey[k] = struct{}{}
	}
	return cp
}

func (a *usageAggregator) addRow(row *officialent.UsageLog) {
	if row == nil {
		return
	}
	hourUnix := row.CreatedAt.UTC().Truncate(time.Hour).Unix()
	var groupID, apiKeyID int64
	if row.GroupID != nil && *row.GroupID > 0 {
		groupID = *row.GroupID
	}
	if row.APIKeyID != nil && *row.APIKeyID > 0 {
		apiKeyID = *row.APIKeyID
	}
	accountID := row.AccountID
	if accountID < 0 {
		accountID = 0
	}
	model := row.Model
	if model == "" {
		model = "unknown"
	}

	totalMicros := fleetproto.FloatToMicrosOrZero(row.TotalCost)
	actualMicros := fleetproto.FloatToMicrosOrZero(row.ActualCost)
	var statsMicros *int64
	if row.AccountStatsCost != nil {
		v := fleetproto.FloatToMicrosOrZero(*row.AccountStatsCost)
		statsMicros = &v
	}
	var multMicros *int64
	if row.AccountRateMultiplier != nil {
		v := fleetproto.FloatToMicrosOrZero(*row.AccountRateMultiplier)
		multMicros = &v
	}
	accountCostMicros := fleetproto.AccountCostMicros(totalMicros, statsMicros, multMicros)

	delta := usageTotals{
		requests:            1,
		inputTokens:         row.InputTokens,
		outputTokens:        row.OutputTokens,
		cacheReadTokens:     row.CacheReadTokens,
		cacheCreationTokens: row.CacheCreationTokens,
		totalCostMicros:     totalMicros,
		actualCostMicros:    actualMicros,
		accountCostMicros:   accountCostMicros,
	}

	ak := accountBucketKey{
		hourUnix:  hourUnix,
		groupID:   groupID,
		accountID: accountID,
		model:     model,
	}
	acc := a.openAccount[ak]
	if acc == nil {
		acc = &usageTotals{}
		a.openAccount[ak] = acc
	}
	acc.add(delta)
	a.dirtyAccount[ak] = struct{}{}

	// Always emit to the key dimension (api_key_id=0 represents the explicit
	// unknown-key bucket) so account and key totals never diverge.
	kk := keyBucketKey{
		hourUnix: hourUnix,
		apiKeyID: apiKeyID,
		model:    model,
	}
	kacc := a.openKey[kk]
	if kacc == nil {
		kacc = &usageTotals{}
		a.openKey[kk] = kacc
	}
	kacc.add(delta)
	a.dirtyKey[kk] = struct{}{}
}

func (a *usageAggregator) hasOpenHour(hourUnix int64) bool {
	for k := range a.openAccount {
		if k.hourUnix == hourUnix {
			return true
		}
	}
	for k := range a.openKey {
		if k.hourUnix == hourUnix {
			return true
		}
	}
	return false
}

func (a *usageAggregator) touchedHours() []int64 {
	seen := make(map[int64]struct{})
	for k := range a.openAccount {
		seen[k.hourUnix] = struct{}{}
	}
	for k := range a.openKey {
		seen[k.hourUnix] = struct{}{}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]int64, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (a *usageAggregator) mergeFrom(stage *usageAggregator) {
	a.mergeFromExcluding(stage, nil)
}

func (a *usageAggregator) mergeFromExcluding(stage *usageAggregator, exclude map[int64]struct{}) {
	if stage == nil {
		return
	}
	for k, v := range stage.openAccount {
		if _, skip := exclude[k.hourUnix]; skip {
			continue
		}
		acc := a.openAccount[k]
		if acc == nil {
			acc = &usageTotals{}
			a.openAccount[k] = acc
		}
		acc.add(*v)
		a.dirtyAccount[k] = struct{}{}
	}
	for k, v := range stage.openKey {
		if _, skip := exclude[k.hourUnix]; skip {
			continue
		}
		acc := a.openKey[k]
		if acc == nil {
			acc = &usageTotals{}
			a.openKey[k] = acc
		}
		acc.add(*v)
		a.dirtyKey[k] = struct{}{}
	}
}

func (a *usageAggregator) replaceHour(hourUnix int64, full *usageAggregator) {
	for k := range a.openAccount {
		if k.hourUnix == hourUnix {
			delete(a.openAccount, k)
			delete(a.dirtyAccount, k)
		}
	}
	for k := range a.openKey {
		if k.hourUnix == hourUnix {
			delete(a.openKey, k)
			delete(a.dirtyKey, k)
		}
	}
	if full == nil {
		return
	}
	for k, v := range full.openAccount {
		if k.hourUnix != hourUnix {
			continue
		}
		vc := *v
		a.openAccount[k] = &vc
		a.dirtyAccount[k] = struct{}{}
	}
	for k, v := range full.openKey {
		if k.hourUnix != hourUnix {
			continue
		}
		vc := *v
		a.openKey[k] = &vc
		a.dirtyKey[k] = struct{}{}
	}
}

func (a *usageAggregator) openHourCount() int {
	hours := make(map[int64]struct{})
	for k := range a.openAccount {
		hours[k.hourUnix] = struct{}{}
	}
	for k := range a.openKey {
		hours[k.hourUnix] = struct{}{}
	}
	return len(hours)
}

func (a *usageAggregator) evictionHours(currentHourUnix int64) map[int64]struct{} {
	evict := make(map[int64]struct{})
	hoursSet := make(map[int64]struct{})
	for k := range a.openAccount {
		hoursSet[k.hourUnix] = struct{}{}
		if k.hourUnix < currentHourUnix {
			evict[k.hourUnix] = struct{}{}
		}
	}
	for k := range a.openKey {
		hoursSet[k.hourUnix] = struct{}{}
		if k.hourUnix < currentHourUnix {
			evict[k.hourUnix] = struct{}{}
		}
	}
	// If remaining unsealed hours still exceed maxOpenHours (e.g. future-skewed
	// timestamps), evict the oldest ones to enforce a strict memory ceiling.
	remaining := make([]int64, 0, len(hoursSet))
	for h := range hoursSet {
		if _, already := evict[h]; !already {
			remaining = append(remaining, h)
		}
	}
	if len(remaining) > a.maxOpenHours {
		sort.Slice(remaining, func(i, j int) bool { return remaining[i] < remaining[j] })
		excess := len(remaining) - a.maxOpenHours
		for i := 0; i < excess; i++ {
			evict[remaining[i]] = struct{}{}
		}
	}
	return evict
}

func (a *usageAggregator) flush(now time.Time) ([]fleetproto.UsageAccountHourBucket, []fleetproto.UsageKeyHourBucket) {
	currentHourUnix := now.UTC().Truncate(time.Hour).Unix()
	evictHours := a.evictionHours(currentHourUnix)

	emitAccount := make(map[accountBucketKey]bool, len(a.dirtyAccount))
	for k := range a.dirtyAccount {
		_, sealed := evictHours[k.hourUnix]
		emitAccount[k] = sealed
	}
	for k := range a.openAccount {
		if _, sealed := evictHours[k.hourUnix]; sealed {
			emitAccount[k] = true
		}
	}

	emitKey := make(map[keyBucketKey]bool, len(a.dirtyKey))
	for k := range a.dirtyKey {
		_, sealed := evictHours[k.hourUnix]
		emitKey[k] = sealed
	}
	for k := range a.openKey {
		if _, sealed := evictHours[k.hourUnix]; sealed {
			emitKey[k] = true
		}
	}

	var accountOut []fleetproto.UsageAccountHourBucket
	if len(emitAccount) > 0 {
		accountOut = make([]fleetproto.UsageAccountHourBucket, 0, len(emitAccount))
		for k, sealed := range emitAccount {
			tot := a.openAccount[k]
			if tot == nil {
				continue
			}
			accountOut = append(accountOut, fleetproto.UsageAccountHourBucket{
				HourStart:           time.Unix(k.hourUnix, 0).UTC(),
				GroupID:             k.groupID,
				AccountID:           k.accountID,
				Model:               k.model,
				Requests:            tot.requests,
				InputTokens:         tot.inputTokens,
				OutputTokens:        tot.outputTokens,
				CacheReadTokens:     tot.cacheReadTokens,
				CacheCreationTokens: tot.cacheCreationTokens,
				TotalCostMicros:     tot.totalCostMicros,
				ActualCostMicros:    tot.actualCostMicros,
				AccountCostMicros:   tot.accountCostMicros,
				Sealed:              sealed,
			})
			if sealed {
				delete(a.openAccount, k)
			}
		}
		sort.Slice(accountOut, func(i, j int) bool {
			if !accountOut[i].HourStart.Equal(accountOut[j].HourStart) {
				return accountOut[i].HourStart.Before(accountOut[j].HourStart)
			}
			if accountOut[i].GroupID != accountOut[j].GroupID {
				return accountOut[i].GroupID < accountOut[j].GroupID
			}
			if accountOut[i].AccountID != accountOut[j].AccountID {
				return accountOut[i].AccountID < accountOut[j].AccountID
			}
			return accountOut[i].Model < accountOut[j].Model
		})
	}

	var keyOut []fleetproto.UsageKeyHourBucket
	if len(emitKey) > 0 {
		keyOut = make([]fleetproto.UsageKeyHourBucket, 0, len(emitKey))
		for k, sealed := range emitKey {
			tot := a.openKey[k]
			if tot == nil {
				continue
			}
			keyOut = append(keyOut, fleetproto.UsageKeyHourBucket{
				HourStart:           time.Unix(k.hourUnix, 0).UTC(),
				APIKeyID:            k.apiKeyID,
				Model:               k.model,
				Requests:            tot.requests,
				InputTokens:         tot.inputTokens,
				OutputTokens:        tot.outputTokens,
				CacheReadTokens:     tot.cacheReadTokens,
				CacheCreationTokens: tot.cacheCreationTokens,
				TotalCostMicros:     tot.totalCostMicros,
				ActualCostMicros:    tot.actualCostMicros,
				AccountCostMicros:   tot.accountCostMicros,
				Sealed:              sealed,
			})
			if sealed {
				delete(a.openKey, k)
			}
		}
		sort.Slice(keyOut, func(i, j int) bool {
			if !keyOut[i].HourStart.Equal(keyOut[j].HourStart) {
				return keyOut[i].HourStart.Before(keyOut[j].HourStart)
			}
			if keyOut[i].APIKeyID != keyOut[j].APIKeyID {
				return keyOut[i].APIKeyID < keyOut[j].APIKeyID
			}
			return keyOut[i].Model < keyOut[j].Model
		})
	}

	clear(a.dirtyAccount)
	clear(a.dirtyKey)
	return accountOut, keyOut
}

func collectUsage(
	ctx context.Context,
	db *officialent.Client,
	cursorID int64,
	batchSize int,
	maxBatches int,
	maxHours int,
) (int64, *usageAggregator, error) {
	if maxHours < 1 {
		maxHours = defaultMaxOpenHours
	}
	stage := newUsageAggregator(maxHours)
	hours := make(map[int64]struct{})
	cur := cursorID
	for batch := 0; batch < maxBatches; batch++ {
		rows, err := db.UsageLog.Query().
			Where(usagelog.IDGT(cur)).
			Order(officialent.Asc(usagelog.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return cursorID, nil, fmt.Errorf("collect: query usage_logs after id %d: %w", cur, err)
		}
		if len(rows) == 0 {
			break
		}
		prev := cur
		stoppedForHourCap := false
		for _, row := range rows {
			h := row.CreatedAt.UTC().Truncate(time.Hour).Unix()
			if _, exists := hours[h]; !exists && len(hours) >= maxHours {
				stoppedForHourCap = true
				break
			}
			hours[h] = struct{}{}
			stage.addRow(row)
			if row.ID > cur {
				cur = row.ID
			}
		}
		// Mechanical forward-progress guard prevents infinite loops if a driver
		// returns duplicate/non-advancing rows.
		if stoppedForHourCap || cur <= prev || len(rows) < batchSize {
			break
		}
	}
	return cur, stage, nil
}

// recomputeUsageHour computes the complete account- and key-dimension buckets
// for a single UTC hour up to maxID (inclusive) via bounded paginated scans on
// the indexed created_at range. This prevents historical backfill splits, Gate
// restarts, or late-arriving rows from overwriting previously emitted buckets
// with partial counts.
func recomputeUsageHour(
	ctx context.Context,
	db *officialent.Client,
	hourUnix int64,
	maxID int64,
	batchSize int,
) (*usageAggregator, error) {
	hourStart := time.Unix(hourUnix, 0).UTC()
	hourEnd := hourStart.Add(time.Hour)
	agg := newUsageAggregator(1)
	var afterID int64
	for {
		q := db.UsageLog.Query().
			Where(
				usagelog.CreatedAtGTE(hourStart),
				usagelog.CreatedAtLT(hourEnd),
				usagelog.IDLTE(maxID),
			)
		if afterID > 0 {
			q = q.Where(usagelog.IDGT(afterID))
		}
		rows, err := q.
			Order(officialent.Asc(usagelog.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, fmt.Errorf("collect: recompute usage_logs hour %s: %w", hourStart.Format(time.RFC3339), err)
		}
		if len(rows) == 0 {
			break
		}
		prev := afterID
		for _, row := range rows {
			agg.addRow(row)
			if row.ID > afterID {
				afterID = row.ID
			}
		}
		if afterID <= prev || len(rows) < batchSize {
			break
		}
	}
	return agg, nil
}
