package billing

import (
	"context"
	"net/url"
	"strconv"
	"sync"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/center/sitecall"
)

const (
	issueCodeMaskCacheMax      = 2048
	issueCodeMaskHitTTL        = 10 * time.Minute
	issueCodeMaskMissTTL       = 60 * time.Second
	issueCodeMaskLookupTimeout = 3 * time.Second
	issueCodeMaskMaxPages      = 5
	issueCodeMaskPageSize      = 100
)

type codeMaskKey struct {
	siteID int64
	codeID int64
}

type codeMaskEntry struct {
	mask      string
	expiresAt time.Time
}

// issueCodeMaskCache is a bounded, lock-safe, idle-zero-write cache mapping
// (site_id, code_id) to masked redeem code strings. It never stores plaintext
// and never spawns background goroutines.
type issueCodeMaskCache struct {
	mu      sync.Mutex
	entries map[codeMaskKey]codeMaskEntry
}

func (c *issueCodeMaskCache) get(siteID, codeID int64, now time.Time) (string, bool) {
	if c == nil || siteID <= 0 || codeID <= 0 {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return "", false
	}
	entry, ok := c.entries[codeMaskKey{siteID: siteID, codeID: codeID}]
	if !ok {
		return "", false
	}
	if now.After(entry.expiresAt) {
		delete(c.entries, codeMaskKey{siteID: siteID, codeID: codeID})
		return "", false
	}
	return entry.mask, true
}

func (c *issueCodeMaskCache) set(siteID, codeID int64, mask string, now time.Time) {
	if c == nil || siteID <= 0 || codeID <= 0 {
		return
	}
	ttl := issueCodeMaskMissTTL
	if mask != "" {
		ttl = issueCodeMaskHitTTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[codeMaskKey]codeMaskEntry)
	}
	key := codeMaskKey{siteID: siteID, codeID: codeID}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= issueCodeMaskCacheMax {
		for k, v := range c.entries {
			if now.After(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= issueCodeMaskCacheMax {
			removed := 0
			for k := range c.entries {
				delete(c.entries, k)
				removed++
				if removed >= issueCodeMaskCacheMax/8 {
					break
				}
			}
		}
	}
	c.entries[key] = codeMaskEntry{mask: mask, expiresAt: now.Add(ttl)}
}

// resolveIssueCodeMasks returns masked redeem code values keyed by (siteID, codeID)
// for a single page of Issue rows. It never holds locks during Gate I/O and bounds
// both upstream pages and per-site lookup latency.
func (h *handler) resolveIssueCodeMasks(ctx context.Context, rows []*ent.Issue) map[codeMaskKey]string {
	out := make(map[codeMaskKey]string, len(rows))
	if h == nil || len(rows) == 0 {
		return out
	}
	now := time.Now()
	missingBySite := make(map[int64]map[int64]struct{})
	for _, row := range rows {
		if row.SiteID == nil || *row.SiteID <= 0 || row.CodeID == nil || *row.CodeID <= 0 {
			continue
		}
		sid, cid := *row.SiteID, *row.CodeID
		if mask, ok := h.codeMasks.get(sid, cid, now); ok {
			if mask != "" {
				out[codeMaskKey{siteID: sid, codeID: cid}] = mask
			}
			continue
		}
		if missingBySite[sid] == nil {
			missingBySite[sid] = make(map[int64]struct{})
		}
		missingBySite[sid][cid] = struct{}{}
	}
	if len(missingBySite) == 0 || h.s == nil || h.s.GateHub == nil {
		return out
	}
	for siteID, wanted := range missingBySite {
		if len(wanted) == 0 {
			continue
		}
		lookupCtx, cancel := context.WithTimeout(ctx, issueCodeMaskLookupTimeout)
		remaining := len(wanted)
		completed := false
		for page := 1; page <= issueCodeMaskMaxPages && remaining > 0; page++ {
			query := url.Values{
				"page":      {strconv.Itoa(page)},
				"page_size": {strconv.Itoa(issueCodeMaskPageSize)},
			}
			rawPage, err := siteQueryAs[sitecall.PageView[adminRedeemCodeView]](lookupCtx, h.s, siteID, "redeem.list", nil, query)
			if err != nil {
				break
			}
			for _, item := range rawPage.Items {
				if item.ID < 1 || item.Code == "" {
					continue
				}
				masked := sitecall.MaskRedeemCode(item.Code)
				h.codeMasks.set(siteID, item.ID, masked, now)
				if _, need := wanted[item.ID]; need {
					out[codeMaskKey{siteID: siteID, codeID: item.ID}] = masked
					delete(wanted, item.ID)
					remaining--
				}
			}
			pages := 0
			if rawPage.Pages != nil {
				pages = *rawPage.Pages
			} else if rawPage.Total != nil && *rawPage.Total >= 0 {
				pages = int((*rawPage.Total + issueCodeMaskPageSize - 1) / issueCodeMaskPageSize)
			}
			if len(rawPage.Items) == 0 || page >= pages {
				completed = true
				break
			}
		}
		cancel()
		if completed || remaining > 0 {
			for cid := range wanted {
				h.codeMasks.set(siteID, cid, "", now)
			}
		}
	}
	return out
}
