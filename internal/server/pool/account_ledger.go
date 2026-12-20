package pool

import "context"

// withLedgerExtras merges ledger card summaries injected via Server.LedgerCards.
// Missing or failed lookups leave ledger fields absent without failing the list.
func (h *handler) withLedgerExtras(ctx context.Context, items []AccountAdminView, ids []int64) {
	if len(items) == 0 || h.s.LedgerCards == nil {
		return
	}
	cards, err := h.s.LedgerCards(ctx, ids)
	if err != nil {
		return
	}
	for i := range items {
		if card, ok := cards[items[i].ID]; ok {
			c := card
			items[i].Ledger = &c
		}
	}
}
