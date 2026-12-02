package database

import (
	"github.com/ratel-online/core/model"
)

type Texas struct {
	Room         *Room          `json:"room"`
	Players      []*TexasPlayer `json:"players"`
	Pot          uint           `json:"pot"`
	BB           int            `json:"bb"`
	SB           int            `json:"sb"`
	Pool         model.Pokers   `json:"pool"`
	Board        model.Pokers   `json:"board"`
	MaxBetAmount uint           `json:"maxBetAmount"`
	MaxBetPlayer *TexasPlayer   `json:"maxBetPlayer"`
	Round        string         `json:"round"`
	Folded       int            `json:"folded"`
	AllIn        int            `json:"allIn"`
}

func (g *Texas) Clean() {
	if g != nil {
		for _, p := range g.Players {
			close(p.State)
		}
	}
}

func (g *Texas) NextPlayer(id int64) *TexasPlayer {
	if g == nil || len(g.Players) == 0 {
		return nil
	}
	idx := -1
	for i, a := range g.Players {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return g.Players[0]
	}
	return g.Players[(idx+1)%len(g.Players)]
}

func (g *Texas) Player(id int64) *TexasPlayer {
	for _, p := range g.Players {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (g *Texas) SBPlayer() *TexasPlayer {
	return g.Players[g.SB]
}

func (g *Texas) BBPlayer() *TexasPlayer {
	return g.Players[g.BB]
}

// EliminateBustedPlayers moves zero-point players to the spectator list after payouts.
func (g *Texas) EliminateBustedPlayers() []string {
	room := g.Room
	room.Lock()
	defer room.Unlock()
	seats := getRoomPlayers(room.ID)
	spectators := getRoomSpectators(room.ID)
	if seats == nil || spectators == nil {
		return nil
	}
	var eliminated []string
	for _, participant := range g.Players {
		player := getPlayer(participant.ID)
		if player == nil || !seats.Has(player.ID) || player.Points() != 0 {
			continue
		}
		seats.Del(player.ID)
		spectators.Add(player.ID)
		player.SetRole(RoleSpectator)
		eliminated = append(eliminated, player.Name)
	}
	room.Players -= len(eliminated)
	if len(eliminated) > 0 {
		room.MaxPlayers = room.Players
	}
	if !seats.Has(room.Creator) {
		assignRoomOwner(room, seats)
	}
	return eliminated
}

func (g *Texas) Bet(player *TexasPlayer, amount uint) {
	if amount > 0 {
		g.Pot += player.Bet(amount)
		if player.Amount() == 0 {
			player.AllIn = true
			g.AllIn++
		}
	}
	if g.MaxBetPlayer == nil {
		g.MaxBetPlayer = player
	}
	if player.Bets > g.MaxBetAmount {
		g.MaxBetAmount = player.Bets
		g.MaxBetPlayer = player
	}
}

func (g *Texas) RoundEnd(currentPlayerId int64) bool {
	if g.AllIn == len(g.Players) ||
		g.AllIn+g.Folded == len(g.Players) ||
		(g.MaxBetPlayer != nil && g.MaxBetPlayer.ID == currentPlayerId) {
		return true
	}
	// all players except one folded or allin
	if g.AllIn+g.Folded == len(g.Players)-1 {
		var activeBet, highestBet uint
		for _, p := range g.Players {
			if p.Folded {
				continue
			}
			highestBet = max(highestBet, p.Bets)
			if !p.AllIn {
				activeBet = p.Bets
			}
		}
		return activeBet == highestBet
	}
	return false
}

func (g *Texas) AmountToCall(player *TexasPlayer) uint {
	target := g.MaxBetAmount
	if g.AllIn+g.Folded == len(g.Players)-1 {
		target = player.Bets
		for _, opponent := range g.Players {
			if !opponent.Folded {
				target = max(target, opponent.Bets)
			}
		}
	}
	return target - player.Bets
}

type TexasPlayer struct {
	ID     int64        `json:"id"`
	Name   string       `json:"name"`
	State  chan int     `json:"state"`
	Hand   model.Pokers `json:"hand"`
	Bets   uint         `json:"bets"`
	Folded bool         `json:"folded"`
	AllIn  bool         `json:"allIn"`
}

func (p *TexasPlayer) Amount() uint {
	return uint(GetPlayer(p.ID).Points())
}

func (p *TexasPlayer) Bet(amount uint) uint {
	paid := uint(-GetPlayer(p.ID).AddPoints(-int(amount)))
	p.Bets += paid
	return paid
}

func (p *TexasPlayer) Add(amount uint) {
	GetPlayer(p.ID).AddPoints(int(amount))
}
