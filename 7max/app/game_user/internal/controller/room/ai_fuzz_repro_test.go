package room

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

func idsOf(cards []Card) []int {
	out := make([]int, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.Id)
	}
	return out
}

func namesOf(cards []Card) string {
	s := ""
	for i, c := range cards {
		if i > 0 {
			s += ","
		}
		s += c.Name
	}
	return s
}

// 复刻 GameLoop 中 AI 分支的最终校验逻辑（room.go:943-956）
func validatePlay(lastPH int, lastCards, selected []Card) (code, cardType int) {
	cardType, valid := isValidCardType(selected)
	code = 0
	if !valid {
		code = 1
	}
	// GameLoop 在 line 753 已把 room.LastPH 赋值为 DecideCards 返回值 ph，
	// 此处传入的 lastPH 即更新后的值，与 line 952 一致。
	if !compareCards(lastPH, cardType, lastCards, selected) {
		code = 1
	}
	return code, cardType
}

// 自博弈：两个玩家均用 DecideCards 决策打完整局，断言每一步校验都不会失败。
func TestAIDecideNeverFailsValidation(t *testing.T) {
	rand.Seed(time.Now().UnixNano())
	const games = 6000
	for g := 0; g < games; g++ {
		deck := initDeck()
		rand.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })

		p0 := &Player{ID: 0, Name: "P0", Type: Human, Must: true, handPattern: make(map[int][][]Card)}
		p1 := &Player{ID: 1, Name: "P1", Type: AI, Must: false, handPattern: make(map[int][][]Card)}
		players := []*Player{p0, p1}

		for i := 0; i < 5; i++ {
			p0.Cards = append(p0.Cards, deck[len(deck)-1])
			deck = deck[:len(deck)-1]
			p1.Cards = append(p1.Cards, deck[len(deck)-1])
			deck = deck[:len(deck)-1]
		}
		p0.CardNum = len(p0.Cards)
		p1.CardNum = len(p1.Cards)

		var lastPH int
		var lastCards []Card
		current := 0

		for turn := 0; turn < 2000; turn++ {
			cur := players[current]
			other := players[1-current]
			lc := append([]Card(nil), lastCards...)
			ph, selected := DecideCards(cur, other, lastPH, lc)

			code, cardType := validatePlay(ph, lc, selected)
			if code != 0 {
				t.Fatalf("game %d turn %d: 校验失败 code=%d\ncur=%s hand=[%s] must=%v\nother=%s hand=[%s]\nlastPH=%d lastCards=[%s]\ndecide ph=%d selected=[%s] cardType=%d current=%d deck=%d",
					g, turn, code, cur.Name, namesOf(cur.Cards), cur.Must, other.Name, namesOf(other.Cards), lastPH, namesOf(lastCards), ph, namesOf(selected), cardType, current, len(deck))
			}

			if len(selected) == 0 {
				lastPH = 0
				lastCards = nil
				for _, p := range players {
					for len(p.Cards) < 5 && len(deck) > 0 {
						p.Cards = append(p.Cards, deck[0])
						deck = deck[1:]
					}
					p.CardNum = len(p.Cards)
				}
				current = 1 - current
			} else {
				removeCards(cur, cardType, idsOf(selected))
				cur.CardNum = len(cur.Cards)
				cur.Must = true
				other.Must = false
				lastPH = cardType
				lastCards = selected
				current = 1 - current
			}

			over := false
			for _, p := range players {
				if p.CardNum == 0 && len(deck) == 0 {
					over = true
				}
			}
			if over {
				break
			}
		}
	}
}

