package main

import (
	"encoding/json"
	"log"
	"sort"
	"time"

	"MahjongGame/server/rules"
)

// claimSlot 一位玩家对当前待抢牌的应答状态。
type claimSlot struct {
	Seat    int
	Options []string
	Chows   [][2]int
	Action  string
	Tiles   []int
}

// claimSrc 待抢的来源：别人打出的牌，或别人加杠的牌（抢杠胡）。
type claimSrc struct {
	Kind string
	Tile int
	From int
	// Meld 抢杠时待提交的加杠；没人胡才真正生效。
	Meld rules.Meld
}

// Match 一局麻将。
type Match struct {
	ID           int64
	Phase        string // countdown | playing | over
	TurnSeq      int64
	Timer        *time.Timer
	Deadline     int64
	CountdownEnd int64

	Dealer int
	Round  int // 连庄次数，用于天胡/地胡判断
	Turn   int

	Wall     []int
	Hands    [4][]int
	Melds    [4][]rules.Meld
	Discards [4][]int

	Drawn       int // 当前玩家刚摸到、尚未打出的牌（-1 表示没有）
	AfterKong   bool
	DiscardBy   int
	LastDiscard int
	Winner      int

	DrawCount     int
	TotalDiscards int
	FirstTurn     bool // 无人鸣牌、且每人还没打完第一轮
	KongRaw       [4]int
	Kongs         [4]int

	Claiming      bool
	ClaimDeadline int64
	claimSrc      *claimSrc
	claims        []*claimSlot

	SpectatorCards bool
	Result         *ResultInfo
}

// ResultInfo 结算结果。
type PlayerResult struct {
	Seat   string `json:"seat"`
	Nick   string `json:"nick"`
	Avatar string `json:"avatar"`
	Delta  int    `json:"delta"`
	Points int    `json:"points"`
	Rake   int    `json:"rake"`
	Win    bool   `json:"win"`
	Kongs  int    `json:"kongs"`
	Hand   []int  `json:"hand"`
	Waits  []int  `json:"waits"`
	Gift   int    `json:"gift"`
}

// ResultInfo 一局的结算信息。
type ResultInfo struct {
	WinKind    string          `json:"winKind"` // zimo/discard/robkong/draw
	Winner     string          `json:"winner"`
	From       string          `json:"from"`
	Fan        int             `json:"fan"`
	Items      []rules.FanItem `json:"items"`
	Base       int             `json:"base"`
	WinTile    int             `json:"winTile"`
	Rake       int             `json:"rake"`
	Tax        int             `json:"tax"`
	FixedRake  int             `json:"fixedRake"`
	Refund     int             `json:"refund"`
	KongBonus  [4]int          `json:"-"`
	Players    []PlayerResult  `json:"players"`
	NextDealer string          `json:"nextDealer"`
	DealerKeep bool            `json:"dealerKeep"`
}

// ============================================================
// 座位 / 准备
// ============================================================

func (h *Hub) seatOfNickLocked(nick string) int {
	for i := range h.seats {
		if nick != "" && h.seats[i].Nick == nick {
			return i
		}
	}
	return -1
}

func (h *Hub) controlledSeatLocked(nick string) int {
	i := h.seatOfNickLocked(nick)
	if i >= 0 && h.seats[i].Connected && !h.seats[i].Auto {
		return i
	}
	return -1
}

func (h *Hub) ensureMinPointsLocked(nick string) (int, string) {
	points := h.store.Points(nick)
	if h.cfg.MinPointsToSit <= 0 || points >= h.cfg.MinPointsToSit {
		return points, ""
	}
	if h.store.GiftEnabled() {
		return points, "积分不足，等待每日赠送或结算赠送"
	}
	if amount, ok := h.store.ClaimRelief(nick); ok {
		log.Printf("[hub] %s 领取救济 +%d，当前 %d", nick, amount, h.store.Points(nick))
		points = h.store.Points(nick)
	} else {
		return points, "积分不足，今日救济已领"
	}
	if bonus, ok := h.store.ClaimActiveReward(nick); ok {
		log.Printf("[hub] %s 补发每日活跃奖励 +%d", nick, bonus)
		points = h.store.Points(nick)
	}
	return points, ""
}

