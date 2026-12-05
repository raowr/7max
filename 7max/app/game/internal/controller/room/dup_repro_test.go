package room

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"

	_ "github.com/gogf/gf/contrib/drivers/mysql/v2"
)

func cardPointRepro(c Card) int64 {
	switch c.Value {
	case "K", "10":
		return 10
	case "5":
		return 5
	}
	return 0
}

func idsOfRepro(cards []Card) []int {
	out := make([]int, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.Id)
	}
	return out
}

func handPatternIds(p *Player) map[int]bool {
	m := map[int]bool{}
	for _, groups := range p.handPattern {
		for _, g := range groups {
			for _, c := range g {
				m[c.Id] = true
			}
		}
	}
	return m
}

func playOneAIGame(seed int64) (dup, revived, badTotal bool, total int64, finished bool, leftover int64, trace []string) {
	rand.Seed(seed)
	rm := NewRoomManager()
	room := rm.CreateRoom(1)
	room.Rgtimer.Stop()
	room.CreatePlayer("AI0", AI)
	room.CreatePlayer("AI1", AI)

	room.Deck = initDeck()
	shuffleDeck(room.Deck)
	initCards := append([]Card(nil), room.Deck...)
	clearPlayerCards(room.Players)
	room.dealCards()
	bidLandlord(room)

	curIdx := -1
	for i, v := range room.Players {
		if v.ID == room.Current {
			curIdx = i
		}
	}
	room.Current = curIdx
	room.LastPH = 0
	room.LastCards = []Card{}
	room.TurnDeck = []Card{}
	room.passCount = 0

	outed := map[int]bool{} // 已经打出过的牌 id
	played := map[int]bool{}
	var playedPts int64
	var totalPt int64
	var fullLog []string
	const maxTurns = 6000
	turn := 0
	for turn < maxTurns {
		turn++
		cur := room.Players[room.Current]
		opp := room.Players[1-room.Current]

		// 复活检测：出牌前，手里是否有已经打出过的牌
		for _, c := range cur.Cards {
			if outed[c.Id] {
				revived = true
				trace = append(trace, fmt.Sprintf("turn %d pid%d REVIVE id=%d val=%s in hand=%v outed", turn, cur.ID, c.Id, c.Value, idsOfRepro(cur.Cards)))
			}
		}

		cardsBeforeAI := idsOfRepro(cur.Cards)
		ct, sel := aiDecideCards(cur, opp, room.LastPH, room.LastCards)
		cardsAfterAI := idsOfRepro(cur.Cards)
		if !reflect.DeepEqual(cardsBeforeAI, cardsAfterAI) {
			trace = append(trace, fmt.Sprintf("turn %d pid%d AI-MODIFIED-HAND before=%v after=%v", turn, cur.ID, cardsBeforeAI, cardsAfterAI))
		}

		if len(sel) > 0 {
			indices := make([]int, 0, len(sel))
			for _, v := range sel {
				indices = append(indices, v.Id)
			}
			handBefore := idsOfRepro(cur.Cards)
			removeCards(cur, ct, indices)
			cur.CardNum -= len(sel)
			handAfter := idsOfRepro(cur.Cards)
			selSet := map[int]bool{}
			for _, v := range sel {
				selSet[v.Id] = true
			}
			handAfterSet := map[int]bool{}
			for _, id := range handAfter {
				handAfterSet[id] = true
			}
			var extraRemoved []int
			for _, id := range handBefore {
				if !handAfterSet[id] && !selSet[id] {
					extraRemoved = append(extraRemoved, id)
				}
			}
			if len(extraRemoved) > 0 {
				trace = append(trace, fmt.Sprintf("turn %d pid%d EXTRA-REMOVED sel=%v extra=%v before=%v after=%v", turn, cur.ID, idsOfRepro(sel), extraRemoved, handBefore, handAfter))
			}
			for _, v := range sel {
				if outed[v.Id] {
					dup = true
					trace = append(trace, fmt.Sprintf("turn %d pid%d DUP id=%d val=%s before=%v after=%v", turn, cur.ID, v.Id, v.Value, handBefore, handAfter))
				}
				outed[v.Id] = true
			}
			// 移除后，已出的牌是否仍残留在 handPattern
			hpid := handPatternIds(cur)
			for _, v := range sel {
				if hpid[v.Id] {
					trace = append(trace, fmt.Sprintf("turn %d pid%d RESIDUAL-IN-HANDPATTERN id=%d val=%s", turn, cur.ID, v.Id, v.Value))
				}
			}
			room.LastPH = ct
			room.LastCards = sel
			room.passCount = 0
			room.TurnDeck = append(room.TurnDeck, sel...)
			for _, v := range sel {
				if !played[v.Id] {
					played[v.Id] = true
					playedPts += cardPointRepro(v)
				}
			}
			for _, v := range room.Players {
				if v.ID == cur.ID {
					v.Must = true
				} else {
					v.Must = false
				}
			}
		} else {
			var inPoint int64
			for _, v := range room.TurnDeck {
				inPoint += cardPointRepro(v)
			}
			for _, v := range room.Players {
				if v.ID != cur.ID {
					v.InPoint += inPoint
				}
			}
			totalPt += inPoint
			room.TurnDeck = []Card{}
			prevID := (cur.ID - 1 + len(room.Players)) % len(room.Players)
			sort.SliceStable(room.Players, func(i, j int) bool {
				return room.Players[i].ID == prevID && room.Players[j].ID != prevID
			})
			for _, v := range room.Players {
				for len(v.Cards) < 5 && len(room.Deck) > 0 {
					v.Cards = append(v.Cards, room.Deck[0])
					room.Deck = room.Deck[1:]
				}
				v.CardNum = len(v.Cards)
			}
			sort.SliceStable(room.Players, func(i, j int) bool {
				return room.Players[i].ID < room.Players[j].ID
			})
			room.LastPH = 0
			room.LastCards = []Card{}
		}

		fullLog = append(fullLog, fmt.Sprintf("t%03d cur=%d sel=%v p0=%v p1=%v deck=%d td=%v",
			turn, cur.ID, idsOfRepro(sel), idsOfRepro(room.Players[0].Cards), idsOfRepro(room.Players[1].Cards), len(room.Deck), idsOfRepro(room.TurnDeck)))
		room.Current = (room.Current + 1) % 2
		room.Turn++

		over := false
		for _, v := range room.Players {
			if v.CardNum == 0 && len(room.Deck) == 0 {
				over = true
			}
		}
		if over {
			if len(room.TurnDeck) > 0 {
				var lp int64
				for _, v := range room.TurnDeck {
					lp += cardPointRepro(v)
				}
				for _, v := range room.Players {
					if v.CardNum == 0 {
						v.InPoint += lp
						break
					}
				}
				totalPt += lp
			}
			finished = true
			break
		}
	}
	leftover = 0
	for _, v := range room.Players {
		for _, c := range v.Cards {
			leftover += cardPointRepro(c)
		}
	}
	if totalPt+leftover != 100 {
		badTotal = true
		var deckPts int64
		exist := map[int]bool{}
		for id := range played {
			exist[id] = true
		}
		for _, p := range room.Players {
			for _, c := range p.Cards {
				exist[c.Id] = true
			}
		}
		for _, c := range room.Deck {
			deckPts += cardPointRepro(c)
			exist[c.Id] = true
		}
		var missIds []int
		var missPts int64
		for _, c := range initCards {
			if !exist[c.Id] {
				missIds = append(missIds, c.Id)
				missPts += cardPointRepro(c)
			}
		}
		trace = append(trace, fmt.Sprintf("DIAG totalPt=%d playedPts=%d leftover=%d deckLen=%d deckPts=%d missIds=%v missPts=%d (sum=%d)",
			totalPt, playedPts, leftover, len(room.Deck), deckPts, missIds, missPts, playedPts+leftover+deckPts+missPts))
		loc := map[int]string{}
		for _, p := range room.Players {
			for _, c := range p.Cards {
				loc[c.Id] = fmt.Sprintf("hand%d", p.ID)
			}
			for pt, groups := range p.handPattern {
				for _, g := range groups {
					for _, c := range g {
						loc[c.Id] = fmt.Sprintf("hp%d-%d", p.ID, pt)
					}
				}
			}
		}
		for _, c := range room.Deck {
			loc[c.Id] = "deck"
		}
		for _, c := range room.TurnDeck {
			loc[c.Id] = "turndeck"
		}
		var missLoc []string
		for _, id := range missIds {
			missLoc = append(missLoc, fmt.Sprintf("%d=>%s", id, loc[id]))
		}
		trace = append(trace, fmt.Sprintf("MISS-LOC %v", missLoc))
		if len(fullLog) > 45 {
			fullLog = fullLog[len(fullLog)-45:]
		}
		for _, l := range fullLog {
			trace = append(trace, "  "+l)
		}
	}
	return dup, revived, badTotal, totalPt, finished, leftover, trace
}