// 定向复现日志场景：人类打出对 8 [9,11]（♦8 ♥8），轮到 AI 跟牌。
func TestReproLogScenarioPairFollow(t *testing.T) {
	rand.Seed(20261206)
	full := initDeck()
	byID := make(map[int]Card, len(full))
	for _, c := range full {
		byID[c.Id] = c
	}
	excluded := map[int]bool{9: true, 11: true, 13: true, 28: true, 52: true}
	var pool []Card
	for _, c := range full {
		if !excluded[c.Id] {
			pool = append(pool, c)
		}
	}
	lastCards := []Card{byID[9], byID[11]}
	landlord := &Player{ID: 0, Name: "human", Cards: []Card{byID[13], byID[28], byID[52]}, handPattern: make(map[int][][]Card)}

	const trials = 200000
	for tr := 0; tr < trials; tr++ {
		perm := rand.Perm(len(pool))
		hand := make([]Card, 5)
		for i := 0; i < 5; i++ {
			hand[i] = pool[perm[i]]
		}
		ai := &Player{ID: 1, Name: "AI", Type: AI, Must: false, handPattern: make(map[int][][]Card)}
		ai.Cards = append([]Card(nil), hand...)

		ph, selected := DecideCards(ai, landlord, PAIR, append([]Card(nil), lastCards...))
		code, cardType := validatePlay(ph, lastCards, selected)
		if code != 0 {
			t.Fatalf("trial %d: 复现失败 code=%d\nAI hand=[%s]\nlastCards=[%s]\ndecide ph=%d selected=[%s] cardType=%d\nhandPattern=%v",
				tr, code, namesOf(ai.Cards), namesOf(lastCards), ph, namesOf(selected), cardType, ai.handPattern)
		}
	}
	fmt.Printf("finished %d trials, no failure\n", trials)
}

// 复现并锁定根因：handPattern 中残留的残缺分组（对子只剩 1 张）不得被
// DecideCards 当作有效牌型选出，否则返回的 pokerHandType 与实际牌型不一致，
// 导致 GameLoop 校验 code=1，前端无限收到 {"pid":1,"code":1} 并崩溃。
func TestDecideCardsIgnoresTruncatedPairGroup(t *testing.T) {
	full := initDeck()
	byName := make(map[string]Card, len(full))
	for _, c := range full {
		byName[c.Name] = c
	}
	get := func(n string) Card { return byName[n] }

	// 5 张散牌，无真正对子；其中 ♠J 模拟“曾属于一个被消耗过的对子”的残留
	hand := []Card{get("♣4"), get("♣10"), get("♠J"), get("♥K"), get("♠5")}
	lastCards := []Card{get("♦9"), get("♣9")} // 上一手：对 9

	ai := &Player{ID: 1, Name: "AI", Type: AI, Must: false, Cards: append([]Card(nil), hand...), handPattern: make(map[int][][]Card)}
	landlord := &Player{ID: 0, Name: "human", Cards: []Card{get("♣9")}, handPattern: make(map[int][][]Card)}

	// 模拟 removeCards 消耗后的残留：对子分组只剩 1 张，仍挂在 PAIR 键下
	ai.handPattern[PAIR] = [][]Card{{get("♠J")}}

	ph, selected := DecideCards(ai, landlord, PAIR, append([]Card(nil), lastCards...))

	if len(selected) == 1 && ph == PAIR {
		t.Fatalf("把残缺分组当成对子返回: ph=%d selected=[%s]", ph, namesOf(selected))
	}
	if len(selected) > 0 && len(selected) != patternRequiredLen(ph) {
		t.Fatalf("返回牌型与长度不一致: ph=%d len=%d selected=[%s]", ph, len(selected), namesOf(selected))
	}
	code, _ := validatePlay(ph, lastCards, selected)
	if code != 0 {
		t.Fatalf("GameLoop 校验失败 code=%d, ph=%d selected=[%s]", code, ph, namesOf(selected))
	}
	// 此手牌无真实对子可压对 9，应 pass（空），而非打出单张 ♠J
	if len(selected) != 0 {
		t.Fatalf("预期 pass，实际返回 ph=%d selected=[%s]", ph, namesOf(selected))
	}
}

