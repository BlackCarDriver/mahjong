package main

import (
	"encoding/json"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"MahjongGame/server/rules"
)

func newTestHub(t *testing.T) *Hub {
	t.Helper()
	cfg := &Config{
		CountdownSeconds:    1,
		ClaimSeconds:        1,
		TurnSeconds:         1,
		SeatGraceSeconds:    1,
		AllowSpectatorHands: true,
		InitialPoints:       200,
		MinPointsToSit:      1,
		GiftDailyLimit:      0,
		BaseScore:           2,
		MaxWin:              300,
		MaxLoss:             300,
		FixedRake:           0,
		TaxLowThreshold:     200,
		TaxLowPercent:       5,
		TaxHighThreshold:    500,
		TaxHighPercent:      10,
		TaxMinWin:           50,
	}
	store := NewStore(filepath.Join(t.TempDir(), "players.json"), cfg.InitialPoints, cfg.MinPointsToSit, 0, 0)
	if err := store.Load(); err != nil {
		t.Fatalf("读取存档: %v", err)
	}
	return NewHub(cfg, store)
}

// join 让一位玩家入座（绕过 websocket，直接塞 client）。
func join(t *testing.T, h *Hub, nick, seat string) {
	t.Helper()
	h.lock.Lock()
	h.clients[nick] = &client{nick: nick, send: make(chan []byte, 256), watchSeat: -1}
	h.lock.Unlock()
	h.store.Touch(nick, "")
	if err := h.sitAt(nick, seat); err != "" {
		t.Fatalf("上座失败: %s", err)
	}
}

func stopTimer(h *Hub) {
	h.lock.Lock()
	if h.match != nil && h.match.Timer != nil {
		h.match.Timer.Stop()
		h.match.Timer = nil
	}
	h.lock.Unlock()
}

// playOneMatch 用托管策略把一局打完，返回结算信息。
func playOneMatch(t *testing.T, h *Hub) *ResultInfo {
	t.Helper()
	h.lock.Lock()
	if h.match == nil {
		h.lock.Unlock()
		t.Fatal("没有开局")
	}
	h.match.Timer.Stop()
	h.match.Timer = nil
	m := h.match
	if m.Phase == "countdown" {
		h.beginDealLocked()
	}
	h.lock.Unlock()

	for step := 0; step < 5000; step++ {
		h.lock.Lock()
		if h.match.Timer != nil {
			h.match.Timer.Stop()
			h.match.Timer = nil
		}
		m := h.match
		if m == nil || m.Phase == "over" {
			h.lock.Unlock()
			break
		}
		if m.Claiming {
			for _, slot := range m.claims {
				if slot.Action != "" {
					continue
				}
				slot.Action = "pass"
				for _, o := range slot.Options {
					if o == "win" {
						slot.Action = "win"
					}
				}
			}
			h.resolveClaimsLocked()
			h.lock.Unlock()
			continue
		}
		seat := m.Turn
		hand := m.Hands[seat]
		if len(hand)%3 == 2 && rules.IsWinning(hand, m.Melds[seat]) {
			h.finishWinLocked(seat, true, -1, m.Drawn, false)
			h.lock.Unlock()
			continue
		}
		if len(hand)%3 != 2 {
			h.lock.Unlock()
			t.Fatalf("轮到座位 %d 但手牌 %d 张", seat, len(hand))
		}
		tile := rules.ChooseDiscard(hand, m.Melds[seat])
		if tile < 0 {
			h.lock.Unlock()
			t.Fatal("托管没牌可打")
		}
		h.discardTileLocked(seat, tile)
		h.lock.Unlock()
	}

	h.lock.Lock()
	defer h.lock.Unlock()
	m = h.match
	if m == nil || m.Phase != "over" || m.Result == nil {
		t.Fatal("一局没有正常结束")
	}
	return m.Result
}

