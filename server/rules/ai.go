package rules

// 托管 / 超时用的简易出牌策略：不追求强，只求“像人”且不犯低级错误。

// usefulness 某牌种在当前门内牌中的价值：同种、相邻、隔张越多越有用。
func usefulness(c [NumKinds]int, k int) int {
	score := (c[k] - 1) * 6
	if IsHonor(k) {
		return score
	}
	r := Rank(k)
	near := func(d int) int {
		nr := r + d
		if nr < 1 || nr > 9 {
			return 0
		}
		return c[k+d]
	}
	score += (near(-1) + near(1)) * 3
	score += near(-2) + near(2)
	if r == 1 || r == 9 {
		score--
	} else if r >= 3 && r <= 7 {
		score++
	}
	return score
}

// ChooseDiscard 选一张要打出的牌 id。优先保证打完后听牌数最多，其次打孤张。
func ChooseDiscard(concealed []int, melds []Meld) int {
	if len(concealed) == 0 {
		return -1
	}
	best, bestWaits, bestUse := -1, -1, 1<<30
	c := Counts(concealed)
	seen := map[int]bool{}
	for _, id := range concealed {
		k := Kind(id)
		if seen[k] {
			continue
		}
		seen[k] = true
		rest, _ := Remove(concealed, id)
		w := 0
		for _, wk := range Waits(rest, melds) {
			// 剩余可摸张数粗估：4 - 自己手里已有的
			w += 4 - c[wk] + boolInt(wk == k)
		}
		use := usefulness(c, k)
		if w > bestWaits || (w == bestWaits && use < bestUse) {
			best, bestWaits, bestUse = id, w, use
		}
	}
	return best
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ShouldPong 托管是否碰：字牌对子或碰后不破坏顺子搭子时碰。
func ShouldPong(concealed []int, kind int) bool {
	if IsHonor(kind) {
		return true
	}
	c := Counts(concealed)
	r := Rank(kind)
	neighbors := 0
	if r > 1 {
		neighbors += c[kind-1]
	}
	if r < 9 {
		neighbors += c[kind+1]
	}
	return neighbors == 0
}