func (h *Hub) sitAt(nick, want string) string {
	h.lock.Lock()
	if h.closed {
		h.lock.Unlock()
		return "房间已关闭"
	}
	if h.activeMatchLocked() {
		h.lock.Unlock()
		return "对局中不能换座"
	}
	// 上一局已经结束：新玩家上坐时清理旧手牌和结算，避免继续显示上一局剩余牌。
	if h.match != nil && h.match.Phase == "over" {
		h.clearFinishedMatchLocked()
	}
	wantIdx := seatIndex(want)
	current := h.seatOfNickLocked(nick)
	if current >= 0 && (h.seats[current].Auto || !h.seats[current].Connected) {
		h.seats[current] = SeatInfo{}
		h.ready[current] = false
		h.allowVotes[current] = false
		current = -1
	}
	if wantIdx < 0 {
		if current >= 0 {
			h.lock.Unlock()
			return ""
		}
		for i := 0; i < 4; i++ {
			if h.seats[i].Nick == "" {
				wantIdx = i
				break
			}
		}
		if wantIdx < 0 {
			h.lock.Unlock()
			return "座位已满，先观战这一局"
		}
	}
	if wantIdx == current {
		h.lock.Unlock()
		return ""
	}
	if current >= 0 && h.ready[current] {
		h.lock.Unlock()
		return "先取消准备再换座"
	}
	if h.seats[wantIdx].Nick != "" {
		h.lock.Unlock()
		return "这个座位已经有人了"
	}
	points, minErr := h.ensureMinPointsLocked(nick)
	if minErr != "" {
		h.lock.Unlock()
		return minErr
	}
	c := h.clients[nick]
	info := SeatInfo{Nick: nick, Connected: true, Points: points}
	if c != nil {
		info.Avatar, info.Frame, info.RoleID = c.avatar, c.frame, c.roleID
	}
	vote := true
	if current >= 0 {
		vote = h.allowVotes[current]
		h.seats[current] = SeatInfo{}
		h.ready[current] = false
		h.allowVotes[current] = false
	}
	h.seats[wantIdx] = info
	h.ready[wantIdx] = false
	h.allowVotes[wantIdx] = vote
	started := h.maybeStartLocked()
	h.lock.Unlock()
	if started {
		h.eventLog("对局开始")
	}
	h.syncAll()
	return ""
}

func (h *Hub) stand(nick string) {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return
	}
	if h.match != nil && h.match.Phase != "over" {
		if h.match.Phase == "countdown" {
			h.cancelCountdownLocked()
			h.seats[seat] = SeatInfo{}
			h.ready[seat] = false
			h.allowVotes[seat] = false
		} else {
			// 对局中离座：座位保留，系统托管；本人转为观众。
			h.seats[seat].Connected = false
			h.seats[seat].Auto = true
			h.ready[seat] = false
			h.allowVotes[seat] = false
			if h.match.Turn == seat {
				h.armTimerLocked(autoActSeconds)
			}
		}
	} else {
		h.seats[seat] = SeatInfo{}
		h.ready[seat] = false
		h.allowVotes[seat] = false
	}
	h.lock.Unlock()
	log.Printf("[hub] %s 离座", nick)
	h.syncAll()
}

func (h *Hub) voteSpectator(nick string, allow bool) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座"
	}
	if h.activeMatchLocked() {
		h.lock.Unlock()
		return "对局已经开始，不能修改投票"
	}
	h.allowVotes[seat] = allow
	h.lock.Unlock()
	h.pushState()
	return ""
}

func (h *Hub) setReady(nick string, ready bool) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座再准备"
	}
	if h.match != nil && h.match.Phase != "over" && h.match.Phase != "countdown" {
		h.lock.Unlock()
		return "本局还没结束"
	}
	if ready {
		points, minErr := h.ensureMinPointsLocked(nick)
		if minErr != "" {
			h.lock.Unlock()
			return minErr
		}
		h.seats[seat].Points = points
	}
	h.ready[seat] = ready
	if !ready && h.match != nil && h.match.Phase == "countdown" {
		h.cancelCountdownLocked()
	}
	started := h.maybeStartLocked()
	h.lock.Unlock()
	if started {
		h.eventLog("对局开始")
	}
	h.syncAll()
	return ""
}

