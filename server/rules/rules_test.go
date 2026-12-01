package rules

import (
	"math/rand"
	"testing"
)

// tiles 用牌种列表构造 id（每种依次取 0..3 号副本）。
func tiles(kinds ...int) []int {
	used := map[int]int{}
	out := make([]int, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k*4+used[k])
		used[k]++
	}
	return out
}

const (
	m1 = iota
	m2
	m3
	m4
	m5
	m6
	m7
	m8
	m9
	s1
	s2
	s3
	s4
	s5
	s6
	s7
	s8
	s9
	p1
	p2
	p3
	p4
	p5
	p6
	p7
	p8
	p9
	east
	south
	west
	north
	red
	green
	white
)

func TestStandardWin(t *testing.T) {
	h := tiles(m1, m2, m3, m4, m5, m6, s7, s8, s9, p2, p2, p2, east, east)
	if !IsWinning(h, nil) {
		t.Fatal("应能和牌")
	}
	r := Score(h, nil, WinContext{})
	if r.Fan != 2 || r.Items[0].Name != "平胡" {
		t.Fatalf("平胡+门清=2番，得到 %+v", r)
	}
	if IsWinning(tiles(m1, m2, m4, m5, m6, m7, s7, s8, s9, p2, p2, p2, east, east), nil) {
		t.Fatal("不应和牌")
	}
}

func TestSevenPairsAndOrphans(t *testing.T) {
	h := tiles(m1, m1, m3, m3, s5, s5, p7, p7, east, east, red, red, white, white)
	if !IsWinning(h, nil) {
		t.Fatal("七对应能和")
	}
	r := Score(h, nil, WinContext{})
	if r.Items[0].Name != "七对" {
		t.Fatalf("应是七对 %+v", r)
	}
	if IsWinning(h, []Meld{{Type: MeldPong, Kind: m9}}) {
		t.Fatal("有副露不算七对")
	}
	o := tiles(m1, m9, s1, s9, p1, p9, east, south, west, north, red, green, white, white)
	if !IsWinning(o, nil) || Score(o, nil, WinContext{}).Fan != MaxFan {
		t.Fatal("十三幺应封顶")
	}
}

func TestFlushAndAllPung(t *testing.T) {
	h := tiles(m1, m1, m1, m3, m3, m3, m5, m5, m5, m9, m9)
	melds := []Meld{{Type: MeldPong, Kind: m7, Tiles: tiles(m7, m7, m7)}}
	if !IsWinning(h, melds) {
		t.Fatal("应能和")
	}
	r := Score(h, melds, WinContext{SelfDraw: true})
	// 清一色4 + 碰碰胡2 + 自摸1
	if r.Fan != 7 {
		t.Fatalf("期望 7 番，得到 %+v", r)
	}
}

func TestWaits(t *testing.T) {
	h := tiles(m1, m1, m1, m2, m3, m4, m5, m6, m7, m8, m9, m9, m9)
	w := Waits(h, nil)
	if len(w) != 9 {
		t.Fatalf("九莲宝灯应听 9 种，得到 %v", w)
	}
	opts := TingOptions(append(h, tiles(east)...), nil)
	if len(opts[east]) != 9 {
		t.Fatalf("打东后应听 9 种 %v", opts)
	}
}

func TestChooseDiscardKeepsTenpai(t *testing.T) {
	h := tiles(m1, m2, m3, s4, s5, s6, p7, p8, p9, east, east, red, green, white)
	d := ChooseDiscard(h, nil)
	if !IsHonor(Kind(d)) || Kind(d) == east {
		t.Fatalf("应打孤立字牌，打了 %s", KindName(Kind(d)))
	}
}

func TestRawDeltas(t *testing.T) {
	d := RawWinDeltas(2, 3, 0, -1, true, 4)
	if d[0] != 18 || d[1] != -6 {
		t.Fatalf("自摸 %v", d)
	}
	d = RawWinDeltas(2, 3, 0, 2, false, 4)
	if d[0] != 12 || d[2] != -12 || d[1] != 0 {
		t.Fatalf("点炮 %v", d)
	}
	k := KongDeltas(2, 1, Meld{Type: MeldAnKong}, -1, 4)
	if k[1] != 12 || k[0] != -4 {
		t.Fatalf("暗杠 %v", k)
	}
}

func TestEconomyCapsAndZeroSum(t *testing.T) {
	out := SettleEconomy(EconomyInput{
		Raw:     []int{60, -20, -20, -20},
		Balance: []int{1000, 5, 100, 100},
		MaxWin:  300, MaxLoss: 300,
	})
	if out.Deltas[1] != -5 || out.Deltas[0] != 45 {
		t.Fatalf("余额封顶 %v", out.Deltas)
	}
	// 赢家余额不足时按比例少收
	out = SettleEconomy(EconomyInput{
		Raw:     []int{60, -20, -20, -20},
		Balance: []int{30, 100, 100, 100},
		MaxWin:  300, MaxLoss: 300, FixedRake: 3,
	})
	sum := 0
	for _, v := range out.Gross {
		sum += v
	}
	if sum != 0 || out.Gross[0] != 30 || out.Deltas[0] != 27 || out.FixedRake != 3 {
		t.Fatalf("对齐/抽水 %+v", out)
	}
}

func TestRandomHandsNoPanic(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 300; n++ {
		w := NewWall(rng)
		h := w[:14]
		_ = IsWinning(h, nil)
		_ = TingOptions(h, nil)
		if d := ChooseDiscard(h, nil); !Contains(h, d) {
			t.Fatal("托管打出了不在手里的牌")
		}
	}
}

// TestChowIsNotAllPung 有吃的副露不能算碰碰胡。
func TestChowIsNotAllPung(t *testing.T) {
	// 门内：111万 222万 333万 55万（全刻子）；副露：吃 456条
	concealed := tiles(0, 0, 0, 1, 1, 1, 2, 2, 2, 4, 4)
	melds := []Meld{{Type: MeldChow, Kind: 12, Tiles: tiles(12, 13, 14)}}
	if !IsWinning(concealed, melds) {
		t.Fatal("这手牌应该成和")
	}
	res := Score(concealed, melds, WinContext{})
	for _, it := range res.Items {
		if it.Name == "碰碰胡" {
			t.Fatalf("有吃不能算碰碰胡：%+v", res.Items)
		}
	}
	// 把吃换成碰就应该是碰碰胡
	res2 := Score(concealed, []Meld{{Type: MeldPong, Kind: 12, Tiles: tiles(12, 12, 12)}}, WinContext{})
	ok := false
	for _, it := range res2.Items {
		if it.Name == "碰碰胡" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("全刻子应算碰碰胡：%+v", res2.Items)
	}
}