func TestDupRepro(t *testing.T) {
	var normal, leftoverUnsettled, realErr, dupCnt, revivedCnt, notFinished int
	const games = 4000
	for g := 0; g < games; g++ {
		seed := rand.Int63()
		dup, revived, badTotal, total, finished, leftover, trace := playOneAIGame(seed)
		if !finished {
			notFinished++
			if notFinished <= 2 {
				t.Logf("game %d seed=%d NOT FINISHED", g, seed)
				for _, s := range trace {
					t.Logf("  %s", s)
				}
			}
			continue
		}
		switch {
		case dup:
			dupCnt++
		case revived:
			revivedCnt++
		case badTotal:
			realErr++
		case total == 100:
			normal++
		default:
			leftoverUnsettled++
		}
		if (dup || revived || badTotal) && dupCnt+revivedCnt+realErr <= 6 {
			t.Logf("game %d seed=%d dup=%v revived=%v badTotal=%v total=%d leftover=%d", g, seed, dup, revived, badTotal, total, leftover)
			for _, s := range trace {
				t.Logf("  %s", s)
			}
		}
	}
	t.Logf("==== SUMMARY games=%d normal(total=100)=%d leftoverUnsettled(total<100,total+leftover=100)=%d realErr(total+leftover!=100)=%d dup=%d revived=%d notFinished=%d ====",
		games, normal, leftoverUnsettled, realErr, dupCnt, revivedCnt, notFinished)
	if dupCnt != 0 || revivedCnt != 0 || realErr != 0 {
		t.Fatalf("出现异常: dup=%d revived=%d realErr=%d", dupCnt, revivedCnt, realErr)
	}
}