func TestFullMatchSettles(t *testing.T) {
	h := newTestHub(t)
	join(t, h, "甲", SeatA)
	join(t, h, "乙", SeatB)
	join(t, h, "丙", SeatC)
	join(t, h, "丁", SeatD)
	for _, nick := range []string{"甲", "乙", "丙", "丁"} {
		if err := h.setReady(nick, true); err != "" {
			t.Fatalf("准备失败: %s", err)
		}
	}
	if h.match == nil {
		t.Fatal("四人准备后应自动开局")
	}
	res := playOneMatch(t, h)
	if len(res.Players) != 4 {
		t.Fatalf("结算应有 4 人，得到 %d", len(res.Players))
	}
	sum := 0
	for _, p := range res.Players {
		sum += p.Delta
	}
	if sum != -(res.Tax + res.FixedRake) {
		t.Fatalf("积分总和应为负抽水，得到 %d（抽水 %d）", sum, res.Tax+res.FixedRake)
	}
	if res.WinKind != "draw" && res.Fan <= 0 {
		t.Fatalf("和牌应有番数，得到 %+v", res)
	}
}

func TestManyMatchesStayConsistent(t *testing.T) {
	h := newTestHub(t)
	names := []string{"甲", "乙", "丙", "丁"}
	seats := []string{SeatA, SeatB, SeatC, SeatD}
	for i, n := range names {
		join(t, h, n, seats[i])
	}
	for round := 0; round < 8; round++ {
		for _, nick := range names {
			if err := h.setReady(nick, true); err != "" {
				t.Fatalf("第 %d 局准备失败: %s", round+1, err)
			}
		}
		if h.match == nil {
			t.Fatalf("第 %d 局没有开局", round+1)
		}
		res := playOneMatch(t, h)
		for _, p := range res.Players {
			if p.Points < 0 {
				t.Fatalf("%s 积分为负：%d", p.Nick, p.Points)
			}
		}
		// 清掉已结束的对局，模拟“再来一局”
		h.lock.Lock()
		h.clearFinishedMatchLocked()
		h.lock.Unlock()
	}
}

func TestClaimWindowPriority(t *testing.T) {
	h := newTestHub(t)
	join(t, h, "甲", SeatA)
	join(t, h, "乙", SeatB)
	join(t, h, "丙", SeatC)
	join(t, h, "丁", SeatD)
	for _, nick := range []string{"甲", "乙", "丙", "丁"} {
		if err := h.setReady(nick, true); err != "" {
			t.Fatalf("准备失败: %s", err)
		}
	}
	h.lock.Lock()
	if h.match.Timer != nil {
		h.match.Timer.Stop()
	}
	h.beginDealLocked()
	m := h.match
	// 构造：庄家打出 一万，下家能碰，对家能碰 → 下家优先
	m.Hands[0] = tilesOf(0, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12)
	m.Hands[1] = tilesOf(0, 0, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13, 14)
	m.Hands[2] = tilesOf(0, 0, 20, 20, 21, 21, 22, 22, 23, 23, 24, 24, 25)
	// 丁的手牌固定成和一万无关的牌，避免随机发牌让它也能碰
	m.Hands[3] = tilesOf(28, 29, 30, 31, 32, 33, 13, 14, 15, 16, 17, 25, 26)
	m.Discards[0] = nil
	h.discardTileLocked(0, 0)
	if !m.Claiming {
		h.lock.Unlock()
		t.Fatal("应该开出抢牌窗口")
	}
	if len(m.claims) != 2 {
		h.lock.Unlock()
		t.Fatalf("应有两家可以碰，得到 %d", len(m.claims))
	}
	for _, slot := range m.claims {
		slot.Action = "pong"
	}
	h.resolveClaimsLocked()
	if m.Turn != 1 {
		h.lock.Unlock()
		t.Fatalf("下家应优先碰牌，得到座位 %d", m.Turn)
	}
	if len(m.Melds[1]) != 1 || m.Melds[1][0].Type != rules.MeldPong {
		h.lock.Unlock()
		t.Fatal("碰牌副露缺失")
	}
	h.lock.Unlock()
}

// tilesOf 用牌种列表构造具体牌 id（同种依次取副本）。
func tilesOf(kinds ...int) []int {
	used := map[int]int{}
	out := make([]int, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k*4+used[k])
		used[k]++
	}
	return out
}

