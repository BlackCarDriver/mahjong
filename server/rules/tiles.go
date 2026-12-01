// Package rules 麻将（广东推倒胡简化版）的纯规则：牌、和牌判定、番型、听牌、托管出牌、经济结算。
// 本包不依赖网络与时间，全部是可测试的纯函数。
package rules

import "math/rand"

// 牌编码：id 0..135，每种牌 4 张；kind = id / 4。
//
//	kind 0..8   一万..九万
//	kind 9..17  一条..九条
//	kind 18..26 一筒..九筒
//	kind 27..30 东 南 西 北
//	kind 31..33 中 发 白
const (
	NumKinds = 34
	NumTiles = 136
	HandSize = 13
)

// Kind 牌 id → 牌种。
func Kind(id int) int { return id / 4 }

// IsHonor 是否字牌。
func IsHonor(kind int) bool { return kind >= 27 }

// Suit 花色：0 万 1 条 2 筒 3 字。
func Suit(kind int) int {
	if kind >= 27 {
		return 3
	}
	return kind / 9
}

// Rank 数牌点数 1..9；字牌返回 0。
func Rank(kind int) int {
	if kind >= 27 {
		return 0
	}
	return kind%9 + 1
}

// IsTerminal 是否幺九（含字牌）。
func IsTerminal(kind int) bool {
	if IsHonor(kind) {
		return true
	}
	r := Rank(kind)
	return r == 1 || r == 9
}

var kindNames = [NumKinds]string{
	"一万", "二万", "三万", "四万", "五万", "六万", "七万", "八万", "九万",
	"一条", "二条", "三条", "四条", "五条", "六条", "七条", "八条", "九条",
	"一筒", "二筒", "三筒", "四筒", "五筒", "六筒", "七筒", "八筒", "九筒",
	"东", "南", "西", "北", "中", "发", "白",
}

// KindName 牌种中文名（日志/公屏用）。
func KindName(kind int) string {
	if kind < 0 || kind >= NumKinds {
		return "?"
	}
	return kindNames[kind]
}

// NewWall 洗好的一副牌墙。
func NewWall(rng *rand.Rand) []int {
	wall := make([]int, NumTiles)
	for i := range wall {
		wall[i] = i
	}
	shuffle := rand.Shuffle
	if rng != nil {
		shuffle = rng.Shuffle
	}
	shuffle(len(wall), func(i, j int) { wall[i], wall[j] = wall[j], wall[i] })
	return wall
}

// Counts 牌 id 列表 → 各牌种张数。
func Counts(ids []int) [NumKinds]int {
	var c [NumKinds]int
	for _, id := range ids {
		if id >= 0 && id < NumTiles {
			c[Kind(id)]++
		}
	}
	return c
}

// CountKind 手牌里某牌种的张数。
func CountKind(ids []int, kind int) int {
	n := 0
	for _, id := range ids {
		if Kind(id) == kind {
			n++
		}
	}
	return n
}

// TakeKind 从手牌中取出 n 张指定牌种，返回取出的牌与剩余手牌；不足时 ok=false 且不修改。
func TakeKind(ids []int, kind, n int) (taken, rest []int, ok bool) {
	if CountKind(ids, kind) < n {
		return nil, ids, false
	}
	rest = make([]int, 0, len(ids))
	for _, id := range ids {
		if Kind(id) == kind && len(taken) < n {
			taken = append(taken, id)
			continue
		}
		rest = append(rest, id)
	}
	return taken, rest, true
}

// Remove 从手牌中移除一张指定 id。
func Remove(ids []int, id int) ([]int, bool) {
	for i, v := range ids {
		if v == id {
			out := make([]int, 0, len(ids)-1)
			out = append(out, ids[:i]...)
			return append(out, ids[i+1:]...), true
		}
	}
	return ids, false
}

// Contains 手牌中是否有某张 id。
func Contains(ids []int, id int) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