func (h *Hub) maybeStartLocked() bool {
	if h.closed || h.activeMatchLocked() {
		return false
	}
	for i := 0; i < 4; i++ {
		if h.seats[i].Nick == "" || !h.seats[i].Connected || h.seats[i].Auto || !h.ready[i] {
			return false
		}
	}
	votes := 0
	for i := 0; i < 4; i++ {
		if h.allowVotes[i] {
			votes++
		}
	}
	spectatorCards := h.cfg.AllowSpectatorHands && votes >= 3
	h.seq++
	h.match = &Match{
		ID: h.seq, Phase: "countdown", Turn: -1, Dealer: h.dealer,
		Drawn: -1, LastDiscard: -1, DiscardBy: -1, Winner: -1, FirstTurn: true,
		SpectatorCards: spectatorCards,
	}
	h.armTimerLocked(h.cfg.CountdownSeconds)
	h.match.CountdownEnd = h.match.Deadline
	return true
}

func (h *Hub) cancelCountdownLocked() {
	if h.match == nil || h.match.Phase != "countdown" {
		return
	}
	if h.match.Timer != nil {
		h.match.Timer.Stop()
	}
	h.match = nil
}

// ============================================================
// 计时器
// ============================================================

func (h *Hub) armTimerLocked(seconds int) {
	if h.match == nil {
		return
	}
	if seconds < 1 {
		seconds = 1
	}
	if h.match.Timer != nil {
		h.match.Timer.Stop()
	}
	h.match.TurnSeq++
	seq := h.match.TurnSeq
	id := h.match.ID
	h.match.Deadline = time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli()
	h.match.Timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() {
		h.onTimer(id, seq)
	})
}

func (h *Hub) armTurnLocked(seconds int) {
	if h.match == nil {
		return
	}
	if h.match.Turn >= 0 && h.match.Turn < 4 {
		s := h.seats[h.match.Turn]
		if s.Auto || !s.Connected {
			if seconds > autoActSeconds {
				seconds = autoActSeconds
			}
		}
	}
	h.armTimerLocked(seconds)
}

func (h *Hub) onTimer(id, seq int64) {
	h.lock.Lock()
	m := h.match
	if m == nil || m.ID != id || m.TurnSeq != seq {
		h.lock.Unlock()
		return
	}
	switch m.Phase {
	case "countdown":
		h.beginDealLocked()
	case "playing":
		h.autoActLocked()
	}
	h.lock.Unlock()
	h.syncAll()
}

// ============================================================
// 发牌 / 摸牌 / 出牌
// ============================================================

func (h *Hub) beginDealLocked() {
	m := h.match
	if m == nil || m.Phase != "countdown" {
		return
	}
	for i := 0; i < 4; i++ {
		if h.seats[i].Nick == "" || !h.seats[i].Connected || h.seats[i].Auto || !h.ready[i] {
			h.cancelCountdownLocked()
			return
		}
	}
	wall := rules.NewWall(nil)
	m.Hands = [4][]int{}
	for round := 0; round < rules.HandSize; round++ {
		for i := 0; i < 4; i++ {
			n := len(wall) - 1
			m.Hands[i] = append(m.Hands[i], wall[n])
			wall = wall[:n]
		}
	}
	m.Wall = wall
	m.Phase = "playing"
	m.Round = 0
	m.Turn = m.Dealer
	m.Melds = [4][]rules.Meld{}
	m.Discards = [4][]int{}
	m.Drawn = -1
	m.LastDiscard = -1
	m.DiscardBy = -1
	m.AfterKong = false
	m.DrawCount = 0
	m.TotalDiscards = 0
	m.FirstTurn = true
	m.KongRaw = [4]int{}
	m.Kongs = [4]int{}
	m.Claiming = false
	m.claimSrc = nil
	m.claims = nil
	m.Winner = -1
	m.Result = nil
	// 投票只对刚开的这一局生效；下一局默认全部勾选“允许观战”。
	h.allowVotes = [4]bool{true, true, true, true}
	m.CountdownEnd = 0
	for i := 0; i < 4; i++ {
		h.ready[i] = false
	}
	h.drawTileLocked(m.Dealer)
	log.Printf("[match #%d] 发牌完成，庄家 %s，牌墙剩 %d", m.ID, seatAt(m.Dealer), len(m.Wall))
}

// drawTileLocked 摸一张牌；牌墙摸完则流局，返回 false。
func (h *Hub) drawTileLocked(seat int) bool {
	m := h.match
	if m == nil || seat < 0 || seat >= 4 {
		return false
	}
	if len(m.Wall) == 0 {
		h.finishDrawLocked()
		return false
	}
	n := len(m.Wall) - 1
	tile := m.Wall[n]
	m.Wall = m.Wall[:n]
	m.Hands[seat] = append(m.Hands[seat], tile)
	m.Drawn = tile
	m.DrawCount++
	m.Turn = seat
	h.armTurnLocked(h.cfg.TurnSeconds)
	return true
}

