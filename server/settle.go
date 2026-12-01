package main

import (
	"log"

	"MahjongGame/server/rules"
)

// finishWinLocked 和牌结算。selfDraw=true 为自摸；否则 discarder 为点炮/被抢杠者，
// winTile 是决定胜负的那张牌（自摸时为刚摸到的牌）。返回是否真的结算成功。
func (h *Hub) finishWinLocked(winner int, selfDraw bool, discarder, winTile int, robKong bool) bool {
	m := h.match
	if m == nil || m.Phase != "playing" {
		return false
	}
	hand := m.Hands[winner]
	if selfDraw && len(hand)%3 != 2 {
		return false
	}
	if !selfDraw {
		if winTile < 0 {
			return false
		}
		// 点炮/抢杠：把那张牌并入临时手牌用于算番
		hand = append(append([]int{}, hand...), winTile)
	}
	if !rules.IsWinning(hand, m.Melds[winner]) {
		log.Printf("[match #%d] 胡牌校验失败，忽略（座位 %s）", m.ID, seatAt(winner))
		return false
	}
	ctx := rules.WinContext{
		SelfDraw:  selfDraw,
		AfterKong: m.AfterKong && selfDraw,
		LastTile:  len(m.Wall) == 0,
		RobKong:   robKong,
		Heavenly:  selfDraw && winner == m.Dealer && m.DrawCount == 1,
	}
	if !selfDraw && m.FirstTurn && m.TotalDiscards <= 4 {
		ctx.FirstRound = true
	}
	score := rules.Score(hand, m.Melds[winner], ctx)
	raw := rules.RawWinDeltas(h.cfg.BaseScore, score.Fan, winner, discarder, selfDraw, 4)
	for i := 0; i < 4; i++ {
		raw[i] += m.KongRaw[i]
	}

	kind := "discard"
	switch {
	case robKong:
		kind = "robkong"
	case selfDraw:
		kind = "zimo"
	}
	m.Winner = winner
	h.settleLocked(raw, &ResultInfo{
		WinKind: kind, Winner: seatAt(winner), From: "", Fan: score.Fan,
		Items: score.Items, Base: h.cfg.BaseScore, WinTile: winTile,
	})
	if discarder >= 0 && discarder < 4 {
		if m.Result != nil {
			m.Result.From = seatAt(discarder)
		}
	}
	tileName := rules.KindName(rules.Kind(winTile))
	var text string
	switch kind {
	case "zimo":
		text = "对局结束：" + h.seats[winner].Nick + " 自摸 " + tileName + "，" + itoa(score.Fan) + " 番"
	case "robkong":
		text = "对局结束：" + h.seats[winner].Nick + " 抢杠胡 " + tileName + "，" + itoa(score.Fan) + " 番"
	default:
		text = "对局结束：" + h.seats[winner].Nick + " 胡 " + h.seats[discarder].Nick + " 的 " + tileName + "，" + itoa(score.Fan) + " 番"
	}
	h.pendingEvents = append(h.pendingEvents, text)
	log.Printf("[match #%d] %s", m.ID, text)
	return true
}

// finishDrawLocked 流局：荒庄荒杠，本局杠分不计。
func (h *Hub) finishDrawLocked() {
	m := h.match
	if m == nil || m.Phase != "playing" {
		return
	}
	h.settleLocked(make([]int, 4), &ResultInfo{
		WinKind: "draw", Winner: "", Fan: 0, Items: []rules.FanItem{}, Base: h.cfg.BaseScore,
	})
	h.pendingEvents = append(h.pendingEvents, "对局结束：牌墙摸完，流局")
	log.Printf("[match #%d] 流局", m.ID)
}