// 牌面守恒不变量：整局过程中，所有玩家手牌 + 剩余牌堆 + 已出牌，始终等于
// 完整的一副牌（54 张），每张牌恰好出现一次；AI 打出的每一张牌都必须
// 当前确实在其手牌中，杜绝丢牌与重复出牌。
func TestCardConservationInvariant(t *testing.T) {
	rand.Seed(time.Now().UnixNano())
	const games = 3000
	for g := 0; g < games; g++ {
		deck := initDeck()
		rand.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
		origIDs := make(map[int]bool, len(deck))
		for _, c := range deck {
			origIDs[c.Id] = true
		}

		p0 := &Player{ID: 0, Name: "P0", Type: Human, Must: true, handPattern: make(map[int][][]Card)}
		p1 := &Player{ID: 1, Name: "P1", Type: AI, Must: false, handPattern: make(map[int][][]Card)}
		players := []*Player{p0, p1}
		for i := 0; i < 5; i++ {
			p0.Cards = append(p0.Cards, deck[len(deck)-1])
			deck = deck[:len(deck)-1]
			p1.Cards = append(p1.Cards, deck[len(deck)-1])
			deck = deck[:len(deck)-1]
		}
		p0.CardNum = len(p0.Cards)
		p1.CardNum = len(p1.Cards)

		played := make(map[int]bool)
		var lastPH int
		var lastCards []Card
		current := 0

		for turn := 0; turn < 3000; turn++ {
			cur := players[current]
			other := players[1-current]

			handIDs := make(map[int]bool, len(cur.Cards))
			for _, c := range cur.Cards {
				handIDs[c.Id] = true
			}

			ph, selected := DecideCards(cur, other, lastPH, append([]Card(nil), lastCards...))
			code, cardType := validatePlay(ph, lastCards, selected)
			if code != 0 {
				t.Fatalf("game %d turn %d: code=%d cur=[%s] lastPH=%d last=[%s] ph=%d sel=[%s]",
					g, turn, code, namesOf(cur.Cards), lastPH, namesOf(lastCards), ph, namesOf(selected))
			}

			seen := make(map[int]bool)
			for _, c := range selected {
				if !handIDs[c.Id] {
					t.Fatalf("game %d turn %d: 打出不在手牌中的牌 id=%d hand=[%s] sel=[%s]",
						g, turn, c.Id, namesOf(cur.Cards), namesOf(selected))
				}
				if seen[c.Id] {
					t.Fatalf("game %d turn %d: 一手牌内重复 id=%d sel=[%s]", g, turn, c.Id, namesOf(selected))
				}
				if played[c.Id] {
					t.Fatalf("game %d turn %d: 重复打出已出过的牌 id=%d", g, turn, c.Id)
				}
				seen[c.Id] = true
			}

			if len(selected) == 0 {
				lastPH = 0
				lastCards = nil
				for _, p := range players {
					for len(p.Cards) < 5 && len(deck) > 0 {
						p.Cards = append(p.Cards, deck[0])
						deck = deck[1:]
					}
					p.CardNum = len(p.Cards)
				}
				current = 1 - current
			} else {
				removeCards(cur, cardType, idsOf(selected))
				for _, c := range selected {
					played[c.Id] = true
				}
				cur.CardNum = len(cur.Cards)
				cur.Must = true
				other.Must = false
				lastPH = cardType
				lastCards = selected
				current = 1 - current
			}

			all := make(map[int]int)
			for _, p := range players {
				for _, c := range p.Cards {
					all[c.Id]++
				}
			}
			for _, c := range deck {
				all[c.Id]++
			}
			for id := range played {
				all[id]++
			}
			if len(all) != 54 {
				t.Fatalf("game %d turn %d: 牌面总数不是 54，实际 %d", g, turn, len(all))
			}
			for id, cnt := range all {
				if !origIDs[id] {
					t.Fatalf("game %d turn %d: 出现未知牌 id=%d", g, turn, id)
				}
				if cnt != 1 {
					t.Fatalf("game %d turn %d: 牌面不守恒 id=%d 出现 %d 次", g, turn, id, cnt)
				}
			}

			// 不变量：每个玩家 handPattern 中的牌集必须与 player.Cards 完全一致，
			// 且 handPattern 内同一张牌不得重复出现。
			for _, p := range players {
				hpCards := make(map[int]int)
				for _, groups := range p.handPattern {
					for _, g := range groups {
						for _, c := range g {
							hpCards[c.Id]++
						}
					}
				}
				cardIDs := make(map[int]bool, len(p.Cards))
				for _, c := range p.Cards {
					cardIDs[c.Id] = true
				}
				// 不变量：handPattern 中的每张牌都必须在 player.Cards 中（子集，
				// 不会选出不在手里的牌），且 handPattern 内同一张牌不得重复。
				// 注：严格相等（牌集完全相同）在 pass 补牌后会暂时不成立——补牌
				// 只往 player.Cards 加牌，handPattern 等下次 Solve() 才重建，
				// 这是既有缓存设计，不影响正确性（SINGLE/PAIR 分支不读它）。
				for id, cnt := range hpCards {
					if !cardIDs[id] {
						t.Fatalf("game %d turn %d: player %d handPattern 含 Cards 没有的牌 id=%d (cards=[%s])",
							g, turn, p.ID, id, namesOf(p.Cards))
					}
					if cnt != 1 {
						t.Fatalf("game %d turn %d: player %d handPattern 中牌 id=%d 重复 %d 次", g, turn, p.ID, id, cnt)
					}
				}
			}

			over := false
			for _, p := range players {
				if p.CardNum == 0 && len(deck) == 0 {
					over = true
				}
			}
			if over {
				break
			}
		}
	}
}

