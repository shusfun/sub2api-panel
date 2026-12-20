package userproxy

import "encoding/json"

func mapPricing(p *ModelPricingView) *ModelPricingView {
	if p == nil {
		return nil
	}
	out := *p
	out.Intervals = nonNilSlice(p.Intervals)
	return &out
}

func projectChannels(raw json.RawMessage) (any, error) {
	type wireGroup struct {
		ID                 FlexID  `json:"id"`
		Name               string  `json:"name"`
		Platform           string  `json:"platform"`
		SubscriptionType   string  `json:"subscription_type"`
		RateMultiplier     float64 `json:"rate_multiplier"`
		PeakRateEnabled    bool    `json:"peak_rate_enabled"`
		PeakStart          string  `json:"peak_start"`
		PeakEnd            string  `json:"peak_end"`
		PeakRateMultiplier float64 `json:"peak_rate_multiplier"`
		IsExclusive        bool    `json:"is_exclusive"`
	}
	type wireModel struct {
		Name     string            `json:"name"`
		Platform string            `json:"platform"`
		Pricing  *ModelPricingView `json:"pricing"`
	}
	type wirePlatform struct {
		Platform        string      `json:"platform"`
		Groups          []wireGroup `json:"groups"`
		SupportedModels []wireModel `json:"supported_models"`
	}
	type wireChannel struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Platforms   []wirePlatform `json:"platforms"`
	}
	rows, err := decodeOfficial[[]wireChannel](raw)
	if err != nil {
		return nil, err
	}
	items := make([]ChannelView, 0, len(rows))
	for _, ch := range rows {
		platforms := make([]ChannelPlatformView, 0, len(ch.Platforms))
		for _, pf := range ch.Platforms {
			groups := make([]ChannelGroupView, 0, len(pf.Groups))
			for _, g := range pf.Groups {
				groups = append(groups, ChannelGroupView{
					ID:                 g.ID.String(),
					Name:               g.Name,
					Platform:           g.Platform,
					SubscriptionType:   g.SubscriptionType,
					RateMultiplier:     g.RateMultiplier,
					PeakRateEnabled:    g.PeakRateEnabled,
					PeakStart:          g.PeakStart,
					PeakEnd:            g.PeakEnd,
					PeakRateMultiplier: g.PeakRateMultiplier,
					IsExclusive:        g.IsExclusive,
				})
			}
			models := make([]ChannelModelView, 0, len(pf.SupportedModels))
			for _, m := range pf.SupportedModels {
				models = append(models, ChannelModelView{
					Name:     m.Name,
					Platform: m.Platform,
					Pricing:  mapPricing(m.Pricing),
				})
			}
			platforms = append(platforms, ChannelPlatformView{
				Platform:        pf.Platform,
				Groups:          groups,
				SupportedModels: models,
			})
		}
		items = append(items, ChannelView{
			Name:        ch.Name,
			Description: ch.Description,
			Platforms:   platforms,
		})
	}
	return ChannelsListView{Items: items}, nil
}

func projectModelPlaza(raw json.RawMessage) (any, error) {
	type wireModel struct {
		Name             string                         `json:"name"`
		Platform         string                         `json:"platform"`
		Pricing          *ModelPricingView              `json:"pricing"`
		OfficialPricing  *ModelPlazaOfficialPricingView `json:"official_pricing"`
		LongContextBasis string                         `json:"long_context_basis"`
		TimePricing      *ModelPlazaTimePricingView     `json:"time_pricing"`
	}
	type wireGroup struct {
		ID                        FlexID      `json:"id"`
		Name                      string      `json:"name"`
		Description               string      `json:"description"`
		Platform                  string      `json:"platform"`
		SubscriptionType          string      `json:"subscription_type"`
		RateMultiplier            float64     `json:"rate_multiplier"`
		UserRateMultiplier        *float64    `json:"user_rate_multiplier"`
		PeakRateEnabled           bool        `json:"peak_rate_enabled"`
		PeakStart                 string      `json:"peak_start"`
		PeakEnd                   string      `json:"peak_end"`
		PeakRateMultiplier        float64     `json:"peak_rate_multiplier"`
		IsExclusive               bool        `json:"is_exclusive"`
		ImageRateIndependent      bool        `json:"image_rate_independent"`
		ImageRateMultiplier       float64     `json:"image_rate_multiplier"`
		LongContextPricingEnabled bool        `json:"long_context_pricing_enabled"`
		Models                    []wireModel `json:"models"`
	}
	type wire struct {
		Description string      `json:"description"`
		Groups      []wireGroup `json:"groups"`
	}
	w, err := decodeOfficial[wire](raw)
	if err != nil {
		return nil, err
	}
	groups := make([]ModelPlazaGroupView, 0, len(w.Groups))
	for _, g := range w.Groups {
		models := make([]ModelPlazaModelView, 0, len(g.Models))
		for _, m := range g.Models {
			var tp *ModelPlazaTimePricingView
			if m.TimePricing != nil {
				tp = &ModelPlazaTimePricingView{
					Timezone:     m.TimePricing.Timezone,
					WeekdaysOnly: m.TimePricing.WeekdaysOnly,
					Periods:      nonNilSlice(m.TimePricing.Periods),
				}
			}
			models = append(models, ModelPlazaModelView{
				Name:             m.Name,
				Platform:         m.Platform,
				Pricing:          mapPricing(m.Pricing),
				OfficialPricing:  m.OfficialPricing,
				LongContextBasis: m.LongContextBasis,
				TimePricing:      tp,
			})
		}
		groups = append(groups, ModelPlazaGroupView{
			ID:                        g.ID.String(),
			Name:                      g.Name,
			Description:               g.Description,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			UserRateMultiplier:        g.UserRateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
			Models:                    models,
		})
	}
	return ModelPlazaView{
		Description: w.Description,
		Groups:      groups,
	}, nil
}
