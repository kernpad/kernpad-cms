package server

import (
	"context"
	"encoding/csv"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

func (s *Server) loadMarketPayouts(ctx context.Context) ([]marketPayout, error) {
	rows, err := s.Store.DB.QueryContext(ctx, `
		SELECT id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents,
		       currency, status, note, created_at, updated_at, settled_at
		  FROM kp_market_payouts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []marketPayout{}
	for rows.Next() {
		var p marketPayout
		if err := rows.Scan(&p.ID, &p.EntryID, &p.PublisherID, &p.Period, &p.GrossCents, &p.FeeCents, &p.NetCents,
			&p.Currency, &p.Status, &p.Note, &p.CreatedAt, &p.UpdatedAt, &p.SettledAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Server) apiMarketPayoutsExportCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.loadMarketPayouts(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	status := strings.TrimSpace(q.Get("status"))
	period := strings.TrimSpace(q.Get("period"))
	publisher := strings.TrimSpace(q.Get("publisher_id"))
	sort.Slice(list, func(i, j int) bool {
		if list[i].Period != list[j].Period {
			return list[i].Period < list[j].Period
		}
		return list[i].CreatedAt < list[j].CreatedAt
	})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=kernpad-market-payouts.csv")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "entry_id", "publisher_id", "period", "gross_cents", "fee_cents", "net_cents", "currency", "status", "created_at", "settled_at", "note"})
	for _, p := range list {
		if status != "" && p.Status != status {
			continue
		}
		if period != "" && p.Period != period {
			continue
		}
		if publisher != "" && p.PublisherID != publisher {
			continue
		}
		_ = cw.Write([]string{
			p.ID, p.EntryID, p.PublisherID, p.Period,
			strconv.FormatInt(p.GrossCents, 10), strconv.FormatInt(p.FeeCents, 10), strconv.FormatInt(p.NetCents, 10),
			p.Currency, p.Status, p.CreatedAt, p.SettledAt, p.Note,
		})
	}
	cw.Flush()
}

type payoutReconcileGroup struct {
	PublisherID       string `json:"publisher_id"`
	Period            string `json:"period"`
	Currency          string `json:"currency"`
	Count             int    `json:"count"`
	SettledCount      int    `json:"settled_count"`
	UnsettledCount    int    `json:"unsettled_count"`
	GrossCents        int64  `json:"gross_cents"`
	FeeCents          int64  `json:"fee_cents"`
	NetCents          int64  `json:"net_cents"`
	SettledNetCents   int64  `json:"settled_net_cents"`
	UnsettledNetCents int64  `json:"unsettled_net_cents"`
}

type payoutAnomaly struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func (s *Server) apiMarketPayoutsReconcile(w http.ResponseWriter, r *http.Request) {
	list, err := s.loadMarketPayouts(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	groups := map[string]*payoutReconcileGroup{}
	anomalies := []payoutAnomaly{}
	var totalGross, totalFee, totalNet, settledNet, unsettledNet int64
	checked := 0
	for _, p := range list {
		if period != "" && p.Period != period {
			continue
		}
		checked++
		if p.NetCents != p.GrossCents-p.FeeCents {
			anomalies = append(anomalies, payoutAnomaly{ID: p.ID, Reason: "net_cents 与 gross-fee 不一致"})
		}
		if p.NetCents < 0 || p.GrossCents < 0 || p.FeeCents < 0 {
			anomalies = append(anomalies, payoutAnomaly{ID: p.ID, Reason: "金额存在负数"})
		}
		if p.Status == "settled" && strings.TrimSpace(p.SettledAt) == "" {
			anomalies = append(anomalies, payoutAnomaly{ID: p.ID, Reason: "已结算但缺少结算时间"})
		}
		if p.Status != "settled" && strings.TrimSpace(p.SettledAt) != "" {
			anomalies = append(anomalies, payoutAnomaly{ID: p.ID, Reason: "未结算但存在结算时间"})
		}
		if strings.TrimSpace(p.Period) == "" {
			anomalies = append(anomalies, payoutAnomaly{ID: p.ID, Reason: "缺少结算周期"})
		}
		key := p.PublisherID + "\x00" + p.Period + "\x00" + p.Currency
		g := groups[key]
		if g == nil {
			g = &payoutReconcileGroup{PublisherID: p.PublisherID, Period: p.Period, Currency: p.Currency}
			groups[key] = g
		}
		g.Count++
		g.GrossCents += p.GrossCents
		g.FeeCents += p.FeeCents
		g.NetCents += p.NetCents
		if p.Status == "settled" {
			g.SettledCount++
			g.SettledNetCents += p.NetCents
			settledNet += p.NetCents
		} else {
			g.UnsettledCount++
			g.UnsettledNetCents += p.NetCents
			unsettledNet += p.NetCents
		}
		totalGross += p.GrossCents
		totalFee += p.FeeCents
		totalNet += p.NetCents
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	outGroups := make([]*payoutReconcileGroup, 0, len(keys))
	for _, k := range keys {
		outGroups = append(outGroups, groups[k])
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": len(anomalies) == 0, "checked": checked, "period": period,
		"groups": outGroups, "anomalies": anomalies,
		"total_gross_cents": totalGross, "total_fee_cents": totalFee, "total_net_cents": totalNet,
		"settled_net_cents": settledNet, "unsettled_net_cents": unsettledNet,
	})
}