func (h *Hub) discard(nick string, id int) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座"
	}
	m := h.match
	if m == nil || m.Phase != "playing" {
		h.lock.Unlock()
		return "现在不能打牌"
	}
	if m.Claiming {
		h.lock.Unlock()
		return "等别人先确定吃碰胡"
	}
	if m.Turn != seat {
		h.lock.Unlock()
		return "还没轮到你"
	}
	if len(m.Hands[seat])%3 != 2 {
		h.lock.Unlock()
		return "现在不该你打牌"
	}
	if !rules.Contains(m.Hands[seat], id) {
		h.lock.Unlock()
		return "手牌里没有这张"
	}
	h.discardTileLocked(seat, id)
	h.lock.Unlock()
	h.syncAll()
	return ""
}

func (h *Hub) discardTileLocked(seat, id int) {
	m := h.match
	rest, ok := rules.Remove(m.Hands[seat], id)
	if !ok {
		return
	}
	m.Hands[seat] = rest
	m.Discards[seat] = append(m.Discards[seat], id)
	m.LastDiscard = id
	m.DiscardBy = seat
	m.Drawn = -1
	m.AfterKong = false
	m.TotalDiscards++
	h.openClaimsLocked()
}

// openClaimsLocked 计算其他三家对刚打出这张牌的可选动作。
func (h *Hub) openClaimsLocked() {
	m := h.match
	src := &claimSrc{Kind: "discard", Tile: m.LastDiscard, From: m.DiscardBy}
	var slots []*claimSlot
	for step := 1; step <= 3; step++ {
		i := (m.DiscardBy + step) % 4
		if slot := h.claimOptionsLocked(i, m.LastDiscard, m.DiscardBy); slot != nil {
			slots = append(slots, slot)
		}
	}
	if len(slots) == 0 {
		h.advanceTurnLocked(m.DiscardBy)
		return
	}
	h.beginClaimLocked(src, slots)
}

// beginClaimLocked 开一个抢牌窗口。托管/掉线的座位立刻替他决定，
// 否则每打一张牌都要白等一个抢牌窗口；全是托管时直接结算。
func (h *Hub) beginClaimLocked(src *claimSrc, slots []*claimSlot) {
	m := h.match
	if m == nil || src == nil || len(slots) == 0 {
		return
	}
	m.Claiming = true
	m.claimSrc = src
	m.claims = slots
	pending := 0
	for _, slot := range slots {
		if h.seatIsAutoLocked(slot.Seat) {
			slot.Action = h.autoClaimActionLocked(slot)
			continue
		}
		pending++
	}
	if pending == 0 {
		h.resolveClaimsLocked()
		return
	}
	h.armTimerLocked(h.cfg.ClaimSeconds)
	m.ClaimDeadline = m.Deadline
}

func (h *Hub) seatIsAutoLocked(seat int) bool {
	if seat < 0 || seat >= 4 {
		return false
	}
	s := h.seats[seat]
	return s.Nick == "" || s.Auto || !s.Connected
}

// autoClaimActionLocked 托管时的抢牌决策：能胡就胡，字牌或不破搭子的对子就碰，其余过。
func (h *Hub) autoClaimActionLocked(slot *claimSlot) string {
	m := h.match
	if m == nil || slot == nil {
		return "pass"
	}
	has := func(opt string) bool {
		for _, o := range slot.Options {
			if o == opt {
				return true
			}
		}
		return false
	}
	if has("win") {
		return "win"
	}
	if m.claimSrc != nil && has("pong") && rules.ShouldPong(m.Hands[slot.Seat], rules.Kind(m.claimSrc.Tile)) {
		return "pong"
	}
	return "pass"
}

