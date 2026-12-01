package rules

// 副露类型。
const (
	MeldChow    = "chow"    // 吃
	MeldPong    = "pong"    // 碰
	MeldKong    = "kong"    // 明杠（别人打出的牌杠）
	MeldAddKong = "addkong" // 加杠（碰后摸到第四张）
	MeldAnKong  = "ankong"  // 暗杠
)

// Meld 一组副露。From 为供牌座位（暗杠为空）。
type Meld struct {
	Type  string `json:"type"`
	Kind  int    `json:"kind"`
	Tiles []int  `json:"tiles"`
	From  string `json:"from,omitempty"`
}

// IsKong 是否杠。
func (m Meld) IsKong() bool {
	return m.Type == MeldKong || m.Type == MeldAddKong || m.Type == MeldAnKong
}

// ============================================================
// 和牌判定
// ============================================================

// canFormSets 手牌计数能否完全拆成面子（刻子/顺子），allPung=true 时只允许刻子。
func canFormSets(c *[NumKinds]int, allPung bool) bool {
	i := 0
	for i < NumKinds && c[i] == 0 {
		i++
	}
	if i == NumKinds {
		return true
	}
	// 刻子
	if c[i] >= 3 {
		c[i] -= 3
		ok := canFormSets(c, allPung)
		c[i] += 3
		if ok {
			return true
		}
	}
	// 顺子（只限数牌且不跨花色）
	if !allPung && !IsHonor(i) && Rank(i) <= 7 && c[i+1] > 0 && c[i+2] > 0 {
		c[i]--
		c[i+1]--
		c[i+2]--
		ok := canFormSets(c, allPung)
		c[i]++
		c[i+1]++
		c[i+2]++
		if ok {
			return true
		}
	}
	return false
}

// isStandard 门内牌能否拆成 n 组面子 + 1 对将。
func isStandard(c [NumKinds]int, allPung bool) bool {
	total := 0
	for _, v := range c {
		total += v
	}
	if total%3 != 2 {
		return false
	}
	for k := 0; k < NumKinds; k++ {
		if c[k] >= 2 {
			c[k] -= 2
			ok := canFormSets(&c, allPung)
			c[k] += 2
			if ok {
				return true
			}
		}
	}
	return false
}

// isSevenPairs 七对（门清 14 张）；四张相同算两对。
func isSevenPairs(c [NumKinds]int) bool {
	total, pairs := 0, 0
	for _, v := range c {
		total += v
		if v%2 != 0 {
			return false
		}
		pairs += v / 2
	}
	return total == 14 && pairs == 7
}

var thirteenKinds = []int{0, 8, 9, 17, 18, 26, 27, 28, 29, 30, 31, 32, 33}

// isThirteenOrphans 十三幺。
func isThirteenOrphans(c [NumKinds]int) bool {
	total, pair := 0, false
	for _, v := range c {
		total += v
	}
	if total != 14 {
		return false
	}
	for _, k := range thirteenKinds {
		switch c[k] {
		case 1:
		case 2:
			if pair {
				return false
			}
			pair = true
		default:
			return false
		}
	}
	return pair
}

// IsWinningCounts 门内牌（含和牌那张）是否成和。meldCount 为副露组数。
func IsWinningCounts(c [NumKinds]int, meldCount int) bool {
	if meldCount == 0 && (isSevenPairs(c) || isThirteenOrphans(c)) {
		return true
	}
	return isStandard(c, false)
}

// IsWinning 门内牌 id 列表（含和牌那张）是否成和。
func IsWinning(concealed []int, melds []Meld) bool {
	return IsWinningCounts(Counts(concealed), len(melds))
}

// CanWinWith 门内 13（或 10/7/4/1）张 + 外来一张能否和。
func CanWinWith(concealed []int, melds []Meld, tile int) bool {
	c := Counts(concealed)
	c[Kind(tile)]++
	return IsWinningCounts(c, len(melds))
}

// Waits 听哪些牌种（门内牌张数需为 3n+1）。
func Waits(concealed []int, melds []Meld) []int {
	c := Counts(concealed)
	total := 0
	for _, v := range c {
		total += v
	}
	if total%3 != 1 {
		return nil
	}
	var out []int
	for k := 0; k < NumKinds; k++ {
		if c[k] >= 4 {
			continue
		}
		c[k]++
		if IsWinningCounts(c, len(melds)) {
			out = append(out, k)
		}
		c[k]--
	}
	return out
}

// TingOptions 出牌阶段（3n+2 张）每打出一种牌后能听哪些牌。key 为打出的牌种。
func TingOptions(concealed []int, melds []Meld) map[int][]int {
	out := map[int][]int{}
	seen := map[int]bool{}
	for _, id := range concealed {
		k := Kind(id)
		if seen[k] {
			continue
		}
		seen[k] = true
		rest, _ := Remove(concealed, id)
		if w := Waits(rest, melds); len(w) > 0 {
			out[k] = w
		}
	}
	return out
}
