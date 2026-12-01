package rules

// EconomyInput 一局结算输入（N 人通用）。Raw 为原始输赢（和牌 + 杠分），总和应为 0。
type EconomyInput struct {
	Raw     []int
	Balance []int

	// MaxWin/MaxLoss 单局每人毛输赢上限；还会被结算前余额进一步限制为 min(上限, 余额)。
	MaxWin  int
	MaxLoss int

	// FixedRake 赢家侧固定抽水总额，按赢家正收益比例分摊。
	FixedRake int

	// 大额抽水：结算前积分达到档位且毛收益超过 TaxMinWin 时只取最高档，向下取整。
	TaxLowThreshold  int
	TaxLowPercent    int
	TaxHighThreshold int
	TaxHighPercent   int
	TaxMinWin        int
}

// EconomyOutput 结算结果。Deltas 已包含封顶、对齐、大额抽水和固定抽水。
type EconomyOutput struct {
	Deltas    []int
	Gross     []int // 封顶/对齐后、抽水前的输赢
	Refund    int   // 因封顶少付/少收的总额
	Tax       int
	FixedRake int
	Rake      int
	Rakes     []int
}

func capValue(value, max, balance int) int {
	if max <= 0 {
		max = 300
	}
	if balance < 0 {
		balance = 0
	}
	if balance < max {
		max = balance
	}
	if value > max {
		return max
	}
	return value
}

// allocateProportional 把 amount 按权重分摊，余数给权重最大者。
func allocateProportional(amount int, weights []int) []int {
	shares := make([]int, len(weights))
	if amount <= 0 || len(weights) == 0 {
		return shares
	}
	total := 0
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return shares
	}
	remaining := amount
	largest := -1
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		share := amount * w / total
		if share > remaining {
			share = remaining
		}
		shares[i] = share
		remaining -= share
		if largest < 0 || w > weights[largest] {
			largest = i
		}
	}
	if remaining > 0 && largest >= 0 {
		shares[largest] += remaining
	}
	return shares
}

// SettleEconomy 结算流程：
//  1. 输家实付 = min(应付, MaxLoss, 余额)；赢家应收 = min(应收, MaxWin, 余额)。
//  2. 两侧总额取较小值，较大一侧按比例缩减（多出部分即封顶退还）。
//  3. 赢家按档位扣大额抽水，再分摊固定抽水（不超过其收益）。
func SettleEconomy(in EconomyInput) EconomyOutput {
	n := len(in.Raw)
	out := EconomyOutput{Deltas: make([]int, n), Gross: make([]int, n), Rakes: make([]int, n)}
	bal := func(i int) int {
		if i < len(in.Balance) {
			return in.Balance[i]
		}
		return 0
	}
	pay := make([]int, n)
	recv := make([]int, n)
	rawPay, rawRecv := 0, 0
	totalPay, totalRecv := 0, 0
	for i, v := range in.Raw {
		if v < 0 {
			rawPay += -v
			pay[i] = capValue(-v, in.MaxLoss, bal(i))
			totalPay += pay[i]
		} else if v > 0 {
			rawRecv += v
			recv[i] = capValue(v, in.MaxWin, bal(i))
			totalRecv += recv[i]
		}
	}
	amount := totalPay
	if totalRecv < amount {
		amount = totalRecv
	}
	if amount < totalPay {
		pay = allocateProportional(amount, pay)
	}
	if amount < totalRecv {
		recv = allocateProportional(amount, recv)
	}
	for i := 0; i < n; i++ {
		out.Gross[i] = recv[i] - pay[i]
		out.Deltas[i] = out.Gross[i]
	}
	out.Refund = rawPay - amount
	if rawRecv-amount > out.Refund {
		out.Refund = rawRecv - amount
	}

	// 大额抽水
	for i := 0; i < n; i++ {
		profit := out.Deltas[i]
		if profit <= 0 || profit <= in.TaxMinWin {
			continue
		}
		rate := 0
		if in.TaxHighThreshold > 0 && bal(i) > in.TaxHighThreshold {
			rate = in.TaxHighPercent
		} else if in.TaxLowThreshold > 0 && bal(i) > in.TaxLowThreshold {
			rate = in.TaxLowPercent
		}
		tax := profit * rate / 100
		if tax <= 0 {
			continue
		}
		out.Deltas[i] -= tax
		out.Rakes[i] += tax
		out.Tax += tax
	}

	// 固定抽水
	if in.FixedRake > 0 {
		weights := make([]int, n)
		totalWin := 0
		for i := 0; i < n; i++ {
			if out.Deltas[i] > 0 {
				weights[i] = out.Deltas[i]
				totalWin += out.Deltas[i]
			}
		}
		rake := in.FixedRake
		if rake > totalWin {
			rake = totalWin
		}
		shares := allocateProportional(rake, weights)
		for i, s := range shares {
			if s > out.Deltas[i] && out.Deltas[i] > 0 {
				s = out.Deltas[i]
			}
			if s <= 0 {
				continue
			}
			out.Deltas[i] -= s
			out.Rakes[i] += s
			out.FixedRake += s
		}
	}
	out.Rake = out.Tax + out.FixedRake
	return out
}