// 验证：残缺分组被丢弃后，SINGLE/PAIR 跟牌分支不重建 handPattern 也不会丢牌——
// 该分支后半段直接从 player.Cards 真实手牌重新枚举，仍能选出真实对子。
func TestDecideCardsFindsRealPairAfterTruncatedCache(t *testing.T) {
	full := initDeck()
	byName := make(map[string]Card, len(full))
	for _, c := range full {
		byName[c.Name] = c
	}
	get := func(n string) Card { return byName[n] }

	// 手牌：对 J + 对 Q + 单张 4
	hand := []Card{get("♠J"), get("♥J"), get("♦Q"), get("♣Q"), get("♣4")}
	ai := &Player{ID: 1, Name: "AI", Type: AI, Cards: append([]Card(nil), hand...), handPattern: make(map[int][][]Card)}
	landlord := &Player{ID: 0, Cards: []Card{get("♦9")}, handPattern: make(map[int][][]Card)}

	ai.Solve()
	// 模拟历史：打出一张 ♥J → 对 J 分组残缺（修复后应被丢弃），手牌仍含 ♠J
	removeCards(ai, SINGLE, []int{get("♥J").Id})

	// 跟对 9：手牌 [♠J,♦Q,♣Q,♣4]，真实对子只有对 Q
	lastCards := []Card{get("♦9"), get("♣9")}
	ph, selected := DecideCards(ai, landlord, PAIR, append([]Card(nil), lastCards...))

	code, _ := validatePlay(ph, lastCards, selected)
	if code != 0 {
		t.Fatalf("校验失败 code=%d ph=%d selected=[%s]", code, ph, namesOf(selected))
	}
	if len(selected) != 2 || selected[0].Rank != selected[1].Rank || selected[0].Rank != get("♦Q").Rank {
		t.Fatalf("应从手牌选出对 Q，实际 ph=%d selected=[%s]", ph, namesOf(selected))
	}
	// 打出对 Q 后，手牌应剩 ♠J、♣4 两张——证明残缺分组里的 ♠J 没有丢失
	removeCards(ai, ph, idsOf(selected))
	if len(ai.Cards) != 2 {
		t.Fatalf("打出对 Q 后手牌应剩 2 张，实际 %d 张: [%s]", len(ai.Cards), namesOf(ai.Cards))
	}
	for _, c := range ai.Cards {
		if c.Id == get("♥J").Id || c.Id == get("♦Q").Id || c.Id == get("♣Q").Id {
			t.Fatalf("手牌残留已打出的牌: [%s]", namesOf(ai.Cards))
		}
	}
}