// claimOptionsLocked 某座位对 tile 的可选动作。
func (h *Hub) claimOptionsLocked(seat, tile, from int) *claimSlot {
	m := h.match
	hand := m.Hands[seat]
	kind := rules.Kind(tile)
	slot := &claimSlot{Seat: seat}
	if rules.CanWinWith(hand, m.Melds[seat], tile) {
		slot.Options = append(slot.Options, "win")
	}
	n := rules.CountKind(hand, kind)
	if n >= 3 {
		slot.Options = append(slot.Options, "kong")
	}
	if n >= 2 {
		slot.Options = append(slot.Options, "pong")
	}
	// 只能吃上家的牌；三种顺子组合都要在同一花色内，且不越出 1..9
	if from == prevIndex(seat) && !rules.IsHonor(kind) {
		candidates := [][2]int{{kind - 2, kind - 1}, {kind - 1, kind + 1}, {kind + 1, kind + 2}}
		for _, p := range candidates {
			if rules.Suit(p[0]) != rules.Suit(kind) || rules.Suit(p[1]) != rules.Suit(kind) {
				continue
			}
			if r := rules.Rank(p[0]); r < 1 || r > 9 {
				continue
			}
			if r := rules.Rank(p[1]); r < 1 || r > 9 {
				continue
			}
			if rules.CountKind(hand, p[0]) > 0 && rules.CountKind(hand, p[1]) > 0 {
				slot.Chows = append(slot.Chows, p)
			}
		}
		if len(slot.Chows) > 0 {
			slot.Options = append(slot.Options, "chow")
		}
	}
	if len(slot.Options) == 0 {
		return nil
	}
	return slot
}

func (h *Hub) claimSlotLocked(seat int) *claimSlot {
	m := h.match
	if m == nil {
		return nil
	}
	for _, s := range m.claims {
		if s.Seat == seat {
			return s
		}
	}
	return nil
}

// advanceTurnLocked 下家摸牌。
func (h *Hub) advanceTurnLocked(from int) {
	m := h.match
	if m == nil {
		return
	}
	m.Claiming = false
	m.claimSrc = nil
	m.claims = nil
	next := nextIndex(from)
	m.Turn = next
	if !h.drawTileLocked(next) {
		return
	}
}

// ============================================================
// 吃 / 碰 / 杠 / 胡
// ============================================================

func (h *Hub) claim(nick, action string, tiles []int) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座"
	}
	m := h.match
	if m == nil || m.Phase != "playing" || !m.Claiming {
		h.lock.Unlock()
		return "现在没有可抢的牌"
	}
	slot := h.claimSlotLocked(seat)
	if slot == nil {
		h.lock.Unlock()
		return "这张牌你不能吃碰"
	}
	if slot.Action != "" {
		h.lock.Unlock()
		return "已经选过了"
	}
	if action != "pass" {
		// 包括 win 在内都必须在服务端算出的可选项里，避免伪造胡牌
		allowed := false
		for _, o := range slot.Options {
			if o == action {
				allowed = true
				break
			}
		}
		if !allowed {
			h.lock.Unlock()
			if action == "win" {
				return "这张牌胡不了"
			}
			return "不能这么打"
		}
	}
	if action == "chow" {
		ok := false
		for _, p := range slot.Chows {
			if len(tiles) == 2 && ((tiles[0] == p[0] && tiles[1] == p[1]) || (tiles[0] == p[1] && tiles[1] == p[0])) {
				ok = true
			}
		}
		if !ok && len(slot.Chows) > 0 {
			// 客户端没给或者给错：用第一个组合，避免玩家点不到
			tiles = []int{slot.Chows[0][0], slot.Chows[0][1]}
			ok = true
		}
		if !ok {
			h.lock.Unlock()
			return "吃不成"
		}
	}
	slot.Action = action
	slot.Tiles = tiles
	h.settleClaimsIfReadyLocked()
	h.lock.Unlock()
	h.syncAll()
	return ""
}

// settleClaimsIfReadyLocked 所有人都答复后立即结算抢牌。
func (h *Hub) settleClaimsIfReadyLocked() {
	m := h.match
	if m == nil || !m.Claiming {
		return
	}
	for _, s := range m.claims {
		if s.Action == "" {
			return
		}
	}
	h.resolveClaimsLocked()
}