func TestHandPayloadHidesOthers(t *testing.T) {
	h := newTestHub(t)
	join(t, h, "甲", SeatA)
	join(t, h, "乙", SeatB)
	join(t, h, "丙", SeatC)
	join(t, h, "丁", SeatD)
	for _, nick := range []string{"甲", "乙", "丙", "丁"} {
		if err := h.setReady(nick, true); err != "" {
			t.Fatalf("准备失败: %s", err)
		}
	}
	h.lock.Lock()
	if h.match.Timer != nil {
		h.match.Timer.Stop()
	}
	h.beginDealLocked()
	m := h.match
	data := h.handPayloadLocked(h.clients["甲"], timeNow())
	h.lock.Unlock()
	payload := map[string]interface{}{}
	if err := jsonUnmarshal(data, &payload); err != nil {
		t.Fatalf("解析手牌包失败: %v", err)
	}
	tiles, _ := payload["tiles"].([]interface{})
	if len(tiles) != len(m.Hands[0]) {
		t.Fatalf("手牌张数不对：%d vs %d", len(tiles), len(m.Hands[0]))
	}
	if payload["seat"] != SeatA {
		t.Fatalf("座位号错误：%v", payload["seat"])
	}
}

func timeNow() time.Time { return time.Now() }

func jsonUnmarshal(data []byte, v interface{}) error { return json.Unmarshal(data, v) }

