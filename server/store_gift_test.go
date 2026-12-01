package main

import (
	"path/filepath"
	"testing"
)

func TestGiftInitialEntryAndAfterGame(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "players.json"), 100, 10, 0, 3)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}

	points, notice := s.TouchWithGift("alice", "a.png")
	if points != 100 || notice == nil || notice.Amount != 100 {
		t.Fatalf("首次创建应送 100 并通知，得到 points=%d notice=%+v", points, notice)
	}
	if points, notice = s.TouchWithGift("alice", "a.png"); points != 100 || notice != nil {
		t.Fatalf("同一天重进不应再触发首次进入赠送，得到 points=%d notice=%+v", points, notice)
	}

	s.ApplyResult(map[string]int{"alice": -80}, map[string]bool{"alice": false}, nil)
	if points := s.Points("alice"); points != 20 {
		t.Fatalf("结算后应为 20，得到 %d", points)
	}
	notice, ok := s.ClaimAfterGameGift("alice")
	if !ok || notice == nil || notice.Amount != 30 || notice.Points != 50 {
		t.Fatalf("低分结算赠送错误：ok=%v notice=%+v", ok, notice)
	}
	notice, ok = s.ClaimAfterGameGift("alice")
	if !ok || notice.Points != 80 {
		t.Fatalf("第二次低分赠送错误：ok=%v notice=%+v", ok, notice)
	}
	if _, ok = s.ClaimAfterGameGift("alice"); ok {
		t.Fatal("每天第 3 次后不应继续送分")
	}
}

func TestGiftDailyFirstEntryAmounts(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "players.json"), 100, 10, 0, 3)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	// 通过结算创建已有玩家记录，避开新账号的首次赠送。
	s.ApplyResult(map[string]int{"a": -50, "b": -70, "c": -20}, map[string]bool{}, nil)
	if notice, ok := s.ClaimAfterGameGift("a"); !ok || notice.Amount != 30 {
		t.Fatalf("50 分结算后应送 30：%+v", notice)
	}
	if _, notice := s.TouchWithGift("b", ""); notice == nil || notice.Amount != 50 || notice.Points != 80 {
		t.Fatalf("30 分首次进入应送 50，得到 %+v", notice)
	}
}
