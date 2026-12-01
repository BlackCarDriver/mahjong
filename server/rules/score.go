package rules

// MaxFan 单局番数封顶。
const MaxFan = 16

// FanItem 一项番型。
type FanItem struct {
	Name string `json:"name"`
	Fan  int    `json:"fan"`
}

// WinContext 和牌时的场况。
type WinContext struct {
	SelfDraw   bool // 自摸
	AfterKong  bool // 杠上开花（杠后补牌自摸）
	LastTile   bool // 牌墙最后一张（自摸=海底捞月，点炮=河底捞鱼）
	RobKong    bool // 抢杠胡
	Heavenly   bool // 天胡：庄家起手自摸
	FirstRound bool // 地胡：闲家第一巡内自摸/点和且无人鸣牌
}

// ScoreResult 番型计算结果。
type ScoreResult struct {
	Items []FanItem `json:"items"`
	Fan   int       `json:"fan"`
}

// Score 计算番数。concealed 为门内牌（含和牌那张），调用方需先保证 IsWinning。
func Score(concealed []int, melds []Meld, ctx WinContext) ScoreResult {
	c := Counts(concealed)
	var items []FanItem
	add := func(name string, fan int) { items = append(items, FanItem{Name: name, Fan: fan}) }

	if ctx.Heavenly {
		add("天胡", MaxFan)
		return finish(items)
	}
	if len(melds) == 0 && isThirteenOrphans(c) {
		add("十三幺", MaxFan)
		return finish(items)
	}

	// 全部牌（门内 + 副露）的牌种计数，用于花色判断。
	all := c
	hasChow := false
	for _, m := range melds {
		if m.Type == MeldChow {
			hasChow = true
		}
		if len(m.Tiles) > 0 {
			for _, t := range m.Tiles {
				if k := Kind(t); k >= 0 && k < NumKinds {
					all[k]++
				}
			}
			continue
		}
		all[m.Kind] += 3
	}
	suits := map[int]bool{}
	honors := false
	for k, v := range all {
		if v == 0 {
			continue
		}
		if IsHonor(k) {
			honors = true
		} else {
			suits[Suit(k)] = true
		}
	}

	sevenPairs := len(melds) == 0 && isSevenPairs(c) && !isStandard(c, true)
	// 碰碰胡：门内全刻子，且副露里没有顺子（吃）
	allPung := !sevenPairs && !hasChow && isStandard(c, true)

	shape := false
	switch {
	case len(suits) == 0:
		add("字一色", 8)
		shape = true
	case len(suits) == 1 && !honors:
		add("清一色", 4)
		shape = true
	case len(suits) == 1 && honors:
		add("混一色", 2)
		shape = true
	}
	if sevenPairs {
		quad := false
		for _, v := range c {
			if v == 4 {
				quad = true
			}
		}
		if quad {
			add("豪华七对", 4)
		} else {
			add("七对", 2)
		}
		shape = true
	} else if allPung {
		add("碰碰胡", 2)
		shape = true
	}
	kongs := 0
	for _, m := range melds {
		if m.IsKong() {
			kongs++
		}
	}
	if kongs >= 3 {
		add("三杠", 4)
		shape = true
	}
	if !shape {
		add("平胡", 1)
	}

	exposed := false
	for _, m := range melds {
		if m.Type != MeldAnKong {
			exposed = true
		}
	}
	if !exposed {
		add("门前清", 1)
	}
	if ctx.SelfDraw {
		add("自摸", 1)
	}
	if ctx.FirstRound {
		add("地胡", 8)
	}
	if ctx.AfterKong {
		add("杠上开花", 1)
	}
	if ctx.RobKong {
		add("抢杠胡", 1)
	}
	if ctx.LastTile {
		if ctx.SelfDraw {
			add("海底捞月", 1)
		} else {
			add("河底捞鱼", 1)
		}
	}
	return finish(items)
}

func finish(items []FanItem) ScoreResult {
	total := 0
	for _, it := range items {
		total += it.Fan
	}
	if total > MaxFan {
		total = MaxFan
	}
	return ScoreResult{Items: items, Fan: total}
}

// ============================================================
// 原始输赢（未经余额封顶与抽水）
// ============================================================

// RawWinDeltas 和牌原始输赢。
//
//	自摸：其余三家各付 底分×番。
//	点炮：放炮者独付 底分×番×2。
func RawWinDeltas(base, fan, winner, discarder int, selfDraw bool, seats int) []int {
	d := make([]int, seats)
	unit := base * fan
	if selfDraw {
		for i := 0; i < seats; i++ {
			if i == winner {
				continue
			}
			d[i] -= unit
			d[winner] += unit
		}
		return d
	}
	if discarder >= 0 && discarder < seats && discarder != winner {
		d[discarder] -= unit * 2
		d[winner] += unit * 2
	}
	return d
}

// KongDeltas 杠分（流局不计：荒庄荒杠）。
//
//	明杠（点杠）：供牌者付 底分×3。
//	加杠：其余三家各付 底分×1。
//	暗杠：其余三家各付 底分×2。
func KongDeltas(base int, owner int, meld Meld, fromIdx int, seats int) []int {
	d := make([]int, seats)
	switch meld.Type {
	case MeldKong:
		if fromIdx >= 0 && fromIdx < seats && fromIdx != owner {
			d[fromIdx] -= base * 3
			d[owner] += base * 3
		}
	case MeldAddKong, MeldAnKong:
		unit := base
		if meld.Type == MeldAnKong {
			unit = base * 2
		}
		for i := 0; i < seats; i++ {
			if i == owner {
				continue
			}
			d[i] -= unit
			d[owner] += unit
		}
	}
	return d
}
