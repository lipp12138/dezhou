package texas

import (
	"maps"
	"slices"

	"github.com/ratel-online/core/model"
	"github.com/ratel-online/core/util/poker"
	"github.com/ratel-online/server/consts"
	"github.com/ratel-online/server/database"
)

const (
	minimumBet = 150
	smallBlind = minimumBet / 2
)

func Init(room *database.Room) (game database.RoomGame, err error) {
	seatIDs := slices.Sorted(maps.Keys(database.RoomPlayers(room.ID)))
	if len(seatIDs) < 2 || len(seatIDs) > consts.TexasMaxPlayers {
		return nil, consts.ErrorsGamePlayersInvalid
	}
	deck := shuffledDeck()
	players := make([]*database.TexasPlayer, 0, len(seatIDs))
	for index, id := range seatIDs {
		players = append(players, &database.TexasPlayer{
			ID:    id,
			Name:  database.GetPlayer(id).Name,
			State: make(chan int, 1),
			Hand:  deck[index*2 : (index+1)*2],
		})
	}
	var bigBlind int
	if previous, ok := room.Game.(*database.Texas); ok {
		for offset := 1; offset <= len(previous.Players); offset++ {
			id := previous.Players[(previous.BB+offset)%len(previous.Players)].ID
			if index, found := slices.BinarySearch(seatIDs, id); found {
				bigBlind = index
				break
			}
		}
	}
	hand := &database.Texas{
		Room:    room,
		Players: players,
		BB:      bigBlind,
		SB:      (bigBlind + 1) % len(players),
		Pool:    deck[len(players)*2:],
		Round:   "start",
	}
	return hand, nextRound(hand)
}

func shuffledDeck() model.Pokers {
	deck := slices.DeleteFunc(poker.GetTexasBase(), func(card model.Poker) bool {
		return card.Key >= 2 && card.Key <= 5
	})
	deck.Shuffle(len(deck), 1)
	return deck
}

func nextPlayer(current *database.Player, game *database.Texas, state int) error {
	next := game.NextPlayer(current.ID)
	if next != nil {
		next.State <- state
	}
	return nil
}