func (h *Hub) resolveClaimsLocked() {
	m := h.match
	src := m.claimSrc
	slots := m.claims
	m.Claiming = false
	m.ClaimDeadline = 0
	m.claimSrc = nil
	m.claims = nil
	if src == nil {
		return
	}
	// 按打牌者下家顺序找第一个应胡的人（一炮单响）
	for step := 1; step <= 3; step++ {
		i := (src.From + step) % 4
		for _, s := range slots {
			if s.Seat == i && s.Action == "win" {
				// 抢杠成功：加杠退回碰，被抢的那张牌归胡牌者
				if src.Kind == "robkong" && rules.CanWinWith(m.Hands[i], m.Melds[i], src.Tile) {
					h.downgradeAddKongLocked(src.From, src.Tile)
				}
				if h.finishWinLocked(i, false, src.From, src.Tile, src.Kind == "robkong") {
					return
				}
				// 胡牌校验没过：当作放弃，继续走后面的杠碰吃与轮转，避免卡死
				s.Action = "pass"
			}
		}
	}
	// 杠 > 碰 > 吃，同样按座次优先
	for _, want := range []string{"kong", "pong", "chow"} {
		for step := 1; step <= 3; step++ {
			i := (src.From + step) % 4
			for _, s := range slots {
				if s.Seat != i || s.Action != want {
					continue
				}
				h.applyClaimLocked(src, s)
				return
			}
		}
	}
	// 全部不要
	if src.Kind == "robkong" {
		// 没人抢杠：加杠正式成立（副露在开窗时就已经改成加杠了）
		h.finalizeAddKongLocked(src.From, src.Meld)
		return
	}
	h.advanceTurnLocked(src.From)
}

// applyClaimLocked 执行吃/碰/杠。
func (h *Hub) applyClaimLocked(src *claimSrc, slot *claimSlot) {
	m := h.match
	seat := slot.Seat
	kind := rules.Kind(src.Tile)
	m.FirstTurn = false
	switch slot.Action {
	case "pong":
		taken, rest, _ := rules.TakeKind(m.Hands[seat], kind, 2)
		m.Hands[seat] = rest
		m.Melds[seat] = append(m.Melds[seat], rules.Meld{
			Type: rules.MeldPong, Kind: kind,
			Tiles: append([]int{src.Tile}, taken...), From: seatAt(src.From),
		})
		h.takeDiscardLocked(src.From)
		m.Turn = seat
		m.Drawn = -1
		h.armTurnLocked(h.cfg.TurnSeconds)
	case "kong":
		taken, rest, _ := rules.TakeKind(m.Hands[seat], kind, 3)
		m.Hands[seat] = rest
		h.takeDiscardLocked(src.From)
		melds := rules.Meld{
			Type: rules.MeldKong, Kind: kind,
			Tiles: append([]int{src.Tile}, taken...), From: seatAt(src.From),
		}
		h.commitKongLocked(seat, melds, src.From)
	case "chow":
		hand := m.Hands[seat]
		var taken []int
		for _, k := range slot.Tiles {
			one, rest, ok := rules.TakeKind(hand, k, 1)
			if !ok {
				continue
			}
			taken = append(taken, one...)
			hand = rest
		}
		m.Hands[seat] = hand
		all := append([]int{src.Tile}, taken...)
		sortTiles(all)
		m.Melds[seat] = append(m.Melds[seat], rules.Meld{
			Type: rules.MeldChow, Kind: kind, Tiles: all, From: seatAt(src.From),
		})
		h.takeDiscardLocked(src.From)
		m.Turn = seat
		m.Drawn = -1
		h.armTurnLocked(h.cfg.TurnSeconds)
	}
	log.Printf("[match #%d] %s %s %s", m.ID, seatAt(seat), slot.Action, rules.KindName(kind))
}

// takeDiscardLocked 被吃碰杠的牌从牌河里移除（避免重复显示）。
func (h *Hub) takeDiscardLocked(seat int) {
	m := h.match
	if m == nil || seat < 0 || len(m.Discards[seat]) == 0 {
		return
	}
	m.Discards[seat] = m.Discards[seat][:len(m.Discards[seat])-1]
	m.LastDiscard = -1
}