// TestAddKongEmptyWall 加杠后牌墙已空时应正常流局，而不是卡住（锁未释放会死锁）。
func TestAddKongEmptyWall(t *testing.T) {
	h := newTestHub(t)
	join(t, h, "甲", SeatA)
	join(t, h, "乙", SeatB)
	join(t, h, "丙", SeatC)
	join(t, h, "丁", SeatD)
	for _, nick := range []string{"甲", "乙", "丙", "丁"} {
		if err := h.setReady(nick, true); err != "" {
			t.Fatalf("准备失败: %s", err)
		}
	}
	h.lock.Lock()
	if h.match.Timer != nil {
		h.match.Timer.Stop()
	}
	h.beginDealLocked()
	m := h.match
	// 座位 a 碰过一万，手里还有一张一万；牌墙清空
	m.Turn = 0
	m.Melds[0] = []rules.Meld{{Type: rules.MeldPong, Kind: 0, Tiles: tilesOf(0, 0, 0)}}
	m.Hands[0] = tilesOf(0, 4, 5, 6, 9, 10, 11, 13, 14, 15, 18, 19, 20, 21)
	m.Wall = nil
	h.lock.Unlock()

	if errText := h.kong("甲", "addkong", 0); errText != "" {
		t.Fatalf("加杠被拒：%s", errText)
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if h.match.Phase != "over" || h.match.Result == nil || h.match.Result.WinKind != "draw" {
		t.Fatalf("牌墙空时应流局，得到 phase=%s", h.match.Phase)
	}
}

// callWithTimeout 在超时内执行 fn，用于暴露“忘记解锁”导致的死锁。
func callWithTimeout(t *testing.T, what string, fn func() string) string {
	t.Helper()
	done := make(chan string, 1)
	go func() { done <- fn() }()
	select {
	case s := <-done:
		return s
	case <-time.After(3 * time.Second):
		t.Fatalf("%s 超时（疑似死锁）", what)
		return ""
	}
}

func dealTestMatch(t *testing.T, h *Hub) *Match {
	t.Helper()
	join(t, h, "甲", SeatA)
	join(t, h, "乙", SeatB)
	join(t, h, "丙", SeatC)
	join(t, h, "丁", SeatD)
	for _, nick := range []string{"甲", "乙", "丙", "丁"} {
		if err := h.setReady(nick, true); err != "" {
			t.Fatalf("准备失败: %s", err)
		}
	}
	h.lock.Lock()
	if h.match.Timer != nil {
		h.match.Timer.Stop()
		h.match.Timer = nil
	}
	h.beginDealLocked()
	m := h.match
	if m.Timer != nil {
		m.Timer.Stop()
		m.Timer = nil
	}
	h.lock.Unlock()
	return m
}

// TestAnKongNoDeadlock 暗杠成功后必须释放锁并继续牌局。
func TestAnKongNoDeadlock(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	m.Turn = 0
	m.Melds[0] = nil
	m.Hands[0] = tilesOf(0, 0, 0, 0, 4, 5, 6, 9, 10, 11, 13, 14, 15, 18)
	h.lock.Unlock()

	if errText := callWithTimeout(t, "暗杠", func() string { return h.kong("甲", "ankong", 0) }); errText != "" {
		t.Fatalf("暗杠被拒：%s", errText)
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if len(m.Melds[0]) != 1 || m.Melds[0][0].Type != rules.MeldAnKong {
		t.Fatalf("暗杠副露缺失：%+v", m.Melds[0])
	}
	if len(m.Hands[0]) != 11 || m.Turn != 0 || m.Drawn < 0 {
		t.Fatalf("暗杠后应补一张并仍在自己回合：hand=%d turn=%d drawn=%d", len(m.Hands[0]), m.Turn, m.Drawn)
	}
	if !m.AfterKong {
		t.Fatal("暗杠补牌后应标记杠上开花")
	}
}

// TestAddKongNoDeadlock 加杠（无人抢杠）同样要释放锁。
func TestAddKongNoDeadlock(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	m.Turn = 0
	m.Melds[0] = []rules.Meld{{Type: rules.MeldPong, Kind: 0, Tiles: tilesOf(0, 0, 0)}}
	m.Hands[0] = tilesOf(0, 4, 5, 6, 9, 10, 11, 13, 14, 15, 18)
	// 其他三家手里不可能胡这张牌
	m.Hands[1] = tilesOf(20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32)
	m.Hands[2] = tilesOf(20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32)
	m.Hands[3] = tilesOf(20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32)
	h.lock.Unlock()

	if errText := callWithTimeout(t, "加杠", func() string { return h.kong("甲", "addkong", 0) }); errText != "" {
		t.Fatalf("加杠被拒：%s", errText)
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if len(m.Melds[0]) != 1 || m.Melds[0][0].Type != rules.MeldAddKong {
		t.Fatalf("加杠副露不对：%+v", m.Melds[0])
	}
	if m.Turn != 0 || m.Drawn < 0 {
		t.Fatalf("加杠后应补牌并留在自己回合：turn=%d drawn=%d", m.Turn, m.Drawn)
	}
}

// TestFakeWinClaimRejected 没有胡牌资格的人发 win 不能胡，牌局也不能卡住。
func TestFakeWinClaimRejected(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	m.Turn = 0
	m.Hands[0] = tilesOf(0, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12)
	m.Hands[1] = tilesOf(0, 0, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13, 14)
	m.Discards[0] = nil
	h.discardTileLocked(0, 0)
	claiming := m.Claiming
	h.lock.Unlock()
	if !claiming {
		t.Fatal("应开出抢牌窗口")
	}
	if errText := callWithTimeout(t, "假胡", func() string { return h.claim("乙", "win", nil) }); errText == "" {
		t.Fatal("没有胡牌资格时 win 应被拒绝")
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if m.Phase != "playing" {
		t.Fatalf("假胡不应结束牌局，phase=%s", m.Phase)
	}
	if !m.Claiming {
		t.Fatal("假胡被拒后抢牌窗口应继续")
	}
}

// TestHintOnlyOnOwnTurn 不是自己回合时不应收到提示（默认 0 会变成“打一万”）。
func TestHintOnlyOnOwnTurn(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	m.Turn = 0
	c := h.clients["乙"]
	for len(c.send) > 0 {
		<-c.send
	}
	h.lock.Unlock()
	h.hint("乙")
	select {
	case data := <-c.send:
		t.Fatalf("非自己回合不该下发提示：%s", string(data))
	case <-time.After(200 * time.Millisecond):
	}
}

// TestNoWinAfterPong 碰完必须打牌，不能直接胡（否则和牌张为 -1）。
func TestNoWinAfterPong(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	// 乙碰了一万后手牌正好成和；但这张牌已用于碰，不能再胡
	m.Turn = 1
	m.Drawn = -1
	m.Melds[1] = []rules.Meld{{Type: rules.MeldPong, Kind: 0, Tiles: tilesOf(0, 0, 0), From: SeatA}}
	m.Hands[1] = tilesOf(9, 10, 11, 13, 14, 15, 18, 19, 20, 22, 22)
	opts := h.selfOptionsLocked(1)
	h.lock.Unlock()
	for _, o := range opts {
		if o == "win" {
			t.Fatalf("碰后不该出现胡牌按钮：%v", opts)
		}
	}
	if errText := callWithTimeout(t, "碰后胡", func() string { return h.winSelf("乙") }); errText == "" {
		t.Fatal("碰后直接胡应被拒绝")
	}
}

// TestRobKongDowngradesMeld 抢杠成功后，加杠要退回碰，并由抢杠者胡牌。
func TestRobKongDowngradesMeld(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	m.Turn = 0
	m.Drawn = 3
	// 甲碰过一万，手上又摸到第四张一万
	m.Melds[0] = []rules.Meld{{Type: rules.MeldPong, Kind: 0, Tiles: []int{0, 1, 2}, From: SeatB}}
	m.Hands[0] = append([]int{3}, tilesOf(4, 5, 6, 9, 10, 11, 13, 14, 15, 18)...)
	// 乙听一万（123万 + 456条 + 789筒 + 东东 等一万）
	m.Hands[1] = tilesOf(1, 2, 12, 13, 14, 24, 25, 26, 27, 27, 4, 5, 6)
	m.Hands[2] = tilesOf(20, 21, 22, 23, 24, 25, 26, 28, 29, 30, 31, 32, 33)
	m.Hands[3] = tilesOf(20, 21, 22, 23, 24, 25, 26, 28, 29, 30, 31, 32, 33)
	h.lock.Unlock()

	if errText := callWithTimeout(t, "加杠", func() string { return h.kong("甲", "addkong", 0) }); errText != "" {
		t.Fatalf("加杠被拒：%s", errText)
	}
	h.lock.Lock()
	claiming := m.Claiming
	melds := append([]rules.Meld{}, m.Melds[0]...)
	h.lock.Unlock()
	if !claiming {
		t.Fatalf("乙听一万，应开抢杠窗口；甲副露=%+v", melds)
	}
	if len(melds) != 1 || melds[0].Type != rules.MeldAddKong || len(melds[0].Tiles) != 4 {
		t.Fatalf("抢杠等待期间副露应显示为加杠：%+v", melds)
	}
	if errText := callWithTimeout(t, "抢杠胡", func() string { return h.claim("乙", "win", nil) }); errText != "" {
		t.Fatalf("抢杠胡被拒：%s", errText)
	}
	h.lock.Lock()
	defer h.lock.Unlock()
	if m.Phase != "over" || m.Result == nil || m.Result.WinKind != "robkong" {
		t.Fatalf("应判抢杠胡，得到 %+v", m.Result)
	}
	if m.Winner != 1 {
		t.Fatalf("赢家应是乙，得到座位 %d", m.Winner)
	}
	if len(m.Melds[0]) != 1 || m.Melds[0][0].Type != rules.MeldPong || len(m.Melds[0][0].Tiles) != 3 {
		t.Fatalf("抢杠后甲的加杠应退回碰：%+v", m.Melds[0])
	}
}

// TestAutoSeatDoesNotStallClaim 托管座位不该让抢牌窗口干等。
func TestAutoSeatDoesNotStallClaim(t *testing.T) {
	h := newTestHub(t)
	m := dealTestMatch(t, h)
	h.lock.Lock()
	h.seats[1].Auto = true
	h.seats[2].Auto = true
	h.seats[3].Auto = true
	m.Turn = 0
	// 乙手里有两张五筒（不是字牌且带搭子 → 托管不碰），甲打五筒
	m.Hands[0] = tilesOf(22, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12)
	m.Hands[1] = tilesOf(22, 22, 21, 23, 1, 2, 3, 4, 5, 6, 7, 8, 9)
	m.Hands[2] = tilesOf(30, 31, 32, 33, 1, 2, 3, 4, 5, 6, 7, 8, 9)
	m.Hands[3] = tilesOf(30, 31, 32, 33, 1, 2, 3, 4, 5, 6, 7, 8, 9)
	m.Discards[0] = nil
	h.discardTileLocked(0, m.Hands[0][0])
	claiming := m.Claiming
	turn := m.Turn
	h.lock.Unlock()
	if claiming {
		t.Fatal("三家都在托管时不该挂起抢牌窗口")
	}
	if turn != 1 {
		t.Fatalf("应直接轮到下家摸牌，得到座位 %d", turn)
	}
}

// TestRandomOperationsNeverDeadlock 用随机操作轰炸所有入口，任何一条路径忘记解锁都会超时暴露。
func TestRandomOperationsNeverDeadlock(t *testing.T) {
	for _, seed := range []int64{1, 7, 20261201} {
		runRandomOps(t, seed)
	}
}

func runRandomOps(t *testing.T, seed int64) {
	t.Helper()
	h := newTestHub(t)
	names := []string{"甲", "乙", "丙", "丁"}
	seats := []string{SeatA, SeatB, SeatC, SeatD}
	for i, n := range names {
		join(t, h, n, seats[i])
	}
	rng := rand.New(rand.NewSource(seed))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for step := 0; step < 20000; step++ {
			nick := names[rng.Intn(len(names))]
			switch rng.Intn(12) {
			case 0:
				h.setReady(nick, rng.Intn(2) == 0)
			case 1:
				h.sitAt(nick, seats[rng.Intn(4)])
			case 2:
				h.discard(nick, rng.Intn(rules.NumTiles))
			case 3:
				h.claim(nick, []string{"pass", "win", "pong", "kong", "chow", "oops"}[rng.Intn(6)], []int{rng.Intn(34), rng.Intn(34)})
			case 4:
				h.kong(nick, []string{"ankong", "addkong", "mingkong"}[rng.Intn(3)], rng.Intn(40)-2)
			case 5:
				h.winSelf(nick)
			case 6:
				h.hint(nick)
			case 7:
				h.watch(nick, seats[rng.Intn(4)])
			case 8:
				h.voteSpectator(nick, rng.Intn(2) == 0)
			case 9:
				h.lock.Lock()
				if h.match != nil && h.match.Phase == "countdown" {
					h.beginDealLocked()
				}
				if h.match != nil && h.match.Timer != nil {
					h.match.Timer.Stop()
					h.match.Timer = nil
				}
				// 推进牌局：轮到谁就替谁按托管出牌
				if m := h.match; m != nil && m.Phase == "playing" && !m.Claiming && m.Turn >= 0 {
					if hand := m.Hands[m.Turn]; len(hand)%3 == 2 {
						if tile := rules.ChooseDiscard(hand, m.Melds[m.Turn]); tile >= 0 {
							h.discardTileLocked(m.Turn, tile)
						}
					}
				}
				h.lock.Unlock()
			case 10:
				h.lock.Lock()
				if h.match != nil && h.match.Phase == "playing" {
					h.autoActLocked()
				}
				h.lock.Unlock()
			case 11:
				h.lock.Lock()
				h.clearFinishedMatchLocked()
				h.lock.Unlock()
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("随机操作卡住了（疑似死锁或死循环）")
	}
	// 最后状态必须自洽：手牌 + 副露不超过 14 张
	h.lock.Lock()
	defer h.lock.Unlock()
	if m := h.match; m != nil && m.Phase == "playing" {
		for i := 0; i < 4; i++ {
			total := len(m.Hands[i])
			total += 3 * len(m.Melds[i])
			if total < 13 || total > 14 {
				t.Fatalf("座位 %d 牌数异常：手牌 %d 副露 %d", i, len(m.Hands[i]), len(m.Melds[i]))
			}
		}
	}
}
