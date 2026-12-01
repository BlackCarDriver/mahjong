package main

import (
	"encoding/json"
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