// kong 自己回合的暗杠 / 加杠。
func (h *Hub) kong(nick, mode string, kind int) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座"
	}
	m := h.match
	if m == nil || m.Phase != "playing" {
		h.lock.Unlock()
		return "现在不能杠"
	}
	if m.Claiming {
		h.lock.Unlock()
		return "等别人先确定吃碰胡"
	}
	if m.Turn != seat {
		h.lock.Unlock()
		return "还没轮到你"
	}
	hand := m.Hands[seat]
	// 吃碰之后必须先打牌，不能再杠；只有摸牌后（含杠上补牌）才允许
	if m.Drawn < 0 || len(hand)%3 != 2 {
		h.lock.Unlock()
		return "打出一张牌后才能继续"
	}
	switch mode {
	case "ankong":
		if rules.CountKind(hand, kind) < 4 {
			h.lock.Unlock()
			return "杠不了这张"
		}
		taken, rest, _ := rules.TakeKind(hand, kind, 4)
		m.Hands[seat] = rest
		h.commitKongLocked(seat, rules.Meld{Type: rules.MeldAnKong, Kind: kind, Tiles: taken}, -1)
	case "addkong":
		idx := -1
		for i, meld := range m.Melds[seat] {
			if meld.Type == rules.MeldPong && meld.Kind == kind {
				idx = i
			}
		}
		if idx < 0 || rules.CountKind(hand, kind) < 1 {
			h.lock.Unlock()
			return "杠不了这张"
		}
		one, rest, _ := rules.TakeKind(hand, kind, 1)
		m.Hands[seat] = rest
		meld := m.Melds[seat][idx]
		meld.Type = rules.MeldAddKong
		meld.Tiles = append(append([]int{}, meld.Tiles...), one...)
		// 先把副露改成加杠，手牌与副露张数才对得上（抢杠成功再退回碰）
		m.Melds[seat][idx] = meld
		// 抢杠胡：别人可以用这张牌胡
		var slots []*claimSlot
		for step := 1; step <= 3; step++ {
			i := (seat + step) % 4
			if rules.CanWinWith(m.Hands[i], m.Melds[i], one[0]) {
				slots = append(slots, &claimSlot{Seat: i, Options: []string{"win"}})
			}
		}
		if len(slots) > 0 {
			log.Printf("[match #%d] %s 加杠 %s，等待抢杠胡", m.ID, seatAt(seat), rules.KindName(kind))
			h.beginClaimLocked(&claimSrc{Kind: "robkong", Tile: one[0], From: seat, Meld: meld}, slots)
			h.lock.Unlock()
			h.syncAll()
			return ""
		}
		h.finalizeAddKongLocked(seat, meld)
	default:
		h.lock.Unlock()
		return "不支持的杠法"
	}
	log.Printf("[match #%d] %s 杠 %s（%s）", m.ID, seatAt(seat), rules.KindName(kind), mode)
	h.lock.Unlock()
	h.syncAll()
	return ""
}

// commitKongLocked 落地一组杠：记副露、算杠分、补牌。
func (h *Hub) commitKongLocked(seat int, meld rules.Meld, from int) {
	m := h.match
	if m == nil {
		return
	}
	m.Melds[seat] = append(m.Melds[seat], meld)
	m.Kongs[seat]++
	m.FirstTurn = false
	h.applyKongDeltasLocked(seat, meld, from)
	m.Turn = seat
	if !h.drawTileLocked(seat) {
		return
	}
	m.AfterKong = true
}

// finalizeAddKongLocked 加杠成立（副露已经在 Melds 里）：算杠分并补牌。
func (h *Hub) finalizeAddKongLocked(seat int, meld rules.Meld) {
	m := h.match
	if m == nil {
		return
	}
	m.Kongs[seat]++
	m.FirstTurn = false
	h.applyKongDeltasLocked(seat, meld, -1)
	m.Turn = seat
	if h.drawTileLocked(seat) {
		m.AfterKong = true
	}
	// drawTileLocked 返回 false 表示牌墙摸完，已按流局结算
}

// downgradeAddKongLocked 抢杠成功：把加杠退回碰，被抢那张牌交给胡牌者。
func (h *Hub) downgradeAddKongLocked(seat, tile int) {
	m := h.match
	if m == nil || seat < 0 || seat >= 4 {
		return
	}
	for i, meld := range m.Melds[seat] {
		if meld.Type != rules.MeldAddKong || meld.Kind != rules.Kind(tile) {
			continue
		}
		tiles := make([]int, 0, 3)
		dropped := false
		for _, t := range meld.Tiles {
			if t == tile && !dropped {
				dropped = true
				continue
			}
			tiles = append(tiles, t)
		}
		meld.Type = rules.MeldPong
		meld.Tiles = tiles
		m.Melds[seat][i] = meld
		return
	}
}

// applyKongDeltasLocked 杠分先记在 KongRaw 里，整局结算时统一封顶与抽水。
func (h *Hub) applyKongDeltasLocked(seat int, meld rules.Meld, from int) {
	m := h.match
	d := rules.KongDeltas(h.cfg.BaseScore, seat, meld, from, 4)
	for i := 0; i < 4; i++ {
		m.KongRaw[i] += d[i]
	}
}