// settleLocked 统一结算：封顶、抽水、积分写回、结果组装、庄家轮转。
func (h *Hub) settleLocked(raw []int, info *ResultInfo) {
	m := h.match
	if m == nil || m.Phase == "over" {
		return
	}
	if m.Timer != nil {
		m.Timer.Stop()
		m.Timer = nil
	}
	var balances [4]int
	for i := 0; i < 4; i++ {
		if h.seats[i].Nick != "" {
			balances[i] = h.store.Points(h.seats[i].Nick)
		}
	}
	out := rules.SettleEconomy(rules.EconomyInput{
		Raw:              raw,
		Balance:          balances[:],
		MaxWin:           h.cfg.MaxWin,
		MaxLoss:          h.cfg.MaxLoss,
		FixedRake:        h.cfg.FixedRake,
		TaxLowThreshold:  h.cfg.TaxLowThreshold,
		TaxLowPercent:    h.cfg.TaxLowPercent,
		TaxHighThreshold: h.cfg.TaxHighThreshold,
		TaxHighPercent:   h.cfg.TaxHighPercent,
		TaxMinWin:        h.cfg.TaxMinWin,
	})

	deltas := map[string]int{}
	win := map[string]bool{}
	avatars := map[string]string{}
	players := make([]PlayerResult, 0, 4)
	for i := 0; i < 4; i++ {
		if h.seats[i].Nick == "" {
			continue
		}
		np := balances[i] + out.Deltas[i]
		if np < 0 {
			np = 0
		}
		h.seats[i].Points = np
		deltas[h.seats[i].Nick] = out.Deltas[i]
		won := m.Winner == i && info.WinKind != "draw"
		win[h.seats[i].Nick] = won
		avatars[h.seats[i].Nick] = h.seats[i].Avatar
		hand := append([]int{}, m.Hands[i]...)
		// 点炮/抢杠的赢家把手里的 13 张加上那张和牌一起摊开，方便复盘
		if won && info.WinKind != "zimo" && info.WinKind != "draw" && info.WinTile >= 0 {
			hand = append(hand, info.WinTile)
		}
		players = append(players, PlayerResult{
			Seat: seatAt(i), Nick: h.seats[i].Nick, Avatar: h.seats[i].Avatar,
			Delta: out.Deltas[i], Points: np, Rake: out.Rakes[i], Win: won,
			Kongs: m.Kongs[i], Hand: hand, Waits: rules.Waits(hand, m.Melds[i]),
		})
	}
	h.store.ApplyResult(deltas, win, avatars)

	for i := 0; i < 4; i++ {
		if h.seats[i].Nick == "" {
			continue
		}
		notice, ok := h.store.ClaimAfterGameGift(h.seats[i].Nick)
		if !ok {
			continue
		}
		h.seats[i].Points = h.store.Points(h.seats[i].Nick)
		for j := range players {
			if players[j].Seat == seatAt(i) {
				players[j].Points = h.seats[i].Points
				players[j].Gift = notice.Amount
			}
		}
		h.pendingGifts = append(h.pendingGifts, pendingGift{nick: h.seats[i].Nick, notice: *notice})
	}

	info.Rake = out.Rake
	info.Tax = out.Tax
	info.FixedRake = out.FixedRake
	info.Refund = out.Refund
	info.Players = players
	info.KongBonus = m.KongRaw

	// 庄家轮转：庄家胡牌连庄，否则赢家坐庄；流局连庄。
	keep := info.WinKind == "draw" || (m.Winner == m.Dealer && info.WinKind != "draw")
	next := m.Dealer
	if info.WinKind != "draw" && m.Winner >= 0 && m.Winner != m.Dealer {
		next = m.Winner
	}
	info.DealerKeep = keep
	info.NextDealer = seatAt(next)
	h.dealer = next
	if keep && info.WinKind != "draw" {
		m.Round++
	}

	m.Phase = "over"
	m.Turn = -1
	m.Deadline = 0
	m.Claiming = false
	m.claimSrc = nil
	m.claims = nil
	m.Result = info
	for i := 0; i < 4; i++ {
		h.ready[i] = false
	}
	// 本局结束后，托管/掉线座位释放。
	for i := 0; i < 4; i++ {
		if h.seats[i].Nick != "" && (h.seats[i].Auto || !h.seats[i].Connected) {
			h.seats[i] = SeatInfo{}
			h.ready[i] = false
			h.allowVotes[i] = false
		}
	}
	if out.Rake > 0 {
		log.Printf("[match #%d] 抽水 %d 分（大额 %d + 固定 %d），封顶退还 %d",
			m.ID, out.Rake, out.Tax, out.FixedRake, out.Refund)
	}
}