// winSelf 自摸 / 自己回合胡牌。
func (h *Hub) winSelf(nick string) string {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	if seat < 0 {
		h.lock.Unlock()
		return "先上座"
	}
	m := h.match
	if m == nil || m.Phase != "playing" {
		h.lock.Unlock()
		return "现在不能胡"
	}
	if m.Claiming || m.Turn != seat {
		h.lock.Unlock()
		return "还没轮到你"
	}
	hand := m.Hands[seat]
	if m.Drawn < 0 {
		// 吃碰之后那张牌已经成为副露，只能打牌，不能自摸
		h.lock.Unlock()
		return "吃碰后要先打一张牌"
	}
	if len(hand)%3 != 2 || !rules.IsWinning(hand, m.Melds[seat]) {
		h.lock.Unlock()
		return "手牌还没成胡"
	}
	h.finishWinLocked(seat, true, -1, m.Drawn, false)
	h.lock.Unlock()
	h.syncAll()
	return ""
}

// hint 给当前玩家一个出牌建议。
func (h *Hub) hint(nick string) {
	h.lock.Lock()
	seat := h.controlledSeatLocked(nick)
	tile := -1
	var waits []int
	m := h.match
	if m != nil && seat >= 0 && m.Phase == "playing" && m.Turn == seat && !m.Claiming {
		hand := m.Hands[seat]
		if len(hand)%3 == 2 {
			tile = rules.ChooseDiscard(hand, m.Melds[seat])
			if rest, ok := rules.Remove(hand, tile); ok {
				waits = rules.Waits(rest, m.Melds[seat])
			}
		}
	}
	c := h.clients[nick]
	h.lock.Unlock()
	if c == nil || tile < 0 {
		return
	}
	data := map[string]interface{}{"type": "hint", "tile": tile, "waits": waits}
	c.trySend(mustJSON(data))
}

func (h *Hub) sendToNick(nick string, payload interface{}) {
	data, err := jsonMarshal(payload)
	if err != nil {
		return
	}
	h.lock.Lock()
	c := h.clients[nick]
	h.lock.Unlock()
	if c != nil {
		c.trySend(data)
	}
}

func (h *Hub) watch(nick, seatName string) string {
	h.lock.Lock()
	c := h.clients[nick]
	if c == nil {
		h.lock.Unlock()
		return ""
	}
	if h.controlledSeatLocked(nick) >= 0 {
		h.lock.Unlock()
		return ""
	}
	idx := seatIndex(seatName)
	if idx < 0 {
		idx = -1
	}
	if idx != c.watchSeat && !c.watchAt.IsZero() && time.Since(c.watchAt) < 30*time.Second {
		h.lock.Unlock()
		return "切换得太频繁了，稍后再试"
	}
	c.watchSeat = idx
	if idx >= 0 {
		c.watchAt = time.Now()
	}
	data := h.handPayloadLocked(c, time.Now())
	h.lock.Unlock()
	c.trySend(data)
	h.pushState()
	return ""
}

// ============================================================
// 托管 / 超时
// ============================================================

func (h *Hub) autoActLocked() {
	m := h.match
	if m == nil || m.Phase != "playing" {
		return
	}
	if m.Claiming {
		for _, s := range m.claims {
			if s.Action != "" {
				continue
			}
			// 真人超时视为放弃；托管座位按策略自动决定
			if h.seatIsAutoLocked(s.Seat) {
				s.Action = h.autoClaimActionLocked(s)
			} else {
				s.Action = "pass"
			}
		}
		h.resolveClaimsLocked()
		return
	}
	seat := m.Turn
	if seat < 0 || seat >= 4 {
		return
	}
	hand := m.Hands[seat]
	if m.Drawn >= 0 && len(hand)%3 == 2 && rules.IsWinning(hand, m.Melds[seat]) {
		if h.finishWinLocked(seat, true, -1, m.Drawn, false) {
			return
		}
	}
	if len(hand)%3 != 2 {
		return
	}
	tile := rules.ChooseDiscard(hand, m.Melds[seat])
	if tile < 0 {
		return
	}
	log.Printf("[match #%d] %s 超时/托管，自动打出 %s", m.ID, seatAt(seat), rules.KindName(rules.Kind(tile)))
	h.discardTileLocked(seat, tile)
}

// sortTiles 按牌 id 排序，保证副露展示顺序稳定。
func sortTiles(ids []int) {
	sort.Ints(ids)
}

func mustJSON(v interface{}) []byte {
	data, _ := json.Marshal(v)
	return data
}

func jsonMarshal(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}
